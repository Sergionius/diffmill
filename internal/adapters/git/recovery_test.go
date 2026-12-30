package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/engine"
)

func TestRestoreSnapshotUsesPrivateIndexAndVerifiesTree(t *testing.T) {
	ctx := context.Background()
	dir := gitTestRepo(t)
	ws := Workspace{}
	baseline, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "added.txt"), []byte("added\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	snapshot, err := ws.Snapshot(ctx, dir, baseline)
	if err != nil {
		t.Fatal(err)
	}
	patch, err := ws.Patch(ctx, dir, baseline, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	indexBefore := strings.TrimSpace(gitTestCommand(t, dir, "write-tree"))
	if _, err := ws.RestoreSnapshot(ctx, dir, baseline, snapshot, []byte(patch)); err != nil {
		t.Fatal(err)
	}
	indexAfter := strings.TrimSpace(gitTestCommand(t, dir, "write-tree"))
	if indexBefore != indexAfter || indexAfter != baseline.Index {
		t.Fatalf("real index changed during recovery: before=%s after=%s baseline=%s", indexBefore, indexAfter, baseline.Index)
	}
	if _, err := os.Stat(filepath.Join(dir, "added.txt")); err != nil {
		t.Fatal(err)
	}
}

func gitTestCommand(t *testing.T, dir string, args ...string) string {
	t.Helper()
	stdout, stderr, err := command(context.Background(), dir, nil, args...)
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, stderr)
	}
	return stdout
}

func TestRestoreSnapshotSurvivesPrunedUnreachableObjects(t *testing.T) {
	ctx := context.Background()
	dir := gitTestRepo(t)
	ws := Workspace{}
	baseline, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pruned.txt"), []byte("durable\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	snapshot, err := ws.Snapshot(ctx, dir, baseline)
	if err != nil {
		t.Fatal(err)
	}
	patch, err := ws.Patch(ctx, dir, baseline, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := command(ctx, dir, nil, "gc", "--prune=now"); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.RestoreSnapshot(ctx, dir, baseline, snapshot, []byte(patch)); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreSnapshotHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dir := gitTestRepo(t)
	ws := Workspace{}
	_, err := ws.RestoreSnapshot(ctx, dir, engine.Baseline{Head: "head", Index: "index"}, engine.Snapshot{ID: "tree"}, nil)
	if err == nil {
		t.Fatal("canceled recovery was accepted")
	}
}

func TestRestoreSnapshotRejectsCorruptPatchAndMismatchedTree(t *testing.T) {
	ctx := context.Background()
	dir := gitTestRepo(t)
	ws := Workspace{}
	baseline, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "changed.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	snapshot, err := ws.Snapshot(ctx, dir, baseline)
	if err != nil {
		t.Fatal(err)
	}
	patch, err := ws.Patch(ctx, dir, baseline, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.RestoreSnapshot(ctx, dir, baseline, snapshot, []byte(patch[:len(patch)/2])); err == nil {
		t.Fatal("corrupt patch was accepted")
	}
	if _, err := ws.RestoreSnapshot(ctx, dir, baseline, engine.Snapshot{ID: baseline.Index}, []byte(patch)); err == nil {
		t.Fatal("mismatched recovered tree was accepted")
	}
}
