package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/domain"
)

type memoryWorkspace struct{ snapshots int }

type stableWorkspace struct{}

func (stableWorkspace) Baseline(context.Context, string) (Baseline, error) {
	return Baseline{Head: "head", Branch: "main", Index: "tree"}, nil
}
func (stableWorkspace) Verify(context.Context, string, Baseline) error { return nil }
func (stableWorkspace) Snapshot(context.Context, string, Baseline) (Snapshot, error) {
	return Snapshot{ID: "tree"}, nil
}
func (stableWorkspace) Diff(context.Context, string, Baseline) (string, error) {
	return "diff from baseline", nil
}
func (stableWorkspace) Unchanged(context.Context, string, Baseline) (bool, error) { return false, nil }

func (w *memoryWorkspace) Baseline(context.Context, string) (Baseline, error) {
	return Baseline{Head: "head", Branch: "main", Index: "tree"}, nil
}
func (w *memoryWorkspace) Verify(context.Context, string, Baseline) error { return nil }
func (w *memoryWorkspace) Snapshot(context.Context, string, Baseline) (Snapshot, error) {
	w.snapshots++
	switch {
	case w.snapshots <= 2:
		return Snapshot{ID: "tree"}, nil
	case w.snapshots <= 5:
		return Snapshot{ID: "snapshot-1"}, nil
	case w.snapshots <= 9:
		return Snapshot{ID: "snapshot-2"}, nil
	default:
		return Snapshot{ID: "snapshot-3"}, nil
	}
}
func (w *memoryWorkspace) Diff(context.Context, string, Baseline) (string, error) {
	return "diff from baseline", nil
}
func (w *memoryWorkspace) Unchanged(context.Context, string, Baseline) (bool, error) {
	return false, nil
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
			got = append(got, req)
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			return CheckResult{ExitCode: 1, Argv: []string{"go", "test"}, Diagnostics: "failure"}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: &memoryWorkspace{},
	})
	if result.State != domain.Rejected || len(got) != 2 {
		t.Fatalf("result=%+v development calls=%d", result, len(got))
	}
	if got[0].Task != "task" || got[0].Plan != "plan" || got[1].Task != "task" || got[1].Plan != "plan" {
		t.Fatalf("development context was not repeated: %+v", got)
	}
}

func TestRunPassesBoundedCheckContextWithoutStaleReviewFindings(t *testing.T) {
	var development []DeveloperRequest
	checkCalls := 0
	long := strings.Repeat("x", maxDiagnosticsBytes+10)
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(2)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(_ context.Context, req DeveloperRequest) (DeveloperResult, error) {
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
		Workspace: &memoryWorkspace{},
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
	developerCalls := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			developerCalls++
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) { return CheckResult{ExitCode: 0}, nil }),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"approve","findings":["unexpected"]}`}, nil
		}),
		Workspace: &memoryWorkspace{},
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
	developers := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(0)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			developers++
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			return CheckResult{ExitCode: 1, Diagnostics: "failure"}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			t.Fatal("review called")
			return ReviewResult{}, nil
		}),
		Workspace: &memoryWorkspace{},
	})
	if result.State != domain.Rejected || developers != 1 {
		t.Fatalf("result=%+v developers=%d", result, developers)
	}
}

func TestRunTechnicalCheckErrorDoesNotConsumeFix(t *testing.T) {
	developers := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			developers++
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			return CheckResult{}, errors.New("cannot start")
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			t.Fatal("review called")
			return ReviewResult{}, nil
		}),
		Workspace: &memoryWorkspace{},
	})
	if result.State != domain.Failed || developers != 1 {
		t.Fatalf("result=%+v developers=%d", result, developers)
	}
}

func TestRunAllowsSkippedChecksButReturnsUnverified(t *testing.T) {
	var reviewed ReviewRequest
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner:   plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) { return DeveloperResult{}, nil }),
		Checker:   batchCheckerStub(func(context.Context, CheckRequest) ([]CheckResult, error) { return nil, nil }),
		Reviewer: reviewerStub(func(_ context.Context, req ReviewRequest) (ReviewResult, error) {
			reviewed = req
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: stableWorkspace{},
	})
	if result.State != domain.Unverified || len(reviewed.Checks) != 1 || !reviewed.Checks[0].Skipped {
		t.Fatalf("result=%+v review=%+v", result, reviewed)
	}
}

func TestRunChecksAllCommandsAndStopsReviewAfterFailure(t *testing.T) {
	checks := 0
	developers := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(1)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			developers++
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
		Workspace: &memoryWorkspace{},
	})
	if result.State != domain.Rejected || checks != 2 || developers != 2 {
		t.Fatalf("result=%+v checks=%d developers=%d", result, checks, developers)
	}
	if len(result.History) < 3 || result.History[2].Check.Stdout != "out" || result.History[3].Check.Stderr != "err" {
		t.Fatalf("check history=%+v", result.History)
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
		Workspace: stableWorkspace{},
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
		Workspace: stableWorkspace{},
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
