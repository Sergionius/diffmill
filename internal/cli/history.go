package cli

import (
	"context"
	"errors"
	"github.com/Sergionius/diffmill/internal/engine"
)

var ErrNoHistory = errors.New("no history")

type EmptyHistory struct{}

func (EmptyHistory) ListRuns(context.Context) ([]engine.RunSummary, error) { return nil, nil }
func (EmptyHistory) LoadRunDetails(context.Context, engine.RunID) (engine.RunDetails, error) {
	return engine.RunDetails{}, ErrNoHistory
}
func (EmptyHistory) Events(context.Context, engine.RunID, *engine.LogicalAttempt) ([]engine.HistoryEvent, error) {
	return nil, ErrNoHistory
}
