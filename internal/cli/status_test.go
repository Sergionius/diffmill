package cli

import (
	"context"
	"errors"
	"github.com/Sergionius/diffmill/internal/engine"
	"strings"
	"testing"
)

type fakeHistory struct {
	runs    []engine.RunSummary
	details engine.RunDetails
	events  []engine.HistoryEvent
}

func (f fakeHistory) ListRuns(context.Context) ([]engine.RunSummary, error) { return f.runs, nil }
func (f fakeHistory) LoadRunDetails(context.Context, engine.RunID) (engine.RunDetails, error) {
	if f.details.RunID == "" {
		return engine.RunDetails{}, errors.New("not found")
	}
	return f.details, nil
}
func (f fakeHistory) Events(context.Context, engine.RunID, *engine.LogicalAttempt) ([]engine.HistoryEvent, error) {
	return f.events, nil
}

func TestStatusListsRecentRunsAndDetailedState(t *testing.T) {
	h := fakeHistory{runs: []engine.RunSummary{{RunID: "run-1", State: "running", CreatedAt: "now", Stage: engine.StageImplement, Attempt: 1, Active: true}}}
	var out strings.Builder
	if code := runStatus(context.Background(), Options{}, &out, Dependencies{History: h}); code != 0 || !strings.Contains(out.String(), "run-1") || !strings.Contains(out.String(), "active") {
		t.Fatalf("code=%d output=%q", code, out.String())
	}
	h.details = engine.RunDetails{RunID: "run-1", Config: engine.RunConfig{Planner: "pi", Developer: "codex", Reviewer: "claude", MaxFixes: 2}, Baseline: engine.Baseline{Head: "abc"}, History: []engine.StageHistoryEntry{{Kind: engine.StageImplement, Attempt: 1, Status: engine.InvocationStarted}}, Active: true}
	out.Reset()
	if code := runStatus(context.Background(), Options{RunID: "run-1"}, &out, Dependencies{History: h}); code != 0 || !strings.Contains(out.String(), "explicit continuation") {
		t.Fatalf("code=%d output=%q", code, out.String())
	}
}
