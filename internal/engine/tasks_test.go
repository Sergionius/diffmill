package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/domain"
)

const stagedPlan = `{"plan":"ship both","outputs":[{"path":"a","kind":"tracked"},{"path":"b","kind":"tracked"},{"path":"notes","kind":"local"}],"tasks":[{"goal":"first","acceptance":["wired"],"outputs":["a"]},{"goal":"second","acceptance":["visible"],"outputs":["b"]}]}`

func TestDecodeStagedPlan(t *testing.T) {
	if _, err := DecodePlanResult(stagedPlan); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`"a"`, `"notes"`, `"other"`, `"b","b"`, ``} {
		if _, err := DecodePlanResult(strings.Replace(stagedPlan, `["b"]`, `[`+bad+`]`, 1)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	for _, bad := range []string{`"goal":""`, `"goal":"second","goal":"third"`, `"unexpected":"second"`} {
		if _, err := DecodePlanResult(strings.Replace(stagedPlan, `"goal":"second"`, bad, 1)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

type taskWorkspace struct{ memoryWorkspace }

func (w *taskWorkspace) Diff(_ context.Context, _ string, _ Baseline, s Snapshot) (Comparison, error) {
	return Comparison{Diff: s.ID, ChangedPaths: strings.Fields(strings.TrimPrefix(s.ID, "tree-"))}, nil
}

type taskStore struct {
	recordingPersistence
	config   RunConfig
	baseline Baseline
	entries  []StageHistoryEntry
}

func (p *taskStore) LoadRun(context.Context, RunID) (RunConfig, Baseline, error) {
	return p.config, p.baseline, nil
}
func (p *taskStore) BeginStage(_ context.Context, _ RunID, s StageStart) error {
	p.entries = append(p.entries, StageHistoryEntry{Kind: s.Kind, Attempt: s.Attempt, Fix: s.Fix, InvocationID: s.InvocationID, Status: InvocationConfirmed})
	return nil
}
func (p *taskStore) History(context.Context, RunID) ([]StageHistoryEntry, error) {
	return p.entries, nil
}
func (p *taskStore) LoadCheckpoint(context.Context, RunID) (Checkpoint, error) {
	return p.checkpoints[len(p.checkpoints)-1], nil
}

// Exercise incomplete -> fix, scoped review -> fix and integration -> fix,
// each with one available retry. Replay every confirmed checkpoint, including
// both review boundaries, and verify that no completed writer is repeated.
func TestTaskExecutionAndRecovery(t *testing.T) {
	checks := []CheckSpec{{Name: "test", Argv: []string{"test"}}}
	config, err := NewM4RunConfig("task", "pi", "pi", "pi", "p", "d", "r", 1, time.Minute, false, "", 0, 1, checks)
	if err != nil {
		t.Fatal(err)
	}
	w := &taskWorkspace{}
	store := &taskStore{config: config}
	store.baseline, _ = w.Baseline(context.Background(), "work")
	req := RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(1)}
	var calls []string
	deps := Dependencies{Workspace: w, Persistence: store, Checks: checks,
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
			calls = append(calls, "plan")
			return DecodePlanResult(stagedPlan)
		}),
		Developer: developerStub(func(_ context.Context, r DeveloperRequest) (DeveloperResult, error) {
			calls = append(calls, string(r.Phase))
			if r.Phase == Fix && r.Attempt != 1 {
				t.Fatalf("fix %d", r.Attempt)
			}
			switch w.state {
			case "":
				if !strings.Contains(r.Plan, "ACTIVE TASK 1/2") || len(r.Outputs) != 2 {
					t.Fatal(r)
				}
				w.write("other")
			case "other":
				if r.FixContext == nil || strings.Join(r.FixContext.MissingOutputs, ",") != "a" {
					t.Fatal(r)
				}
				w.write("a")
			case "a":
				if !strings.Contains(r.Plan, "ACTIVE TASK 2/2") || r.Phase != Implement {
					t.Fatal(r)
				}
				w.write("a b")
			case "a b":
				w.write("a b wired")
			case "a b wired":
				if !strings.Contains(r.Plan, "FINAL INTEGRATION") {
					t.Fatal(r)
				}
				w.write("a b wired tested")
			default:
				t.Fatal("unexpected write")
			}
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			calls = append(calls, "check")
			return CheckResult{}, nil
		}),
		Reviewer: reviewerStub(func(_ context.Context, r ReviewRequest) (ReviewResult, error) {
			calls = append(calls, "review")
			if w.state == "a b" || (w.state == "a b wired" && strings.Contains(r.Plan, "FINAL INTEGRATION")) {
				return ReviewResult{Raw: `{"verdict":"request-changes","findings":["fix"]}`}, nil
			}
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
	}
	result := Run(context.Background(), req, deps)
	if result.State != domain.Accepted || strings.Join(calls, " ") != "plan implement fix check review implement check review fix check review review fix check review" {
		t.Fatalf("%+v %v", result, calls)
	}
	req.RunID = result.RunID
	expected := calls
	for i, cp := range store.checkpoints[:len(store.entries)] {
		if cp.NextAction == ActionReview && cp.Verdict == domain.Approve {
			forged := cp
			forged.NextAction = ActionFinalAccept
			if validTaskHistory(forged, store.entries[:i+1]) {
				t.Fatal("last task approval allowed to replace integration review")
			}
		}
		t.Run(fmt.Sprintf("%d-%s", i, cp.NextAction), func(t *testing.T) {
			replay := *store
			replay.entries = store.entries[: i+1 : i+1]
			replay.checkpoints = store.checkpoints[: i+1 : i+1]
			deps.Persistence = &replay
			w.write(strings.TrimPrefix(cp.CurrentSnapshot.ID, "tree-"))
			calls = nil
			got := Resume(context.Background(), req, deps)
			if got.State != domain.Accepted || strings.Join(calls, " ") != strings.Join(expected[i+1:], " ") {
				t.Fatalf("state=%s reason=%s calls=%v", got.State, got.Reason, calls)
			}
		})
	}
}
