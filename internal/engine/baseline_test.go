package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/Sergionius/diffmill/internal/domain"
)

type baselineCopyStub struct{ dir string }

func (c baselineCopyStub) Workdir() string { return c.dir }
func (c baselineCopyStub) Close() error    { return nil }

type baselineSourceStub struct{ calls int }

func (s *baselineSourceStub) Acquire(context.Context, Baseline) (ProcessorCopy, error) {
	s.calls++
	return baselineCopyStub{dir: "source"}, nil
}

type baselineProcessorStub struct {
	calls  int
	report domain.EvidenceReport
}

func (p *baselineProcessorStub) Process(_ context.Context, req ProcessorRequest) (ProcessorResult, error) {
	p.calls++
	if req.Check.ExitCode == 0 {
		return ProcessorResult{Report: domain.EvidenceReport{Version: domain.EvidenceVersion, Complete: true, Items: []domain.EvidenceItem{{ID: "test.one", Status: domain.EvidencePassed}}}}, nil
	}
	return ProcessorResult{Report: p.report}, nil
}

func validBaselineReport() domain.EvidenceReport {
	return domain.EvidenceReport{Version: domain.EvidenceVersion, Complete: true, Items: []domain.EvidenceItem{{ID: "test.one", Status: domain.EvidenceFailed, Issues: []domain.EvidenceIssue{{ID: "failure", Fingerprint: "stable"}}}}}
}

func TestBaselineRunsBeforeDeveloperAndOnlyEvidenceChecks(t *testing.T) {
	workspace := &memoryWorkspace{}
	source := &baselineSourceStub{}
	processor := &baselineProcessorStub{report: validBaselineReport()}
	var calls []string
	developerCalls := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(1)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
			calls = append(calls, "plan")
			return PlanResult{Plan: "plan"}, nil
		}),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			calls = append(calls, "developer")
			developerCalls++
			workspace.write("v1")
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(_ context.Context, req CheckRequest) (CheckResult, error) {
			if len(calls) == 1 {
				calls = append(calls, "baseline-check")
				return CheckResult{ExitCode: 1, OutputComplete: true}, nil
			}
			calls = append(calls, "check-"+req.Check.Name)
			return CheckResult{ExitCode: 0, OutputComplete: true}, nil
		}),
		Processor: processor, ProcessorSource: source,
		Checks: []CheckSpec{{Name: "evidence", Argv: []string{"test"}, Processor: []string{"parse"}}, {Name: "strict", Argv: []string{"build"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			calls = append(calls, "review")
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Accepted || developerCalls != 1 || processor.calls != 2 || source.calls != 2 {
		t.Fatalf("result=%+v calls=%v developer=%d processor=%d source=%d", result, calls, developerCalls, processor.calls, source.calls)
	}
	if len(calls) < 3 || calls[0] != "plan" || calls[1] != "baseline-check" || calls[2] != "developer" {
		t.Fatalf("baseline did not precede developer: %v", calls)
	}
	for _, record := range result.History {
		if record.Stage == string(StageBaseline) && record.Check == nil {
			t.Fatal("baseline history omitted check result")
		}
	}
}

func TestBaselineStopsBeforeDeveloperOnProcessorFailure(t *testing.T) {
	workspace := &memoryWorkspace{}
	developerCalls := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			developerCalls++
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			return CheckResult{ExitCode: 0, OutputComplete: true}, nil
		}),
		Processor: processorErrorStub{}, ProcessorSource: &baselineSourceStub{},
		Checks:   []CheckSpec{{Name: "evidence", Argv: []string{"test"}, Processor: []string{"parse"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) { return ReviewResult{}, nil }), Workspace: workspace,
	})
	if result.State != domain.Failed || developerCalls != 0 {
		t.Fatalf("result=%+v developer=%d", result, developerCalls)
	}
}

type processorErrorStub struct{}

func (processorErrorStub) Process(context.Context, ProcessorRequest) (ProcessorResult, error) {
	return ProcessorResult{}, errors.New("processor failed")
}

func TestBaselineAcceptsNonZeroExitAsEvidence(t *testing.T) {
	workspace := &memoryWorkspace{}
	processor := &baselineProcessorStub{report: validBaselineReport()}
	checks := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			workspace.write("v1")
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			checks++
			if checks == 1 {
				return CheckResult{ExitCode: 1, OutputComplete: true}, nil
			}
			return CheckResult{ExitCode: 0, OutputComplete: true}, nil
		}),
		Processor: processor, ProcessorSource: &baselineSourceStub{}, Checks: []CheckSpec{{Name: "evidence", Argv: []string{"test"}, Processor: []string{"parse"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}), Workspace: workspace,
	})
	if result.State != domain.Accepted || checks != 2 || processor.calls != 2 {
		t.Fatalf("non-zero baseline was not retained without fix: result=%+v checks=%d", result, checks)
	}
}
