package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Sergionius/diffmill/internal/engine"
)

func (s *SQLiteStore) BeginStage(ctx context.Context, runID engine.RunID, start engine.StageStart) error {
	if !validRunID(runID) || start.RunID != runID || !start.AttemptID.Valid() || !start.StageID.Valid() || !start.InvocationID.Valid() || start.Kind == "" || start.Attempt < 1 || start.Fix < 0 {
		return fmt.Errorf("invalid stage start")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin stage: %w", err)
	}
	defer rollback(tx)
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM runs WHERE run_id = ?", string(runID)).Scan(&exists); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return fmt.Errorf("verify run: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO attempts(run_id, attempt, attempt_id) VALUES (?, ?, ?)
		ON CONFLICT(run_id, attempt) DO NOTHING`, string(runID), int(start.Attempt), string(start.AttemptID))
	if err != nil {
		return fmt.Errorf("insert attempt: %w", err)
	}
	// A replacement invocation supersedes a crashed one under the workspace lock.
	if _, err = tx.ExecContext(ctx, `UPDATE stages SET status='interrupted', outcome='interrupted', completed_at=CURRENT_TIMESTAMP WHERE run_id=? AND status='started'`, runID); err != nil {
		return err
	}
	var attemptID string
	if err := tx.QueryRowContext(ctx, "SELECT attempt_id FROM attempts WHERE run_id = ? AND attempt = ?", string(runID), int(start.Attempt)).Scan(&attemptID); err != nil || attemptID != string(start.AttemptID) {
		return fmt.Errorf("attempt identity conflicts")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO stages
		(run_id, attempt, stage_id, invocation_id, kind, fix_number, status, outcome, event_order)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, (SELECT COALESCE(MAX(event_order), 0) + 1 FROM stages WHERE run_id = ?))`, string(runID), int(start.Attempt), string(start.StageID), string(start.InvocationID),
		string(start.Kind), int(start.Fix), string(engine.InvocationStarted), string(engine.OutcomeStarted), string(runID))
	if err != nil {
		return fmt.Errorf("record stage start: %w", err)
	}
	if s.lock != nil {
		if err := s.lock.RegisterOwner(runID); err != nil {
			return err
		}
	}
	startedEvent := Event{RunID: runID, Attempt: start.Attempt, InvocationID: start.InvocationID, Kind: "started", Stage: start.Kind, Status: engine.InvocationStarted, Outcome: engine.OutcomeStarted, OccurredAt: time.Now().UTC()}
	if err := s.recordEventTx(ctx, tx, startedEvent); err != nil {
		return fmt.Errorf("record stage event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit stage start: %w", err)
	}
	s.recordEventFile(startedEvent)
	return nil
}

func (s *SQLiteStore) CompleteStage(ctx context.Context, runID engine.RunID, invocationID engine.InvocationID, result engine.StageResult) error {
	if !validRunID(runID) || !invocationID.Valid() || !validInvocationStatus(result.Status) || !validWorkflowOutcome(result.Outcome) || result.Status == engine.InvocationStarted || result.Outcome == engine.OutcomeStarted {
		return fmt.Errorf("invalid stage result")
	}
	if result.Checkpoint.FixContext != nil && result.Checkpoint.FixContext.Check != nil {
		failure := result.Checkpoint.FixContext.Check
		failure.Diagnostics = SanitizeDiagnostics(failure.Diagnostics)
	}
	data, err := json.Marshal(result.Checkpoint)
	if err != nil {
		return fmt.Errorf("encode checkpoint: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin stage completion: %w", err)
	}
	defer rollback(tx)
	var attempt int
	var kind string
	var prior engine.InvocationStatus
	if err := tx.QueryRowContext(ctx, `SELECT attempt,kind,status FROM stages WHERE run_id=? AND invocation_id=? AND event_order=(SELECT MAX(event_order) FROM stages WHERE run_id=?)`, runID, invocationID, runID).Scan(&attempt, &kind, &prior); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("stage is missing or already completed")
		}
		return fmt.Errorf("load stage: %w", err)
	}
	final := result.Status == engine.InvocationFinal && result.Outcome == engine.OutcomeFinal && result.Checkpoint.Terminal()
	if prior != engine.InvocationStarted && !(prior == engine.InvocationConfirmed && final) {
		return fmt.Errorf("stage already completed")
	}
	for _, record := range result.Evidence {
		if record.RunID != runID || record.Attempt != engine.LogicalAttempt(attempt) {
			return fmt.Errorf("evidence is not bound to stage")
		}
		if err := validateEvidenceRecord(record); err != nil {
			return err
		}
		payload, err := canonicalReport(record.Report)
		if err != nil {
			return err
		}
		if err := insertEvidenceTx(ctx, tx, record, payload); err != nil {
			return err
		}
	}
	completedAt := time.Now().UTC()
	res, err := tx.ExecContext(ctx, `UPDATE stages SET status = ?, outcome = ?, completed_at = ?
		WHERE run_id = ? AND invocation_id = ? AND status = ?`, string(result.Status), string(result.Outcome), completedAt.Format(time.RFC3339Nano),
		string(runID), string(invocationID), prior)
	if err != nil {
		return fmt.Errorf("complete stage: %w", err)
	}
	count, err := res.RowsAffected()
	if err != nil || count != 1 {
		return fmt.Errorf("stage is missing or already completed")
	}
	if result.Status == engine.InvocationConfirmed || final {
		if _, err := tx.ExecContext(ctx, `INSERT INTO checkpoints(run_id, invocation_id, checkpoint_json) VALUES (?, ?, ?)
            ON CONFLICT(run_id,invocation_id) DO UPDATE SET checkpoint_json=excluded.checkpoint_json`, runID, invocationID, string(data)); err != nil {
			return fmt.Errorf("record checkpoint: %w", err)
		}
	}
	completedEvent := Event{RunID: runID, Attempt: engine.LogicalAttempt(attempt), InvocationID: invocationID, Kind: "completed", Stage: engine.StageKind(kind), Status: result.Status, Outcome: result.Outcome, OccurredAt: completedAt, SnapshotID: result.Checkpoint.CurrentSnapshot.ID}
	cp := result.Checkpoint
	completedEvent.Verdict = string(cp.Verdict)
	if result.Status == engine.InvocationTechnicalError || result.Status == engine.InvocationInterrupted {
		completedEvent.ErrorCategory = engine.SafeErrorCategory(result.ErrorCategory)
	} else if final {
		completedEvent.Kind = "final"
		completedEvent.Message = string(cp.FinalState)
	} else if kind == string(engine.StageCheck) || kind == string(engine.StageBaseline) {
		completedEvent.CheckIndex = persistedCheckIndex(cp)
		completedEvent.ExitCode = persistedCheckExit(cp)
		if result := persistedCheckSummary(cp, kind); result != "" {
			completedEvent.Message = result
		}
		if cp.FixContext != nil && cp.FixContext.Check != nil {
			f := cp.FixContext.Check
			completedEvent.CheckIndex = f.CheckIndex + 1
			completedEvent.ExitCode = f.ExitCode
			completedEvent.Message = checkSummary(summaryMode(f.ComparisonKind), f.ComparisonKind, 0, 0, f.ExistingIssues, f.NewIssues, f.ResolvedIssues, f.MissingItems)
			phase := "current"
			if kind == string(engine.StageBaseline) {
				phase = "baseline"
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO private_diagnostics(run_id,attempt,phase,check_index,diagnostics) VALUES(?,?,?,?,?)`, runID, attempt, phase, f.CheckIndex+1, f.Diagnostics); err != nil {
				return err
			}
		}
	}
	if err := s.recordEventTx(ctx, tx, completedEvent); err != nil {
		return fmt.Errorf("record completion event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit stage completion: %w", err)
	}
	s.recordEventFile(completedEvent)
	return nil
}

func (s *SQLiteStore) LoadCheckpoint(ctx context.Context, runID engine.RunID) (engine.Checkpoint, error) {
	if !validRunID(runID) {
		return engine.Checkpoint{}, fmt.Errorf("invalid run ID")
	}
	var data string
	// A missing latest checkpoint is corruption, not permission to replay an older stage.
	err := s.db.QueryRowContext(ctx, `SELECT c.checkpoint_json FROM stages s LEFT JOIN checkpoints c
        ON s.run_id=c.run_id AND s.invocation_id=c.invocation_id WHERE s.run_id=?
        AND s.status IN ('confirmed','final') ORDER BY s.event_order DESC LIMIT 1`, runID).Scan(&data)
	if err == sql.ErrNoRows {
		return engine.Checkpoint{}, engine.ErrCheckpointNotFound
	}
	if err != nil {
		return engine.Checkpoint{}, fmt.Errorf("load checkpoint: %w", err)
	}
	var checkpoint engine.Checkpoint
	if err := json.Unmarshal([]byte(data), &checkpoint); err != nil {
		return engine.Checkpoint{}, fmt.Errorf("invalid stored checkpoint")
	}
	return checkpoint, nil
}

func (s *SQLiteStore) History(ctx context.Context, runID engine.RunID) ([]engine.StageHistoryEntry, error) {
	if !validRunID(runID) {
		return nil, fmt.Errorf("invalid run ID")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT s.attempt, a.attempt_id, s.stage_id, s.invocation_id, s.kind, s.fix_number, s.status, s.outcome FROM stages s JOIN attempts a ON a.run_id = s.run_id AND a.attempt = s.attempt WHERE s.run_id = ? ORDER BY s.event_order`, string(runID))
	if err != nil {
		return nil, fmt.Errorf("read stage history: %w", err)
	}
	defer rows.Close()
	var history []engine.StageHistoryEntry
	for rows.Next() {
		var entry engine.StageHistoryEntry
		var attempt, fix int
		var attemptID, stageID, invocationID, kind, status, outcome string
		if err := rows.Scan(&attempt, &attemptID, &stageID, &invocationID, &kind, &fix, &status, &outcome); err != nil {
			return nil, fmt.Errorf("read stage history row: %w", err)
		}
		entry = engine.StageHistoryEntry{RunID: runID, AttemptID: engine.AttemptID(attemptID), StageID: engine.StageID(stageID), InvocationID: engine.InvocationID(invocationID), Kind: engine.StageKind(kind), Attempt: engine.LogicalAttempt(attempt), Fix: engine.FixNumber(fix), Status: engine.InvocationStatus(status), Outcome: engine.WorkflowOutcome(outcome)}
		history = append(history, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read stage history: %w", err)
	}
	return history, nil
}

func (s *SQLiteStore) SaveArtifact(ctx context.Context, runID engine.RunID, attempt engine.LogicalAttempt, artifact engine.RunArtifact) error {
	if !validRunID(runID) || attempt < 1 || artifact.Name == "" || len(artifact.Name) > 128 {
		return fmt.Errorf("invalid artifact")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)
	attemptID := engine.AttemptID(fmt.Sprintf("attempt-%d", attempt))
	_, err = tx.ExecContext(ctx, `INSERT INTO attempts(run_id, attempt, attempt_id) VALUES (?, ?, ?) ON CONFLICT(run_id, attempt) DO NOTHING`, string(runID), int(attempt), string(attemptID))
	if err == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO artifacts(run_id, attempt, name, private, content) VALUES (?, ?, ?, ?, ?)`, string(runID), int(attempt), artifact.Name, boolInt(artifact.Private), artifact.Content)
	}
	if err != nil {
		return fmt.Errorf("save artifact: %w", err)
	}
	return tx.Commit()
}

func summaryMode(kind string) string {
	if kind == "" {
		return "strict"
	}
	return "evidence"
}

func persistedCheckSummary(checkpoint engine.Checkpoint, kind string) string {
	var results []engine.PersistedCheckResult
	if kind == string(engine.StageBaseline) {
		results = checkpoint.BaselineChecks
	} else {
		results = checkpoint.ConfirmedChecks
	}
	if len(results) == 0 {
		return ""
	}
	r := results[len(results)-1]
	mode := "strict"
	if r.ComparisonKind != "" {
		mode = "evidence"
	}
	if kind == string(engine.StageBaseline) {
		return checkSummary("baseline", "baseline", r.BaselineItems, 0, 0, 0, 0, 0)
	}
	return checkSummary(mode, r.ComparisonKind, r.BaselineItems, r.CurrentItems, r.ExistingIssues, r.NewIssues, r.ResolvedIssues, r.MissingItems)
}

func persistedCheckExit(checkpoint engine.Checkpoint) int {
	if len(checkpoint.ConfirmedChecks) > 0 {
		return checkpoint.ConfirmedChecks[len(checkpoint.ConfirmedChecks)-1].ExitCode
	}
	if len(checkpoint.BaselineChecks) > 0 {
		return checkpoint.BaselineChecks[len(checkpoint.BaselineChecks)-1].ExitCode
	}
	return 0
}

func persistedCheckIndex(checkpoint engine.Checkpoint) int {
	if len(checkpoint.ConfirmedChecks) > 0 {
		return checkpoint.ConfirmedChecks[len(checkpoint.ConfirmedChecks)-1].Index + 1
	}
	if len(checkpoint.BaselineChecks) > 0 {
		return checkpoint.BaselineChecks[len(checkpoint.BaselineChecks)-1].Index + 1
	}
	return 0
}

func validInvocationStatus(status engine.InvocationStatus) bool {
	switch status {
	case engine.InvocationConfirmed, engine.InvocationTechnicalError, engine.InvocationInterrupted, engine.InvocationFinal:
		return true
	default:
		return false
	}
}

func validWorkflowOutcome(outcome engine.WorkflowOutcome) bool {
	switch outcome {
	case engine.OutcomeConfirmed, engine.OutcomeTechnicalError, engine.OutcomeInterrupted, engine.OutcomeFinal:
		return true
	default:
		return false
	}
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
