package storage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Sergionius/diffmill/internal/engine"
)

const DefaultRetention = 7 * 24 * time.Hour

// PurgeFinished removes only terminal runs older than retention. The caller
// must hold the workspace lock; this method never follows symlinks.
func (s *SQLiteStore) PurgeFinished(ctx context.Context, now time.Time, retention time.Duration) error {
	if retention <= 0 {
		retention = DefaultRetention
	}
	cutoff := now.UTC().Add(-retention).Format("2006-01-02 15:04:05")
	rows, err := s.db.QueryContext(ctx, `SELECT s.run_id FROM stages s JOIN checkpoints c ON c.run_id=s.run_id AND c.invocation_id=s.invocation_id
        WHERE s.status='final' AND s.outcome='final' AND datetime(s.completed_at) < ?
        AND s.event_order=(SELECT MAX(event_order) FROM stages WHERE run_id=s.run_id)
        AND json_extract(c.checkpoint_json,'$.next_action')='none'
        AND NOT EXISTS(SELECT 1 FROM stages WHERE run_id=s.run_id AND status='started')`, cutoff)
	if err != nil {
		return fmt.Errorf("select expired runs: %w", err)
	}
	defer rows.Close()
	var ids []engine.RunID
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		if validRunID(engine.RunID(id)) {
			ids = append(ids, engine.RunID(id))
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		dir := filepath.Join(s.layout.Runs, string(id))
		if err := removePrivateTree(dir); err != nil {
			return err
		}
		if _, err := s.db.ExecContext(ctx, "DELETE FROM runs WHERE run_id = ?", string(id)); err != nil {
			return fmt.Errorf("delete expired run: %w", err)
		}
	}
	if err := purgeProcessorSources(s.layout.ProcessorSources); err != nil {
		return err
	}
	return nil
}

func purgeProcessorSources(root string) error {
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(root, entry.Name())
		if err := removePrivateTree(path); err != nil {
			return err
		}
	}
	return nil
}

// CleanupExpired is the descriptive alias used by composition code.
func (s *SQLiteStore) CleanupExpired(ctx context.Context, now time.Time) error {
	return s.PurgeFinished(ctx, now, DefaultRetention)
}

func removePrivateTree(root string) error {
	info, err := os.Lstat(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm() != 0o700 || !ownedByCurrentUser(info) {
		return fmt.Errorf("unsafe retention path")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(root, entry.Name())
		child, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if child.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink during retention")
		}
		if child.IsDir() {
			if err := removePrivateTree(path); err != nil {
				return err
			}
		} else if child.Mode().IsRegular() && child.Mode().Perm() == 0o600 {
			if err := os.Remove(path); err != nil {
				return err
			}
		} else {
			return fmt.Errorf("unsafe retention file")
		}
	}
	return os.Remove(root)
}
