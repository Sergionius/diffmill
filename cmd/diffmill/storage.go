package main

import (
	"context"
	"fmt"
	"time"

	gitadapter "github.com/Sergionius/diffmill/internal/adapters/git"
	"github.com/Sergionius/diffmill/internal/adapters/storage"
)

type productionStorage struct {
	layout storage.Layout
	lock   *storage.WorkspaceLock
	store  *storage.SQLiteStore
}

func openProductionStorage(ctx context.Context, workdir string) (*productionStorage, error) {
	root, err := (gitadapter.Workspace{}).Root(ctx, workdir)
	if err != nil {
		return nil, fmt.Errorf("determine repository root: %w", err)
	}
	layout, err := storage.PrepareRepository(ctx, root)
	if err != nil {
		return nil, err
	}
	lock, err := storage.AcquireWorkspaceLock(layout.WorkspaceLock)
	if err != nil {
		return nil, err
	}
	store, err := storage.OpenSQLite(ctx, layout)
	if err != nil {
		_ = lock.Release()
		return nil, err
	}
	if err := store.UseWorkspaceLock(lock); err != nil {
		_ = store.Close()
		_ = lock.Release()
		return nil, err
	}
	if err := store.CleanupExpired(ctx, time.Now()); err != nil {
		_ = store.Close()
		_ = lock.Release()
		return nil, err
	}
	return &productionStorage{layout: layout, lock: lock, store: store}, nil
}

func openHistoryStorage(ctx context.Context, workdir string) (*productionStorage, error) {
	root, err := (gitadapter.Workspace{}).Root(ctx, workdir)
	if err != nil {
		return nil, err
	}
	layout, err := storage.NewLayout(root)
	if err != nil {
		return nil, err
	}
	store, err := storage.OpenSQLiteReadOnly(ctx, layout)
	if err != nil {
		return nil, err
	}
	return &productionStorage{layout: layout, store: store}, nil
}

func (s *productionStorage) close() error {
	if s == nil {
		return nil
	}
	storeErr := s.store.Close()
	lockErr := s.lock.Release()
	if storeErr != nil {
		return storeErr
	}
	return lockErr
}
