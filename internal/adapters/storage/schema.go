package storage

import (
	"context"
	"database/sql"
	"fmt"
)

const schemaVersion = 1

const schemaSQL = `
CREATE TABLE IF NOT EXISTS schema_version (
  version INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS runs (
  run_id TEXT PRIMARY KEY,
  task TEXT NOT NULL,
  planner TEXT NOT NULL,
  developer TEXT NOT NULL,
  reviewer TEXT NOT NULL,
  max_fixes INTEGER NOT NULL CHECK (max_fixes >= 0),
  contract_version INTEGER NOT NULL,
  checks_fingerprint TEXT NOT NULL,
  baseline_json TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS attempts (
  run_id TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
  attempt INTEGER NOT NULL CHECK (attempt > 0),
  attempt_id TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (run_id, attempt),
  UNIQUE (run_id, attempt_id)
);
CREATE TABLE IF NOT EXISTS stages (
  run_id TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
  attempt INTEGER NOT NULL,
  stage_id TEXT NOT NULL,
  invocation_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('plan', 'implement', 'check', 'review', 'fix')),
  fix_number INTEGER NOT NULL CHECK (fix_number >= 0),
  status TEXT NOT NULL CHECK (status IN ('started', 'confirmed', 'technical-error', 'interrupted', 'final')),
  outcome TEXT NOT NULL CHECK (outcome IN ('started', 'confirmed', 'technical-error', 'interrupted', 'final')),
  event_order INTEGER NOT NULL,
  started_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
  completed_at TEXT,
  PRIMARY KEY (run_id, invocation_id),
  FOREIGN KEY (run_id, attempt) REFERENCES attempts(run_id, attempt)
);
CREATE TABLE IF NOT EXISTS checkpoints (
  run_id TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
  invocation_id TEXT NOT NULL,
  checkpoint_json TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (run_id, invocation_id),
  FOREIGN KEY (run_id, invocation_id) REFERENCES stages(run_id, invocation_id)
);
CREATE TABLE IF NOT EXISTS artifacts (
  run_id TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
  attempt INTEGER NOT NULL,
  name TEXT NOT NULL,
  private INTEGER NOT NULL CHECK (private IN (0, 1)),
  content BLOB NOT NULL,
  created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (run_id, attempt, name),
  FOREIGN KEY (run_id, attempt) REFERENCES attempts(run_id, attempt)
);
CREATE INDEX IF NOT EXISTS stages_run_order ON stages(run_id, event_order);
CREATE INDEX IF NOT EXISTS attempts_run_order ON attempts(run_id, attempt);
`

func initializeSchema(ctx context.Context, db *sql.DB) error {
	var version int
	err := db.QueryRowContext(ctx, "SELECT version FROM schema_version LIMIT 1").Scan(&version)
	if err == sql.ErrNoRows {
		if _, err := db.ExecContext(ctx, "INSERT INTO schema_version(version) VALUES (?)", schemaVersion); err != nil {
			return fmt.Errorf("initialize schema version: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	} else if version != schemaVersion {
		return fmt.Errorf("unsupported SQLite schema version %d", version)
	}
	return nil
}
