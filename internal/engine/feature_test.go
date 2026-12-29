package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/domain"
)

type memoryWorkspace struct{ snapshots int }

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

func (f checkerStub) Check(ctx context.Context, req CheckRequest) (CheckResult, error) {
	return f(ctx, req)
}

type reviewerStub func(context.Context, ReviewRequest) (ReviewResult, error)

func (f reviewerStub) Review(ctx context.Context, req ReviewRequest) (ReviewResult, error) {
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
