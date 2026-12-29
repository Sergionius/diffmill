package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/domain"
)

// memoryWorkspace models a working copy whose content only changes when a
// development attempt writes it. The initial state matches the baseline so
// pre-plan stability checks pass until the first write. Snapshot identifiers
// derive from the current content state, never from call counts.
type memoryWorkspace struct{ state string }

func (w *memoryWorkspace) write(state string) { w.state = state }

func (w *memoryWorkspace) Baseline(context.Context, string) (Baseline, error) {
	return Baseline{Head: "head", Branch: "main", Index: "tree"}, nil
}
func (w *memoryWorkspace) Verify(context.Context, string, Baseline) error { return nil }
func (w *memoryWorkspace) Snapshot(context.Context, string, Baseline) (Snapshot, error) {
	if w.state == "" {
		return Snapshot{ID: "tree"}, nil
	}
	return Snapshot{ID: "tree-" + w.state}, nil
}
func (w *memoryWorkspace) Diff(context.Context, string, Baseline, Snapshot) (Comparison, error) {
	return Comparison{Diff: "diff from baseline"}, nil
}

type plannerStub func(context.Context, PlanRequest) (PlanResult, error)

func (f plannerStub) Plan(ctx context.Context, req PlanRequest) (PlanResult, error) {
	return f(ctx, req)
}

type developerStub func(context.Context, DeveloperRequest) (DeveloperResult, error)

func (f developerStub) Develop(ctx context.Context, req DeveloperRequest) (DeveloperResult, error) {
	return f(ctx, req)
}

type checkerStub func(context.Context, CheckRequest) (CheckResult, error)

func (f checkerStub) Check(ctx context.Context, req CheckRequest) ([]CheckResult, error) {
	result, err := f(ctx, req)
	if err != nil {
		return nil, err
	}
	return []CheckResult{result}, nil
}

type reviewerStub func(context.Context, ReviewRequest) (ReviewResult, error)

func (f reviewerStub) Review(ctx context.Context, req ReviewRequest) (ReviewResult, error) {
	return f(ctx, req)
}

type batchCheckerStub func(context.Context, CheckRequest) ([]CheckResult, error)

func (f batchCheckerStub) Check(ctx context.Context, req CheckRequest) ([]CheckResult, error) {
	return f(ctx, req)
}

func TestRunTrimsPlanAndPassesTaskAndPlanToEveryDevelopment(t *testing.T) {
	ctx := context.WithValue(context.Background(), struct{}{}, "marker")
	workspace := &memoryWorkspace{}
	var got []DeveloperRequest
	result := Run(ctx, RunRequest{Context: ctx, Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(1)}, Dependencies{
		Planner: plannerStub(func(gotCtx context.Context, req PlanRequest) (PlanResult, error) {
			if gotCtx.Value(struct{}{}) != "marker" {
				t.Fatal("context was not passed to planner")
			}
			return PlanResult{Plan: "  plan  "}, nil
		}),
		Developer: developerStub(func(gotCtx context.Context, req DeveloperRequest) (DeveloperResult, error) {
			if gotCtx.Value(struct{}{}) != "marker" {
				t.Fatal("context was not passed to developer")
			}
			workspace.write(fmt.Sprintf("v%d", len(got)+1))
			got = append(got, req)
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			return CheckResult{ExitCode: 1, Argv: []string{"go", "test"}, Diagnostics: "failure"}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Rejected || len(got) != 2 {
		t.Fatalf("result=%+v development calls=%d", result, len(got))
	}
	if got[0].Task != "task" || got[0].Plan != "plan" || got[1].Task != "task" || got[1].Plan != "plan" {
		t.Fatalf("development context was not repeated: %+v", got)
	}
}

func TestRunPassesBoundedCheckContextWithoutStaleReviewFindings(t *testing.T) {
	workspace := &memoryWorkspace{}
	var development []DeveloperRequest
	checkCalls := 0
	long := strings.Repeat("x", maxDiagnosticsBytes+10)
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(2)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(_ context.Context, req DeveloperRequest) (DeveloperResult, error) {
			workspace.write(fmt.Sprintf("v%d", len(development)+1))
			development = append(development, req)
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			checkCalls++
			if checkCalls == 1 {
				return CheckResult{Argv: []string{"go", "test", "./..."}, ExitCode: 1, Diagnostics: long}, nil
			}
			return CheckResult{Argv: []string{"go", "test", "./..."}, ExitCode: 0}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"request-changes","findings":["new finding"]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Rejected || len(development) != 3 {
		t.Fatalf("result=%+v development=%d", result, len(development))
	}
	failure := development[1]
	if failure.FixContext == nil || failure.FixContext.Check == nil || len(failure.FixContext.Check.Diagnostics) != maxDiagnosticsBytes {
		t.Fatalf("bounded check context missing: %+v", failure.FixContext)
	}
	if strings.Join(failure.FixContext.Check.Argv, " ") != "go test ./..." || failure.FixContext.Check.ExitCode != 1 {
		t.Fatalf("check context incomplete: %+v", failure.FixContext.Check)
	}
	if development[2].FixContext == nil || strings.Join(development[2].FixContext.Findings, "\n") != "new finding" || development[2].FixContext.Check != nil {
		t.Fatalf("stale check context leaked into review fix: %+v", development[2].FixContext)
	}
	if strings.Contains(development[2].Reason, long) || development[2].Reason != "new finding" {
		t.Fatalf("stale reason leaked: %q", development[2].Reason)
	}
}

func TestRunStopsOnInvalidReviewWithoutFix(t *testing.T) {
	workspace := &memoryWorkspace{}
	developerCalls := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			developerCalls++
			workspace.write("v1")
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) { return CheckResult{ExitCode: 0}, nil }),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"approve","findings":["unexpected"]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Failed || developerCalls != 1 {
		t.Fatalf("result=%+v calls=%d", result, developerCalls)
	}
}

func TestRunRejectsTerminalDeveloperErrorBeforeAnyPayload(t *testing.T) {
	developerCalls := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			developerCalls++
			return DeveloperResult{}, errors.New(`terminal adapter error: {"verdict":"approve","findings":[]}`)
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			return CheckResult{}, errors.New("not called")
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{}, errors.New("not called")
		}),
		Workspace: &memoryWorkspace{},
	})
	if result.State != domain.Failed || developerCalls != 1 {
		t.Fatalf("result=%+v calls=%d", result, developerCalls)
	}
}

func TestRunValidatesBeforeCallingAnyExecutor(t *testing.T) {
	called := false
	result := Run(context.Background(), RunRequest{Task: " ", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { called = true; return PlanResult{}, nil }),
	})
	if result.State != domain.Failed || called {
		t.Fatalf("result=%+v plannerCalled=%v", result, called)
	}
}

func TestRunZeroLimitDoesNotFix(t *testing.T) {
	workspace := &memoryWorkspace{}
	developers := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(0)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			developers++
			workspace.write("v1")
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			return CheckResult{ExitCode: 1, Diagnostics: "failure"}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			t.Fatal("review called")
			return ReviewResult{}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Rejected || developers != 1 {
		t.Fatalf("result=%+v developers=%d", result, developers)
	}
}

func TestRunTechnicalCheckErrorDoesNotConsumeFix(t *testing.T) {
	workspace := &memoryWorkspace{}
	developers := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			developers++
			workspace.write("v1")
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			return CheckResult{}, errors.New("cannot start")
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			t.Fatal("review called")
			return ReviewResult{}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Failed || developers != 1 {
		t.Fatalf("result=%+v developers=%d", result, developers)
	}
}

func TestRunAllowsSkippedChecksButReturnsUnverified(t *testing.T) {
	workspace := &memoryWorkspace{}
	var reviewed ReviewRequest
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			workspace.write("v1")
			return DeveloperResult{}, nil
		}),
		Checker: batchCheckerStub(func(context.Context, CheckRequest) ([]CheckResult, error) { return nil, nil }),
		Reviewer: reviewerStub(func(_ context.Context, req ReviewRequest) (ReviewResult, error) {
			reviewed = req
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Unverified || len(reviewed.Checks) != 1 || !reviewed.Checks[0].Skipped {
		t.Fatalf("result=%+v review=%+v", result, reviewed)
	}
}

func TestRunChecksAllCommandsAndStopsReviewAfterFailure(t *testing.T) {
	workspace := &memoryWorkspace{}
	checks := 0
	developers := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(1)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			developers++
			workspace.write(fmt.Sprintf("v%d", developers))
			return DeveloperResult{}, nil
		}),
		Checker: batchCheckerStub(func(context.Context, CheckRequest) ([]CheckResult, error) {
			checks++
			return []CheckResult{{Argv: []string{"one"}, ExitCode: 0, Stdout: "out"}, {Argv: []string{"two"}, ExitCode: 1, Stderr: "err"}}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			t.Fatal("review called")
			return ReviewResult{}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Rejected || checks != 2 || developers != 2 {
		t.Fatalf("result=%+v checks=%d developers=%d", result, checks, developers)
	}
	if len(result.History) < 3 || result.History[2].Check.Stdout != "out" || result.History[3].Check.Stderr != "err" {
		t.Fatalf("check history=%+v", result.History)
	}
	// Check results are linked to the expected snapshot of their attempt.
	if result.History[2].Snapshot != "tree-v1" || result.History[4].Stage != "fix" || result.History[5].Snapshot != "tree-v2" {
		t.Fatalf("snapshot linkage=%+v", result.History)
	}
}

func TestRunCancellationAndTimeoutAreTerminal(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	result := Run(cancelled, RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner:   plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { called = true; return PlanResult{}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) { return DeveloperResult{}, nil }),
		Checker:   checkerStub(func(context.Context, CheckRequest) (CheckResult, error) { return CheckResult{}, nil }),
		Reviewer:  reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) { return ReviewResult{}, nil }),
		Workspace: &memoryWorkspace{},
	})
	if result.State != domain.Interrupted || called {
		t.Fatalf("cancelled result=%+v plannerCalled=%v", result, called)
	}
	deadline, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	result = Run(deadline, RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner:   plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) { return DeveloperResult{}, nil }),
		Checker:   checkerStub(func(context.Context, CheckRequest) (CheckResult, error) { return CheckResult{}, nil }),
		Reviewer:  reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) { return ReviewResult{}, nil }),
		Workspace: &memoryWorkspace{},
	})
	if result.State != domain.Failed {
		t.Fatalf("deadline result=%+v", result)
	}
}

func TestRunRejectsEmptyTrimmedPlan(t *testing.T) {
	called := false
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: " \n\t"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			called = true
			return DeveloperResult{}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{}, errors.New("not called")
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			return CheckResult{}, errors.New("not called")
		}),
		Workspace: &memoryWorkspace{},
	})
	if result.State != domain.Failed || called {
		t.Fatalf("result=%+v developerCalled=%v", result, called)
	}
}

// statefulWorkspace models a working copy whose state is captured into
// immutable snapshots. It records the call order so the test can prove that
// the engine captures the snapshot before requesting the diff and that the
// diff is derived from the captured snapshot only.
type statefulWorkspace struct {
	calls   []string
	content string
}

func (w *statefulWorkspace) Baseline(context.Context, string) (Baseline, error) {
	return Baseline{Head: "head", Branch: "main", Index: "tree-clean"}, nil
}
func (w *statefulWorkspace) Verify(context.Context, string, Baseline) error { return nil }
func (w *statefulWorkspace) Snapshot(context.Context, string, Baseline) (Snapshot, error) {
	w.calls = append(w.calls, "snapshot:"+w.content)
	return Snapshot{ID: "tree-" + w.content}, nil
}
func (w *statefulWorkspace) Diff(_ context.Context, _ string, b Baseline, s Snapshot) (Comparison, error) {
	w.calls = append(w.calls, "diff:"+s.ID)
	// Identical recorded trees produce no diff, like the real adapter.
	if s.ID == b.Index {
		return Comparison{}, nil
	}
	// The text deliberately contains markers that the removed diffPaths
	// parser would misinterpret; the engine must not derive paths from it.
	text := "diff --git a/decoy b/decoy b/trap\n" + s.ID
	return Comparison{Diff: text, ChangedPaths: []string{"actual/from/snapshot.txt"}}, nil
}

func TestRunCapturesSnapshotOnceAndDerivesDiffFromIt(t *testing.T) {
	workspace := &statefulWorkspace{content: "clean"}
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(_ context.Context, _ DeveloperRequest) (DeveloperResult, error) {
			workspace.content = "v1"
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) { return CheckResult{ExitCode: 0}, nil }),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Accepted {
		t.Fatalf("result=%+v", result)
	}
	// The attempt snapshot is captured before the diff and the diff is
	// requested for exactly that captured snapshot.
	if len(workspace.calls) < 5 || workspace.calls[2] != "snapshot:v1" || workspace.calls[3] != "diff:tree-v1" {
		t.Fatalf("workspace calls=%v", workspace.calls)
	}
	if result.Diff != "diff --git a/decoy b/decoy b/trap\ntree-v1" {
		t.Fatalf("diff=%q", result.Diff)
	}
	// Changed paths come from the typed comparison value, not from parsing
	// the diff text with its decoy path markers.
	if strings.Join(result.ChangedPaths, ",") != "actual/from/snapshot.txt" {
		t.Fatalf("changed paths=%v", result.ChangedPaths)
	}
}

func TestRunRejectsAttemptWithoutChanges(t *testing.T) {
	workspace := &statefulWorkspace{content: "clean"}
	reviewerCalled := false
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner:   plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) { return DeveloperResult{}, nil }),
		Checker:   checkerStub(func(context.Context, CheckRequest) (CheckResult, error) { return CheckResult{ExitCode: 0}, nil }),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			reviewerCalled = true
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Rejected || result.Reason != "no changes" || reviewerCalled {
		t.Fatalf("result=%+v reviewerCalled=%v", result, reviewerCalled)
	}
}

// substitutedWorkspace replaces the working copy content between fixing the
// attempt snapshot and starting the check stage.
type substitutedWorkspace struct{ statefulWorkspace }

func (w *substitutedWorkspace) Diff(ctx context.Context, dir string, b Baseline, s Snapshot) (Comparison, error) {
	w.content = "tampered"
	return w.statefulWorkspace.Diff(ctx, dir, b, s)
}

func TestRunDetectsWorkspaceSubstitutionBetweenSnapshotAndCheck(t *testing.T) {
	workspace := &substitutedWorkspace{statefulWorkspace{content: "clean"}}
	checkerCalled := false
	reviewerCalled := false
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			workspace.content = "v1"
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			checkerCalled = true
			return CheckResult{ExitCode: 0}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			reviewerCalled = true
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	// The substitution is a technical integrity violation: failed, and no
	// check, review or acceptance may happen on top of it.
	if result.State != domain.Failed || checkerCalled || reviewerCalled {
		t.Fatalf("result=%+v checker=%v reviewer=%v", result, checkerCalled, reviewerCalled)
	}
	if !strings.HasPrefix(result.Reason, "workspace changed") {
		t.Fatalf("reason=%q", result.Reason)
	}
}

func TestRunDetectsChangeDuringCheck(t *testing.T) {
	workspace := &statefulWorkspace{content: "clean"}
	reviewerCalled := false
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			workspace.content = "v1"
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			workspace.content = "mutated" // the file changes while the check runs
			return CheckResult{ExitCode: 0}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			reviewerCalled = true
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Failed || reviewerCalled {
		t.Fatalf("result=%+v reviewer=%v", result, reviewerCalled)
	}
	if !strings.HasPrefix(result.Reason, "workspace changed") {
		t.Fatalf("reason=%q", result.Reason)
	}
}

func TestRunRefusesApprovalWhenSnapshotChangedBeforeResult(t *testing.T) {
	workspace := &statefulWorkspace{content: "clean"}
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			workspace.content = "v1"
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) { return CheckResult{ExitCode: 0}, nil }),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			// The reviewer changes the working copy and still approves.
			workspace.content = "approved-state-gone"
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	// The approval must never turn into accepted or unverified.
	if result.State != domain.Failed || result.Review != nil {
		t.Fatalf("result=%+v", result)
	}
	if !strings.HasPrefix(result.Reason, "workspace changed") {
		t.Fatalf("reason=%q", result.Reason)
	}
	// The recorded review stays linked to the expected snapshot of its
	// attempt, against which the approval was invalidated.
	var reviewRecord *StageRecord
	for i := range result.History {
		if result.History[i].Stage == "review" {
			reviewRecord = &result.History[i]
		}
	}
	if reviewRecord == nil || reviewRecord.Snapshot != "tree-v1" {
		t.Fatalf("review record=%+v", reviewRecord)
	}
}
