package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const diffmillExcludeRule = "/.diffmill/"

// EnsureDiffmillExcluded verifies that the repository-local service directory
// is not tracked and is ignored by Git. If necessary it adds only the root
// rule to the repository's local info/exclude file, never to .gitignore.
func (Workspace) EnsureDiffmillExcluded(ctx context.Context, dir string) (string, error) {
	root, err := repositoryRoot(ctx, dir)
	if err != nil {
		return "", err
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("canonicalize repository root: %w", err)
	}
	if err := rejectDiffmillConflict(ctx, canonical); err != nil {
		return "", err
	}
	if ignored, err := diffmillIgnored(ctx, canonical); err != nil {
		return "", err
	} else if ignored {
		return canonical, nil
	}
	path, _, err := command(ctx, canonical, nil, "rev-parse", "--git-path", "info/exclude")
	if err != nil {
		return "", fmt.Errorf("cannot locate Git exclusions: %w", withGitOutput(err, ""))
	}
	exclude := strings.TrimSpace(path)
	if !filepath.IsAbs(exclude) {
		exclude = filepath.Join(canonical, exclude)
	}
	if err := appendExcludeRule(exclude, diffmillExcludeRule); err != nil {
		return "", err
	}
	ignored, err := diffmillIgnored(ctx, canonical)
	if err != nil {
		return "", err
	}
	if !ignored {
		return "", fmt.Errorf("Git did not apply local exclusion for %s", diffmillExcludeRule)
	}
	return canonical, nil
}

func rejectDiffmillConflict(ctx context.Context, root string) error {
	out, _, err := command(ctx, root, nil, "ls-files", "--", ".diffmill")
	if err != nil {
		return fmt.Errorf("cannot inspect tracked Diffmill path: %w", err)
	}
	if strings.TrimSpace(out) != "" {
		return fmt.Errorf(".diffmill is tracked by Git")
	}
	info, err := os.Lstat(filepath.Join(root, ".diffmill"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect .diffmill: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf(".diffmill must not be a symbolic link")
	}
	if !info.IsDir() {
		return fmt.Errorf(".diffmill conflicts with a non-directory")
	}
	return nil
}

func diffmillIgnored(ctx context.Context, root string) (bool, error) {
	_, stderr, err := command(ctx, root, nil, "check-ignore", "--no-index", "--quiet", "--", ".diffmill/")
	if err == nil {
		return true, nil
	}
	var exit interface{ ExitCode() int }
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return false, fmt.Errorf("cannot verify Git exclusion: %w", withGitOutput(err, stderr))
}

func appendExcludeRule(path, rule string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create Git exclusion directory: %w", err)
	}
	lock := path + ".diffmill-lock"
	fd, err := os.OpenFile(lock, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("open Git exclusion lock: %w", err)
	}
	defer fd.Close()
	if err := syscall.Flock(int(fd.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock Git exclusions: %w", err)
	}
	defer syscall.Flock(int(fd.Fd()), syscall.LOCK_UN)

	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		f, createErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if createErr != nil {
			return fmt.Errorf("create Git exclusions: %w", createErr)
		}
		info, err = f.Stat()
		if err == nil {
			_, err = io.WriteString(f, rule+"\n")
		}
		_ = f.Close()
		if err != nil {
			return fmt.Errorf("write Git exclusions: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("inspect Git exclusions: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fmt.Errorf("Git exclusions is not a regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read Git exclusions: %w", err)
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == rule {
			return nil
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, info.Mode().Perm())
	if err != nil {
		return fmt.Errorf("open Git exclusions: %w", err)
	}
	defer f.Close()
	if len(data) > 0 && data[len(data)-1] != '\n' {
		if _, err = f.WriteString("\n"); err != nil {
			return err
		}
	}
	if _, err = f.WriteString(rule + "\n"); err != nil {
		return fmt.Errorf("write Git exclusions: %w", err)
	}
	return nil
}
