package storage

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/engine"
)

func TestSQLiteV5ReadOnlyAndWritableMigrationPreservesRunAndEvidence(t *testing.T) {
	ctx := context.Background()
	layout := testLayout(t)
	store, err := OpenSQLite(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := engine.NewM4RunConfig("task", "pi", "pi", "claude", "pi/a", "pi/b", "claude/c", 1, time.Minute, true, strings.Repeat("a", 64), 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.CreateRun(ctx, cfg, engine.Baseline{Head: strings.Repeat("b", 40)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO attempts(run_id, attempt, attempt_id) VALUES (?, 1, 'attempt-1')`, run); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO evidence_records(run_id, attempt, phase, check_index, snapshot_id, contract_version, exit_code, source_tree, processor_ref, report_json, digest) VALUES (?, 1, 'baseline', 0, 'snap', 1, 0, 'tree', 'processor', '{}', 'digest')`, run); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`ALTER TABLE runs DROP COLUMN planner_effort; ALTER TABLE runs DROP COLUMN developer_effort; ALTER TABLE runs DROP COLUMN reviewer_effort; UPDATE schema_version SET version=5`); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	read, err := OpenSQLiteReadOnly(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	loaded, _, err := read.LoadRun(ctx, run)
	if err != nil || loaded.PlannerEffort != "" || loaded.DeveloperEffort != "" {
		t.Fatalf("legacy load=%+v err=%v", loaded, err)
	}
	var evidence int
	if err := read.db.QueryRow(`SELECT count(*) FROM evidence_records WHERE run_id=?`, run).Scan(&evidence); err != nil || evidence != 1 {
		t.Fatalf("evidence=%d err=%v", evidence, err)
	}
	read.Close()
	store, err = OpenSQLite(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	loaded, _, err = store.LoadRun(ctx, run)
	if err != nil || loaded.PlannerEffort != "" {
		t.Fatalf("migrated load=%+v err=%v", loaded, err)
	}
	if _, err := store.db.Exec(`SELECT planner_effort, developer_effort, reviewer_effort FROM runs WHERE run_id=?`, run); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateRun(ctx, cfg, engine.Baseline{Head: strings.Repeat("c", 40)}); err != nil {
		t.Fatal(err)
	}
}

func TestSQLiteRoundTripsAbsentAndExplicitEffort(t *testing.T) {
	store, err := OpenSQLite(context.Background(), testLayout(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cfg, err := engine.NewM4RunConfig("task", "pi", "pi", "claude", "pi/a", "pi/b", "claude/c", 1, time.Minute, true, strings.Repeat("a", 64), 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg.PlannerEffort, cfg.DeveloperEffort = "high", ""
	id, err := store.CreateRun(context.Background(), cfg, engine.Baseline{Head: strings.Repeat("b", 40)})
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := store.LoadRun(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.PlannerEffort != "high" || got.DeveloperEffort != "" {
		t.Fatalf("efforts = %+v", got)
	}
}
