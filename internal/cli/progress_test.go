package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

func TestLiveReviewFixAndEvidence(t *testing.T) {
	var out strings.Builder
	p := liveProgress{out: &out, tty: true, cfg: engine.RunConfig{DeveloperModel: "test/luna", DeveloperEffort: "medium", MaxFixes: 2}, checks: []engine.CheckSpec{{Argv: []string{"make", "check"}}}}
	for _, e := range []engine.Progress{
		{Stage: engine.StageReview, Status: engine.InvocationStarted, Attempt: 1},
		{Status: engine.InvocationConfirmed, Verdict: domain.RequestChanges, Findings: []string{"add tests", "token=PRIVATE"}},
		{Stage: engine.StageFix, Status: engine.InvocationStarted, Attempt: 2},
		{Tool: "edit", Path: "cmd/main.go"}, {Message: "Working\n\x1b[31m"},
		{Status: engine.InvocationConfirmed},
		{Stage: engine.StageCheck, Status: engine.InvocationStarted, CheckNumber: 1, Attempt: 2},
		{Status: engine.InvocationConfirmed, Comparison: "baseline_only", ExitCode: 1},
	} {
		p.event(e)
	}
	for _, want := range []string{"requested changes", "add tests", "[redacted]", "Fix 1/2 · test/luna · medium", "Editing cmd/main.go", "Check 1/1 · make check", "baseline_only"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q: %q", want, out.String())
		}
	}
	if strings.Contains(out.String(), "PRIVATE") || strings.Contains(out.String(), "\x1b[31m") || strings.Contains(out.String(), "passed") {
		t.Fatal(out.String())
	}
}

func TestLiveDisplayFlags(t *testing.T) {
	for _, args := range [][]string{{"run", "feature", "x", "--quiet", "--verbose"}, {"resume", "run-1", "--quiet", "--json"}, {"logs", "run-1", "--follow", "--json"}, {"logs", "run-1", "--follow", "--follow"}} {
		if _, err := ParseOptions(args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	if o, err := ParseOptions([]string{"resume", "run-1", "--verbose"}); err != nil || !o.Verbose {
		t.Fatal(o, err)
	}
	if o, err := ParseOptions([]string{"run", "feature", "x", "--quiet"}); err != nil || !o.Quiet {
		t.Fatal(o, err)
	}
}

type followingHistory struct {
	fakeHistory
	reads int
}

func (h *followingHistory) LoadRunDetails(context.Context, engine.RunID) (engine.RunDetails, error) {
	h.reads++
	return engine.RunDetails{Active: h.reads == 1, Checkpoint: engine.Checkpoint{FinalState: domain.Accepted}}, nil
}
func (h *followingHistory) Events(context.Context, engine.RunID, *engine.LogicalAttempt) ([]engine.HistoryEvent, error) {
	return h.events[:h.reads+1], nil
}
func TestFollowAppliesTailOnceAndDrainsAfterUnlock(t *testing.T) {
	h := &followingHistory{fakeHistory: fakeHistory{events: []engine.HistoryEvent{{ID: 1, Stage: engine.StagePlan}, {ID: 2, Stage: engine.StageImplement}, {ID: 3, Stage: engine.StageReview, Verdict: "approve", Message: "PRIVATE"}}}}
	var out strings.Builder
	code := Run(t.Context(), []string{"logs", "run-1", "--follow", "--tail", "1"}, ".", "dev", &out, &out, Dependencies{History: h})
	if code != 0 || strings.Count(out.String(), "Developer") != 1 || !strings.Contains(out.String(), "verdict=approve") || !strings.Contains(out.String(), "state: accepted") || strings.Contains(out.String(), "Planner") || strings.Contains(out.String(), "PRIVATE") {
		t.Fatal(code, out.String())
	}
}
