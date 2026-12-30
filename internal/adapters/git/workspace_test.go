package git

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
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
		gitDir, _, err := command(ctx, dir, nil, "rev-parse", "--git-dir")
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
	comparison, err := ws.Diff(ctx, dir, base, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.ID == base.Index || !strings.Contains(comparison.Diff, "new.txt") || strings.Contains(comparison.Diff, "not in snapshot") || !strings.Contains(comparison.Diff, "old mode") {
		t.Fatalf("unexpected snapshot diff: %q", comparison.Diff)
	}
	// Creation, mode change and deletion are each reported as a changed path.
	got := append([]string(nil), comparison.ChangedPaths...)
	sort.Strings(got)
	want := []string{"greeting.txt", "new.txt", "old.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("changed paths=%v, want %v", got, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "ignored")); err != nil {
		t.Fatal(err)
	}
}

func TestPathStatusUsesGitForIgnoredMissingAndTrackedPaths(t *testing.T) {
	ctx := context.Background()
	ws := Workspace{}
	dir := gitTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("docs/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, dir, "add", ".gitignore")
	gitTest(t, dir, "commit", "-q", "-m", "ignore docs")
	base, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	statuses, err := ws.PathStatus(ctx, dir, base, []string{"docs/result.md", "greeting.txt", "new.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if !statuses[0].Ignored || statuses[0].Tracked || statuses[0].Untracked {
		t.Fatalf("ignored missing path=%+v", statuses[0])
	}
	if !statuses[1].Tracked || statuses[1].Ignored {
		t.Fatalf("tracked path=%+v", statuses[1])
	}
	if statuses[2].Tracked || statuses[2].Ignored || statuses[2].Untracked {
		t.Fatalf("missing untracked path=%+v", statuses[2])
	}
}

func TestPathStatusRejectsGitInspectionFailure(t *testing.T) {
	dir := gitTestRepo(t)
	ws := Workspace{}
	base, err := ws.Baseline(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "outside")); err != nil {
		t.Fatal(err)
	}
	// Git check-ignore exits 128 for a path beyond a symbolic link. This is
	// not the ordinary exit 1 for a file that is not ignored.
	if _, err := ws.PathStatus(context.Background(), dir, base, []string{"outside/result"}); err == nil {
		t.Fatal("accepted uninspectable path")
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

// gitMultiDirRepo builds a repository with committed content in several
// sibling directories and returns its root together with a tracked nested
// directory to launch from.
func gitMultiDirRepo(t *testing.T) (dir, nested string) {
	t.Helper()
	dir = gitTestRepo(t)
	for _, rel := range []string{"svc/api.txt", "svc/nested/launch.txt", "app/ui.txt", "web/index.html"} {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(rel+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitTest(t, dir, "add", "svc", "app", "web")
	gitTest(t, dir, "commit", "-q", "-m", "modules")
	return dir, filepath.Join(dir, "svc", "nested")
}

func TestAdapterControlsWholeRepositoryFromNestedDirectory(t *testing.T) {
	ctx := context.Background()
	ws := Workspace{}
	dir, nested := gitMultiDirRepo(t)

	base, err := ws.Baseline(ctx, nested)
	if err != nil {
		t.Fatalf("baseline from nested directory: %v", err)
	}
	canonicalDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if base.Root != canonicalDir {
		t.Fatalf("baseline root=%q, want repository root %q", base.Root, canonicalDir)
	}
	if err := ws.Verify(ctx, nested, base); err != nil {
		t.Fatalf("verify from nested directory: %v", err)
	}
	// Changes in several sibling directories, including outside svc/.
	if err := os.WriteFile(filepath.Join(dir, "svc", "api.txt"), []byte("api v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app", "extra.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "web", "index.html")); err != nil {
		t.Fatal(err)
	}
	snapshot, err := ws.Snapshot(ctx, nested, base)
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := ws.Diff(ctx, nested, base, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.ID == base.Index {
		t.Fatal("snapshot ignored working copy changes")
	}
	for _, path := range []string{"svc/api.txt", "app/extra.txt", "web/index.html"} {
		if !strings.Contains(comparison.Diff, path) {
			t.Fatalf("diff misses %s from a sibling directory: %q", path, comparison.Diff)
		}
	}
	got := append([]string(nil), comparison.ChangedPaths...)
	sort.Strings(got)
	want := []string{"app/extra.txt", "svc/api.txt", "web/index.html"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("changed paths=%v, want %v", got, want)
	}

	t.Run("change outside launch directory is detected", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(dir, "app", "ui.txt"), []byte("ui v2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		after, err := ws.Snapshot(ctx, nested, base)
		if err != nil {
			t.Fatal(err)
		}
		if after.ID == snapshot.ID {
			t.Fatal("change outside the launch subdirectory was not detected")
		}
		outside, err := ws.Diff(ctx, nested, base, after)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(outside.Diff, "app/ui.txt") {
			t.Fatalf("diff misses change outside the launch directory: %q", outside.Diff)
		}
	})
}

func TestBaselineRejectsPreexistingChangeOutsideLaunchDirectory(t *testing.T) {
	ctx := context.Background()
	ws := Workspace{}
	t.Run("modified tracked neighbor", func(t *testing.T) {
		dir, nested := gitMultiDirRepo(t)
		if err := os.WriteFile(filepath.Join(dir, "app", "ui.txt"), []byte("tampered\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ws.Baseline(ctx, nested); err == nil {
			t.Fatal("expected dirty neighbor directory to reject baseline")
		}
	})
	t.Run("untracked neighbor", func(t *testing.T) {
		dir, nested := gitMultiDirRepo(t)
		if err := os.WriteFile(filepath.Join(dir, "app", "untracked.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ws.Baseline(ctx, nested); err == nil {
			t.Fatal("expected untracked neighbor file to reject baseline")
		}
	})
}

func TestAdapterIgnoresPlantedIndexEnvironment(t *testing.T) {
	ctx := context.Background()
	ws := Workspace{}
	dir := gitTestRepo(t)
	foreign := filepath.Join(dir, ".git", "foreign-index")
	if err := os.WriteFile(foreign, []byte("not a real index\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	foreignBefore, err := os.ReadFile(foreign)
	if err != nil {
		t.Fatal(err)
	}
	// The planted variable is visible to the production adapter through the
	// process environment; the adapter must never use or modify it.
	t.Setenv("GIT_INDEX_FILE", foreign)

	base, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatalf("baseline under planted GIT_INDEX_FILE: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	snapshot, err := ws.Snapshot(ctx, dir, base)
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := ws.Diff(ctx, dir, base, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.ID == base.Index || !strings.Contains(comparison.Diff, "new.txt") {
		t.Fatalf("snapshot did not capture the working copy under planted environment: %q", comparison.Diff)
	}
	indexAfter, _, err := command(ctx, dir, nil, "write-tree")
	if err != nil {
		t.Fatal(err)
	}
	if base.Index != strings.TrimSpace(indexAfter) {
		t.Fatalf("real index changed: before=%q after=%q", base.Index, indexAfter)
	}
	foreignAfter, err := os.ReadFile(foreign)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(foreignBefore, foreignAfter) {
		t.Fatal("planted foreign index was modified by adapter operations")
	}
}

func TestGitWarningsOnStderrDoNotPolluteAdapterOutput(t *testing.T) {
	ctx := context.Background()
	ws := Workspace{}
	dir := gitTestRepo(t)
	// GIT_TRACE makes every Git command emit diagnostics on stderr while
	// still succeeding; identifiers and diffs must stay clean.
	t.Setenv("GIT_TRACE", "1")
	base, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(base.Head, "trace:") || strings.Contains(base.Branch, "trace:") || strings.Contains(base.Index, "trace:") {
		t.Fatalf("stderr trace polluted baseline: %+v", base)
	}
	if len(base.Head) != 40 || len(base.Index) != 40 {
		t.Fatalf("stderr trace polluted baseline identifiers: %+v", base)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	snapshot, err := ws.Snapshot(ctx, dir, base)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(snapshot.ID, "trace:") || len(snapshot.ID) != 40 {
		t.Fatalf("stderr trace polluted snapshot id: %q", snapshot.ID)
	}
	diff, err := ws.Diff(ctx, dir, base, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(diff.Diff, "trace:") {
		t.Fatalf("stderr trace polluted diff: %q", diff.Diff)
	}
}

func TestBaselineAllowsDetachedHead(t *testing.T) {
	ctx := context.Background()
	ws := Workspace{}
	dir := gitTestRepo(t)
	gitTest(t, dir, "checkout", "-q", "--detach", "HEAD")
	base, err := ws.Baseline(ctx, dir)
	if err != nil {
		t.Fatalf("detached head must be a valid baseline state: %v", err)
	}
	if base.Branch != "" {
		t.Fatalf("detached head reported branch %q", base.Branch)
	}
	if err := ws.Verify(ctx, dir, base); err != nil {
		t.Fatalf("verify with detached head: %v", err)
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
