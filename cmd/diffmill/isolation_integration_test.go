package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	gitadapter "github.com/Sergionius/diffmill/internal/adapters/git"
)

func TestIsolatedWorktreeUsesHEADAndPreservesDirtySource(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := t.TempDir()
	gitRun(t, dir, "init")
	gitRun(t, dir, "config", "user.email", "test@example.invalid")
	gitRun(t, dir, "config", "user.name", "Diffmill Test")
	writeTestFile(t, filepath.Join(dir, "tracked.txt"), "committed\n")
	gitRun(t, dir, "add", "tracked.txt")
	gitRun(t, dir, "commit", "-m", "initial")
	writeTestFile(t, filepath.Join(dir, "tracked.txt"), "staged\n")
	gitRun(t, dir, "add", "tracked.txt")
	writeTestFile(t, filepath.Join(dir, "tracked.txt"), "unstaged\n")
	writeTestFile(t, filepath.Join(dir, "untracked.txt"), "only source\n")

	wt, err := (gitadapter.Workspace{}).CreateIsolated(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(wt.Path))
	cmd := exec.Command("git", "symbolic-ref", "--quiet", "--short", "HEAD")
	cmd.Dir = wt.Path
	if err := cmd.Run(); err == nil {
		t.Fatal("worktree is not detached")
	}
	if got := strings.TrimSpace(gitRun(t, wt.Path, "rev-parse", "HEAD")); got != strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD")) {
		t.Fatal("worktree HEAD differs")
	}
	if _, err := os.Stat(filepath.Join(wt.Path, "untracked.txt")); !os.IsNotExist(err) {
		t.Fatalf("untracked source file copied: %v", err)
	}
	if got := string(mustReadTestFile(t, filepath.Join(dir, "tracked.txt"))); got != "unstaged\n" {
		t.Fatalf("source changed: %q", got)
	}
	if got := gitRun(t, dir, "status", "--porcelain"); !strings.Contains(got, "MM tracked.txt") || !strings.Contains(got, "?? untracked.txt") {
		t.Fatalf("source status changed: %q", got)
	}
}

func TestIsolatedCLIReportsPreparationErrorsAndRetainsWorktree(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, _ := newProviderDoubles(t, "accept")
	withPath(t, bin)
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("diffmill.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".gitignore")
	gitRun(t, dir, "commit", "-m", "ignore local config")
	if err := os.WriteFile(filepath.Join(dir, "diffmill.yaml"), []byte("version: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := runInDirectory(t, dir, "run", "feature", "task", "--isolated", "--json")
	if code != 1 {
		t.Fatalf("code=%d output=%q", code, out)
	}
	var response map[string]any
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	if response["error_code"] != "isolation_failed" {
		t.Fatalf("response=%v", response)
	}
	path, ok := response["worktree_path"].(string)
	if !ok || path == "" {
		t.Fatalf("missing retained worktree path: %v", response)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("retained worktree missing: %v", err)
	}
	if filepath.Base(path) != "worktree" || !strings.HasPrefix(filepath.Base(filepath.Dir(path)), "diffmill-isolated-") {
		t.Fatal("unexpected worktree path")
	}
	defer os.RemoveAll(filepath.Dir(path))
}

func TestIsolatedCLIUsesDedicatedRepositoryError(t *testing.T) {
	dir := t.TempDir()
	code, out, _ := runInDirectory(t, dir, "run", "feature", "task", "--isolated", "--json")
	if code != 1 || !strings.Contains(out, `"error_code":"isolation_failed"`) {
		t.Fatalf("code=%d output=%q", code, out)
	}
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}
func writeTestFile(t *testing.T, path, value string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}
func mustReadTestFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
