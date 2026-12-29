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

// checkerStub executes one configured command per call.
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
				return ReviewResult{Raw: `{"verdict":"request-changes","findings":["переименовать переменную"]}`}, nil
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
		strings.Join(reviewFix.FixContext.Findings, "|") != "переименовать переменную" {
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
	} {
		deps.Checks = checks
		result := Run(context.Background(), RunRequest{Task: "task", Workdir: "work", Policy: domain.DefaultPolicy()}, deps)
		if result.State != domain.Failed || !strings.HasPrefix(result.Reason, "invalid check command") || plannerCalled {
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

func TestRunCapturesSnapshotOnceAndDerivesDiffFromIt(t *testing.T) {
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
