package git

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Sergionius/diffmill/internal/engine"
)

type Workspace struct{}

func (Workspace) Baseline(ctx context.Context, dir string) (engine.Baseline, error) {
	if _, err := command(ctx, dir, nil, "rev-parse", "--git-dir"); err != nil {
		return engine.Baseline{}, fmt.Errorf("not a Git repository: %w", err)
	}
	head, err := command(ctx, dir, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || strings.TrimSpace(head) == "" {
		return engine.Baseline{}, fmt.Errorf("repository has no HEAD")
	}
	if err := operationInProgress(ctx, dir); err != nil {
		return engine.Baseline{}, err
	}
	status, err := command(ctx, dir, nil, "status", "--porcelain=v1", "--untracked-files=all")
	if err != nil {
		return engine.Baseline{}, fmt.Errorf("cannot inspect working tree: %w", err)
	}
	if strings.TrimSpace(status) != "" {
		return engine.Baseline{}, fmt.Errorf("working tree and index must be clean")
	}
	branch, _ := command(ctx, dir, nil, "symbolic-ref", "--quiet", "--short", "HEAD")
	index, err := command(ctx, dir, nil, "write-tree")
	if err != nil {
		return engine.Baseline{}, fmt.Errorf("cannot capture index: %w", err)
	}
	return engine.Baseline{Head: strings.TrimSpace(head), Branch: strings.TrimSpace(branch), Index: strings.TrimSpace(index)}, nil
}

func (Workspace) Verify(ctx context.Context, dir string, baseline engine.Baseline) error {
	head, err := command(ctx, dir, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || strings.TrimSpace(head) != baseline.Head {
		return fmt.Errorf("HEAD changed during run")
	}
	branch, _ := command(ctx, dir, nil, "symbolic-ref", "--quiet", "--short", "HEAD")
	if strings.TrimSpace(branch) != baseline.Branch {
		return fmt.Errorf("current branch changed during run")
	}
	index, err := command(ctx, dir, nil, "write-tree")
	if err != nil || strings.TrimSpace(index) != baseline.Index {
		return fmt.Errorf("Git index changed during run")
	}
	if err := operationInProgress(ctx, dir); err != nil {
		return err
	}
	return nil
}

func (Workspace) Snapshot(ctx context.Context, dir string, b engine.Baseline) (engine.Snapshot, error) {
	index, cleanup, err := temporaryIndex(ctx, dir, b.Head)
	if err != nil {
		return engine.Snapshot{}, err
	}
	defer cleanup()
	if _, err := command(ctx, dir, []string{"GIT_INDEX_FILE=" + index}, "add", "-A", "--", "."); err != nil {
		return engine.Snapshot{}, fmt.Errorf("cannot stage snapshot: %w", err)
	}
	tree, err := command(ctx, dir, []string{"GIT_INDEX_FILE=" + index}, "write-tree")
	if err != nil {
		return engine.Snapshot{}, fmt.Errorf("cannot write snapshot tree: %w", err)
	}
	return engine.Snapshot{ID: strings.TrimSpace(tree)}, nil
}

func (w Workspace) Diff(ctx context.Context, dir string, b engine.Baseline) (string, error) {
	index, cleanup, err := temporaryIndex(ctx, dir, b.Head)
	if err != nil {
		return "", err
	}
	defer cleanup()
	if _, err := command(ctx, dir, []string{"GIT_INDEX_FILE=" + index}, "add", "-A", "--", "."); err != nil {
		return "", fmt.Errorf("cannot stage diff snapshot: %w", err)
	}
	diff, err := command(ctx, dir, []string{"GIT_INDEX_FILE=" + index}, "diff", "--cached", "--binary", "--no-ext-diff", "--no-textconv", b.Head, "--")
	if err != nil {
		return "", fmt.Errorf("cannot produce complete diff: %w", err)
	}
	if strings.Contains(diff, "GIT binary patch") || strings.Contains(diff, "Binary files") {
		return "", fmt.Errorf("binary changes are not supported")
	}
	return diff, nil
}

func (Workspace) Unchanged(ctx context.Context, dir string, b engine.Baseline) (bool, error) {
	d, err := (Workspace{}).Diff(ctx, dir, b)
	return d == "", err
}

func temporaryIndex(ctx context.Context, dir, head string) (string, func(), error) {
	gitDir, err := command(ctx, dir, nil, "rev-parse", "--git-dir")
	if err != nil {
		return "", func() {}, err
	}
	path := strings.TrimSpace(gitDir)
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	f, err := os.CreateTemp(path, "diffmill-index-")
	if err != nil {
		return "", func() {}, err
	}
	name := f.Name()
	if err := f.Close(); err != nil {
		os.Remove(name)
		return "", func() {}, err
	}
	cleanup := func() { _ = os.Remove(name) }
	if _, err := command(ctx, dir, []string{"GIT_INDEX_FILE=" + name}, "read-tree", head); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("cannot initialize snapshot index: %w", err)
	}
	return name, cleanup, nil
}

func operationInProgress(ctx context.Context, dir string) error {
	gitDir, err := command(ctx, dir, nil, "rev-parse", "--git-dir")
	if err != nil {
		return fmt.Errorf("cannot inspect Git state: %w", err)
	}
	root := strings.TrimSpace(gitDir)
	if !filepath.IsAbs(root) {
		root = filepath.Join(dir, root)
	}
	for _, marker := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "sequencer", "rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(root, marker)); err == nil {
			return fmt.Errorf("Git operation in progress: %s", marker)
		}
	}
	return nil
}

func command(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, "git", args...)
	c.Dir = dir
	if env != nil {
		base := make([]string, 0, len(os.Environ())+len(env))
		for _, value := range os.Environ() {
			if !strings.HasPrefix(value, "GIT_INDEX_FILE=") {
				base = append(base, value)
			}
		}
		c.Env = append(base, env...)
	}
	out, err := c.CombinedOutput()
	return string(out), err
}
