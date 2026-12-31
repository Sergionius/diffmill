package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/Sergionius/diffmill/internal/engine"
	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("storage record not found")

// SQLiteStore is the durable Engine persistence adapter. Individual methods
// use short transactions; no transaction spans an external executor call.
type SQLiteStore struct {
	exportPlans  bool
	db           *sql.DB
	layout       Layout
	lock         *WorkspaceLock
	legacyCounts bool
	legacyM4     bool
	legacyV4     bool
	legacyV5     bool
}

func NewRunID() (engine.RunID, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate run id: %w", err)
	}
	return engine.RunID(hex.EncodeToString(raw[:])), nil
}

func OpenSQLite(ctx context.Context, layout Layout) (*SQLiteStore, error) {
	if err := validateDBLayout(layout); err != nil {
		return nil, err
	}
	if err := ensureDBFile(layout.StateDB); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", sqliteDSN(layout.StateDB, false))
	if err != nil {
		return nil, fmt.Errorf("open SQLite: %w", err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(8)
	store := &SQLiteStore{db: db, layout: layout}
	if err := store.configure(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := validateSQLiteSidecars(layout.StateDB); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

// OpenSQLiteReadOnly never creates a database, directory, or schema.
func OpenSQLiteReadOnly(ctx context.Context, layout Layout) (*SQLiteStore, error) {
	if err := validateDBLayout(layout); err != nil {
		return nil, err
	}
	info, err := os.Lstat(layout.StateDB)
	if err != nil {
		return nil, fmt.Errorf("inspect SQLite database: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || !ownedByCurrentUser(info) {
		return nil, fmt.Errorf("SQLite database has unsafe permissions or owner")
	}
	db, err := sql.Open("sqlite", sqliteDSN(layout.StateDB, true))
	if err != nil {
		return nil, fmt.Errorf("open SQLite read-only: %w", err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(8)
	store := &SQLiteStore{db: db, layout: layout}
	if err := store.check(ctx, true); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

func sqliteDSN(path string, readOnly bool) string {
	path = (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath()
	if readOnly {
		return "file:" + path + "?mode=ro&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	}
	return "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)"
}

func (s *SQLiteStore) configure(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, "PRAGMA foreign_keys = ON; PRAGMA busy_timeout = 5000; PRAGMA journal_mode = WAL; PRAGMA synchronous = FULL"); err != nil {
		return fmt.Errorf("configure SQLite: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("create SQLite schema: %w", err)
	}
	if err := initializeSchema(ctx, s.db); err != nil {
		return err
	}
	return s.check(ctx, false)
}

func (s *SQLiteStore) check(ctx context.Context, readOnly bool) error {
	if !readOnly {
		if err := ensureDBFile(s.layout.StateDB); err != nil {
			return err
		}
	}
	var version int
	if err := s.db.QueryRowContext(ctx, "SELECT version FROM schema_version LIMIT 1").Scan(&version); err != nil {
		return fmt.Errorf("validate SQLite schema: %w", err)
	}
	s.legacyCounts = readOnly && version == 2
	s.legacyM4 = readOnly && version >= 2 && version < 4
	s.legacyV4 = readOnly && version == 4
	s.legacyV5 = readOnly && version == 5
	if version != schemaVersion && !s.legacyCounts && !s.legacyM4 && !s.legacyV4 && !s.legacyV5 {
		return fmt.Errorf("unsupported SQLite schema version %d", version)
	}
	var integrity string
	if err := s.db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&integrity); err != nil || strings.ToLower(integrity) != "ok" {
		if err == nil {
			err = errors.New(integrity)
		}
		return fmt.Errorf("SQLite integrity check failed: %w", err)
	}
	return nil
}

func ensureDBFile(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		file, createErr := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if createErr != nil {
			return fmt.Errorf("create SQLite database: %w", createErr)
		}
		if closeErr := file.Close(); closeErr != nil {
			return closeErr
		}
		info, err = os.Lstat(path)
	}
	if err != nil {
		return fmt.Errorf("inspect SQLite database: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || !ownedByCurrentUser(info) {
		return fmt.Errorf("SQLite database has unsafe permissions or owner")
	}
	return nil
}

func validateDBLayout(layout Layout) error {
	if layout.StateDB == "" || layout.Dir == "" || filepath.Dir(layout.StateDB) != layout.Dir {
		return fmt.Errorf("invalid SQLite layout")
	}
	if err := validateDirectory(layout.Dir, 0o700, true); err != nil {
		return err
	}
	return validateSQLiteSidecars(layout.StateDB)
}

func (s *SQLiteStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func validateSQLiteSidecars(path string) error {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		candidate := path + suffix
		info, err := os.Lstat(candidate)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect SQLite service file: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || !ownedByCurrentUser(info) {
			return fmt.Errorf("SQLite service file has unsafe permissions or owner")
		}
	}
	return nil
}

func validRunID(id engine.RunID) bool {
	return id.Valid() && len(id) >= 16 && !strings.ContainsRune(string(id), filepath.Separator)
}
