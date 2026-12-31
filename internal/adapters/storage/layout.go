package storage

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	gitadapter "github.com/Sergionius/diffmill/internal/adapters/git"
)

const (
	DiffmillDirName         = ".diffmill"
	StateDBName             = "state.db"
	WorkspaceLockName       = "workspace.lock"
	RunsDirName             = "runs"
	ProcessorSourcesDirName = "processor-sources"
)

// Layout is the repository-local, private Diffmill storage layout. Root is
// canonical and all other paths are derived from it; callers must not accept
// user-provided paths for these locations.
type Layout struct {
	Root             string
	Dir              string
	StateDB          string
	WorkspaceLock    string
	Runs             string
	ProcessorSources string
}

// NewLayout derives the storage paths without creating anything.
func NewLayout(root string) (Layout, error) {
	if root == "" || !filepath.IsAbs(root) {
		return Layout{}, fmt.Errorf("repository root must be absolute")
	}
	info, err := os.Lstat(root)
	if err != nil {
		return Layout{}, fmt.Errorf("inspect repository root: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return Layout{}, fmt.Errorf("repository root is not a directory")
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return Layout{}, fmt.Errorf("canonicalize repository root: %w", err)
	}
	if !filepath.IsAbs(canonical) {
		return Layout{}, fmt.Errorf("canonical repository root is not absolute")
	}
	dir := filepath.Join(canonical, DiffmillDirName)
	return Layout{
		Root: canonical, Dir: dir,
		StateDB:          filepath.Join(dir, StateDBName),
		WorkspaceLock:    filepath.Join(dir, WorkspaceLockName),
		Runs:             filepath.Join(dir, RunsDirName),
		ProcessorSources: filepath.Join(dir, ProcessorSourcesDirName),
	}, nil
}

// PrepareRepository resolves and excludes the repository service path before
// creating any Diffmill data, then prepares the private layout.
func PrepareRepository(ctx context.Context, root string) (Layout, error) {
	canonical, err := (gitadapter.Workspace{}).EnsureDiffmillExcluded(ctx, root)
	if err != nil {
		return Layout{}, err
	}
	layout, err := NewLayout(canonical)
	if err != nil {
		return Layout{}, err
	}
	if err := layout.Prepare(); err != nil {
		return Layout{}, err
	}
	return layout, nil
}

// Prepare creates the private layout after validating every pre-existing
// component. Callers must establish Git exclusion first, normally through
// PrepareRepository.
func (l Layout) Prepare() error {
	if l.Root == "" || l.Dir == "" || filepath.Dir(l.Dir) != l.Root {
		return fmt.Errorf("invalid Diffmill layout")
	}
	if err := validateDirectory(l.Root, 0o755, false); err != nil {
		return err
	}
	if err := ensurePrivateDirectory(l.Dir); err != nil {
		return err
	}
	if err := ensurePrivateDirectory(l.Runs); err != nil {
		return err
	}
	if err := ensurePrivateDirectory(l.ProcessorSources); err != nil {
		return err
	}
	if err := validateKnownEntries(l); err != nil {
		return err
	}
	return nil
}

func ensurePrivateDirectory(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		if err := os.Mkdir(path, 0o700); err != nil {
			return fmt.Errorf("create private directory %s: %w", path, err)
		}
		info, err = os.Lstat(path)
	}
	if err != nil {
		return fmt.Errorf("inspect private directory %s: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("private directory %s is not a real directory", path)
	}
	if info.Mode().Perm() != 0o700 || !ownedByCurrentUser(info) {
		return fmt.Errorf("private directory %s has unsafe permissions or owner", path)
	}
	return nil
}

func validateDirectory(path string, expected fs.FileMode, exact bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("path %s is not a directory", path)
	}
	if exact && info.Mode().Perm() != expected.Perm() || !exact && info.Mode().Perm()&0o002 != 0 {
		return fmt.Errorf("directory %s has unsafe permissions", path)
	}
	if !ownedByCurrentUser(info) {
		return fmt.Errorf("directory %s has unsafe owner", path)
	}
	return nil
}

func validateKnownEntries(l Layout) error {
	return filepath.WalkDir(l.Dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == l.Dir || path == l.Runs || path == l.ProcessorSources {
			return nil
		}
		rel, err := filepath.Rel(l.Dir, path)
		if err != nil {
			return err
		}
		if strings.Contains(rel, string(filepath.Separator)+".") || rel == "." {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("storage contains symbolic link %s", path)
		}
		if rel == StateDBName || rel == WorkspaceLockName || rel == StateDBName+"-wal" || rel == StateDBName+"-shm" || rel == StateDBName+"-journal" {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || !ownedByCurrentUser(info) {
				return fmt.Errorf("storage file %s has unsafe permissions or owner", path)
			}
			return nil
		}
		if strings.HasPrefix(rel, RunsDirName+string(filepath.Separator)) || strings.HasPrefix(rel, ProcessorSourcesDirName+string(filepath.Separator)) {
			if entry.IsDir() {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || !ownedByCurrentUser(info) {
				return fmt.Errorf("run artifact %s has unsafe permissions or owner", path)
			}
			return nil
		}
		return fmt.Errorf("unknown Diffmill storage entry %s", rel)
	})
}

func ownedByCurrentUser(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && uint32(stat.Uid) == uint32(os.Getuid())
}
