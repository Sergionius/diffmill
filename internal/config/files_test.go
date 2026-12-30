package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPathsAndSnapshot(t *testing.T) {
	root := t.TempDir()
	paths, err := NewPaths(filepath.Join(t.TempDir(), "user"), root)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("version: 1\n")
	if err := os.WriteFile(paths.ProjectFile(), data, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := ReadSnapshot(paths.ProjectFile())
	if err != nil {
		t.Fatal(err)
	}
	if string(s.Bytes) != string(data) || s.Hash() == "" {
		t.Fatalf("snapshot=%+v", s)
	}
	if _, err := ReadSnapshot(filepath.Join(root, "missing.yaml")); !errors.Is(err, ErrConfigNotFound) {
		t.Fatalf("err=%v", err)
	}
	if err := os.Remove(paths.ProjectFile()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "elsewhere"), paths.ProjectFile()); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSnapshot(paths.ProjectFile()); !errors.Is(err, ErrConfigSymlink) {
		t.Fatalf("err=%v", err)
	}
}

func TestNewPathsCanonicalizesSymlinkedRoot(t *testing.T) {
	realRoot := t.TempDir()
	linkParent := t.TempDir()
	link := filepath.Join(linkParent, "repo")
	if err := os.Symlink(realRoot, link); err != nil {
		t.Fatal(err)
	}
	paths, err := NewPaths(t.TempDir(), link)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(realRoot)
	if err != nil {
		t.Fatal(err)
	}
	if paths.ProjectRoot != want {
		t.Fatalf("root=%q want %q", paths.ProjectRoot, want)
	}
}
