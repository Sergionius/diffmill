package engine

import (
	"context"
	"slices"
	"testing"

	"github.com/Sergionius/diffmill/internal/domain"
)

// Model a concurrent edit immediately after the workspace returned the
// recorded tree. The next consumer must not silently adopt the new tree.
type boundaryWorkspace struct {
	memoryWorkspace
	afterCapture func()
}

func (w *boundaryWorkspace) Snapshot(ctx context.Context, dir string, b Baseline) (Snapshot, error) {
	snapshot, err := w.memoryWorkspace.Snapshot(ctx, dir, b)
	if action := w.afterCapture; action != nil {
		w.afterCapture = nil
		action()
	}
	return snapshot, err
}

func TestRunRejectsEditsAtHandoffs(t *testing.T) {
	for _, tc := range []struct {
		boundary string
		want     []string
	}{
		{"before review", []string{"implement", "check"}},
		{"before fix", []string{"implement", "check", "review"}},
		{"after fix capture", []string{"implement", "check", "review", "fix"}},
		{"final gate", []string{"implement", "check", "review"}},
	} {
		t.Run(tc.boundary, func(t *testing.T) {
			w := &boundaryWorkspace{}
			arm := func(boundary string) {
				if tc.boundary == boundary {
					w.afterCapture = func() { w.write("external") }
				}
			}
			var calls []string
			deps := depsDeps(w)
			deps.Developer = developerStub(func(_ context.Context, req DeveloperRequest) (DeveloperResult, error) {
				calls = append(calls, string(req.Phase))
				w.write(string(req.Phase))
				if req.Phase == Fix {
					arm("after fix capture")
				}
				return DeveloperResult{}, nil
			})
			deps.Checks = []CheckSpec{{Argv: []string{"check"}}}
			deps.Checker = checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
				calls = append(calls, "check")
				arm("before review")
				return CheckResult{}, nil
			})
			deps.Reviewer = reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
				calls = append(calls, "review")
				if tc.boundary == "final gate" {
					arm("final gate")
					return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
				}
				arm("before fix")
				return ReviewResult{Raw: `{"verdict":"request-changes","findings":["fix"]}`}, nil
			})
			r := Run(context.Background(), RunRequest{Task: "task", Workdir: "work"}, deps)
			if r.State != domain.Failed || w.state != "external" || !slices.Equal(calls, tc.want) {
				t.Fatalf("state=%s calls=%v result=%+v", w.state, calls, r)
			}
			if tc.boundary == "final gate" {
				last := r.History[len(r.History)-1]
				if !last.Failed || last.Review != nil || r.Review != nil {
					t.Fatalf("stale approval retained: %+v", r)
				}
			}
		})
	}
}

func TestCancellationPrecedesInvalidPayload(t *testing.T) {
	for _, at := range []string{"plan", "check", "after plan snapshot"} {
		t.Run(at, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			w := &boundaryWorkspace{}
			deps := depsDeps(w)
			deps.Planner = plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
				switch at {
				case "plan":
					cancel()
					return PlanResult{}, nil
				case "after plan snapshot":
					w.afterCapture = cancel
				}
				return PlanResult{Plan: "plan"}, nil
			})
			deps.Developer = developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
				if at != "check" {
					t.Fatal("developer ran after cancellation")
				}
				w.write("written")
				return DeveloperResult{}, nil
			})
			deps.Checks = []CheckSpec{{Argv: []string{"check"}}}
			deps.Checker = checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
				cancel()
				return CheckResult{Skipped: true}, nil
			})
			r := Run(ctx, RunRequest{Task: "task", Workdir: "work"}, deps)
			if r.State != domain.Interrupted || !r.History[len(r.History)-1].Failed {
				t.Fatalf("cancellation lost: %+v", r)
			}
		})
	}
}

func TestInvalidReviewRecordsFailureAndKnownPaths(t *testing.T) {
	w := newGatedWorkspace()
	deps := depsDeps(w)
	deps.Reviewer = reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
		return ReviewResult{Raw: "{"}, nil
	})
	r := Run(context.Background(), RunRequest{Task: "task", Workdir: "work"}, deps)
	last := r.History[len(r.History)-1]
	if r.State != domain.Failed || last.Stage != "review" || !last.Failed || !slices.Equal(r.ChangedPaths, []string{"feature.txt"}) {
		t.Fatalf("missing failure evidence: %+v", r)
	}
}
