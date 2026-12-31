package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// IsolatedWorktree is a retained worktree created from the committed HEAD.
type IsolatedWorktree struct{ Path string }

// CreateIsolated creates a private detached worktree without touching the
// source working tree or index. The returned directory is never removed here.
func (Workspace) CreateIsolated(ctx context.Context, dir string) (IsolatedWorktree, error) {
	root, err := repositoryRoot(ctx, dir)
	if err != nil {
		return IsolatedWorktree{}, err
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return IsolatedWorktree{}, fmt.Errorf("cannot canonicalize repository root: %w", err)
	}
	head, stderr, err := command(ctx, canonical, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || strings.TrimSpace(head) == "" {
		if err == nil {
			return IsolatedWorktree{}, fmt.Errorf("cannot resolve committed HEAD")
		}
		return IsolatedWorktree{}, fmt.Errorf("cannot resolve committed HEAD: %w", withGitOutput(err, stderr))
	}

	var parent string
	for _, base := range []string{os.TempDir(), filepath.Dir(canonical)} {
		candidate, mkErr := os.MkdirTemp(base, "diffmill-isolated-")
		if mkErr != nil {
			continue
		}
		resolved, evalErr := filepath.EvalSymlinks(candidate)
		outside := evalErr == nil && !sameOrBelow(resolved, canonical)
		if outside {
			parent = candidate
			break
		}
		_ = os.RemoveAll(candidate)
	}
	if parent == "" {
		return IsolatedWorktree{}, fmt.Errorf("cannot choose a private directory outside repository")
	}
	path := filepath.Join(parent, "worktree")
	if err := os.Mkdir(path, 0700); err != nil {
		_ = os.RemoveAll(parent)
		return IsolatedWorktree{}, err
	}
	if _, stderr, err := command(ctx, canonical, nil, "worktree", "add", "--detach", path, strings.TrimSpace(head)); err != nil {
		_ = os.RemoveAll(parent)
		return IsolatedWorktree{}, fmt.Errorf("cannot create isolated worktree: %w", withGitOutput(err, stderr))
	}
	return IsolatedWorktree{Path: path}, nil
}

func sameOrBelow(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))))
}

// IsIgnored reports whether path is ignored by the repository at dir.
func (Workspace) IsIgnored(ctx context.Context, dir, path string) (bool, error) {
	_, _, err := command(ctx, dir, nil, "check-ignore", "--quiet", "--", path)
	if err == nil {
		return true, nil
	}
	var code interface{ ExitCode() int }
	if errors.As(err, &code) && code.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}

func (Workspace) TrackedAtHead(ctx context.Context, dir, path string) (bool, error) {
	out, stderr, err := command(ctx, dir, nil, "ls-tree", "-r", "--name-only", "HEAD", "--", path)
	if err != nil {
		return false, fmt.Errorf("inspect committed configuration: %w", withGitOutput(err, stderr))
	}
	return strings.TrimSpace(out) == path, nil
}

func (Workspace) TrackedLocally(ctx context.Context, dir, path string) (bool, error) {
	out, stderr, err := command(ctx, dir, nil, "ls-files", "--cached", "--", path)
	if err != nil {
		return false, fmt.Errorf("inspect local configuration: %w", withGitOutput(err, stderr))
	}
	return strings.TrimSpace(out) == path, nil
}
