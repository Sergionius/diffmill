package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/engine"
)

func TestPurgeFinishedUsesControlledTimeAndKeepsActiveRuns(t *testing.T) {
	ctx := context.Background()
	layout := testLayout(t)
	store, err := OpenSQLite(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	finished, err := store.CreateRun(ctx, testConfig(t), engine.Baseline{Head: "head"})
	if err != nil {
		t.Fatal(err)
	}
	start := engine.StageStart{RunID: finished, AttemptID: "a", StageID: "s", InvocationID: "i", Kind: engine.StagePlan, Attempt: 1}
	if err := store.BeginStage(ctx, finished, start); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteStage(ctx, finished, start.InvocationID, engine.StageResult{Status: engine.InvocationFinal, Outcome: engine.OutcomeFinal, Checkpoint: engine.Checkpoint{ContractVersion: engine.ContractVersion, NextAction: engine.ActionNone, Outcome: engine.OutcomeFinal}}); err != nil {
		t.Fatal(err)
	}
	active, err := store.CreateRun(ctx, testConfig(t), engine.Baseline{Head: "head"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.BeginStage(ctx, active, engine.StageStart{RunID: active, AttemptID: "a", StageID: "s", InvocationID: "i", Kind: engine.StagePlan, Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02 15:04:05")
	if _, err := store.db.Exec(`UPDATE runs SET created_at = ? WHERE run_id IN (?, ?)`, old, string(finished), string(active)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE stages SET completed_at=? WHERE run_id=?`, old, finished); err != nil {
		t.Fatal(err)
	}
	if err := store.PurgeFinished(ctx, time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC), 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.LoadRun(ctx, finished); err == nil {
		t.Fatal("finished run retained")
	}
	if _, _, err := store.LoadRun(ctx, active); err != nil {
		t.Fatal("active run removed")
	}
	if _, err := os.Stat(filepath.Join(layout.Runs, string(active))); err != nil {
		t.Fatal(err)
	}
	staleSource := filepath.Join(layout.ProcessorSources, "source-stale")
	if err := os.Mkdir(staleSource, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleSource, "processor"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.PurgeFinished(ctx, time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC), 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(staleSource); !os.IsNotExist(err) {
		t.Fatalf("stale processor source retained: %v", err)
	}
}
