package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

func TestElapsedSpaces(t *testing.T) {
	for d, want := range map[time.Duration]string{500 * time.Millisecond: "0.5s", 15 * time.Second: "15s", 80 * time.Second: "1m 20s", time.Hour: "1h 0m 0s", 3723 * time.Second: "1h 2m 3s"} {
		if got := elapsed(d); got != want {
			t.Errorf("elapsed(%v)=%q want %q", d, got, want)
		}
	}
}

func TestToolDetailsOnlyInTerminal(t *testing.T) {
	for _, tty := range []bool{false, true} {
		var out strings.Builder
		p := liveProgress{out: &out, tty: tty, verbose: true}
		for _, e := range []engine.Progress{
			{Tool: "grep", Pattern: "doctor", Path: "cmd"}, {Tool: "ls", Path: "internal"},
			{Tool: "bash", Command: "gofmt -w a.go && go test -count=1 ./..."},
			{Tool: "bash", Command: "curl -H 'Authorization: Bearer PRIVATE'"},
			{Tool: "bash", Command: "python -c 'print(\"PRIVATE\")'"},
			{Tool: "bash", Command: "git status; echo PRIVATE"},
			{Tool: "custom_search"},
		} {
			p.tool(e)
		}
		if strings.Contains(out.String(), "PRIVATE") {
			t.Fatal(out.String())
		}
		for _, want := range []string{`grep "doctor" cmd`, "ls internal", "gofmt -w a.go && go test -count=1 ./...", "custom_search"} {
			if strings.Contains(out.String(), want) != tty {
				t.Fatalf("tty=%t: %q", tty, out.String())
			}
		}
	}
}

func TestLiveStagedProgress(t *testing.T) {
	var out strings.Builder
	p := liveProgress{out: &out, cfg: engine.RunConfig{MaxFixes: 2}}
	p.event(engine.Progress{Status: engine.InvocationStarted, Stage: engine.StageFix, Attempt: 5, FixNumber: 1, TaskIndex: 1, TaskCount: 3})
	p.event(engine.Progress{Status: engine.InvocationConfirmed, MissingOutputs: 4})
	p.event(engine.Progress{Status: engine.InvocationStarted, Stage: engine.StageReview, Attempt: 7, TaskIndex: 3, TaskCount: 3})
	for _, want := range []string{"1/2", "task 2/3", "incomplete · missing tracked outputs: 4", "integration"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q: %s", want, out.String())
		}
	}
}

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
