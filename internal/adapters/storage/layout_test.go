package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrepareCreatesPrivateRepositoryLayout(t *testing.T) {
	root := t.TempDir()
	layout, err := NewLayout(root)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if layout.Dir != filepath.Join(canonical, ".diffmill") || layout.Runs != filepath.Join(canonical, ".diffmill", "runs") || layout.ProcessorSources != filepath.Join(canonical, ".diffmill", "processor-sources") {
		t.Fatalf("unexpected layout: %+v", layout)
	}
	if err := layout.Prepare(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{layout.Dir, layout.Runs, layout.ProcessorSources} {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.IsDir() || info.Mode().Perm() != 0o700 {
			t.Fatalf("unsafe directory %s: %v", path, info.Mode())
		}
	}
}

func TestPrepareRejectsSymlinkAndUnknownStorageEntries(t *testing.T) {
	root := t.TempDir()
	layout, err := NewLayout(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), layout.Dir); err != nil {
		t.Fatal(err)
	}
	if err := layout.Prepare(); err == nil {
		t.Fatal("accepted storage symlink")
	}

	root = t.TempDir()
	layout, err = NewLayout(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := layout.Prepare(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(layout.Dir, "unknown"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := layout.Prepare(); err == nil {
		t.Fatal("accepted unknown storage entry")
	}
}
