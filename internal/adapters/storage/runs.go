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
		(run_id, task, planner, developer, reviewer, max_fixes, contract_version, checks_fingerprint, baseline_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, string(id), config.Task, config.Planner, config.Developer,
		config.Reviewer, config.MaxFixes, config.ContractVersion, config.ChecksFingerprint, string(data))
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
	row := s.db.QueryRowContext(ctx, `SELECT task, planner, developer, reviewer, max_fixes, contract_version, checks_fingerprint, baseline_json FROM runs WHERE run_id = ?`, string(id))
	if err := row.Scan(&config.Task, &config.Planner, &config.Developer, &config.Reviewer, &config.MaxFixes, &config.ContractVersion, &config.ChecksFingerprint, &baselineJSON); err != nil {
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

func rollback(tx *sql.Tx) { _ = tx.Rollback() }
