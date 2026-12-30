package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Sergionius/diffmill/internal/engine"
)

func (s *SQLiteStore) CreateRun(ctx context.Context, config engine.RunConfig, baseline engine.Baseline) (engine.RunID, error) {
	if config.ContractVersion != engine.ContractVersion || config.Task == "" || config.MaxFixes < 0 {
		return "", fmt.Errorf("invalid run configuration")
	}
	if baseline.Head == "" {
		return "", fmt.Errorf("baseline HEAD is required")
	}
	id, err := NewRunID()
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(baseline)
	if err != nil {
		return "", fmt.Errorf("encode baseline: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin create run: %w", err)
	}
	defer rollback(tx)
	_, err = tx.ExecContext(ctx, `INSERT INTO runs
		(run_id, task, planner, developer, reviewer, max_fixes, contract_version, checks_fingerprint, baseline_json, check_count)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, string(id), config.Task, config.Planner, config.Developer,
		config.Reviewer, config.MaxFixes, config.ContractVersion, config.ChecksFingerprint, string(data), config.CheckCount)
	if err != nil {
		return "", fmt.Errorf("insert run: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit run: %w", err)
	}
	return id, nil
}

func (s *SQLiteStore) LoadRun(ctx context.Context, id engine.RunID) (engine.RunConfig, engine.Baseline, error) {
	if !validRunID(id) {
		return engine.RunConfig{}, engine.Baseline{}, fmt.Errorf("invalid run ID")
	}
	var config engine.RunConfig
	var baseline engine.Baseline
	var baselineJSON string
	countExpr := "COALESCE(check_count,-1)"
	if s.legacyCounts {
		countExpr = "-1"
	}
	row := s.db.QueryRowContext(ctx, `SELECT task, planner, developer, reviewer, max_fixes, contract_version, checks_fingerprint, baseline_json, `+countExpr+` FROM runs WHERE run_id = ?`, string(id))
	if err := row.Scan(&config.Task, &config.Planner, &config.Developer, &config.Reviewer, &config.MaxFixes, &config.ContractVersion, &config.ChecksFingerprint, &baselineJSON, &config.CheckCount); err != nil {
		if err == sql.ErrNoRows {
			return engine.RunConfig{}, engine.Baseline{}, ErrNotFound
		}
		return engine.RunConfig{}, engine.Baseline{}, fmt.Errorf("load run: %w", err)
	}
	if err := json.Unmarshal([]byte(baselineJSON), &baseline); err != nil || baseline.Head == "" {
		return engine.RunConfig{}, engine.Baseline{}, fmt.Errorf("invalid stored baseline")
	}
	if !validRunID(id) || config.ContractVersion != engine.ContractVersion {
		return engine.RunConfig{}, engine.Baseline{}, fmt.Errorf("invalid stored run")
	}
	return config, baseline, nil
}

func (s *SQLiteStore) ListRuns(ctx context.Context) ([]engine.RunSummary, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.run_id, r.created_at,
		COALESCE((SELECT CASE WHEN s.status = 'started' THEN 'running' WHEN s.status='final' THEN (SELECT json_extract(checkpoint_json,'$.final_state') FROM checkpoints c WHERE c.run_id=s.run_id AND c.invocation_id=s.invocation_id) ELSE s.outcome END FROM stages s WHERE s.run_id = r.run_id ORDER BY s.event_order DESC LIMIT 1), 'created'),
		COALESCE((SELECT s.kind FROM stages s WHERE s.run_id = r.run_id ORDER BY s.event_order DESC LIMIT 1), ''),
		COALESCE((SELECT s.attempt FROM stages s WHERE s.run_id = r.run_id ORDER BY s.event_order DESC LIMIT 1), 0)
		FROM runs r ORDER BY r.created_at DESC, r.rowid DESC LIMIT 20`)
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	defer rows.Close()
	var result []engine.RunSummary
	owner, lockErr := activeRun(s.layout.WorkspaceLock)
	if lockErr != nil {
		return nil, fmt.Errorf("inspect workspace activity: %w", lockErr)
	}
	for rows.Next() {
		var id, created, state, stage string
		var attempt int
		if err := rows.Scan(&id, &created, &state, &stage, &attempt); err != nil {
			return nil, err
		}
		active := owner == engine.RunID(id) && state == "running"
		if state == "running" && !active {
			state = "interrupted"
		}
		result = append(result, engine.RunSummary{RunID: engine.RunID(id), State: state, CreatedAt: created, Stage: engine.StageKind(stage), Attempt: engine.LogicalAttempt(attempt), Active: active})
	}
	return result, rows.Err()
}

func (s *SQLiteStore) LoadRunDetails(ctx context.Context, id engine.RunID) (engine.RunDetails, error) {
	config, baseline, err := s.LoadRun(ctx, id)
	if err != nil {
		return engine.RunDetails{}, err
	}
	history, err := s.History(ctx, id)
	if err != nil {
		return engine.RunDetails{}, err
	}
	checkpoint, err := s.LoadCheckpoint(ctx, id)
	hasCheckpoint := err == nil
	if err != nil && err != engine.ErrCheckpointNotFound {
		return engine.RunDetails{}, err
	}
	owner, err := activeRun(s.layout.WorkspaceLock)
	if err != nil {
		return engine.RunDetails{}, err
	}
	active := false
	if len(history) > 0 {
		active = owner == id && history[len(history)-1].Status == engine.InvocationStarted
	}
	checks := config.CheckCount
	return engine.RunDetails{RunID: id, Config: config, Baseline: baseline, History: history, Checkpoint: checkpoint, HasCheckpoint: hasCheckpoint, Active: active, Checks: checks}, nil
}

func rollback(tx *sql.Tx) { _ = tx.Rollback() }
