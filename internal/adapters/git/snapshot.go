package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Sergionius/diffmill/internal/engine"
)

// Snapshot captures the working copy content and file modes once through a
// temporary index and records the resulting tree identifier. The tree object
// is immutable, so every later comparison against this snapshot describes
// exactly the state captured here and never the later working copy state.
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

// Diff compares the original baseline tree with the immutable tree of an
// already captured snapshot without external diff and textconv. Only the
// recorded snapshot identifier is consumed; the mutable working copy is not
// re-read. Changed paths come from a machine Git format with NUL separators,
// and binary changes are detected structurally instead of by searching the
// diff text for markers.
func (Workspace) Diff(ctx context.Context, dir string, b engine.Baseline, s engine.Snapshot) (engine.Comparison, error) {
	root, err := repositoryRoot(ctx, dir)
	if err != nil {
		return engine.Comparison{}, err
	}
	if strings.TrimSpace(s.ID) == "" {
		return engine.Comparison{}, fmt.Errorf("snapshot identifier is required")
	}
	entries, err := changedEntries(ctx, root, b.Index, s.ID)
	if err != nil {
		return engine.Comparison{}, err
	}
	changed := make([]string, 0, len(entries))
	var binaries []string
	for _, entry := range entries {
		changed = append(changed, entry.Path)
		if entry.Binary {
			binaries = append(binaries, entry.Path)
		}
	}
	if len(binaries) > 0 {
		return engine.Comparison{ChangedPaths: changed}, fmt.Errorf("%w: %q", engine.ErrBinaryChange, binaries)
	}
	diff, err := (Workspace{}).Patch(ctx, dir, b, s)
	if err != nil {
		return engine.Comparison{}, err
	}
	return engine.Comparison{Diff: diff, ChangedPaths: changed}, nil
}

// Patch produces the complete reproducible patch between two recorded trees.
// It receives the snapshot ID rather than reading the working copy, so later
// mutations cannot change the persisted attempt.
func (Workspace) Patch(ctx context.Context, dir string, b engine.Baseline, s engine.Snapshot) (string, error) {
	root, err := repositoryRoot(ctx, dir)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(b.Index) == "" || strings.TrimSpace(s.ID) == "" {
		return "", fmt.Errorf("baseline and snapshot identifiers are required")
	}
	entries, err := changedEntries(ctx, root, b.Index, s.ID)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.Binary {
			return "", fmt.Errorf("%w: %q", engine.ErrBinaryChange, entry.Path)
		}
	}
	diff, stderr, err := command(ctx, root, nil, "diff", "--binary", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames", b.Index, s.ID)
	if err != nil {
		return "", fmt.Errorf("cannot produce complete diff: %w", withGitOutput(err, stderr))
	}
	return diff, nil
}

type changedEntry struct {
	Path   string
	Binary bool
}

// changedEntries lists the paths changed between two recorded trees through
// the machine numstat format with NUL separators, so paths with spaces,
// tabs, newlines or non-ASCII characters survive verbatim. Binary changes
// are reported structurally through the "-" line counts, and --no-renames
// keeps every rename unambiguous as an explicit deletion and addition
// regardless of the user's diff.renames configuration.
func changedEntries(ctx context.Context, root, from, to string) ([]changedEntry, error) {
	out, stderr, err := command(ctx, root, nil, "diff", "--numstat", "-z", "--no-renames", "--no-textconv", "--no-color", from, to)
	if err != nil {
		return nil, fmt.Errorf("cannot list changed paths: %w", withGitOutput(err, stderr))
	}
	var entries []changedEntry
	for _, record := range strings.Split(out, "\x00") {
		if record == "" {
			continue
		}
		fields := strings.SplitN(record, "\t", 3)
		if len(fields) != 3 {
			return nil, fmt.Errorf("cannot parse changed paths output")
		}
		entries = append(entries, changedEntry{
			Path:   fields[2],
			Binary: fields[0] == "-" && fields[1] == "-",
		})
	}
	return entries, nil
}

// temporaryIndex prepares a private index seeded from head. The returned
// cleanup removes the index file and a lock file possibly left behind by a
// killed Git child process; it must run on success, error and cancellation.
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
	cleanup := func() {
		_ = os.Remove(name)
		_ = os.Remove(name + ".lock")
	}
	if _, stderr, err := command(ctx, dir, []string{"GIT_INDEX_FILE=" + name}, "read-tree", head); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("cannot initialize snapshot index: %w", withGitOutput(err, stderr))
	}
	return name, cleanup, nil
}
