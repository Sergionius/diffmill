package storage

import (
	"context"
	"database/sql"
	"fmt"
)

const schemaVersion = 6

const maxEvidenceBytes = 4 << 20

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
  planner_effort TEXT,
  developer_effort TEXT,
  reviewer_effort TEXT,
  step_timeout INTEGER CHECK(step_timeout > 0),
  project_config_present INTEGER CHECK(project_config_present IN (0, 1)),
  project_config_sha256 TEXT,
  project_checks INTEGER CHECK(project_checks >= 0),
  cli_checks INTEGER CHECK(cli_checks >= 0),
  config_version INTEGER,
  evidence_contract_version INTEGER,
  evidence_enabled INTEGER CHECK(evidence_enabled IN (0, 1)),
  processor_source_tree TEXT,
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
  kind TEXT NOT NULL CHECK (kind IN ('plan', 'baseline', 'implement', 'check', 'review', 'fix')),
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
CREATE TABLE IF NOT EXISTS evidence_records (
  run_id TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
  attempt INTEGER NOT NULL,
  phase TEXT NOT NULL CHECK (phase IN ('baseline', 'current')),
  check_index INTEGER NOT NULL CHECK (check_index >= 0),
  snapshot_id TEXT NOT NULL,
  contract_version INTEGER NOT NULL,
  exit_code INTEGER NOT NULL,
  source_tree TEXT NOT NULL,
  processor_ref TEXT NOT NULL,
  report_json TEXT NOT NULL,
  digest TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (run_id, attempt, phase, check_index),
  FOREIGN KEY (run_id, attempt) REFERENCES attempts(run_id, attempt)
);
CREATE INDEX IF NOT EXISTS evidence_run_lookup ON evidence_records(run_id, attempt, phase, check_index);
CREATE UNIQUE INDEX IF NOT EXISTS evidence_baseline_once ON evidence_records(run_id, check_index) WHERE phase = 'baseline';
CREATE TABLE IF NOT EXISTS private_diagnostics (
  run_id TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
  attempt INTEGER NOT NULL,
  phase TEXT NOT NULL DEFAULT 'current' CHECK (phase IN ('baseline', 'current')),
  check_index INTEGER NOT NULL,
  diagnostics TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY(run_id, attempt, phase, check_index),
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
		// Rebuilding stages temporarily requires foreign-key checks to be off:
		// SQLite rewrites references to the renamed table while the dependent
		// tables still contain rows. Integrity is checked again when opening the
		// migrated database.
		if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
			return fmt.Errorf("disable foreign keys for migration: %w", err)
		}
		defer db.ExecContext(ctx, `PRAGMA foreign_keys = ON`)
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
			{"planner_effort", "TEXT"}, {"developer_effort", "TEXT"}, {"reviewer_effort", "TEXT"},
			{"step_timeout", "INTEGER CHECK(step_timeout > 0)"},
			{"project_config_present", "INTEGER CHECK(project_config_present IN (0, 1))"},
			{"project_config_sha256", "TEXT"}, {"project_checks", "INTEGER CHECK(project_checks >= 0)"},
			{"cli_checks", "INTEGER CHECK(cli_checks >= 0)"}, {"config_version", "INTEGER"},
			{"evidence_contract_version", "INTEGER"}, {"evidence_enabled", "INTEGER CHECK(evidence_enabled IN (0, 1))"},
			{"processor_source_tree", "TEXT"},
		} {
			if err := addColumnIfMissing(ctx, tx, column.name, column.definition); err != nil {
				return fmt.Errorf("upgrade runs %s: %w", column.name, err)
			}
		}
		if version < 5 {
			if err := rebuildStagesForEvidence(ctx, tx); err != nil {
				return fmt.Errorf("upgrade stages for evidence: %w", err)
			}
			if err := rebuildPrivateDiagnosticsForEvidence(ctx, tx); err != nil {
				return fmt.Errorf("upgrade private diagnostics for evidence: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE schema_version SET version=?`, schemaVersion); err != nil {
			return err
		}
		return tx.Commit()
	}
	return nil
}

func rebuildStagesForEvidence(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `ALTER TABLE stages RENAME TO stages_v4`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE stages (
		run_id TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
		attempt INTEGER NOT NULL,
		stage_id TEXT NOT NULL,
		invocation_id TEXT NOT NULL,
		kind TEXT NOT NULL CHECK (kind IN ('plan', 'baseline', 'implement', 'check', 'review', 'fix')),
		fix_number INTEGER NOT NULL CHECK (fix_number >= 0),
		status TEXT NOT NULL CHECK (status IN ('started', 'confirmed', 'technical-error', 'interrupted', 'final')),
		outcome TEXT NOT NULL CHECK (outcome IN ('started', 'confirmed', 'technical-error', 'interrupted', 'final')),
		event_order INTEGER NOT NULL,
		started_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
		completed_at TEXT,
		PRIMARY KEY (run_id, invocation_id),
		FOREIGN KEY (run_id, attempt) REFERENCES attempts(run_id, attempt)
	)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO stages SELECT run_id, attempt, stage_id, invocation_id, kind, fix_number, status, outcome, event_order, started_at, completed_at FROM stages_v4`); err != nil {
		return err
	}
	// Rebuild the two tables whose composite foreign keys SQLite retargets
	// when stages is renamed. This keeps their rows and restores references to
	// the new stages table rather than the temporary stages_v4 name.
	if _, err := tx.ExecContext(ctx, `ALTER TABLE checkpoints RENAME TO checkpoints_v4`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE checkpoints (
		run_id TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
		invocation_id TEXT NOT NULL,
		checkpoint_json TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (run_id, invocation_id),
		FOREIGN KEY (run_id, invocation_id) REFERENCES stages(run_id, invocation_id)
	)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO checkpoints SELECT run_id, invocation_id, checkpoint_json, created_at FROM checkpoints_v4`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE checkpoints_v4`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE events RENAME TO events_v4`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE events (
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
	)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO events SELECT event_id, run_id, attempt, invocation_id, kind, stage_status, outcome, check_index, exit_code, verdict, error_category, occurred_at, snapshot_id, message FROM events_v4`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE events_v4`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE stages_v4`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS stages_run_order ON stages(run_id, event_order)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS events_run_order ON events(run_id, event_id)`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS events_attempt_order ON events(run_id, attempt, event_id)`)
	return err
}

func rebuildPrivateDiagnosticsForEvidence(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `ALTER TABLE private_diagnostics RENAME TO private_diagnostics_v4`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE private_diagnostics (
		run_id TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
		attempt INTEGER NOT NULL,
		phase TEXT NOT NULL DEFAULT 'current' CHECK (phase IN ('baseline', 'current')),
		check_index INTEGER NOT NULL,
		diagnostics TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY(run_id, attempt, phase, check_index),
		FOREIGN KEY (run_id, attempt) REFERENCES attempts(run_id, attempt)
	)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO private_diagnostics(run_id, attempt, phase, check_index, diagnostics, created_at)
		SELECT run_id, attempt, 'current', check_index, diagnostics, created_at FROM private_diagnostics_v4`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DROP TABLE private_diagnostics_v4`)
	return err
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
