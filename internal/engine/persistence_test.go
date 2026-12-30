package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/Sergionius/diffmill/internal/domain"
)

type recordingPersistence struct {
	begins       []StageKind
	completions  int
	checkpoints  []Checkpoint
	createCalls  int
	beginFailure error
}

func (p *recordingPersistence) CreateRun(context.Context, RunConfig, Baseline) (RunID, error) {
	p.createCalls++
	return RunID("run-test"), nil
}
func (p *recordingPersistence) BeginStage(_ context.Context, _ RunID, start StageStart) error {
	p.begins = append(p.begins, start.Kind)
	return p.beginFailure
}
func (p *recordingPersistence) CompleteStage(_ context.Context, _ RunID, _ InvocationID, r StageResult) error {
	p.checkpoints = append(p.checkpoints, r.Checkpoint)
	p.completions++
	return nil
}
func (p *recordingPersistence) LoadCheckpoint(context.Context, RunID) (Checkpoint, error) {
	return Checkpoint{}, errors.New("not expected")
}
func (p *recordingPersistence) SaveArtifact(context.Context, RunID, LogicalAttempt, RunArtifact) error {
	return nil
}
func (p *recordingPersistence) History(context.Context, RunID) ([]StageHistoryEntry, error) {
	return nil, nil
}

func TestRunPersistsBeforeExternalCallsAndAfterConfirmedBoundaries(t *testing.T) {
	workspace := &memoryWorkspace{}
	store := &recordingPersistence{}
	plannerCalls := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(0)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
			plannerCalls++
			return PlanResult{Plan: "plan"}, nil
		}),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			workspace.write("v1")
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) { return CheckResult{ExitCode: 0}, nil }),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace:   workspace,
		Checks:      []CheckSpec{{Name: "test", Argv: []string{"test"}}},
		Persistence: store,
	})
	if result.State != domain.Accepted || plannerCalls != 1 || store.createCalls != 1 {
		t.Fatalf("result=%+v planner=%d creates=%d", result, plannerCalls, store.createCalls)
	}
	if len(store.begins) != 4 || store.begins[0] != StagePlan || store.begins[1] != StageImplement || store.begins[2] != StageCheck || store.begins[3] != StageReview {
		t.Fatalf("stage starts=%v", store.begins)
	}
	if store.completions != 5 || store.checkpoints[1].CurrentSnapshot.ID == "" || !store.checkpoints[4].Terminal() || store.checkpoints[4].FinalState != domain.Accepted {
		t.Fatalf("completions=%d", store.completions)
	}
}

func TestRunDoesNotCallExecutorWhenStageStartFails(t *testing.T) {
	store := &recordingPersistence{beginFailure: errors.New("storage unavailable")}
	plannerCalls := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
			plannerCalls++
			return PlanResult{Plan: "plan"}, nil
		}),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			t.Fatal("developer called")
			return DeveloperResult{}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			t.Fatal("reviewer called")
			return ReviewResult{}, nil
		}),
		Workspace:   &memoryWorkspace{},
		Persistence: store,
	})
	if result.State != domain.Failed || result.Reason != "persistence failure" || plannerCalls != 0 {
		t.Fatalf("result=%+v planner=%d", result, plannerCalls)
	}
}
