package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBaselineRejectsInvalidAndDirtyRepositories(t *testing.T) {
	ctx := context.Background()
	ws := Workspace{}
	t.Run("not repository", func(t *testing.T) {
		if _, err := ws.Baseline(ctx, t.TempDir()); err == nil {
			t.Fatal("expected repository error")
		}
	})
	t.Run("no HEAD", func(t *testing.T) {
		dir := gitTestDir(t)
		gitTest(t, dir, "init", "-q")
		if _, err := ws.Baseline(ctx, dir); err == nil {
			t.Fatal("expected missing HEAD error")
		}
	})
	dir := gitTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "untracked"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Baseline(ctx, dir); err == nil {
		t.Fatal("expected dirty worktree error")
	}
	t.Run("operation in progress", func(t *testing.T) {
		dir := gitTestRepo(t)
		gitDir, err := command(ctx, dir, nil, "rev-parse", "--git-dir")
		if err != nil {
			t.Fatal(err)
		}
		marker := filepath.Join(dir, strings.TrimSpace(gitDir), "MERGE_HEAD")
		if err := os.WriteFile(marker, []byte("not-a-head"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ws.Baseline(ctx, dir); err == nil {
			t.Fatal("expected operation-in-progress error")
		}
	})
}

func TestSnapshotTracksFilesModesAndIgnoresIgnoredFiles(t *testing.T) {
	ctx := context.Background()
	ws := Workspace{}
	dir := gitTestRepo(t)
	gitTest(t, dir, "config", "core.fileMode", "true")
	gitTest(t, dir, "--no-pager", "log", "-1")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("ignored\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, dir, "add", ".gitignore")
	gitTest(t, dir, "commit", "-q", "-m", "ignore")
	base, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ignored"), []byte("not in snapshot"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "greeting.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "old.txt")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	snapshot, err := ws.Snapshot(ctx, dir, base)
	if err != nil {
		t.Fatal(err)
	}
	diff, err := ws.Diff(ctx, dir, base)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.ID == base.Index || !strings.Contains(diff, "new.txt") || strings.Contains(diff, "not in snapshot") || !strings.Contains(diff, "old mode") {
		t.Fatalf("unexpected snapshot diff: %q", diff)
	}
	if _, err := os.Stat(filepath.Join(dir, "ignored")); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyDetectsHEADBranchAndIndexChanges(t *testing.T) {
	ctx := context.Background()
	ws := Workspace{}
	dir := gitTestRepo(t)
	base, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.Verify(ctx, dir, base); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "greeting.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, dir, "add", "greeting.txt")
	if err := ws.Verify(ctx, dir, base); err == nil {
		t.Fatal("expected index change")
	}
}

func gitTestDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	return dir
}

func gitTestRepo(t *testing.T) string {
	t.Helper()
	dir := gitTestDir(t)
	gitTest(t, dir, "init", "-q")
	gitTest(t, dir, "config", "user.name", "Diffmill Test")
	gitTest(t, dir, "config", "user.email", "diffmill@example.test")
	gitTest(t, dir, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "greeting.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "old.txt"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, dir, "add", "greeting.txt", "old.txt")
	gitTest(t, dir, "commit", "-q", "-m", "baseline")
	return dir
}

func gitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(dir, "home"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_COUNT=0"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}
