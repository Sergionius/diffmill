package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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
	return Comparison{Diff: "diff from baseline", ChangedPaths: []string{"feature.txt"}}, nil
}

type outputMemoryWorkspace struct {
	memoryWorkspace
	statuses []PathStatus
}

func (w *outputMemoryWorkspace) Baseline(context.Context, string) (Baseline, error) {
	return Baseline{Head: "head", Branch: "main", Index: "tree", Root: "."}, nil
}

func (w *outputMemoryWorkspace) PathStatus(context.Context, string, Baseline, []string) ([]PathStatus, error) {
	return append([]PathStatus(nil), w.statuses...), nil
}

func TestRunRejectsVisibleLocalOutputBeforeDeveloper(t *testing.T) {
	for _, tracked := range []bool{false, true} {
		w := &outputMemoryWorkspace{statuses: []PathStatus{{Path: "note.md", Tracked: tracked}}}
		deps := depsDeps(w)
		deps.Planner = plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
			return PlanResult{Plan: "plan", Outputs: []PlannedOutput{{Path: "note.md", Kind: LocalMaterial}}}, nil
		})
		deps.Developer = developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			t.Fatal("unexpected write")
			return DeveloperResult{}, nil
		})
		result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, deps)
		if result.State != domain.Failed || result.Reason != ErrLocalOutput.Error() {
			t.Fatalf("tracked=%v result=%+v", tracked, result)
		}
	}
}

func TestRunRejectsIgnoredRequiredOutputBeforeDeveloper(t *testing.T) {
	workspace := &outputMemoryWorkspace{statuses: []PathStatus{{Path: "docs/result.md", Ignored: true}}}
	developerCalls := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
			return PlanResult{Plan: "plan", Outputs: []PlannedOutput{{Path: "docs/result.md", Kind: TrackedResult}}}, nil
		}),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			developerCalls++
			return DeveloperResult{}, nil
		}),
		Reviewer:  reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) { return ReviewResult{}, nil }),
		Workspace: workspace,
	})
	if result.State != domain.Failed || result.Reason != ErrOutputConflict.Error() || developerCalls != 0 {
		t.Fatalf("result=%+v developerCalls=%d", result, developerCalls)
	}
}

type plannerStub func(context.Context, PlanRequest) (PlanResult, error)

func (f plannerStub) Plan(ctx context.Context, req PlanRequest) (PlanResult, error) {
	return f(ctx, req)
}

type developerStub func(context.Context, DeveloperRequest) (DeveloperResult, error)

func (f developerStub) Develop(ctx context.Context, req DeveloperRequest) (DeveloperResult, error) {
	return f(ctx, req)
}

// checkerStub executes one configured command per call.
type checkerStub func(context.Context, CheckRequest) (CheckResult, error)

func (f checkerStub) Check(ctx context.Context, req CheckRequest) (CheckResult, error) {
	return f(ctx, req)
}

type reviewerStub func(context.Context, ReviewRequest) (ReviewResult, error)

func (f reviewerStub) Review(ctx context.Context, req ReviewRequest) (ReviewResult, error) {
	return f(ctx, req)
}

type sequenceProcessorStub struct {
	calls   int
	reports []domain.EvidenceReport
}

func (p *sequenceProcessorStub) Process(context.Context, ProcessorRequest) (ProcessorResult, error) {
	report := p.reports[min(p.calls, len(p.reports)-1)]
	p.calls++
	return ProcessorResult{Report: report}, nil
}

type sourceStub struct{}

func (sourceStub) Acquire(context.Context, Baseline) (ProcessorCopy, error) {
	return baselineCopyStub{dir: "source"}, nil
}

func TestEvidenceBaselineOnlyReachesReviewAndAcceptance(t *testing.T) {
	workspace := &memoryWorkspace{}
	report := validBaselineReport()
	processor := &sequenceProcessorStub{reports: []domain.EvidenceReport{report, report}}
	reviews := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(0)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			workspace.write("v1")
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			return CheckResult{ExitCode: 1, OutputComplete: true}, nil
		}),
		Processor: processor, ProcessorSource: sourceStub{}, Checks: []CheckSpec{{Name: "evidence", Argv: []string{"check"}, Processor: []string{"parse"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			reviews++
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}), Workspace: workspace,
	})
	if result.State != domain.AcceptedWithBaseline || reviews != 1 || processor.calls != 2 {
		t.Fatalf("result=%+v reviews=%d processor=%d", result, reviews, processor.calls)
	}
}

func TestEvidenceRegressionStopsBeforeReview(t *testing.T) {
	workspace := &memoryWorkspace{}
	baseline := validBaselineReport()
	current := validBaselineReport()
	current.Items[0].Issues[0].Fingerprint = "new"
	processor := &sequenceProcessorStub{reports: []domain.EvidenceReport{baseline, current}}
	reviews := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(0)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			workspace.write("v1")
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			return CheckResult{ExitCode: 1, OutputComplete: true}, nil
		}),
		Processor: processor, ProcessorSource: sourceStub{}, Checks: []CheckSpec{{Name: "evidence", Argv: []string{"check"}, Processor: []string{"parse"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			reviews++
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}), Workspace: workspace,
	})
	if result.State != domain.Rejected || reviews != 0 {
		t.Fatalf("result=%+v reviews=%d", result, reviews)
	}
}

func TestRunTrimsPlanAndPassesTaskAndPlanToEveryDevelopment(t *testing.T) {
	ctx := context.WithValue(context.Background(), struct{}{}, "marker")
	workspace := &memoryWorkspace{}
	var got []DeveloperRequest
	result := Run(ctx, RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(1)}, Dependencies{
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
		Checks: []CheckSpec{{Name: "test", Argv: []string{"go", "test"}}},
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

// collectStrings walks a value recursively and collects every string it
// contains, so no text field of a delivered context can hide a limit
// bypass from the test.
func collectStrings(v reflect.Value, out *[]string) {
	switch v.Kind() {
	case reflect.String:
		*out = append(*out, v.String())
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			collectStrings(v.Elem(), out)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			collectStrings(v.Index(i), out)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			collectStrings(v.Field(i), out)
		}
	case reflect.Map:
		for _, key := range v.MapKeys() {
			collectStrings(key, out)
			collectStrings(v.MapIndex(key), out)
		}
	}
}

// A mixed chain proves each fix receives exactly its own reason: the
// bounded failed-check context after the check, only the current findings
// after the review, and never a stale mixture of both.
func TestRunMixedChainPassesExactReasonForEachFix(t *testing.T) {
	workspace := &memoryWorkspace{}
	var development []DeveloperRequest
	var reviewed []ReviewRequest
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(2)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(_ context.Context, req DeveloperRequest) (DeveloperResult, error) {
			workspace.write(fmt.Sprintf("v%d", len(development)+1))
			development = append(development, req)
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			if len(development) == 1 {
				return CheckResult{Argv: []string{"go", "test", "./..."}, ExitCode: 1, Stderr: "compile error: undefined: Ada"}, nil
			}
			return CheckResult{Argv: []string{"go", "test", "./..."}, ExitCode: 0}, nil
		}),
		Checks: []CheckSpec{{Name: "test", Argv: []string{"go", "test", "./..."}}},
		Reviewer: reviewerStub(func(_ context.Context, req ReviewRequest) (ReviewResult, error) {
			reviewed = append(reviewed, req)
			if len(reviewed) == 1 {
				return ReviewResult{Raw: `{"verdict":"request-changes","findings":["Rename the variable"]}`}, nil
			}
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	// check → fix → check → review → fix → check → review: every stage ran
	// and the run ends accepted.
	if result.State != domain.Accepted || len(development) != 3 || len(reviewed) != 2 {
		t.Fatalf("result=%+v development=%d reviewed=%d", result.State, len(development), len(reviewed))
	}
	// Fix after the failed check: the actual argv, exit and the tail of the
	// actual diagnostics, without any review findings.
	checkFix := development[1]
	if checkFix.Phase != Fix || checkFix.Attempt != 1 || checkFix.FixContext == nil || checkFix.FixContext.Check == nil || len(checkFix.FixContext.Findings) != 0 {
		t.Fatalf("check fix=%+v", checkFix)
	}
	if strings.Join(checkFix.FixContext.Check.Argv, " ") != "go test ./..." || checkFix.FixContext.Check.ExitCode != 1 ||
		!strings.Contains(checkFix.FixContext.Check.Diagnostics, "compile error: undefined: Ada") {
		t.Fatalf("check context=%+v", checkFix.FixContext.Check)
	}
	// Fix after the review: only the current findings, no check diagnostics.
	reviewFix := development[2]
	if reviewFix.Phase != Fix || reviewFix.Attempt != 2 || reviewFix.FixContext == nil || reviewFix.FixContext.Check != nil ||
		strings.Join(reviewFix.FixContext.Findings, "|") != "Rename the variable" {
		t.Fatalf("review fix=%+v", reviewFix)
	}
	var stringsInContext []string
	collectStrings(reflect.ValueOf(reviewFix), &stringsInContext)
	for _, s := range stringsInContext {
		if strings.Contains(s, "compile error") {
			t.Fatalf("stale check diagnostics leaked into review fix: %q", s)
		}
	}
	// The original task, plan and the full current diff are repeated on
	// every new fix attempt (the initial implement call precedes any diff).
	for i, req := range development {
		if i == 0 {
			continue
		}
		if req.Task != "task" || req.Plan != "plan" || req.Diff == "" {
			t.Fatalf("development %d lost the attempt context: %+v", i, req)
		}
	}
	// The run history keeps the original failed result with its raw stream.
	for _, record := range result.History {
		if record.Stage == "check" && record.Check != nil && record.Check.ExitCode == 1 {
			if record.Check.Stderr != "compile error: undefined: Ada" || record.Check.Diagnostics != "" {
				t.Fatalf("history record=%+v", record.Check)
			}
		}
	}
}

// A check failure whose message lives only on the output streams must
// reach the fix context even though the auxiliary Diagnostics field is
// left unfilled by the adapter.
func TestRunAssemblesFixDiagnosticsFromStreamsWhenAuxiliaryFieldEmpty(t *testing.T) {
	workspace := &memoryWorkspace{}
	var development []DeveloperRequest
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(1)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(_ context.Context, req DeveloperRequest) (DeveloperResult, error) {
			workspace.write(fmt.Sprintf("v%d", len(development)+1))
			development = append(development, req)
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			if len(development) == 1 {
				return CheckResult{Argv: []string{"go", "build"}, ExitCode: 1, Stdout: "building ./...\n", Stderr: "fatal error: module not found"}, nil
			}
			return CheckResult{ExitCode: 0}, nil
		}),
		Checks: []CheckSpec{{Name: "build", Argv: []string{"go", "build"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Accepted || len(development) != 2 {
		t.Fatalf("result=%+v development=%d", result, len(development))
	}
	failure := development[1].FixContext.Check
	if failure == nil || failure.ExitCode != 1 || strings.Join(failure.Argv, " ") != "go build" {
		t.Fatalf("fix context=%+v", failure)
	}
	if got, want := failure.Diagnostics, "building ./...\nfatal error: module not found"; got != want {
		t.Fatalf("diagnostics=%q, want %q", got, want)
	}
}

// The full check result with its raw streams stays in the run history; the
// executor receives a bounded context whose every text field respects the
// 16 KiB limit, and forming or mutating it never alters the history.
func TestRunKeepsRawHistoryAndBoundedExecutorContext(t *testing.T) {
	workspace := &memoryWorkspace{}
	var development []DeveloperRequest
	stdout := "stdout " + strings.Repeat("o", 20*1024)
	stderr := "stderr " + strings.Repeat("e", 20*1024) + " compiler error: undefined: Ada"
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(1)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(_ context.Context, req DeveloperRequest) (DeveloperResult, error) {
			workspace.write(fmt.Sprintf("v%d", len(development)+1))
			development = append(development, req)
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			if len(development) == 1 {
				return CheckResult{Argv: []string{"go", "test", "./..."}, ExitCode: 1, Stdout: stdout, Stderr: stderr}, nil
			}
			return CheckResult{ExitCode: 0}, nil
		}),
		Checks: []CheckSpec{{Name: "test", Argv: []string{"go", "test", "./..."}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Accepted || len(development) != 2 {
		t.Fatalf("result=%+v development=%d", result, len(development))
	}
	// The delivered context keeps the actual argv and exit and the tail of
	// the diagnostics ending with the compiler message.
	failure := development[1].FixContext.Check
	if failure == nil || failure.ExitCode != 1 || strings.Join(failure.Argv, " ") != "go test ./..." {
		t.Fatalf("fix context=%+v", failure)
	}
	if len(failure.Diagnostics) != maxDiagnosticsBytes || !strings.HasSuffix(failure.Diagnostics, "compiler error: undefined: Ada") {
		t.Fatalf("diagnostics len=%d tail=%q", len(failure.Diagnostics), failure.Diagnostics[max(0, len(failure.Diagnostics)-80):])
	}
	// No text field of the delivered context bypasses the size limit or
	// carries one of the full unbounded streams.
	var stringsInContext []string
	collectStrings(reflect.ValueOf(development[1]), &stringsInContext)
	for _, s := range stringsInContext {
		if len(s) > maxDiagnosticsBytes {
			t.Fatalf("context string of len %d bypasses the limit", len(s))
		}
		if strings.Contains(s, stdout) || strings.Contains(s, stderr) {
			t.Fatalf("raw stream data leaked into the context: %.80q", s)
		}
	}
	// The history record of the failed check keeps the original result untouched.
	var checkRecord *CheckResult
	for i := range result.History {
		if result.History[i].Stage == "check" && result.History[i].Check != nil && result.History[i].Check.ExitCode == 1 {
			checkRecord = result.History[i].Check
			break
		}
	}
	if checkRecord == nil || checkRecord.Stdout != stdout || checkRecord.Stderr != stderr || checkRecord.Diagnostics != "" {
		t.Fatalf("history lost the original result: %+v", checkRecord)
	}
	// Mutating the delivered context must not change the history record.
	failure.Diagnostics = "tampered"
	failure.Argv[0] = "tampered"
	failure.ExitCode = 0
	if checkRecord.Stdout != stdout || checkRecord.Stderr != stderr || strings.Join(checkRecord.Argv, " ") != "go test ./..." || checkRecord.ExitCode != 1 {
		t.Fatalf("history changed through the fix context: %+v", checkRecord)
	}
}

// The 16 KiB tail must never split a multibyte UTF-8 character at the cut.
func TestRunUtf8TailStaysValidAtLimitBoundary(t *testing.T) {
	workspace := &memoryWorkspace{}
	var development []DeveloperRequest
	// Three-byte runes: the byte limit falls inside a rune.
	diagnostics := strings.Repeat("€", 6000) + "END"
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(1)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(_ context.Context, req DeveloperRequest) (DeveloperResult, error) {
			workspace.write(fmt.Sprintf("v%d", len(development)+1))
			development = append(development, req)
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			if len(development) == 1 {
				return CheckResult{ExitCode: 1, Diagnostics: diagnostics}, nil
			}
			return CheckResult{ExitCode: 0}, nil
		}),
		Checks: []CheckSpec{{Name: "test", Argv: []string{"go", "test"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Accepted || len(development) != 2 {
		t.Fatalf("result=%+v development=%d", result, len(development))
	}
	got := development[1].FixContext.Check.Diagnostics
	if !utf8.ValidString(got) || len(got) > maxDiagnosticsBytes || strings.ContainsRune(got, '\uFFFD') {
		t.Fatalf("invalid tail: valid=%v len=%d", utf8.ValidString(got), len(got))
	}
	if !strings.HasSuffix(diagnostics, got) || !strings.HasSuffix(got, "END") {
		t.Fatalf("tail is not a suffix of the original: %q", got[max(0, len(got)-40):])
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
		Checks:  []CheckSpec{{Name: "test", Argv: []string{"go", "test"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"approve","findings":["unexpected"]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Failed || developerCalls != 1 {
		t.Fatalf("result=%+v calls=%d", result, developerCalls)
	}
}

// A formally valid approve delivered together with a technical adapter
// error is never honored: the technical failure wins, the approval is
// discarded and no fix, retry or further review runs.
func TestRunPrefersTechnicalErrorOverValidApprove(t *testing.T) {
	workspace := &memoryWorkspace{}
	developCalls, checkCalls, reviewCalls := 0, 0, 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(2)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			developCalls++
			workspace.write("v1")
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			checkCalls++
			return CheckResult{ExitCode: 0}, nil
		}),
		Checks: []CheckSpec{{Name: "test", Argv: []string{"go", "test"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			reviewCalls++
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, errors.New("connection reset")
		}),
		Workspace: workspace,
	})
	if result.State != domain.Failed || result.Reason != "review failed" {
		t.Fatalf("state=%v reason=%q", result.State, result.Reason)
	}
	if result.Review != nil {
		t.Fatalf("approval survived the technical error: %+v", result.Review)
	}
	if developCalls != 1 || checkCalls != 1 || reviewCalls != 1 {
		t.Fatalf("develop=%d check=%d review=%d", developCalls, checkCalls, reviewCalls)
	}
	if strings.Contains(result.Reason, "reset") {
		t.Fatalf("raw infrastructure text leaked into the reason: %q", result.Reason)
	}
	last := result.History[len(result.History)-1]
	if last.Stage != "review" || !last.Failed {
		t.Fatalf("last history record: %+v", last)
	}
}

// Any invalid structured verdict — ambiguous keys, wrong case, truncated
// data, foreign wrappers, unknown values — terminates the run as failed:
// no fix, no technical retry of the review or the checks, no acceptance.
func TestRunInvalidVerdictEndsRunWithoutFixOrRetry(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{"duplicate verdict keys", `{"verdict":"approve","verdict":"request-changes","findings":[]}`},
		{"duplicate findings keys", `{"verdict":"approve","findings":[],"findings":[]}`},
		{"case-variant field", `{"Verdict":"approve","findings":[]}`},
		{"truncated json", `{"verdict":"approve","findings":`},
		{"markdown wrapper", "```json\n{\"verdict\":\"approve\",\"findings\":[]}\n```"},
		{"unknown verdict", `{"verdict":"block","findings":[]}`},
		{"approve with findings", `{"verdict":"approve","findings":["unexpected"]}`},
		{"invalid utf-8", "{\"verdict\":\"appro\xffve\",\"findings\":[]}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workspace := &memoryWorkspace{}
			developCalls, checkCalls, reviewCalls := 0, 0, 0
			result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(2)}, Dependencies{
				Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
				Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
					developCalls++
					workspace.write("v1")
					return DeveloperResult{}, nil
				}),
				Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
					checkCalls++
					return CheckResult{ExitCode: 0}, nil
				}),
				Checks: []CheckSpec{{Name: "test", Argv: []string{"go", "test"}}},
				Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
					reviewCalls++
					return ReviewResult{Raw: tt.raw}, nil
				}),
				Workspace: workspace,
			})
			if result.State != domain.Failed || result.Reason != "invalid review" {
				t.Fatalf("state=%v reason=%q", result.State, result.Reason)
			}
			if result.Review != nil {
				t.Fatalf("invalid verdict stored in the result: %+v", result.Review)
			}
			// Exactly one pass of each stage: the initial implement and check
			// run once, the review runs once — the fix budget stays unused.
			if developCalls != 1 || checkCalls != 1 || reviewCalls != 1 {
				t.Fatalf("develop=%d check=%d review=%d", developCalls, checkCalls, reviewCalls)
			}
			for _, record := range result.History {
				if record.Stage == "fix" {
					t.Fatalf("fix stage ran after an invalid verdict: %+v", record)
				}
			}
		})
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

func TestRunValidatesCheckSpecsBeforeExecutors(t *testing.T) {
	plannerCalled := false
	deps := Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
			plannerCalled = true
			return PlanResult{Plan: "plan"}, nil
		}),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			t.Fatal("developer ran despite invalid check configuration")
			return DeveloperResult{}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			t.Fatal("reviewer ran despite invalid check configuration")
			return ReviewResult{}, nil
		}),
		Checker:   checkerStub(func(context.Context, CheckRequest) (CheckResult, error) { return CheckResult{ExitCode: 0}, nil }),
		Workspace: &memoryWorkspace{},
	}
	for _, checks := range [][]CheckSpec{
		{{Name: "fmt"}},
		{{Name: "fmt", Argv: []string{"  "}}},
		{{Name: "fmt", Argv: []string{"go", "test", ""}}},
		{{Name: "fmt", Argv: []string{"go", "test"}, Processor: []string{"parse"}}},
	} {
		deps.Checks = checks
		result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, deps)
		if result.State != domain.Failed || (checks[0].Processor == nil && !strings.HasPrefix(result.Reason, "invalid check command")) || (checks[0].Processor != nil && result.Reason != "evidence processor mode is not connected") || plannerCalled {
			t.Fatalf("checks=%+v result=%+v plannerCalled=%v", checks, result, plannerCalled)
		}
	}
	// Checks configured without a checker are rejected as well.
	deps.Checks = []CheckSpec{{Name: "fmt", Argv: []string{"go", "test"}}}
	deps.Checker = nil
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, deps)
	if result.State != domain.Failed || result.Reason != "check commands are configured without a checker" || plannerCalled {
		t.Fatalf("result=%+v plannerCalled=%v", result, plannerCalled)
	}
}

func TestRunToleratesCheckerWithoutConfiguredChecks(t *testing.T) {
	// A checker without configured checks is allowed and never invoked: the
	// run proceeds without any check command. If the checker were invoked,
	// its stub error would fail the run.
	workspace := &memoryWorkspace{}
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			workspace.write("v1")
			return DeveloperResult{}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			return CheckResult{}, errors.New("checker must not run without configured checks")
		}),
		Workspace: workspace,
	})
	if result.State != domain.Unverified || strings.Contains(result.Reason, "checker") {
		t.Fatalf("result=%+v", result)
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
		Checks: []CheckSpec{{Name: "test", Argv: []string{"go", "test"}}},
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
	reviewerCalled := false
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
		Checks: []CheckSpec{{Name: "test", Argv: []string{"go", "test"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			reviewerCalled = true
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	// The launch error is a technical failure: failed without a review, no
	// fix attempt, so the fix budget is not consumed.
	if result.State != domain.Failed || result.Reason != "check failed" || developers != 1 || reviewerCalled {
		t.Fatalf("result=%+v developers=%d reviewer=%v", result, developers, reviewerCalled)
	}
}

// A run without configured checks never executes or simulates a check
// command: the warning is observable before the first planner call, the
// reviewer receives one explicit skipped status, and an approval can only
// lead to an unverified result.
func TestRunWarnsNoChecksBeforePlanning(t *testing.T) {
	var warnings bytes.Buffer
	workspace := &memoryWorkspace{}
	var reviewed ReviewRequest
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy(), Warnings: &warnings}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
			// The warning must already be observable when the first executor
			// runs, not only in the final report.
			if !strings.Contains(warnings.String(), "checks: skipped") {
				t.Fatal("checks: skipped warning was not emitted before the planner call")
			}
			return PlanResult{Plan: "plan"}, nil
		}),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			workspace.write("v1")
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			t.Fatal("checker must not run without configured checks")
			return CheckResult{}, nil
		}),
		Reviewer: reviewerStub(func(_ context.Context, req ReviewRequest) (ReviewResult, error) {
			reviewed = req
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Unverified {
		t.Fatalf("result=%+v", result)
	}
	if warnings.String() != "checks: skipped\n" {
		t.Fatalf("warnings=%q", warnings.String())
	}
	// The reviewer-facing status is an explicit skipped marker without any
	// fabricated command.
	if len(reviewed.Checks) != 1 || !reviewed.Checks[0].Skipped || reviewed.Checks[0].Argv != nil {
		t.Fatalf("review checks=%+v", reviewed.Checks)
	}
	var checkRecord *StageRecord
	for i := range result.History {
		if result.History[i].Stage == "check" {
			checkRecord = &result.History[i]
		}
	}
	if checkRecord == nil || checkRecord.Check == nil || !checkRecord.Check.Skipped || checkRecord.Check.Argv != nil || checkRecord.Snapshot != "tree-v1" {
		t.Fatalf("check record=%+v", checkRecord)
	}
}

func TestRunChecksAllCommandsAndStopsReviewAfterFailure(t *testing.T) {
	workspace := &memoryWorkspace{}
	developers := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(0)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			developers++
			workspace.write(fmt.Sprintf("v%d", developers))
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(_ context.Context, req CheckRequest) (CheckResult, error) {
			switch strings.Join(req.Check.Argv, " ") {
			case "one":
				return CheckResult{ExitCode: 0, Stdout: "out"}, nil
			case "two":
				return CheckResult{ExitCode: 1, Stderr: "err"}, nil
			default:
				t.Fatalf("unexpected command %v", req.Check.Argv)
				return CheckResult{}, nil
			}
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			t.Fatal("review called")
			return ReviewResult{}, nil
		}),
		Workspace: workspace,
		Checks:    []CheckSpec{{Name: "one", Argv: []string{"one"}}, {Name: "two", Argv: []string{"two"}}},
	})
	if result.State != domain.Rejected || result.Reason != "fix limit reached" || developers != 1 {
		t.Fatalf("result=%+v developers=%d", result, developers)
	}
	// One separate history record per executed command, each keeping its own
	// streams: the passed first and the failed second.
	if len(result.History) != 4 || result.History[2].Check.Stdout != "out" || result.History[3].Check.Stderr != "err" {
		t.Fatalf("check history=%+v", result.History)
	}
	// Both results stay linked to the expected snapshot of their attempt and
	// carry the argv of the command they belong to.
	if result.History[2].Snapshot != "tree-v1" || result.History[3].Snapshot != "tree-v1" ||
		strings.Join(result.History[2].Check.Argv, " ") != "one" || strings.Join(result.History[3].Check.Argv, " ") != "two" {
		t.Fatalf("check records=%+v", result.History[2:4])
	}
}

func TestRunStopsAfterFirstFailingCheckAndRestartsFromFirstAfterFix(t *testing.T) {
	workspace := &memoryWorkspace{}
	var executed []string
	var developers []DeveloperRequest
	var reviewed ReviewRequest
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(1)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(_ context.Context, req DeveloperRequest) (DeveloperResult, error) {
			workspace.write(fmt.Sprintf("v%d", len(developers)+1))
			developers = append(developers, req)
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(_ context.Context, req CheckRequest) (CheckResult, error) {
			command := strings.Join(req.Check.Argv, " ")
			executed = append(executed, command)
			// The second command of the first pass fails; everything later
			// passes.
			if len(executed) == 2 {
				return CheckResult{ExitCode: 1, Stderr: "two failed"}, nil
			}
			return CheckResult{ExitCode: 0}, nil
		}),
		Reviewer: reviewerStub(func(_ context.Context, req ReviewRequest) (ReviewResult, error) {
			reviewed = req
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
		Checks: []CheckSpec{
			{Name: "one", Argv: []string{"one"}},
			{Name: "two", Argv: []string{"two"}},
			{Name: "three", Argv: []string{"three"}},
		},
	})
	if result.State != domain.Accepted || len(developers) != 2 {
		t.Fatalf("result=%+v developers=%d", result, len(developers))
	}
	// The first pass stops after the failing second command; the third
	// command runs only in the second pass, which restarts from the first
	// command.
	if got, want := strings.Join(executed, ","), "one,two,one,two,three"; got != want {
		t.Fatalf("executed=%q, want %q", got, want)
	}
	// The fix context names the actually failed command of the first pass.
	fixContext := developers[1].FixContext
	if fixContext == nil || fixContext.Check == nil || fixContext.Check.ExitCode != 1 || strings.Join(fixContext.Check.Argv, " ") != "two" {
		t.Fatalf("fix context=%+v", fixContext)
	}
	// The reviewer sees the three passed results of the second pass in
	// declaration order.
	if len(reviewed.Checks) != 3 {
		t.Fatalf("review checks=%+v", reviewed.Checks)
	}
	for i, check := range reviewed.Checks {
		if check.ExitCode != 0 || check.Skipped || strings.Join(check.Argv, " ") != []string{"one", "two", "three"}[i] {
			t.Fatalf("review check %d=%+v", i, check)
		}
	}
	// History: plan, implement, check×2, fix, check×3, review — one separate
	// record per executed command, linked to its attempt snapshot.
	checkRecords := 0
	for _, record := range result.History {
		if record.Stage == "check" {
			checkRecords++
			if record.Attempt == 1 && record.Snapshot != "tree-v1" || record.Attempt == 2 && record.Snapshot != "tree-v2" {
				t.Fatalf("check record=%+v", record)
			}
		}
	}
	if checkRecords != 5 || result.History[4].Stage != "fix" || result.History[8].Stage != "review" {
		t.Fatalf("history=%+v", result.History)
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

func TestRunDerivesDiffFromCapturedSnapshot(t *testing.T) {
	workspace := &statefulWorkspace{content: "clean"}
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(_ context.Context, _ DeveloperRequest) (DeveloperResult, error) {
			workspace.content = "v1"
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) { return CheckResult{ExitCode: 0}, nil }),
		Checks:  []CheckSpec{{Name: "test", Argv: []string{"make", "check"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Accepted {
		t.Fatalf("result=%+v", result)
	}
	// The diff for the attempt is requested only after the attempt snapshot
	// was captured, and exactly for that captured snapshot — never for a
	// fresh reread of the mutable working copy. The assertion is order-based
	// and stays valid regardless of how many stability probes the engine
	// performs around its stages.
	capture := -1
	for i, call := range workspace.calls {
		if call == "snapshot:v1" {
			capture = i
			break
		}
	}
	if capture < 0 || capture+1 >= len(workspace.calls) || workspace.calls[capture+1] != "diff:tree-v1" {
		t.Fatalf("workspace calls=%v: the attempt diff was not derived from the captured snapshot", workspace.calls)
	}
	for _, call := range workspace.calls[:capture] {
		if strings.HasPrefix(call, "diff:") {
			t.Fatalf("workspace calls=%v: a diff was requested before the attempt snapshot was captured", workspace.calls)
		}
	}
	if result.Diff != "diff --git a/decoy b/decoy b/trap\ntree-v1" {
		t.Fatalf("diff=%q", result.Diff)
	}
	// Changed paths come from the typed comparison value, not from parsing
	// the diff text with its decoy path markers.
	if strings.Join(result.ChangedPaths, ",") != "actual/from/snapshot.txt" {
		t.Fatalf("changed paths=%v", result.ChangedPaths)
	}
	// Every check result and the review verdict of the attempt are bound to
	// the one expected snapshot of that attempt.
	for _, record := range result.History {
		if (record.Stage == "check" || record.Stage == "review") && record.Snapshot != "tree-v1" {
			t.Fatalf("%s record is not bound to the expected snapshot: %+v", record.Stage, record)
		}
	}
}

func TestRunRejectsAttemptWithoutChanges(t *testing.T) {
	workspace := &statefulWorkspace{content: "clean"}
	reviewerCalled := false
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		// The executor's brief summary is informational only: it claims a
		// complete implementation, but the attempt changed nothing, so the
		// snapshot comparison rejects the run regardless of the summary.
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			return DeveloperResult{Summary: "implemented the whole feature"}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) { return CheckResult{ExitCode: 0}, nil }),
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
		Checks: []CheckSpec{{Name: "test", Argv: []string{"go", "test"}}},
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

// A working copy mutation by the first check command must stop the run
// before the second command is even launched.
func TestRunStopsRemainingCommandsWhenCheckMutatesWorkspace(t *testing.T) {
	workspace := &statefulWorkspace{content: "clean"}
	checkCalls := 0
	reviewerCalled := false
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			workspace.content = "v1"
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			checkCalls++
			workspace.content = "mutated" // the first check changes the working copy
			return CheckResult{ExitCode: 0}, nil
		}),
		Checks: []CheckSpec{
			{Name: "first", Argv: []string{"first"}},
			{Name: "second", Argv: []string{"second"}},
		},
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
	if checkCalls != 1 {
		t.Fatalf("remaining commands were launched: %d", checkCalls)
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
		Checks:  []CheckSpec{{Name: "test", Argv: []string{"go", "test"}}},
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

// actorOutcome models a dependency whose call overlaps a cancellation:
// either the context is canceled and the dependency still returns success,
// or the dependency translates the cancellation itself and returns an error
// wrapping the context error.
func actorOutcome(cancel context.CancelFunc, wrap bool, ctxErr error) error {
	if wrap {
		return fmt.Errorf("dependency broken: %w", ctxErr)
	}
	cancel()
	return nil
}

// Cancellation is recognized inside dependency calls, not only before the
// run starts: every stage must stop the run as interrupted (or timeout for
// a deadline) without launching any later stage, and an approval delivered
// during cancellation is never used.
func TestRunCancellationInsideDependencyCalls(t *testing.T) {
	for _, tc := range []struct {
		name   string
		checks bool
		actor  string
		wrap   bool
		ctxErr error
		want   domain.State
		reason string
		calls  []string
	}{
		{name: "planner canceled mid-call", actor: "plan", want: domain.Interrupted, reason: "context canceled", calls: []string{"plan"}},
		{name: "planner wraps cancellation", actor: "plan", wrap: true, ctxErr: context.Canceled, want: domain.Interrupted, reason: "context canceled", calls: []string{"plan"}},
		{name: "developer canceled mid-call", actor: "develop", want: domain.Interrupted, reason: "context canceled", calls: []string{"plan", "develop"}},
		{name: "developer wraps cancellation", actor: "develop", wrap: true, ctxErr: context.Canceled, want: domain.Interrupted, reason: "context canceled", calls: []string{"plan", "develop"}},
		{name: "checker canceled mid-call", checks: true, actor: "check", want: domain.Interrupted, reason: "context canceled", calls: []string{"plan", "develop", "check"}},
		{name: "checker wraps cancellation", checks: true, actor: "check", wrap: true, ctxErr: context.Canceled, want: domain.Interrupted, reason: "context canceled", calls: []string{"plan", "develop", "check"}},
		{name: "reviewer cancels and approves", checks: true, actor: "review", want: domain.Interrupted, reason: "context canceled", calls: []string{"plan", "develop", "check", "review"}},
		{name: "reviewer wraps cancellation with approve", checks: true, actor: "review", wrap: true, ctxErr: context.Canceled, want: domain.Interrupted, reason: "context canceled", calls: []string{"plan", "develop", "check", "review"}},
		{name: "planner wraps deadline", actor: "plan", wrap: true, ctxErr: context.DeadlineExceeded, want: domain.Failed, reason: "timeout", calls: []string{"plan"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var record []string
			workspace := &memoryWorkspace{}
			deps := Dependencies{Workspace: workspace}
			deps.Planner = plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
				record = append(record, "plan")
				return PlanResult{Plan: "plan"}, nil
			})
			deps.Developer = developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
				record = append(record, "develop")
				workspace.write("v1")
				return DeveloperResult{}, nil
			})
			deps.Checker = checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
				record = append(record, "check")
				return CheckResult{ExitCode: 0}, nil
			})
			deps.Reviewer = reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
				record = append(record, "review")
				return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
			})
			switch tc.actor {
			case "plan":
				deps.Planner = plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
					record = append(record, "plan")
					return PlanResult{Plan: "plan"}, actorOutcome(cancel, tc.wrap, tc.ctxErr)
				})
			case "develop":
				deps.Developer = developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
					record = append(record, "develop")
					return DeveloperResult{}, actorOutcome(cancel, tc.wrap, tc.ctxErr)
				})
			case "check":
				deps.Checker = checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
					record = append(record, "check")
					return CheckResult{ExitCode: 0}, actorOutcome(cancel, tc.wrap, tc.ctxErr)
				})
			case "review":
				deps.Reviewer = reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
					record = append(record, "review")
					return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, actorOutcome(cancel, tc.wrap, tc.ctxErr)
				})
			}
			if tc.checks {
				deps.Checks = []CheckSpec{{Name: "test", Argv: []string{"test"}}}
			}
			result := Run(ctx, RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, deps)
			if result.State != tc.want || result.Reason != tc.reason {
				t.Fatalf("result=%+v, want %s/%s", result, tc.want, tc.reason)
			}
			if !reflect.DeepEqual(record, tc.calls) {
				t.Fatalf("calls=%v, want %v: a later stage ran after the terminal outcome", record, tc.calls)
			}
			if tc.actor == "review" && result.Review != nil {
				t.Fatalf("approval used after cancellation: %+v", result.Review)
			}
			if tc.actor == "review" {
				failed := false
				for _, rec := range result.History {
					if rec.Stage == "review" && rec.Failed {
						failed = true
					}
				}
				if !failed {
					t.Fatalf("no failed review record in history: %+v", result.History)
				}
			}
		})
	}
}

// A deadline that expires while a dependency call is in flight must end the
// run as failed with the timeout reason even when the dependency reports a
// formally successful result afterwards.
func TestRunDeadlineExpiryInsideSuccessfulDependencyCall(t *testing.T) {
	deadline := time.Now().Add(-time.Second)
	ctx, stop := context.WithDeadline(context.Background(), deadline)
	defer stop()
	result := Run(ctx, RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Workspace: &memoryWorkspace{},
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
			return PlanResult{Plan: "plan"}, nil
		}),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			return DeveloperResult{}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
	})
	if result.State != domain.Failed || result.Reason != "timeout" {
		t.Fatalf("result=%+v, want failed/timeout", result)
	}
}

// gatedWorkspace wraps memoryWorkspace and cancels the context or injects a
// wrapped context error inside Workspace calls, so cancellation inside Git
// operations can be observed instead of only before Run. Its triggers fire
// by observable workflow state — the attempt content was written, the
// reviewer approved — each exactly once, never by counting internal
// working-tree reads.
type gatedWorkspace struct {
	*memoryWorkspace
	log    []string
	cancel context.CancelFunc
	fail   map[string]error
	// cancelSnapshotAfterWrite cancels once, on the first snapshot observed
	// after the developer wrote the attempt.
	cancelSnapshotAfterWrite bool
	// cancelVerifyAfterWrite cancels once, on the first verification observed
	// after the developer wrote the attempt.
	cancelVerifyAfterWrite bool
	// cancelVerifyAfterApproval cancels once, on the first verification
	// observed after the reviewer approved.
	cancelVerifyAfterApproval bool
	fired                     map[string]bool
	reviews                   int
}

func newGatedWorkspace() *gatedWorkspace {
	return &gatedWorkspace{memoryWorkspace: &memoryWorkspace{}, fail: map[string]error{}}
}

// once reports whether a one-shot trigger must fire on this call.
func (w *gatedWorkspace) once(key string, condition bool) bool {
	if !condition {
		return false
	}
	if w.fired[key] {
		return false
	}
	if w.fired == nil {
		w.fired = map[string]bool{}
	}
	w.fired[key] = true
	return true
}

func (w *gatedWorkspace) Verify(ctx context.Context, dir string, b Baseline) error {
	w.log = append(w.log, "verify")
	if w.once("verify-after-write", w.cancelVerifyAfterWrite && w.state != "") ||
		w.once("verify-after-approval", w.cancelVerifyAfterApproval && w.reviews > 0) {
		w.cancel()
	}
	if err := w.fail["verify"]; err != nil {
		return err
	}
	return w.memoryWorkspace.Verify(ctx, dir, b)
}

func (w *gatedWorkspace) Snapshot(ctx context.Context, dir string, b Baseline) (Snapshot, error) {
	w.log = append(w.log, "snapshot")
	if w.once("snapshot-after-write", w.cancelSnapshotAfterWrite && w.state != "") {
		w.cancel()
	}
	if err := w.fail["snapshot"]; err != nil {
		return Snapshot{}, err
	}
	return w.memoryWorkspace.Snapshot(ctx, dir, b)
}

func (w *gatedWorkspace) Diff(ctx context.Context, dir string, b Baseline, s Snapshot) (Comparison, error) {
	w.log = append(w.log, "diff")
	if err := w.fail["diff"]; err != nil {
		return Comparison{}, err
	}
	return w.memoryWorkspace.Diff(ctx, dir, b, s)
}

// Workspace-side triggers fire by observable workflow state instead of
// counting internal working-tree reads: each cancellation lands once, on
// the first matching call observed after the attempt content was written or
// after the reviewer approved.
func TestRunCancellationDuringWorkspaceCalls(t *testing.T) {
	setup := func() (context.Context, context.CancelFunc, *gatedWorkspace) {
		ctx, cancel := context.WithCancel(context.Background())
		w := newGatedWorkspace()
		w.cancel = cancel
		return ctx, cancel, w
	}
	t.Run("cancel during expected snapshot capture", func(t *testing.T) {
		ctx, cancel, w := setup()
		defer cancel()
		w.cancelSnapshotAfterWrite = true
		result := Run(ctx, RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, depsDeps(w))
		if result.State != domain.Interrupted || result.Reason != "context canceled" {
			t.Fatalf("result=%+v", result)
		}
		if len(w.log) == 0 || w.log[len(w.log)-1] != "snapshot" {
			t.Fatalf("workspace calls=%v: work continued after cancellation", w.log)
		}
	})
	t.Run("cancel during workspace stability verification", func(t *testing.T) {
		ctx, cancel, w := setup()
		defer cancel()
		w.cancelVerifyAfterWrite = true
		result := Run(ctx, RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, depsDeps(w))
		if result.State != domain.Interrupted || result.Reason != "context canceled" {
			t.Fatalf("result=%+v", result)
		}
		if len(w.log) == 0 || w.log[len(w.log)-1] != "verify" {
			t.Fatalf("workspace calls=%v: work continued after cancellation", w.log)
		}
	})
	t.Run("cancel during verification after approval", func(t *testing.T) {
		ctx, cancel, w := setup()
		defer cancel()
		w.cancelVerifyAfterApproval = true
		result := Run(ctx, RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, depsDeps(w))
		if w.reviews != 1 {
			t.Fatalf("reviews=%d", w.reviews)
		}
		// The approval and every passed verification do not produce an
		// accepted result once the context has been canceled.
		if result.State != domain.Interrupted || result.Review != nil {
			t.Fatalf("result=%+v review=%+v", result, result.Review)
		}
	})
	t.Run("snapshot returns wrapped cancellation", func(t *testing.T) {
		ctx, _, w := setup()
		w.fail["snapshot"] = fmt.Errorf("git killed: %w", context.Canceled)
		result := Run(ctx, RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, depsDeps(w))
		if result.State != domain.Interrupted || result.Reason != "context canceled" {
			t.Fatalf("result=%+v", result)
		}
	})
	t.Run("diff returns wrapped cancellation", func(t *testing.T) {
		ctx, _, w := setup()
		w.fail["diff"] = fmt.Errorf("git killed: %w", context.Canceled)
		result := Run(ctx, RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, depsDeps(w))
		if result.State != domain.Interrupted || result.Reason != "context canceled" {
			t.Fatalf("result=%+v", result)
		}
	})
	t.Run("verify returns wrapped deadline", func(t *testing.T) {
		ctx, _, w := setup()
		w.fail["verify"] = fmt.Errorf("git killed: %w", context.DeadlineExceeded)
		result := Run(ctx, RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, depsDeps(w))
		if result.State != domain.Failed || result.Reason != "timeout" {
			t.Fatalf("result=%+v", result)
		}
	})
}

// depsDeps rebuilds the dependency set used by the workspace-cancellation
// subtests. The reviewer call is counted on the workspace so subtests can
// assert that no review ran after a terminal outcome.
func depsDeps(w Workspace) Dependencies {
	return Dependencies{
		Workspace: w,
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
			return PlanResult{Plan: "plan"}, nil
		}),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			if mw, ok := w.(*gatedWorkspace); ok {
				mw.write("v1")
			}
			return DeveloperResult{}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			if mw, ok := w.(*gatedWorkspace); ok {
				mw.reviews++
			}
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
	}
}

// failingWorkspace injects errors into individual Workspace operations.
// The snapshot failure is armed by an observable workflow state: it fires on
// the first snapshot captured after the developer wrote the attempt, so
// stability probes of earlier stages still succeed without counting
// internal working-tree reads.
type failingWorkspace struct {
	*memoryWorkspace
	baseline           error
	snapshotAfterWrite error
	diff               error
}

func (w *failingWorkspace) Baseline(context.Context, string) (Baseline, error) {
	if w.baseline != nil {
		return Baseline{}, w.baseline
	}
	return w.memoryWorkspace.Baseline(context.Background(), "")
}

func (w *failingWorkspace) Snapshot(ctx context.Context, dir string, b Baseline) (Snapshot, error) {
	if w.snapshotAfterWrite != nil && w.state != "" {
		return Snapshot{}, w.snapshotAfterWrite
	}
	return w.memoryWorkspace.Snapshot(ctx, dir, b)
}

func (w *failingWorkspace) Diff(ctx context.Context, dir string, b Baseline, s Snapshot) (Comparison, error) {
	if w.diff != nil {
		return Comparison{}, w.diff
	}
	return w.memoryWorkspace.Diff(ctx, dir, b, s)
}

// Every dependency failure maps to a safe report reason: recognized
// workspace conditions get their specific phrase, everything else collapses
// to the stage fallback, and raw infrastructure error text never surfaces.
func TestRunSafeReasonsForDependencyFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		dep     string
		err     error
		develop func(*int) error
		want    string
		noRaw   string
	}{
		{name: "missing HEAD", dep: "baseline", err: fmt.Errorf("%w", ErrNoHead), want: "repository has no HEAD"},
		{name: "dirty repository", dep: "baseline", err: fmt.Errorf("%w", ErrDirtyWorkspace), want: "working tree and index must be clean"},
		{name: "snapshot error", dep: "snapshot", err: errors.New("cannot write snapshot tree: fatal: not a tree object"), want: "snapshot failed", noRaw: "fatal"},
		{name: "unsupported binary change", dep: "diff", err: fmt.Errorf("%w: secret", ErrBinaryChange), want: "binary changes are not supported", noRaw: "secret"},
		{name: "planning failure", dep: "plan", err: errors.New("provider socket closed"), want: "planning failed", noRaw: "socket"},
		{name: "implementation failure", dep: "develop", err: errors.New("agent crashed"), want: "implementation failed", noRaw: "crashed"},
		{name: "check failure", dep: "check", err: errors.New("cannot spawn"), want: "check failed", noRaw: "spawn"},
		{name: "review failure", dep: "review", err: errors.New("connection reset"), want: "review failed", noRaw: "reset"},
		{name: "fix failure", dep: "fix", err: errors.New("agent crashed again"), want: "fix failed", noRaw: "crashed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			workspace := &failingWorkspace{memoryWorkspace: &memoryWorkspace{}}
			switch tc.dep {
			case "baseline":
				workspace.baseline = tc.err
			case "snapshot":
				workspace.snapshotAfterWrite = tc.err
			case "diff":
				workspace.diff = tc.err
			}
			deps := Dependencies{
				Workspace: workspace,
				Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
					calls = append(calls, "plan")
					if tc.dep == "plan" {
						return PlanResult{}, tc.err
					}
					return PlanResult{Plan: "plan"}, nil
				}),
				Developer: developerStub(func(_ context.Context, req DeveloperRequest) (DeveloperResult, error) {
					calls = append(calls, string(req.Phase))
					if tc.dep == "develop" && req.Phase == Implement {
						return DeveloperResult{}, tc.err
					}
					if tc.dep == "fix" && req.Phase == Fix {
						return DeveloperResult{}, tc.err
					}
					workspace.write("v1")
					return DeveloperResult{}, nil
				}),
				Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
					calls = append(calls, "check")
					if tc.dep == "check" {
						return CheckResult{}, tc.err
					}
					return CheckResult{ExitCode: 0}, nil
				}),
				Checks: []CheckSpec{{Name: "test", Argv: []string{"test"}}},
				Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
					calls = append(calls, "review")
					if tc.dep == "review" {
						return ReviewResult{}, tc.err
					}
					if tc.dep == "fix" {
						return ReviewResult{Raw: `{"verdict":"request-changes","findings":["fix it"]}`}, nil
					}
					return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
				}),
			}
			result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, deps)
			if result.State != domain.Failed || result.Reason != tc.want {
				t.Fatalf("result=%+v, want failed/%s (calls=%v)", result, tc.want, calls)
			}
			if tc.noRaw != "" && strings.Contains(result.Reason, tc.noRaw) {
				t.Fatalf("raw infrastructure text leaked into reason: %q", result.Reason)
			}
			if tc.dep == "baseline" && len(calls) != 0 {
				t.Fatalf("planner ran after baseline failure: %v", calls)
			}
			if tc.dep == "fix" {
				found := false
				for _, rec := range result.History {
					if rec.Stage == "fix" && rec.Failed && rec.Attempt == 1 {
						found = true
					}
				}
				if !found {
					t.Fatalf("no failed fix record: %+v", result.History)
				}
			}
		})
	}
}

// Every stage that started and finished with an error stays in the run
// history, marked as failed, together with the safe stop reason.
func TestRunRecordsFailedStagesInHistory(t *testing.T) {
	for _, tc := range []struct {
		name       string
		dep        string
		emptyPlan  bool
		wantStage  string
		wantReason string
	}{
		{name: "planning error", dep: "plan", wantStage: "plan", wantReason: "planning failed"},
		{name: "empty plan", emptyPlan: true, wantStage: "plan", wantReason: "planning failed"},
		{name: "implementation error", dep: "develop", wantStage: "implement", wantReason: "implementation failed"},
		{name: "check error", dep: "check", wantStage: "check", wantReason: "check failed"},
		{name: "review error", dep: "review", wantStage: "review", wantReason: "review failed"},
		{name: "fix error", dep: "fix", wantStage: "fix", wantReason: "fix failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			developCalls := 0
			workspace := &memoryWorkspace{}
			deps := Dependencies{
				Workspace: workspace,
				Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) {
					if tc.dep == "plan" {
						return PlanResult{}, errors.New("boom")
					}
					if tc.emptyPlan {
						return PlanResult{Plan: "  \n\t"}, nil
					}
					return PlanResult{Plan: "plan"}, nil
				}),
				Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
					developCalls++
					if (tc.dep == "develop" && developCalls == 1) || (tc.dep == "fix" && developCalls == 2) {
						return DeveloperResult{}, errors.New("boom")
					}
					workspace.write(fmt.Sprintf("v%d", developCalls))
					return DeveloperResult{}, nil
				}),
				Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
					if tc.dep == "check" {
						return CheckResult{}, errors.New("boom")
					}
					return CheckResult{ExitCode: 0}, nil
				}),
				Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
					if tc.dep == "review" {
						return ReviewResult{}, errors.New("boom")
					}
					return ReviewResult{Raw: `{"verdict":"request-changes","findings":["fix it"]}`}, nil
				}),
				Checks: []CheckSpec{{Name: "test", Argv: []string{"test"}}},
			}
			result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, deps)
			if result.State != domain.Failed || result.Reason != tc.wantReason {
				t.Fatalf("result=%+v, want failed/%s", result, tc.wantReason)
			}
			if strings.Contains(result.Reason, "boom") {
				t.Fatalf("raw error text leaked: %q", result.Reason)
			}
			var record *StageRecord
			for i := range result.History {
				if result.History[i].Stage == tc.wantStage {
					record = &result.History[i]
				}
			}
			if record == nil || !record.Failed {
				t.Fatalf("history=%+v: no failed %s record", result.History, tc.wantStage)
			}
		})
	}
}

// Successful completion without any fix: one writing attempt, one check
// pass, one approval, and no fix attempt anywhere in the run history.
func TestRunSucceedsWithoutFixes(t *testing.T) {
	workspace := &memoryWorkspace{}
	var phases []DevelopmentPhase
	checkCalls, reviewCalls := 0, 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(_ context.Context, req DeveloperRequest) (DeveloperResult, error) {
			phases = append(phases, req.Phase)
			workspace.write("v1")
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			checkCalls++
			return CheckResult{ExitCode: 0}, nil
		}),
		Checks: []CheckSpec{{Name: "test", Argv: []string{"go", "test"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			reviewCalls++
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Accepted || result.Review == nil || result.Review.Verdict != domain.Approve {
		t.Fatalf("result=%+v", result)
	}
	if !reflect.DeepEqual(phases, []DevelopmentPhase{Implement}) || checkCalls != 1 || reviewCalls != 1 {
		t.Fatalf("phases=%v checks=%d reviews=%d", phases, checkCalls, reviewCalls)
	}
	for _, record := range result.History {
		if record.Stage == "fix" {
			t.Fatalf("fix stage ran without any failure: %+v", record)
		}
	}
}

// The common fix budget can be exhausted purely by reviewer rejections:
// every rejected attempt still gets its fix until the budget is spent, and
// the run ends rejected with the last verdict, the attempt diff and the
// changed paths.
func TestRunBudgetExhaustedByReviewerRejections(t *testing.T) {
	workspace := &memoryWorkspace{}
	var phases []DevelopmentPhase
	checkCalls, reviewCalls := 0, 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(_ context.Context, req DeveloperRequest) (DeveloperResult, error) {
			phases = append(phases, req.Phase)
			workspace.write(fmt.Sprintf("v%d", len(phases)))
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			checkCalls++
			return CheckResult{ExitCode: 0}, nil
		}),
		Checks: []CheckSpec{{Name: "test", Argv: []string{"go", "test"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			reviewCalls++
			return ReviewResult{Raw: `{"verdict":"request-changes","findings":["Rewrite this section"]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Rejected || result.Reason != "fix limit reached" {
		t.Fatalf("result=%+v", result)
	}
	// The default budget of two fixes yields exactly one implement and two
	// fix attempts, each with its own check pass and review.
	if !reflect.DeepEqual(phases, []DevelopmentPhase{Implement, Fix, Fix}) || checkCalls != 3 || reviewCalls != 3 {
		t.Fatalf("phases=%v checks=%d reviews=%d", phases, checkCalls, reviewCalls)
	}
	if result.Review == nil || result.Review.Verdict != domain.RequestChanges {
		t.Fatalf("result review=%+v", result.Review)
	}
	if result.Diff == "" || len(result.ChangedPaths) == 0 {
		t.Fatalf("rejected result lost the attempt comparison: %+v", result)
	}
	fixes := 0
	for _, record := range result.History {
		if record.Stage == "fix" {
			fixes++
		}
	}
	if fixes != 2 {
		t.Fatalf("fix records=%d", fixes)
	}
}

// The common fix budget can be exhausted purely by failed checks: every
// attempt restarts the checks from the first command, the reviewer never
// runs, and the run ends rejected while keeping the attempt comparison.
func TestRunBudgetExhaustedByFailedChecks(t *testing.T) {
	workspace := &memoryWorkspace{}
	var phases []DevelopmentPhase
	checkCalls, reviewCalls := 0, 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(_ context.Context, req DeveloperRequest) (DeveloperResult, error) {
			phases = append(phases, req.Phase)
			workspace.write(fmt.Sprintf("v%d", len(phases)))
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			checkCalls++
			return CheckResult{ExitCode: 1, Diagnostics: "still failing"}, nil
		}),
		Checks: []CheckSpec{{Name: "test", Argv: []string{"go", "test"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			reviewCalls++
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Rejected || result.Reason != "fix limit reached" || reviewCalls != 0 {
		t.Fatalf("result=%+v reviews=%d", result, reviewCalls)
	}
	if !reflect.DeepEqual(phases, []DevelopmentPhase{Implement, Fix, Fix}) || checkCalls != 3 {
		t.Fatalf("phases=%v checks=%d", phases, checkCalls)
	}
	if result.Review != nil || result.Diff == "" || len(result.ChangedPaths) == 0 {
		t.Fatalf("rejected result=%+v", result)
	}
}

// The two fixes of the common budget are shared across failure kinds: the
// first fix answers a failed check, the second answers review findings, and
// after the budget is spent neither a third fix nor a further check pass
// runs, even though the last check failed again.
func TestRunMixedCycleExhaustsCommonBudgetWithoutThirdFix(t *testing.T) {
	workspace := &memoryWorkspace{}
	var phases []DevelopmentPhase
	var executed []string
	reviewCalls := 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(_ context.Context, req DeveloperRequest) (DeveloperResult, error) {
			phases = append(phases, req.Phase)
			workspace.write(fmt.Sprintf("v%d", len(phases)))
			return DeveloperResult{}, nil
		}),
		Checker: checkerStub(func(_ context.Context, req CheckRequest) (CheckResult, error) {
			executed = append(executed, req.Check.Name)
			switch len(executed) {
			case 1, 5:
				// The first pass fails immediately; the third pass fails
				// again after the budget is spent.
				return CheckResult{ExitCode: 1, Stderr: "Check failed"}, nil
			case 2, 3, 4:
				// The second pass executes every command successfully.
				return CheckResult{ExitCode: 0}, nil
			default:
				t.Fatalf("a further check ran after the budget was spent: %v", executed)
				return CheckResult{}, nil
			}
		}),
		Checks: []CheckSpec{
			{Name: "one", Argv: []string{"one"}},
			{Name: "two", Argv: []string{"two"}},
			{Name: "three", Argv: []string{"three"}},
		},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			reviewCalls++
			return ReviewResult{Raw: `{"verdict":"request-changes","findings":["Fix this issue"]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Rejected || result.Reason != "fix limit reached" {
		t.Fatalf("result=%+v", result)
	}
	// check → fix → (check × 3) → review → fix → check: the first fix
	// follows the failed check, the second follows the review findings, and
	// the failing check of the third pass is the last executed command.
	if got, want := strings.Join(executed, ","), "one,one,two,three,one"; got != want {
		t.Fatalf("executed=%q, want %q", got, want)
	}
	if !reflect.DeepEqual(phases, []DevelopmentPhase{Implement, Fix, Fix}) || reviewCalls != 1 {
		t.Fatalf("phases=%v reviews=%d", phases, reviewCalls)
	}
}

// An executor claim that a failing check already existed before the change
// never turns the non-zero exit into a passing check: the failure stays a
// quality verdict, no review is requested and the run ends rejected.
func TestRunExecutorClaimOfPreexistingErrorDoesNotPassCheck(t *testing.T) {
	workspace := &memoryWorkspace{}
	reviewerCalled := false
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.WithMaxFixes(0)}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			workspace.write("v1")
			// The executor reports the error as pre-existing and asks for
			// the check to be treated as passing anyway.
			return DeveloperResult{Summary: "The error predates the change, so the check can be considered passed"}, nil
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			return CheckResult{ExitCode: 1, Diagnostics: "missing greeting"}, nil
		}),
		Checks: []CheckSpec{{Name: "greeting", Argv: []string{"check", "greeting"}}},
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			reviewerCalled = true
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Rejected || result.Reason != "fix limit reached" || reviewerCalled {
		t.Fatalf("result=%+v reviewer=%v", result, reviewerCalled)
	}
	// The failed check stays failed in the run history; no result is ever
	// recorded as passed because of the executor's claim.
	failed := false
	for _, record := range result.History {
		if record.Stage != "check" || record.Check == nil {
			continue
		}
		if record.Check.ExitCode == 1 {
			failed = true
		}
		if record.Check.ExitCode == 0 {
			t.Fatalf("the claimed pre-existing error became a passed check: %+v", record)
		}
	}
	if !failed {
		t.Fatal("no failed check record in the run history")
	}
}

// An approval over a changed snapshot can never end in unverified, even
// when no checks are configured: unverified requires a valid approval over
// the current snapshot, so the run fails as a technical integrity violation.
func TestRunApprovalOverChangedSnapshotIsNeverUnverified(t *testing.T) {
	workspace := &statefulWorkspace{content: "clean"}
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			workspace.content = "v1"
			return DeveloperResult{}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			// The reviewer changes the working copy and still approves; with
			// no checks configured the only alternative outcome would be
			// unverified.
			workspace.content = "approved-state-gone"
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Failed || result.Review != nil || !strings.HasPrefix(result.Reason, "workspace changed") {
		t.Fatalf("result=%+v", result)
	}
}

// A technical error after a partially performed implement keeps the written
// state, ends the run immediately, triggers no automatic re-implementation
// and calls no later executor.
func TestRunPartialImplementErrorKeepsWrittenStateAndStops(t *testing.T) {
	workspace := &memoryWorkspace{}
	developCalls, checkCalls, reviewCalls := 0, 0, 0
	result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, Dependencies{
		Planner: plannerStub(func(context.Context, PlanRequest) (PlanResult, error) { return PlanResult{Plan: "plan"}, nil }),
		Developer: developerStub(func(context.Context, DeveloperRequest) (DeveloperResult, error) {
			developCalls++
			workspace.write("partial")
			return DeveloperResult{}, errors.New("agent crashed")
		}),
		Checker: checkerStub(func(context.Context, CheckRequest) (CheckResult, error) {
			checkCalls++
			return CheckResult{ExitCode: 0}, nil
		}),
		Reviewer: reviewerStub(func(context.Context, ReviewRequest) (ReviewResult, error) {
			reviewCalls++
			return ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	})
	if result.State != domain.Failed || result.Reason != "implementation failed" || strings.Contains(result.Reason, "crashed") {
		t.Fatalf("result=%+v", result)
	}
	if developCalls != 1 || checkCalls != 0 || reviewCalls != 0 {
		t.Fatalf("develop=%d check=%d review=%d", developCalls, checkCalls, reviewCalls)
	}
	// The partially written state is preserved, not rolled back.
	if workspace.state != "partial" {
		t.Fatalf("partial state lost: %q", workspace.state)
	}
	// The started implement stage stays in the history as failed, and no fix
	// attempt follows it.
	for _, record := range result.History {
		if record.Stage == "implement" && !record.Failed {
			t.Fatalf("implement record not marked failed: %+v", record)
		}
		if record.Stage == "fix" {
			t.Fatalf("fix ran after the failed implement: %+v", record)
		}
	}
}
