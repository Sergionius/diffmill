package storage

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/Sergionius/diffmill/internal/engine"
)

var ErrWorkspaceLocked = errors.New("Diffmill workspace is already locked")

// WorkspaceLock owns the open descriptor and therefore the advisory lock for
// the complete lifetime of a run or resume. The lock file's existence is not
// an activity signal.
type WorkspaceLock struct {
	file *os.File
	path string
}

func AcquireWorkspaceLock(path string) (*WorkspaceLock, error) {
	if path == "" {
		return nil, fmt.Errorf("workspace lock path is required")
	}
	parent := filepathDir(path)
	if err := validateLockParent(parent); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	created := os.IsNotExist(err)
	if err != nil && !created {
		return nil, fmt.Errorf("inspect workspace lock: %w", err)
	}
	if !created {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || !ownedByCurrentUser(info) {
			return nil, fmt.Errorf("workspace lock has unsafe permissions, owner, or type")
		}
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open workspace lock: %w", err)
	}
	syscall.CloseOnExec(int(file.Fd()))
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EACCES) {
			return nil, ErrWorkspaceLocked
		}
		return nil, fmt.Errorf("acquire workspace lock: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		_ = file.Close()
		return nil, err
	}
	// A previous process may have crashed. Never attribute this lock to its run.
	if err := file.Truncate(0); err != nil {
		_ = file.Close()
		return nil, err
	}
	return &WorkspaceLock{file: file, path: path}, nil
}

// RegisterOwner publishes the durable run identity while the lock is held.
// The descriptor, rather than the lock file's existence, remains the owner.
func (l *WorkspaceLock) RegisterOwner(id engine.RunID) error {
	if l == nil || l.file == nil || !validRunID(id) {
		return fmt.Errorf("invalid workspace owner")
	}
	if _, err := l.file.WriteAt([]byte(id), 0); err != nil {
		return err
	}
	return l.file.Truncate(int64(len(id)))
}

// UseWorkspaceLock ties production stage starts to the held descriptor. The
// identifier is advisory and is ignored whenever the lock is not held.
func (s *SQLiteStore) UseWorkspaceLock(l *WorkspaceLock) error {
	if l == nil || l.file == nil || l.path != s.layout.WorkspaceLock {
		return fmt.Errorf("invalid workspace lock")
	}
	s.lock = l
	return nil
}

func activeRun(path string) (engine.RunID, error) {
	held, err := IsWorkspaceLocked(path)
	if err != nil || !held {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 129))
	if err != nil {
		return "", err
	}
	id := engine.RunID(data)
	if !validRunID(id) {
		return "", nil
	}
	return id, nil
}

func (l *WorkspaceLock) Release() error {
	if l == nil || l.file == nil {
		return nil
	}
	file := l.file
	l.file = nil
	unlockErr := syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	closeErr := file.Close()
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}

// IsWorkspaceLocked probes the advisory lock briefly and never leaves a
// descriptor held after returning.
func IsWorkspaceLocked(path string) (bool, error) {
	if err := validateLockParent(filepathDir(path)); err != nil {
		return false, err
	}
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	file, err := os.OpenFile(path, os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return false, err
	}
	defer file.Close()
	syscall.CloseOnExec(int(file.Fd()))
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EACCES) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	return false, nil
}

func validateLockParent(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect workspace lock directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm() != 0o700 || !ownedByCurrentUser(info) {
		return fmt.Errorf("workspace lock directory is unsafe")
	}
	return nil
}

func filepathDir(path string) string { return filepath.Dir(path) }
