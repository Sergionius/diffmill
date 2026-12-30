package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Sergionius/diffmill/internal/engine"
)

func TestArtifactsArePrivateAtomicAndVerified(t *testing.T) {
	ctx := context.Background()
	layout := testLayout(t)
	store, err := OpenSQLite(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	run, err := store.CreateRun(ctx, testConfig(t), engine.Baseline{Head: "head", Index: "index"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SavePlan(ctx, run, engine.PlanArtifact{Plan: "plan", Outputs: []engine.PlannedOutput{{Path: "out.txt", Kind: engine.TrackedResult}}}); err != nil {
		t.Fatal(err)
	}
	artifact := engine.AttemptArtifact{
		Snapshot:     engine.Snapshot{ID: "tree"},
		Baseline:     engine.Baseline{Head: "head", Index: "index"},
		Previous:     engine.Snapshot{ID: "base"},
		ChangedPaths: []string{"out.txt"},
		Patch:        []byte("diff --git a/out.txt b/out.txt\n+value\n"),
	}
	if err := store.SaveAttempt(ctx, run, 1, artifact); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.LoadAttempt(ctx, run, 1)
	if err != nil {
		t.Fatal(err)
	}
	if string(loaded.Patch) != string(artifact.Patch) || loaded.Snapshot != artifact.Snapshot || loaded.Previous != artifact.Previous {
		t.Fatalf("loaded artifact = %+v", loaded)
	}
	for _, path := range []string{
		filepath.Join(layout.Runs, string(run), "plan.json"),
		filepath.Join(layout.Runs, string(run), "attempts", "0001", "snapshot.json"),
		filepath.Join(layout.Runs, string(run), "attempts", "0001", "changes.patch"),
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("artifact %s mode = %o", path, info.Mode().Perm())
		}
	}
}

func TestArtifactDirectoryRejectsSymlinkBeforeCreatingChildren(t *testing.T) {
	runs := filepath.Join(t.TempDir(), RunsDirName)
	if err := os.Mkdir(runs, 0700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(runs, "run")); err != nil {
		t.Fatal(err)
	}
	if err := ensureArtifactDirectory(filepath.Join(runs, "run", "attempts", "0001")); err == nil {
		t.Fatal("followed symlink")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("outside changed: %v %v", entries, err)
	}
}

func TestArtifactsRejectMissingOrChangedConfirmation(t *testing.T) {
	ctx := context.Background()
	layout := testLayout(t)
	store, err := OpenSQLite(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	run, err := store.CreateRun(ctx, testConfig(t), engine.Baseline{Head: "head", Index: "index"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveAttempt(ctx, run, 1, engine.AttemptArtifact{Snapshot: engine.Snapshot{ID: "tree"}, Baseline: engine.Baseline{Head: "head"}, Patch: []byte("patch")}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(layout.Runs, string(run), "attempts", "0001", "changes.patch")
	if err := os.WriteFile(path, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadAttempt(ctx, run, 1); err == nil {
		t.Fatal("tampered artifact was accepted")
	}
	if err := os.Remove(filepath.Join(layout.Runs, string(run), "attempts", "0001", "snapshot.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadAttempt(ctx, run, 1); err == nil {
		t.Fatal("incomplete artifact was accepted")
	}
}

func TestArtifactsRequireSQLiteConfirmation(t *testing.T) {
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
	if err := store.SaveAttempt(ctx, run, 1, engine.AttemptArtifact{Snapshot: engine.Snapshot{ID: "tree"}, Baseline: engine.Baseline{Head: "head"}, Patch: []byte("patch")}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`DELETE FROM artifacts WHERE run_id = ? AND name LIKE '%snapshot.json'`, string(run)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadAttempt(ctx, run, 1); err == nil {
		t.Fatal("file without SQLite confirmation was accepted")
	}
}
