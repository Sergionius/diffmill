package git

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/Sergionius/diffmill/internal/engine"
)

// RestoreSnapshot reconstructs a recorded tree in a private temporary index.
// It never checks out files and never uses the repository's real index.
func (Workspace) RestoreSnapshot(ctx context.Context, dir string, baseline engine.Baseline, expected engine.Snapshot, patch []byte) (engine.Snapshot, error) {
	root, err := repositoryRoot(ctx, dir)
	if err != nil {
		return engine.Snapshot{}, err
	}
	if baseline.Head == "" || baseline.Index == "" || expected.ID == "" {
		return engine.Snapshot{}, fmt.Errorf("baseline and expected snapshot are required")
	}
	index, cleanup, err := temporaryIndex(ctx, root, baseline.Head)
	if err != nil {
		return engine.Snapshot{}, err
	}
	defer cleanup()
	if _, stderr, err := command(ctx, root, []string{"GIT_INDEX_FILE=" + index}, "read-tree", baseline.Index); err != nil {
		return engine.Snapshot{}, fmt.Errorf("cannot initialize recovery index: %w", withGitOutput(err, stderr))
	}
	if len(patch) > 0 {
		file, err := os.CreateTemp(root, ".diffmill-recovery-*.patch")
		if err != nil {
			return engine.Snapshot{}, fmt.Errorf("create recovery patch: %w", err)
		}
		patchPath := file.Name()
		defer os.Remove(patchPath)
		if err := file.Chmod(0o600); err != nil {
			_ = file.Close()
			return engine.Snapshot{}, err
		}
		if _, err := file.Write(patch); err != nil {
			_ = file.Close()
			return engine.Snapshot{}, err
		}
		if err := file.Sync(); err != nil {
			_ = file.Close()
			return engine.Snapshot{}, err
		}
		if err := file.Close(); err != nil {
			return engine.Snapshot{}, err
		}
		if _, stderr, err := command(ctx, root, []string{"GIT_INDEX_FILE=" + index}, "apply", "--cached", "--binary", "--whitespace=nowarn", "--", patchPath); err != nil {
			return engine.Snapshot{}, fmt.Errorf("cannot apply recovery patch: %w", withGitOutput(err, stderr))
		}
	}
	tree, stderr, err := command(ctx, root, []string{"GIT_INDEX_FILE=" + index}, "write-tree")
	if err != nil {
		return engine.Snapshot{}, fmt.Errorf("cannot write recovered snapshot: %w", withGitOutput(err, stderr))
	}
	actual := engine.Snapshot{ID: strings.TrimSpace(tree)}
	if actual.ID != expected.ID {
		return engine.Snapshot{}, fmt.Errorf("recovered snapshot does not match saved snapshot")
	}
	return actual, nil
}
