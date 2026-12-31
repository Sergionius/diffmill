package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/engine"
)

func TestProcessorSourceUsesCommittedTreeAfterWorkingCopyChanges(t *testing.T) {
	dir := gitTestRepo(t)
	dep := filepath.Join(dir, "scripts", "dep.txt")
	script := filepath.Join(dir, "scripts", "processor.sh")
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dep, []byte("baseline dependency\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("#!/bin/sh\ncat scripts/dep.txt\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitTest(t, dir, "add", "scripts")
	gitTest(t, dir, "commit", "-q", "-m", "processor")

	base, err := (Workspace{}).Baseline(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	runtime := filepath.Join(dir, ".runtime")
	if err := os.Mkdir(runtime, 0o700); err != nil {
		t.Fatal(err)
	}
	source, err := NewProcessorSource(runtime).Acquire(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	if err := os.WriteFile(dep, []byte("developer dependency\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho changed\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(source.Workdir(), "scripts", "dep.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "baseline dependency\n" {
		t.Fatalf("source used mutable dependency: %q", got)
	}
	info, err := os.Stat(filepath.Join(source.Workdir(), "scripts", "processor.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("processor mode=%o, want 755", info.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(source.Workdir(), ".git")); !os.IsNotExist(err) {
		t.Fatalf("source contains .git: %v", err)
	}
}

func TestProcessorSourceDoesNotChangeGitStateAndCleansCopy(t *testing.T) {
	dir := gitTestRepo(t)
	base, err := (Workspace{}).Baseline(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	statusBefore := gitOutput(t, dir, "status", "--porcelain=v1", "--untracked-files=all")
	indexBefore := gitOutput(t, dir, "write-tree")
	runtime := filepath.Join(dir, ".runtime")
	if err := os.Mkdir(runtime, 0o700); err != nil {
		t.Fatal(err)
	}
	copy, err := NewProcessorSource(runtime).Acquire(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	path := copy.Workdir()
	if err := copy.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("source was not cleaned: %v", err)
	}
	if got := gitOutput(t, dir, "status", "--porcelain=v1", "--untracked-files=all"); got != statusBefore {
		t.Fatalf("git status changed: before %q after %q", statusBefore, got)
	}
	if got := gitOutput(t, dir, "write-tree"); got != indexBefore {
		t.Fatalf("git index changed: before %q after %q", indexBefore, got)
	}
}

func TestProcessorSourceRejectsUnsafeEntriesAndUnavailableTree(t *testing.T) {
	dir := gitTestRepo(t)
	if err := os.Symlink("../../outside", filepath.Join(dir, "unsafe-link")); err != nil {
		t.Fatal(err)
	}
	gitTest(t, dir, "add", "unsafe-link")
	gitTest(t, dir, "commit", "-q", "-m", "unsafe")
	base, err := (Workspace{}).Baseline(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	runtime := filepath.Join(dir, ".runtime")
	if err := os.Mkdir(runtime, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := NewProcessorSource(runtime).Acquire(context.Background(), base); err == nil {
		t.Fatal("accepted symlink escaping source")
	}
	if _, err := NewProcessorSource(runtime).Acquire(context.Background(), engine.Baseline{Root: dir, Index: strings.Repeat("0", 40)}); err == nil {
		t.Fatal("accepted unavailable baseline tree")
	}
}

func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}
