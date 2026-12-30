package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Sergionius/diffmill/internal/engine"
)

func testLayout(t *testing.T) Layout {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, DiffmillDirName)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return Layout{Root: root, Dir: dir, StateDB: filepath.Join(dir, StateDBName), WorkspaceLock: filepath.Join(dir, WorkspaceLockName), Runs: filepath.Join(root, RunsDirName)}
}

func TestSQLiteOpenReopenAndReadOnly(t *testing.T) {
	ctx := context.Background()
	layout := testLayout(t)
	store, err := OpenSQLite(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	read, err := OpenSQLiteReadOnly(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	if _, err := read.LoadCheckpoint(ctx, engine.RunID("invalid")); err == nil {
		t.Fatal("invalid run ID accepted")
	}
}

func TestSQLiteRejectsUnsafeDatabase(t *testing.T) {
	layout := testLayout(t)
	if err := os.WriteFile(layout.StateDB, []byte("not sqlite"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSQLite(context.Background(), layout); err == nil {
		t.Fatal("unsafe database accepted")
	}
}
