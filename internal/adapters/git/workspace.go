package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Sergionius/diffmill/internal/engine"
)

// redirectedEnvPrefixes lists inherited environment variables that can
// redirect the repository, working tree, or index to locations outside the
// directory the adapter is given. They are stripped from every Git command so
// behaviour only depends on dir and the adapter's explicit overrides.
var redirectedEnvPrefixes = []string{
	"GIT_DIR=",
	"GIT_WORK_TREE=",
	"GIT_INDEX_FILE=",
	"GIT_COMMON_DIR=",
	"GIT_OBJECT_DIRECTORY=",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES=",
}

type Workspace struct{}

func (Workspace) Baseline(ctx context.Context, dir string) (engine.Baseline, error) {
	root, err := repositoryRoot(ctx, dir)
	if err != nil {
		return engine.Baseline{}, err
	}
	head, _, err := command(ctx, root, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || strings.TrimSpace(head) == "" {
		return engine.Baseline{}, fmt.Errorf("repository has no HEAD")
	}
	branch, err := currentBranch(ctx, root)
	if err != nil {
		return engine.Baseline{}, err
	}
	if err := operationInProgress(ctx, root); err != nil {
		return engine.Baseline{}, err
	}
	status, stderr, err := command(ctx, root, nil, "status", "--porcelain=v1", "--untracked-files=all")
	if err != nil {
		return engine.Baseline{}, fmt.Errorf("cannot inspect working tree: %w", withGitOutput(err, stderr))
	}
	if strings.TrimSpace(status) != "" {
		return engine.Baseline{}, fmt.Errorf("working tree and index must be clean")
	}
	index, stderr, err := command(ctx, root, nil, "write-tree")
	if err != nil {
		return engine.Baseline{}, fmt.Errorf("cannot capture index: %w", withGitOutput(err, stderr))
	}
	return engine.Baseline{Head: strings.TrimSpace(head), Branch: branch, Index: strings.TrimSpace(index)}, nil
}

func (Workspace) Verify(ctx context.Context, dir string, baseline engine.Baseline) error {
	root, err := repositoryRoot(ctx, dir)
	if err != nil {
		return err
	}
	head, _, err := command(ctx, root, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || strings.TrimSpace(head) != baseline.Head {
		return fmt.Errorf("HEAD changed during run")
	}
	branch, err := currentBranch(ctx, root)
	if err != nil {
		return err
	}
	if branch != baseline.Branch {
		return fmt.Errorf("current branch changed during run")
	}
	index, _, err := command(ctx, root, nil, "write-tree")
	if err != nil || strings.TrimSpace(index) != baseline.Index {
		return fmt.Errorf("Git index changed during run")
	}
	if err := operationInProgress(ctx, root); err != nil {
		return err
	}
	return nil
}

func (Workspace) Snapshot(ctx context.Context, dir string, b engine.Baseline) (engine.Snapshot, error) {
	root, err := repositoryRoot(ctx, dir)
	if err != nil {
		return engine.Snapshot{}, err
	}
	index, cleanup, err := temporaryIndex(ctx, root, b.Head)
	if err != nil {
		return engine.Snapshot{}, err
	}
	defer cleanup()
	if _, stderr, err := command(ctx, root, []string{"GIT_INDEX_FILE=" + index}, "add", "-A", "--", "."); err != nil {
		return engine.Snapshot{}, fmt.Errorf("cannot stage snapshot: %w", withGitOutput(err, stderr))
	}
	tree, stderr, err := command(ctx, root, []string{"GIT_INDEX_FILE=" + index}, "write-tree")
	if err != nil {
		return engine.Snapshot{}, fmt.Errorf("cannot write snapshot tree: %w", withGitOutput(err, stderr))
	}
	return engine.Snapshot{ID: strings.TrimSpace(tree)}, nil
}

func (w Workspace) Diff(ctx context.Context, dir string, b engine.Baseline) (string, error) {
	root, err := repositoryRoot(ctx, dir)
	if err != nil {
		return "", err
	}
	index, cleanup, err := temporaryIndex(ctx, root, b.Head)
	if err != nil {
		return "", err
	}
	defer cleanup()
	if _, stderr, err := command(ctx, root, []string{"GIT_INDEX_FILE=" + index}, "add", "-A", "--", "."); err != nil {
		return "", fmt.Errorf("cannot stage diff snapshot: %w", withGitOutput(err, stderr))
	}
	diff, stderr, err := command(ctx, root, []string{"GIT_INDEX_FILE=" + index}, "diff", "--cached", "--binary", "--no-ext-diff", "--no-textconv", b.Head, "--")
	if err != nil {
		return "", fmt.Errorf("cannot produce complete diff: %w", withGitOutput(err, stderr))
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

// repositoryRoot resolves the canonical working copy root through Git so all
// adapter operations cover the whole repository regardless of the directory
// the run started in. No global os.Chdir is involved.
func repositoryRoot(ctx context.Context, dir string) (string, error) {
	stdout, _, err := command(ctx, dir, nil, "rev-parse", "--show-toplevel")
	root := strings.TrimSpace(stdout)
	if err != nil {
		return "", fmt.Errorf("not a Git repository: %w", err)
	}
	if root == "" {
		return "", fmt.Errorf("not a Git repository")
	}
	return root, nil
}

// currentBranch resolves the checked out branch. An empty name denotes a
// detached HEAD, which Git reports through exit code 1 and is a valid state;
// any other failure is a technical Git error and is reported instead of being
// mistaken for detachment.
func currentBranch(ctx context.Context, dir string) (string, error) {
	stdout, stderr, err := command(ctx, dir, nil, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err == nil {
		return strings.TrimSpace(stdout), nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil
	}
	return "", fmt.Errorf("cannot resolve current branch: %w", withGitOutput(err, stderr))
}

func temporaryIndex(ctx context.Context, dir, head string) (string, func(), error) {
	stdout, stderr, err := command(ctx, dir, nil, "rev-parse", "--git-dir")
	if err != nil {
		return "", func() {}, fmt.Errorf("cannot locate Git directory: %w", withGitOutput(err, stderr))
	}
	path := strings.TrimSpace(stdout)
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
	if _, stderr, err := command(ctx, dir, []string{"GIT_INDEX_FILE=" + name}, "read-tree", head); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("cannot initialize snapshot index: %w", withGitOutput(err, stderr))
	}
	return name, cleanup, nil
}

func operationInProgress(ctx context.Context, dir string) error {
	stdout, stderr, err := command(ctx, dir, nil, "rev-parse", "--git-dir")
	if err != nil {
		return fmt.Errorf("cannot inspect Git state: %w", withGitOutput(err, stderr))
	}
	root := strings.TrimSpace(stdout)
	if !filepath.IsAbs(root) {
		root = filepath.Join(dir, root)
	}
	for _, marker := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "sequencer", "rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(root, marker)); err == nil {
			return fmt.Errorf("Git operation in progress: %s", marker)
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("cannot inspect Git operation files: %w", err)
		}
	}
	return nil
}

// command runs Git in dir with a predictable environment. stdout and stderr
// are captured separately so Git warnings on stderr never become part of a
// snapshot identifier, file list, or diff. Inherited variables that could
// redirect the repository, working tree, or index are stripped; explicit env
// values are appended last and win.
func command(ctx context.Context, dir string, env []string, args ...string) (string, string, error) {
	c := exec.CommandContext(ctx, "git", args...)
	c.Dir = dir
	base := make([]string, 0, len(os.Environ())+len(env))
	for _, value := range os.Environ() {
		redirected := false
		for _, prefix := range redirectedEnvPrefixes {
			if strings.HasPrefix(value, prefix) {
				redirected = true
				break
			}
		}
		if !redirected {
			base = append(base, value)
		}
	}
	c.Env = append(base, env...)
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	err := c.Run()
	return stdout.String(), stderr.String(), err
}

// withGitOutput decorates a technical Git failure with its stderr so the
// cause stays diagnosable without conflating it with successful output.
func withGitOutput(err error, stderr string) error {
	msg := strings.TrimSpace(stderr)
	if msg == "" {
		return err
	}
	return fmt.Errorf("%w: %s", err, msg)
}
