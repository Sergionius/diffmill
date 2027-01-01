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

// Root returns the canonical root of the current Git working copy without
// inspecting or requiring a clean worktree. It is intended for composition
// of repository-wide services such as the persistent Diffmill store.
func (Workspace) Root(ctx context.Context, dir string) (string, error) {
	root, err := repositoryRoot(ctx, dir)
	if err != nil {
		return "", err
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("cannot canonicalize repository root: %w", err)
	}
	return canonical, nil
}

// ReadOnlyBaseline inspects the committed tree without writing the index.
func (Workspace) ReadOnlyBaseline(ctx context.Context, dir string) (engine.Baseline, error) {
	root, err := repositoryRoot(ctx, dir)
	if err != nil {
		return engine.Baseline{}, err
	}
	head, _, err := command(ctx, root, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return engine.Baseline{}, fmt.Errorf("%w", engine.ErrNoHead)
	}
	branch, err := currentBranch(ctx, root)
	if err != nil {
		return engine.Baseline{}, err
	}
	if err := operationInProgress(ctx, root); err != nil {
		return engine.Baseline{}, err
	}
	status, stderr, err := command(ctx, root, nil, "--no-optional-locks", "status", "--porcelain=v1", "--untracked-files=all")
	if err != nil {
		return engine.Baseline{}, fmt.Errorf("cannot inspect working tree: %w", withGitOutput(err, stderr))
	}
	if strings.TrimSpace(status) != "" {
		return engine.Baseline{}, fmt.Errorf("%w", engine.ErrDirtyWorkspace)
	}
	tree, stderr, err := command(ctx, root, nil, "rev-parse", "HEAD^{tree}")
	if err != nil {
		return engine.Baseline{}, fmt.Errorf("cannot inspect committed tree: %w", withGitOutput(err, stderr))
	}
	return engine.Baseline{Head: strings.TrimSpace(head), Branch: branch, Index: strings.TrimSpace(tree), Root: root}, nil
}

func (Workspace) Baseline(ctx context.Context, dir string) (engine.Baseline, error) {
	root, err := repositoryRoot(ctx, dir)
	if err != nil {
		return engine.Baseline{}, err
	}
	head, _, err := command(ctx, root, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		// command translates cancellation into the context error; a genuine
		// rev-parse failure means there is no commit to baseline against.
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return engine.Baseline{}, err
		}
		return engine.Baseline{}, fmt.Errorf("%w", engine.ErrNoHead)
	}
	if strings.TrimSpace(head) == "" {
		return engine.Baseline{}, fmt.Errorf("%w", engine.ErrNoHead)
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
		return engine.Baseline{}, fmt.Errorf("%w", engine.ErrDirtyWorkspace)
	}
	index, stderr, err := command(ctx, root, nil, "write-tree")
	if err != nil {
		return engine.Baseline{}, fmt.Errorf("cannot capture index: %w", withGitOutput(err, stderr))
	}
	return engine.Baseline{
		Head:   strings.TrimSpace(head),
		Branch: branch,
		Index:  strings.TrimSpace(index),
		Root:   root,
	}, nil
}

func (Workspace) PathStatus(ctx context.Context, dir string, baseline engine.Baseline, paths []string) ([]engine.PathStatus, error) {
	root, err := repositoryRoot(ctx, dir)
	if err != nil {
		return nil, err
	}
	result := make([]engine.PathStatus, 0, len(paths))
	for _, path := range paths {
		files, _, err := command(ctx, root, nil, "--literal-pathspecs", "ls-files", "-z", "--", path)
		if err != nil {
			return nil, fmt.Errorf("inspect tracked output: %w", err)
		}
		tracked := files == path+"\x00"
		_, _, err = command(ctx, root, nil, "check-ignore", "--no-index", "--quiet", "--", path)
		ignored := err == nil
		var exit *exec.ExitError
		if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
			return nil, fmt.Errorf("inspect ignored output: %w", err)
		}
		untracked := false
		if !tracked && !ignored {
			_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(path)))
			untracked = err == nil
			if err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
		result = append(result, engine.PathStatus{Path: path, Tracked: tracked, Untracked: untracked, Ignored: ignored})
	}
	return result, nil
}

func (Workspace) Verify(ctx context.Context, dir string, baseline engine.Baseline) error {
	root, err := repositoryRoot(ctx, dir)
	if err != nil {
		return err
	}
	head, _, err := command(ctx, root, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		// A context or technical error must not be reported as a workspace
		// change; the engine classifies it from the returned error.
		return err
	}
	if strings.TrimSpace(head) != baseline.Head {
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
	if err != nil {
		return err
	}
	if strings.TrimSpace(index) != baseline.Index {
		return fmt.Errorf("Git index changed during run")
	}
	if err := operationInProgress(ctx, root); err != nil {
		return err
	}
	return nil
}

// repositoryRoot resolves the canonical working copy root through Git so all
// adapter operations cover the whole repository regardless of the directory
// the run started in. No global os.Chdir is involved.
func repositoryRoot(ctx context.Context, dir string) (string, error) {
	stdout, _, err := command(ctx, dir, nil, "rev-parse", "--show-toplevel")
	// Strip only Git's record terminator. Spaces can be part of the checkout name.
	root := strings.TrimSuffix(stdout, "\n")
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
	if err != nil {
		// A canceled context kills the child process, so the wait error is a
		// process error ("signal: killed") rather than a wrapped
		// context.Canceled. Translate it so callers classify cancellation
		// uniformly through the context error.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return stdout.String(), stderr.String(), ctxErr
		}
	}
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
