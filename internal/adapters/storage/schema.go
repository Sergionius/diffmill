package storage

import (
	"context"
	"database/sql"
	"fmt"
)

const schemaVersion = 4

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
  check_count INTEGER CHECK(check_count >= 0),
  planner_model TEXT,
  developer_model TEXT,
  reviewer_model TEXT,
  step_timeout INTEGER CHECK(step_timeout > 0),
  project_config_present INTEGER CHECK(project_config_present IN (0, 1)),
  project_config_sha256 TEXT,
  project_checks INTEGER CHECK(project_checks >= 0),
  cli_checks INTEGER CHECK(cli_checks >= 0),
  config_version INTEGER,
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
CREATE TABLE IF NOT EXISTS events (
  event_id INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
  attempt INTEGER NOT NULL,
  invocation_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  stage_status TEXT NOT NULL,
  outcome TEXT NOT NULL,
  check_index INTEGER NOT NULL DEFAULT 0,
  exit_code INTEGER NOT NULL DEFAULT 0,
  verdict TEXT NOT NULL DEFAULT '',
  error_category TEXT NOT NULL DEFAULT '',
  occurred_at TEXT NOT NULL,
  snapshot_id TEXT NOT NULL DEFAULT '',
  message TEXT NOT NULL DEFAULT '',
  UNIQUE(run_id, invocation_id, kind),
  FOREIGN KEY (run_id, attempt) REFERENCES attempts(run_id, attempt),
  FOREIGN KEY (run_id, invocation_id) REFERENCES stages(run_id, invocation_id)
);
CREATE INDEX IF NOT EXISTS events_run_order ON events(run_id, event_id);
CREATE INDEX IF NOT EXISTS events_attempt_order ON events(run_id, attempt, event_id);
CREATE TABLE IF NOT EXISTS private_diagnostics (
  run_id TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
  attempt INTEGER NOT NULL,
  check_index INTEGER NOT NULL,
  diagnostics TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY(run_id, attempt, check_index),
  FOREIGN KEY (run_id, attempt) REFERENCES attempts(run_id, attempt)
);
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
	} else if version > schemaVersion || version < 1 {
		return fmt.Errorf("unsupported SQLite schema version %d", version)
	} else if version < schemaVersion {
		// Migrations are deliberately sequential and transactional. SQLite does
		// not support IF NOT EXISTS on ALTER TABLE, so inspect each column first;
		// this keeps the v2 check_count migration separate from the M4 fields.
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer rollback(tx)
		if version < 3 {
			if err := addColumnIfMissing(ctx, tx, "check_count", "INTEGER CHECK(check_count >= 0)"); err != nil {
				return fmt.Errorf("upgrade runs check_count: %w", err)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE schema_version SET version=3`); err != nil {
				return err
			}
		}
		for _, column := range []struct{ name, definition string }{
			{"planner_model", "TEXT"}, {"developer_model", "TEXT"}, {"reviewer_model", "TEXT"},
			{"step_timeout", "INTEGER CHECK(step_timeout > 0)"},
			{"project_config_present", "INTEGER CHECK(project_config_present IN (0, 1))"},
			{"project_config_sha256", "TEXT"}, {"project_checks", "INTEGER CHECK(project_checks >= 0)"},
			{"cli_checks", "INTEGER CHECK(cli_checks >= 0)"}, {"config_version", "INTEGER"},
		} {
			if err := addColumnIfMissing(ctx, tx, column.name, column.definition); err != nil {
				return fmt.Errorf("upgrade runs %s: %w", column.name, err)
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE schema_version SET version=?`, schemaVersion); err != nil {
			return err
		}
		return tx.Commit()
	}
	return nil
}

func addColumnIfMissing(ctx context.Context, tx *sql.Tx, name, definition string) error {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('runs') WHERE name = ?`, name).Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `ALTER TABLE runs ADD COLUMN `+name+` `+definition)
	return err
}
