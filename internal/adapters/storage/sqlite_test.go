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
	if err := os.Mkdir(filepath.Join(dir, ProcessorSourcesDirName), 0o700); err != nil {
		t.Fatal(err)
	}
	return Layout{Root: root, Dir: dir, StateDB: filepath.Join(dir, StateDBName), WorkspaceLock: filepath.Join(dir, WorkspaceLockName), Runs: filepath.Join(dir, RunsDirName), ProcessorSources: filepath.Join(dir, ProcessorSourcesDirName)}
}

func TestSQLiteCheckCountMigration(t *testing.T) {
	layout := testLayout(t)
	ctx := context.Background()
	store, err := OpenSQLite(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.CreateRun(ctx, testConfig(t), engine.Baseline{Head: "head"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`ALTER TABLE runs DROP COLUMN check_count; UPDATE schema_version SET version=2`); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	for _, open := range []func(context.Context, Layout) (*SQLiteStore, error){OpenSQLiteReadOnly, OpenSQLite} {
		db, err := open(ctx, layout)
		if err != nil {
			t.Fatal(err)
		}
		config, _, err := db.LoadRun(ctx, id)
		if err != nil || config.CheckCount != -1 {
			t.Fatalf("old run count=%d err=%v", config.CheckCount, err)
		}
		if !db.legacyCounts {
			config.CheckCount = 2
			newID, err := db.CreateRun(ctx, config, engine.Baseline{Head: "head"})
			if err != nil {
				t.Fatal(err)
			}
			details, err := db.LoadRunDetails(ctx, newID)
			if err != nil || details.Checks != 2 {
				t.Fatalf("checks=%d err=%v", details.Checks, err)
			}
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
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

func TestSQLiteRejectsSidecarSymlinksBeforeOpen(t *testing.T) {
	layout := testLayout(t)
	ctx := context.Background()
	store, err := OpenSQLite(ctx, layout)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-shm", "-wal", "-journal"} {
		path := layout.StateDB + suffix
		if err := os.Symlink(filepath.Join(t.TempDir(), "outside"), path); err != nil {
			t.Fatal(err)
		}
		for _, open := range []func(context.Context, Layout) (*SQLiteStore, error){OpenSQLite, OpenSQLiteReadOnly} {
			if db, err := open(ctx, layout); err == nil {
				db.Close()
				t.Fatalf("opened with unsafe %s", suffix)
			}
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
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
