package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/engine"
)

func TestEventsAreOrderedAndStageBound(t *testing.T) {
	ctx := context.Background()
	layout := testLayout(t)
	store, err := OpenSQLite(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	run, err := store.CreateRun(ctx, testConfig(t), engine.Baseline{Head: "head"})
	if err != nil {
		t.Fatal(err)
	}
	start := engine.StageStart{RunID: run, AttemptID: "attempt", StageID: "stage", InvocationID: "invocation", Kind: engine.StageCheck, Attempt: 1}
	if err := store.BeginStage(ctx, run, start); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteStage(ctx, run, start.InvocationID, engine.StageResult{Status: engine.InvocationConfirmed, Outcome: engine.OutcomeConfirmed, Checkpoint: engine.Checkpoint{ContractVersion: engine.ContractVersion, CurrentSnapshot: engine.Snapshot{ID: "snap"}}}); err != nil {
		t.Fatal(err)
	}
	events, err := store.Events(ctx, run, nil)
	if err != nil || len(events) != 2 {
		t.Fatalf("events=%#v err=%v", events, err)
	}
	if events[0].Kind != "started" || events[1].Kind != "completed" || events[1].SnapshotID != "snap" {
		t.Fatalf("events=%#v", events)
	}
	path := filepath.Join(layout.Runs, string(run), "attempts", "0001", "events.jsonl")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("event log=%v info=%v", err, info)
	}
	attempt := engine.LogicalAttempt(1)
	filtered, err := store.Events(ctx, run, &attempt)
	if err != nil || len(filtered) != 2 {
		t.Fatal(err)
	}
	_ = time.Now()
}
