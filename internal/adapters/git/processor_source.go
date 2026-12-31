package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/Sergionius/diffmill/internal/engine"
)

// ProcessorSource materializes a tree object into a private directory. The
// directory is deliberately not a Git worktree: no checkout, hooks, filters,
// index writes, or user working-copy reads are involved.
type ProcessorSource struct {
	RuntimeRoot string
}

func NewProcessorSource(runtimeRoot string) ProcessorSource {
	return ProcessorSource{RuntimeRoot: runtimeRoot}
}

type processorCopy struct {
	path   string
	closed bool
}

func (c *processorCopy) Workdir() string { return c.path }

func (c *processorCopy) Close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	return removeProcessorTree(c.path)
}

func (s ProcessorSource) Acquire(ctx context.Context, baseline engine.Baseline) (engine.ProcessorCopy, error) {
	root, err := canonicalRoot(baseline.Root)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(baseline.Index) == "" {
		return nil, fmt.Errorf("baseline index is required")
	}
	if s.RuntimeRoot == "" || !filepath.IsAbs(s.RuntimeRoot) {
		return nil, fmt.Errorf("processor runtime root must be absolute")
	}
	runtime, err := secureRuntimeRoot(s.RuntimeRoot)
	if err != nil {
		return nil, err
	}
	if err := validateBaselineTree(ctx, root, baseline.Index); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(runtime, "source-")
	if err != nil {
		return nil, fmt.Errorf("create processor source: %w", err)
	}
	if err := materializeTree(ctx, root, baseline.Index, dir); err != nil {
		_ = removeProcessorTree(dir)
		return nil, err
	}
	return &processorCopy{path: dir}, nil
}

func canonicalRoot(root string) (string, error) {
	if root == "" || !filepath.IsAbs(root) {
		return "", fmt.Errorf("baseline root must be absolute")
	}
	info, err := os.Lstat(root)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", fmt.Errorf("baseline root is not a real directory")
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("canonicalize baseline root: %w", err)
	}
	return canonical, nil
}

func secureRuntimeRoot(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("processor runtime root is unsafe")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm() != 0o700 || !ok || uint32(stat.Uid) != uint32(os.Getuid()) {
		return "", fmt.Errorf("processor runtime root is unsafe")
	}
	return path, nil
}

func validateBaselineTree(ctx context.Context, root, tree string) error {
	headTree, stderr, err := command(ctx, root, nil, "rev-parse", "HEAD^{tree}")
	if err != nil {
		return fmt.Errorf("cannot resolve baseline tree: %w", withGitOutput(err, stderr))
	}
	if strings.TrimSpace(headTree) != tree {
		return fmt.Errorf("baseline index is not the committed Git baseline")
	}
	if _, stderr, err := command(ctx, root, nil, "cat-file", "-e", tree+"^{tree}"); err != nil {
		return fmt.Errorf("baseline tree is unavailable: %w", withGitOutput(err, stderr))
	}
	return nil
}

type treeEntry struct {
	mode     string
	typeName string
	object   string
	path     string
}

func materializeTree(ctx context.Context, root, tree, destination string) error {
	out, stderr, err := command(ctx, root, nil, "ls-tree", "-r", "-z", "--full-tree", tree)
	if err != nil {
		return fmt.Errorf("cannot list baseline tree: %w", withGitOutput(err, stderr))
	}
	for _, record := range strings.Split(out, "\x00") {
		if record == "" {
			continue
		}
		sep := strings.IndexByte(record, '\t')
		if sep < 0 {
			return fmt.Errorf("malformed baseline tree entry")
		}
		meta := strings.Fields(record[:sep])
		if len(meta) != 3 {
			return fmt.Errorf("malformed baseline tree entry")
		}
		entry := treeEntry{mode: meta[0], typeName: meta[1], object: meta[2], path: record[sep+1:]}
		if err := materializeEntry(ctx, root, destination, entry); err != nil {
			return err
		}
	}
	return nil
}

func materializeEntry(ctx context.Context, root, destination string, entry treeEntry) error {
	if err := validateRelativePath(entry.path); err != nil {
		return err
	}
	if entry.typeName == "commit" || entry.mode == "160000" {
		return fmt.Errorf("unsupported Git entry %q", entry.path)
	}
	target := filepath.Join(destination, filepath.FromSlash(entry.path))
	if err := ensureWithin(destination, target); err != nil {
		return err
	}
	if entry.mode == "120000" || entry.typeName == "blob" && entry.mode == "120000" {
		data, err := catBlob(ctx, root, entry.object)
		if err != nil {
			return err
		}
		link := string(data)
		if err := validateSymlinkTarget(destination, target, link); err != nil {
			return fmt.Errorf("unsafe symlink %q: %w", entry.path, err)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if err := os.Symlink(link, target); err != nil {
			return fmt.Errorf("materialize symlink %q: %w", entry.path, err)
		}
		return nil
	}
	if entry.mode != "100644" && entry.mode != "100755" {
		return fmt.Errorf("unsupported Git mode %q for %q", entry.mode, entry.path)
	}
	data, err := catBlob(ctx, root, entry.object)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	perm := os.FileMode(0o644)
	if entry.mode == "100755" {
		perm = 0o755
	}
	if err := os.WriteFile(target, data, perm); err != nil {
		return fmt.Errorf("materialize %q: %w", entry.path, err)
	}
	return nil
}

func catBlob(ctx context.Context, root, object string) ([]byte, error) {
	out, stderr, err := command(ctx, root, nil, "cat-file", "blob", object)
	if err != nil {
		return nil, fmt.Errorf("read baseline object %s: %w", object, withGitOutput(err, stderr))
	}
	return []byte(out), nil
}

func validateRelativePath(path string) error {
	if path == "" || filepath.IsAbs(filepath.FromSlash(path)) || strings.ContainsRune(path, '\x00') {
		return fmt.Errorf("unsafe baseline path")
	}
	clean := filepath.Clean(filepath.FromSlash(path))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return fmt.Errorf("baseline path escapes source: %q", path)
	}
	parts := strings.Split(filepath.ToSlash(clean), "/")
	if parts[0] == ".git" || parts[0] == ".diffmill" {
		return fmt.Errorf("private path is not materialized: %q", path)
	}
	return nil
}

func ensureWithin(root, path string) error {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("path escapes processor source")
	}
	return nil
}

func validateSymlinkTarget(root, linkPath, link string) error {
	if link == "" || filepath.IsAbs(filepath.FromSlash(link)) || strings.ContainsRune(link, '\x00') {
		return fmt.Errorf("target escapes processor source")
	}
	resolved := filepath.Join(filepath.Dir(linkPath), filepath.FromSlash(link))
	return ensureWithin(root, filepath.Clean(resolved))
}

func removeProcessorTree(root string) error {
	if root == "" {
		return nil
	}
	info, err := os.Lstat(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm() != 0o700 || !ok || uint32(stat.Uid) != uint32(os.Getuid()) {
		return fmt.Errorf("unsafe processor source cleanup path")
	}
	return os.RemoveAll(root)
}
