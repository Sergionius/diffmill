package storage

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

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

func TestSQLiteRoundTripsM4RunConfig(t *testing.T) {
	ctx := context.Background()
	store, err := OpenSQLite(ctx, testLayout(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	config, err := engine.NewM4RunConfig("task", "pi", "pi", "claude", "provider/planner", "provider/developer", "claude/reviewer", 0, 2*time.Minute, true, strings.Repeat("b", 64), 1, 1, []engine.CheckSpec{{Name: "test", Argv: []string{"go", "test"}}, {Name: "extra", Argv: []string{"go", "vet"}}})
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.CreateRun(ctx, config, engine.Baseline{Head: "head"})
	if err != nil {
		t.Fatal(err)
	}
	loaded, _, err := store.LoadRun(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if loaded != config {
		t.Fatalf("round-trip mismatch:\nwant=%+v\n got=%+v", config, loaded)
	}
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

func TestCheckpointUsesEventOrderWithinOneSecond(t *testing.T) {
	ctx := context.Background()
	store, err := OpenSQLite(ctx, testLayout(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	id, err := store.CreateRun(ctx, testConfig(t), engine.Baseline{Head: "head"})
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range []engine.InvocationID{"z-first", "a-second"} {
		start := engine.StageStart{RunID: id, AttemptID: "attempt-1", Attempt: 1, StageID: engine.StageID(v), InvocationID: v, Kind: []engine.StageKind{engine.StagePlan, engine.StageImplement}[i]}
		if err := store.BeginStage(ctx, id, start); err != nil {
			t.Fatal(err)
		}
		cp := engine.Checkpoint{NextAction: []engine.NextAction{engine.ActionImplement, engine.ActionCheck}[i]}
		if err := store.CompleteStage(ctx, id, v, engine.StageResult{Status: engine.InvocationConfirmed, Outcome: engine.OutcomeConfirmed, Checkpoint: cp}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.db.Exec("UPDATE stages SET started_at='2026-12-30 12:00:00'"); err != nil {
		t.Fatal(err)
	}
	cp, err := store.LoadCheckpoint(ctx, id)
	if err != nil || cp.NextAction != engine.ActionCheck {
		t.Fatalf("next=%s err=%v", cp.NextAction, err)
	}
	if _, err := store.db.Exec(`DELETE FROM checkpoints WHERE invocation_id='a-second'`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadCheckpoint(ctx, id); err == nil || err == engine.ErrCheckpointNotFound {
		t.Fatal("replayed old checkpoint after data loss")
	}
}

func TestStatusIdentifiesActiveRunNotStaleStage(t *testing.T) {
	ctx := context.Background()
	layout := testLayout(t)
	store, err := OpenSQLite(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	start := func() engine.RunID {
		id, err := store.CreateRun(ctx, testConfig(t), engine.Baseline{Head: "head"})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.BeginStage(ctx, id, engine.StageStart{RunID: id, Attempt: 1, AttemptID: "a", StageID: "plan", Kind: engine.StagePlan, InvocationID: "i"}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	stale := start()
	lock, err := AcquireWorkspaceLock(layout.WorkspaceLock)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if err := store.UseWorkspaceLock(lock); err != nil {
		t.Fatal(err)
	}
	current := start()
	reader, err := OpenSQLiteReadOnly(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	for _, id := range []engine.RunID{stale, current} {
		details, err := reader.LoadRunDetails(ctx, id)
		if err != nil || details.Active != (id == current) || details.HasCheckpoint {
			t.Fatalf("details=%+v err=%v", details, err)
		}
		events, err := reader.Events(ctx, id, nil)
		if err != nil || len(events) != 1 {
			t.Fatalf("events=%v err=%v", events, err)
		}
	}
	list, err := reader.ListRuns(ctx)
	if err != nil || len(list) != 2 || !list[0].Active || list[1].State != "interrupted" {
		t.Fatalf("runs=%+v err=%v", list, err)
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
