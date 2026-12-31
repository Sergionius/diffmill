package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

func TestExitCode(t *testing.T) {
	for _, tc := range []struct {
		state domain.State
		code  int
	}{
		{domain.Accepted, 0}, {domain.AcceptedWithBaseline, 0}, {domain.Rejected, 1}, {domain.Failed, 1},
		{domain.Unverified, 3}, {domain.Interrupted, 130},
	} {
		if got := ExitCode(tc.state); got != tc.code {
			t.Errorf("state=%s: got %d, want %d", tc.state, got, tc.code)
		}
	}
}

func TestRunRejectsInvalidSyntaxBeforeDependencies(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"run", "unknown", "task"}, t.TempDir(), "test", &out, &errOut, engine.Dependencies{})
	if code != 2 || !strings.Contains(errOut.String(), "run feature <task>") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
}

func TestHelpMatchesM5CommandSyntax(t *testing.T) {
	for _, want := range []string{
		"diffmill init",
		"diffmill run feature <task>",
		"--planner pi|claude|codex|omp|opencode",
		"--developer pi|claude|codex|omp|opencode",
		"--reviewer pi|claude|codex|omp|opencode",
		"--planner-model MODEL",
		"--developer-model MODEL",
		"--reviewer-model MODEL",
		"diffmill status [run-id]",
		"diffmill logs <run-id> [--attempt N]",
		"diffmill resume <run-id> [--continue-partial]",
		"--check 'command [args...]'",
		"processor: [program, arg...]",
		"accepted_with_baseline (exit 0)",
	} {
		if !strings.Contains(Help, want) {
			t.Fatalf("help missing %q: %s", want, Help)
		}
	}
	if strings.Contains(Help, "resume <run-id> [--developer") {
		t.Fatalf("help advertises unsupported resume provider flags: %s", Help)
	}
}

func TestHelpDocumentsOnlyParserSupportedOptions(t *testing.T) {
	for _, flag := range []string{"--planner-model", "--developer-model", "--reviewer-model", "--check"} {
		if _, err := ParseOptions([]string{"run", "feature", "task", flag, "openai-codex/gpt-5.2"}); err != nil {
			t.Fatalf("helped option %s is not accepted by parser: %v", flag, err)
		}
	}
}

type fnPlanner func(context.Context, engine.PlanRequest) (engine.PlanResult, error)

func (f fnPlanner) Plan(ctx context.Context, r engine.PlanRequest) (engine.PlanResult, error) {
	return f(ctx, r)
}

type fnDeveloper func(context.Context, engine.DeveloperRequest) (engine.DeveloperResult, error)

func (f fnDeveloper) Develop(ctx context.Context, r engine.DeveloperRequest) (engine.DeveloperResult, error) {
	return f(ctx, r)
}

type fnReviewer func(context.Context, engine.ReviewRequest) (engine.ReviewResult, error)

func (f fnReviewer) Review(ctx context.Context, r engine.ReviewRequest) (engine.ReviewResult, error) {
	return f(ctx, r)
}

// fakeWorkspace is an in-memory working copy: the state only moves when a
// development attempt writes it.
type fakeWorkspace struct{ state string }

func (w *fakeWorkspace) Baseline(context.Context, string) (engine.Baseline, error) {
	return engine.Baseline{Head: "head", Branch: "main", Index: "tree"}, nil
}
func (w *fakeWorkspace) Verify(context.Context, string, engine.Baseline) error { return nil }
func (w *fakeWorkspace) Snapshot(_ context.Context, _ string, b engine.Baseline) (engine.Snapshot, error) {
	if w.state == "" {
		return engine.Snapshot{ID: b.Index}, nil
	}
	return engine.Snapshot{ID: b.Index + "-" + w.state}, nil
}
func (w *fakeWorkspace) Diff(_ context.Context, _ string, b engine.Baseline, s engine.Snapshot) (engine.Comparison, error) {
	if s.ID == b.Index {
		return engine.Comparison{}, nil
	}
	return engine.Comparison{Diff: "diff", ChangedPaths: []string{"feature.txt"}}, nil
}

// The CLI wires stderr as the engine warning sink, so the skipped-checks
// warning is observable there before the first executor runs.
func TestRunWarnsAboutSkippedChecksBeforePlanning(t *testing.T) {
	var out, errOut bytes.Buffer
	warningAtPlanner := ""
	var reviewed engine.ReviewRequest
	workspace := &fakeWorkspace{}
	deps := engine.Dependencies{
		Planner: fnPlanner(func(context.Context, engine.PlanRequest) (engine.PlanResult, error) {
			warningAtPlanner = errOut.String()
			return engine.PlanResult{Plan: "plan"}, nil
		}),
		Developer: fnDeveloper(func(context.Context, engine.DeveloperRequest) (engine.DeveloperResult, error) {
			workspace.state = "v1"
			return engine.DeveloperResult{}, nil
		}),
		Reviewer: fnReviewer(func(_ context.Context, req engine.ReviewRequest) (engine.ReviewResult, error) {
			reviewed = req
			return engine.ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	}
	code := Run(context.Background(), []string{"run", "feature", "task"}, t.TempDir(), "test", &out, &errOut, deps)
	if code != 3 {
		t.Fatalf("code=%d out=%q errOut=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(warningAtPlanner, "checks: skipped") {
		t.Fatalf("warning was not emitted before the planner call: %q", warningAtPlanner)
	}
	if strings.Count(errOut.String(), "checks: skipped") != 1 {
		t.Fatalf("errOut=%q", errOut.String())
	}
	if !strings.Contains(out.String(), "state: unverified") || !strings.Contains(out.String(), "duration: ") {
		t.Fatalf("report=%q", out.String())
	}
	if len(reviewed.Checks) != 1 || !reviewed.Checks[0].Skipped {
		t.Fatalf("review checks=%+v", reviewed.Checks)
	}
}

func TestRunJSONOmitsDurationAndAdditionalReportText(t *testing.T) {
	var out, errOut bytes.Buffer
	workspace := &fakeWorkspace{}
	deps := engine.Dependencies{
		Planner: fnPlanner(func(context.Context, engine.PlanRequest) (engine.PlanResult, error) {
			return engine.PlanResult{Plan: "plan"}, nil
		}),
		Developer: fnDeveloper(func(context.Context, engine.DeveloperRequest) (engine.DeveloperResult, error) {
			workspace.state = "v1"
			return engine.DeveloperResult{}, nil
		}),
		Reviewer: fnReviewer(func(context.Context, engine.ReviewRequest) (engine.ReviewResult, error) {
			return engine.ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
		Workspace: workspace,
	}
	Run(context.Background(), []string{"run", "feature", "task", "--json"}, t.TempDir(), "test", &out, &errOut, deps)
	var response map[string]any
	if err := json.Unmarshal(out.Bytes(), &response); err != nil {
		t.Fatalf("invalid JSON output: %v: %q", err, out.String())
	}
	if strings.Contains(out.String(), "duration:") || strings.Contains(out.String(), "state:") || strings.Contains(strings.TrimSpace(out.String()), "\n") {
		t.Fatalf("JSON output contains text report: %q", out.String())
	}
	if strings.Contains(out.String(), `"duration"`) {
		t.Fatalf("JSON output contains duration field: %q", out.String())
	}
}
