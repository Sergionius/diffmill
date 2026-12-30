package storage

import (
	"context"
	"sync"
	"testing"

	"github.com/Sergionius/diffmill/internal/engine"
)

func testConfig(t *testing.T) engine.RunConfig {
	t.Helper()
	config, err := engine.NewRunConfig("task", "planner", "developer", "reviewer", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func TestSQLiteRunStagesAreAtomicAndOrdered(t *testing.T) {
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
	start := engine.StageStart{RunID: run, AttemptID: "attempt-1", StageID: "stage-1", InvocationID: "invoke-1", Kind: engine.StagePlan, Attempt: 1}
	if err := store.BeginStage(ctx, run, start); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadCheckpoint(ctx, run); err == nil {
		t.Fatal("unfinished stage has checkpoint")
	}
	if err := store.CompleteStage(ctx, run, start.InvocationID, engine.StageResult{Status: engine.InvocationConfirmed, Outcome: engine.OutcomeConfirmed, Checkpoint: engine.Checkpoint{Baseline: engine.Baseline{Head: "head"}, Attempt: 1, ContractVersion: engine.ContractVersion, NextAction: engine.ActionImplement, Outcome: engine.OutcomeConfirmed}}); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteStage(ctx, run, start.InvocationID, engine.StageResult{Status: engine.InvocationConfirmed, Outcome: engine.OutcomeConfirmed}); err == nil {
		t.Fatal("stage completed twice")
	}
	history, err := store.History(ctx, run)
	if err != nil || len(history) != 1 || history[0].InvocationID != start.InvocationID {
		t.Fatalf("history = %#v, err=%v", history, err)
	}
	if _, err := store.LoadCheckpoint(ctx, run); err != nil {
		t.Fatal(err)
	}
}

func TestSQLiteConcurrentHistoryReads(t *testing.T) {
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
	if err := store.BeginStage(ctx, run, engine.StageStart{RunID: run, AttemptID: "a", StageID: "s", InvocationID: "i", Kind: engine.StagePlan, Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := store.History(ctx, run); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}
