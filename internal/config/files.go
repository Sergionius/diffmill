package config

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

var (
	ErrConfigNotFound  = errors.New("configuration file not found")
	ErrConfigSymlink   = errors.New("configuration file must not be a symbolic link")
	ErrConfigDirectory = errors.New("configuration path is a directory")
)

// Paths describes the user and project configuration locations. UserConfigDir
// is injected so callers and tests can use an isolated configuration tree.
type Paths struct {
	UserConfigDir string
	ProjectRoot   string
}

func NewPaths(userConfigDir, projectRoot string) (Paths, error) {
	if userConfigDir == "" {
		var err error
		userConfigDir, err = os.UserConfigDir()
		if err != nil {
			return Paths{}, fmt.Errorf("determine user config directory: %w", err)
		}
	}
	root, err := CanonicalRoot(projectRoot)
	if err != nil {
		return Paths{}, err
	}
	return Paths{UserConfigDir: filepath.Join(userConfigDir, "diffmill"), ProjectRoot: root}, nil
}

func (p Paths) GlobalFile() string  { return filepath.Join(p.UserConfigDir, "config.yaml") }
func (p Paths) ProjectFile() string { return filepath.Join(p.ProjectRoot, "diffmill.yaml") }
func (p Paths) TrustDir() string    { return filepath.Join(p.UserConfigDir, "trust") }

// CanonicalRoot matches the repository identity used by git.Workspace.Root.
func CanonicalRoot(root string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("repository root is empty")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("canonicalize repository root: %w", err)
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", fmt.Errorf("canonicalize repository root: %w", err)
	}
	return filepath.Clean(canonical), nil
}

// Snapshot is the exact byte sequence passed to a decoder, together with its
// content identity. The file is inspected with Lstat first so links and other
// non-regular objects are never followed.
type Snapshot struct {
	Path   string
	Bytes  []byte
	SHA256 [sha256.Size]byte
}

func (s Snapshot) Hash() string { return fmt.Sprintf("%x", s.SHA256[:]) }

func ReadSnapshot(path string) (Snapshot, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Snapshot{}, fmt.Errorf("%w: %s", ErrConfigNotFound, filepath.Base(path))
		}
		return Snapshot{}, fmt.Errorf("inspect configuration file: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return Snapshot{}, fmt.Errorf("%w: %s", ErrConfigSymlink, filepath.Base(path))
	}
	if info.IsDir() {
		return Snapshot{}, fmt.Errorf("%w: %s", ErrConfigDirectory, filepath.Base(path))
	}
	if !info.Mode().IsRegular() {
		return Snapshot{}, fmt.Errorf("configuration path is not a regular file: %s", filepath.Base(path))
	}
	f, err := os.Open(path)
	if err != nil {
		return Snapshot{}, fmt.Errorf("open configuration file: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return Snapshot{}, fmt.Errorf("read configuration file: %w", err)
	}
	if int64(len(data)) > MaxBytes {
		return Snapshot{}, fmt.Errorf("configuration exceeds the size limit")
	}
	return Snapshot{Path: path, Bytes: data, SHA256: sha256.Sum256(data)}, nil
}
