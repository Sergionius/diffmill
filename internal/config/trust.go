package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const TrustVersion = 1

var (
	ErrTrustNotFound = errors.New("project configuration is not trusted")
	ErrTrustUnsafe   = errors.New("trust record is unsafe")
	ErrTrustMismatch = errors.New("project configuration trust does not match")
)

type TrustRecord struct {
	Version    int    `json:"version"`
	Root       string `json:"root"`
	SHA256     string `json:"sha256"`
	SourceTree string `json:"source_tree,omitempty"`
}

// TrustStore keeps approval records outside the repository. The record name is
// derived from the canonical root, so a repository path can never become a
// relative path or escape the private trust directory.
type TrustStore struct {
	Dir string
}

func NewTrustStore(dir string) TrustStore { return TrustStore{Dir: dir} }

func rootKey(root string) string {
	sum := sha256.Sum256([]byte(root))
	return hex.EncodeToString(sum[:])
}

func (s TrustStore) Path(root string) string {
	if canonical, err := CanonicalRoot(root); err == nil {
		root = canonical
	}
	return filepath.Join(s.Dir, rootKey(root)+".json")
}

func (s TrustStore) Trusted(root, hash string) (bool, error) {
	return s.trusted(root, hash, "")
}

func (s TrustStore) TrustedWithSourceTree(root, hash, sourceTree string) (bool, error) {
	return s.trusted(root, hash, sourceTree)
}

func (s TrustStore) trusted(root, hash, sourceTree string) (bool, error) {
	canonical, err := CanonicalRoot(root)
	if err != nil {
		return false, err
	}
	if hash == "" {
		return false, ErrTrustMismatch
	}
	data, err := s.read(canonical)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, ErrTrustNotFound
		}
		return false, err
	}
	if data.Version != TrustVersion || data.Root != canonical || data.SHA256 != hash || data.SourceTree != sourceTree {
		return false, ErrTrustMismatch
	}
	return true, nil
}

func (s TrustStore) Save(root, hash string) error {
	return s.save(root, hash, "")
}

func (s TrustStore) SaveWithSourceTree(root, hash, sourceTree string) error {
	return s.save(root, hash, sourceTree)
}

func (s TrustStore) save(root, hash, sourceTree string) error {
	canonical, err := CanonicalRoot(root)
	if err != nil {
		return err
	}
	if !isHash(hash) {
		return fmt.Errorf("invalid configuration hash")
	}
	if err := s.ensureDir(); err != nil {
		return err
	}
	record := TrustRecord{Version: TrustVersion, Root: canonical, SHA256: hash, SourceTree: sourceTree}
	data, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode trust record: %w", err)
	}
	data = append(data, '\n')
	path := s.Path(canonical)
	f, err := os.CreateTemp(s.Dir, ".trust-*.tmp")
	if err != nil {
		return fmt.Errorf("create trust record: %w", err)
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return fmt.Errorf("secure trust record: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("write trust record: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync trust record: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close trust record: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace trust record: %w", err)
	}
	return nil
}

func (s TrustStore) ensureDir() error {
	if s.Dir == "" {
		return fmt.Errorf("trust directory is empty")
	}
	if info, err := os.Lstat(s.Dir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("%w: trust directory", ErrTrustUnsafe)
		}
		if info.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("%w: trust directory permissions", ErrTrustUnsafe)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(s.Dir, 0o700); err != nil {
			return fmt.Errorf("create trust directory: %w", err)
		}
		info, err := os.Stat(s.Dir)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("%w: trust directory", ErrTrustUnsafe)
		}
	} else {
		return fmt.Errorf("inspect trust directory: %w", err)
	}
	return nil
}

func (s TrustStore) read(root string) (TrustRecord, error) {
	if err := s.checkDir(); err != nil {
		return TrustRecord{}, err
	}
	path := s.Path(root)
	info, err := os.Lstat(path)
	if err != nil {
		return TrustRecord{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 {
		return TrustRecord{}, ErrTrustUnsafe
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return TrustRecord{}, err
	}
	var record TrustRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return TrustRecord{}, fmt.Errorf("%w: malformed record", ErrTrustUnsafe)
	}
	return record, nil
}

func (s TrustStore) checkDir() error {
	info, err := os.Lstat(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return fs.ErrNotExist
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm()&0o022 != 0 {
		return ErrTrustUnsafe
	}
	return nil
}

func isHash(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
