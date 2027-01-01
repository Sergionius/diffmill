package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Sergionius/diffmill/internal/engine"
)

// Event is the public, deliberately small diagnostic record. It contains no
// task data, commands, prompts, diffs, environment, or provider payloads.
type Event struct {
	ID            int64                   `json:"id"`
	RunID         engine.RunID            `json:"run_id"`
	Attempt       engine.LogicalAttempt   `json:"attempt"`
	InvocationID  engine.InvocationID     `json:"invocation_id"`
	Kind          string                  `json:"kind"`
	Stage         engine.StageKind        `json:"stage"`
	Status        engine.InvocationStatus `json:"status"`
	Outcome       engine.WorkflowOutcome  `json:"outcome"`
	CheckIndex    int                     `json:"check_index,omitempty"`
	ExitCode      int                     `json:"exit_code,omitempty"`
	Verdict       string                  `json:"verdict,omitempty"`
	ErrorCategory string                  `json:"error_category,omitempty"`
	OccurredAt    time.Time               `json:"occurred_at"`
	SnapshotID    string                  `json:"snapshot_id,omitempty"`
	Message       string                  `json:"message,omitempty"`
}

// checkSummary is a fixed, numeric-only encoding kept in the existing message
// column for schema compatibility. It never contains command text or report
// identifiers.
func checkSummary(mode, kind string, baselineItems, currentItems, existing, added, resolved, missing int) string {
	return fmt.Sprintf("summary mode=%s result=%s baseline_items=%d current_items=%d existing=%d new=%d resolved=%d missing=%d", mode, kind, baselineItems, currentItems, existing, added, resolved, missing)
}

func parseCheckSummary(value string) (mode, kind string, counts [6]int, ok bool) {
	var baseline, current, existing, added, resolved, missing int
	if _, err := fmt.Sscanf(value, "summary mode=%s result=%s baseline_items=%d current_items=%d existing=%d new=%d resolved=%d missing=%d", &mode, &kind, &baseline, &current, &existing, &added, &resolved, &missing); err != nil {
		return "", "", counts, false
	}
	counts = [6]int{baseline, current, existing, added, resolved, missing}
	return mode, kind, counts, true
}

func (s *SQLiteStore) appendEventFile(event Event) error {
	dir := filepath.Join(s.layout.Runs, string(event.RunID), "attempts", fmt.Sprintf("%04d", int(event.Attempt)))
	if err := ensureArtifactDirectory(dir); err != nil {
		return err
	}
	path := filepath.Join(dir, "events.jsonl")
	info, err := os.Lstat(path)
	if err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || !ownedByCurrentUser(info)) {
		return fmt.Errorf("unsafe event log")
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if info, err := file.Stat(); err == nil && info.Size()+int64(len(data)+1) > MaxAttemptLogBytes {
		return fmt.Errorf("attempt event log limit exceeded")
	}
	if _, err = file.Write(append(data, '\n')); err != nil {
		return err
	}
	return file.Sync()
}

func (s *SQLiteStore) Events(ctx context.Context, runID engine.RunID, attempt *engine.LogicalAttempt) ([]engine.HistoryEvent, error) {
	return s.events(ctx, runID, attempt, 0)
}

// WatchReady keeps idle waits cheap: no deserialization of checkpoints or
// history until there is something new or the worker releases its lock.
func (s *SQLiteStore) WatchReady(ctx context.Context, id engine.RunID, after int64) (bool, error) {
	owner, err := activeRun(s.layout.WorkspaceLock)
	if err != nil || owner != id {
		return true, err
	}
	var ready bool
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM events WHERE run_id=? AND event_id>?)`, id, after).Scan(&ready)
	return ready, err
}

// EventsAfter uses the durable SQLite event ID, not the attempt number or a
// timestamp. IDs need not be consecutive for a single run.
func (s *SQLiteStore) EventsAfter(ctx context.Context, runID engine.RunID, after int64) ([]engine.HistoryEvent, error) {
	return s.events(ctx, runID, nil, after)
}

func (s *SQLiteStore) events(ctx context.Context, runID engine.RunID, attempt *engine.LogicalAttempt, after int64) ([]engine.HistoryEvent, error) {
	if !validRunID(runID) {
		return nil, fmt.Errorf("invalid run ID")
	}
	query := `SELECT e.event_id, e.attempt, e.invocation_id, e.kind, s.kind, e.stage_status, e.outcome, e.check_index, e.exit_code, e.verdict, e.error_category, e.occurred_at, e.snapshot_id, e.message FROM events e JOIN stages s ON s.run_id = e.run_id AND s.invocation_id = e.invocation_id WHERE e.run_id = ? AND e.event_id > ?`
	args := []any{string(runID), after}
	if attempt != nil {
		query += " AND e.attempt = ?"
		args = append(args, int(*attempt))
	}
	query += " ORDER BY e.event_id"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("read events: %w", err)
	}
	defer rows.Close()
	var result []engine.HistoryEvent
	for rows.Next() {
		var e Event
		var occurred string
		var stage, status, outcome, invocation string
		if err := rows.Scan(&e.ID, &e.Attempt, &invocation, &e.Kind, &stage, &status, &outcome, &e.CheckIndex, &e.ExitCode, &e.Verdict, &e.ErrorCategory, &occurred, &e.SnapshotID, &e.Message); err != nil {
			return nil, err
		}
		parsed, parseErr := time.Parse(time.RFC3339Nano, occurred)
		if parseErr != nil {
			return nil, fmt.Errorf("invalid event time")
		}
		mode, comparison, counts, _ := parseCheckSummary(e.Message)
		result = append(result, engine.HistoryEvent{ID: e.ID, RunID: runID, Attempt: e.Attempt, InvocationID: engine.InvocationID(invocation), Kind: e.Kind, Stage: engine.StageKind(stage), Status: engine.InvocationStatus(status), Outcome: engine.WorkflowOutcome(outcome), CheckIndex: e.CheckIndex, ExitCode: e.ExitCode, Mode: mode, ComparisonKind: comparison, BaselineItems: counts[0], CurrentItems: counts[1], ExistingIssues: counts[2], NewIssues: counts[3], ResolvedIssues: counts[4], MissingItems: counts[5], Verdict: e.Verdict, ErrorCategory: e.ErrorCategory, OccurredAt: parsed.Format(time.RFC3339Nano), SnapshotID: e.SnapshotID, Message: e.Message})
	}
	return result, rows.Err()
}

// AppendEvent persists a validated public event and mirrors it to JSONL. The
// database row is authoritative; a JSONL failure never confirms or duplicates
// a stage operation.
func (s *SQLiteStore) AppendEvent(ctx context.Context, event Event) error {
	if !validRunID(event.RunID) || !event.InvocationID.Valid() || event.Attempt < 1 || event.Kind == "" {
		return fmt.Errorf("invalid event")
	}
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now().UTC()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)
	if err := s.recordEventTx(ctx, tx, event); err != nil {
		return fmt.Errorf("record event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := s.appendEventFile(event); err != nil {
		return fmt.Errorf("write event log: %w", err)
	}
	return nil
}

func (s *SQLiteStore) recordEventTx(ctx context.Context, tx *sql.Tx, event Event) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO events(run_id, attempt, invocation_id, kind, stage_status, outcome, check_index, exit_code, verdict, error_category, occurred_at, snapshot_id, message) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, string(event.RunID), int(event.Attempt), string(event.InvocationID), event.Kind, string(event.Status), string(event.Outcome), event.CheckIndex, event.ExitCode, event.Verdict, event.ErrorCategory, event.OccurredAt.UTC().Format(time.RFC3339Nano), event.SnapshotID, event.Message)
	return err
}

func (s *SQLiteStore) recordEventFile(event Event) { _ = s.appendEventFile(event) }
