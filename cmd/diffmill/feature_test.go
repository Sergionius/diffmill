package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/adapters/git"
	"github.com/Sergionius/diffmill/internal/cli"
	"github.com/Sergionius/diffmill/internal/engine"
)

type featureActors struct {
	calls   []string
	plans   []engine.PlanRequest
	devs    []engine.DeveloperRequest
	checks  []engine.CheckResult
	reviews []string
}

func TestFeatureKeepsBaselineAcrossAttempts(t *testing.T) {
	dir := newFeatureRepository(t)
	workspace := git.Workspace{}
	baseline, err := workspace.Baseline(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "first.txt"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	first, err := workspace.Snapshot(context.Background(), dir, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "second.txt"), []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	second, err := workspace.Diff(context.Background(), dir, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == baseline.Index || second == "" || !strings.Contains(second, "first.txt") || !strings.Contains(second, "second.txt") {
		t.Fatalf("baseline was not preserved: first=%q diff=%q", first.ID, second)
	}
}

func TestFeatureRejectsFixWithoutProgressAgainstPreviousSnapshot(t *testing.T) {
	dir := newFeatureRepository(t)
	workspace := git.Workspace{}
	baseline, err := workspace.Baseline(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "changed.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := workspace.Snapshot(context.Background(), dir, baseline)
	if err != nil {
		t.Fatal(err)
	}
	after, err := workspace.Snapshot(context.Background(), dir, baseline)
	if err != nil {
		t.Fatal(err)
	}
	diff, err := workspace.Diff(context.Background(), dir, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if before.ID != after.ID || diff == "" {
		t.Fatalf("expected unchanged attempt with non-empty baseline diff: before=%q after=%q diff=%q", before.ID, after.ID, diff)
	}
}

func TestFeatureFixesThenApproves(t *testing.T) {
	dir := newFeatureRepository(t)
	actors := &featureActors{}
	deps := cli.Dependencies{
		Workspace: git.Workspace{},
		Planner: plannerFunc(func(ctx context.Context, req engine.PlanRequest) (engine.PlanResult, error) {
			actors.calls = append(actors.calls, "plan")
			actors.plans = append(actors.plans, req)
			return engine.PlanResult{Plan: "Добавить имя и приветствие"}, nil
		}),
		Developer: developerFunc(func(ctx context.Context, req engine.DeveloperRequest) (engine.DeveloperResult, error) {
			actors.calls = append(actors.calls, map[engine.DevelopmentPhase]string{engine.Implement: "implement", engine.Fix: "fix"}[req.Phase])
			actors.devs = append(actors.devs, req)
			content := "Ada"
			if req.Phase == engine.Fix && len(actors.devs) == 2 {
				content = "hello Ada"
			}
			if req.Phase == engine.Fix && len(actors.devs) == 3 {
				content = "hello Ada!"
			}
			if err := os.WriteFile(filepath.Join(req.Workdir, "greeting.txt"), []byte(content), 0o644); err != nil {
				return engine.DeveloperResult{}, err
			}
			return engine.DeveloperResult{}, nil
		}),
		Checker: checkerFunc(func(ctx context.Context, req engine.CheckRequest) (engine.CheckResult, error) {
			actors.calls = append(actors.calls, "check")
			data, _ := os.ReadFile(filepath.Join(req.Workdir, "greeting.txt"))
			if !strings.Contains(string(data), "hello") {
				r := engine.CheckResult{ExitCode: 1, Diagnostics: "missing greeting"}
				actors.checks = append(actors.checks, r)
				return r, nil
			}
			r := engine.CheckResult{ExitCode: 0}
			actors.checks = append(actors.checks, r)
			return r, nil
		}),
		Reviewer: reviewerFunc(func(ctx context.Context, req engine.ReviewRequest) (engine.ReviewResult, error) {
			actors.calls = append(actors.calls, "review")
			response := `{"verdict":"request-changes","findings":["Добавить !"]}`
			if len(actors.reviews) > 0 {
				response = `{"verdict":"approve","findings":[]}`
			}
			actors.reviews = append(actors.reviews, response)
			return engine.ReviewResult{Raw: response}, nil
		}),
	}
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), []string{"run", "feature", "Добавить приветствие по имени"}, dir, &out, &errOut, deps)
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "state: accepted") {
		t.Fatalf("report=%q", out.String())
	}
	if got, want := strings.Join(actors.calls, " → "), "plan → implement → check → fix → check → review → fix → check → review"; got != want {
		t.Fatalf("calls=%q, want %q", got, want)
	}
	if got := string(mustRead(t, filepath.Join(dir, "greeting.txt"))); got != "hello Ada!" {
		t.Fatalf("content=%q", got)
	}
	if actors.plans[0].Task != "Добавить приветствие по имени" || actors.plans[0].Workdir != dir {
		t.Fatalf("bad plan request: %+v", actors.plans[0])
	}
	if actors.devs[1].Reason != "missing greeting" || actors.devs[2].Reason != "Добавить !" {
		t.Fatalf("reasons: %q, %q", actors.devs[1].Reason, actors.devs[2].Reason)
	}
	if !strings.Contains(actors.devs[1].Diff, "Ada") || !strings.Contains(actors.devs[2].Diff, "hello Ada") || actors.devs[2].Task == "" || actors.devs[2].Plan == "" {
		t.Fatalf("incomplete fix context: %+v", actors.devs[2])
	}
	if len(actors.reviews) != 2 || actors.reviews[0] != `{"verdict":"request-changes","findings":["Добавить !"]}` || actors.reviews[1] != `{"verdict":"approve","findings":[]}` {
		t.Fatalf("reviews=%v", actors.reviews)
	}
	if !reflect.DeepEqual(actors.checks, []engine.CheckResult{{ExitCode: 1, Diagnostics: "missing greeting"}, {ExitCode: 0}, {ExitCode: 0}}) {
		t.Fatalf("checks=%+v", actors.checks)
	}
	if strings.Contains(errOut.String(), "missing greeting") {
		t.Fatalf("raw diagnostics leaked: %q", errOut.String())
	}
	before := strings.TrimSpace(string(runGitOutput(t, dir, "status", "--porcelain")))
	if before != "M greeting.txt" {
		t.Fatalf("unexpected worktree status: %q", before)
	}
	if strings.TrimSpace(string(runGitOutput(t, dir, "diff", "--cached"))) != "" {
		t.Fatal("index changed")
	}
	if strings.TrimSpace(string(runGitOutput(t, dir, "rev-parse", "HEAD"))) == "" {
		t.Fatal("HEAD missing")
	}
}

type plannerFunc func(context.Context, engine.PlanRequest) (engine.PlanResult, error)

func (f plannerFunc) Plan(ctx context.Context, r engine.PlanRequest) (engine.PlanResult, error) {
	return f(ctx, r)
}

type developerFunc func(context.Context, engine.DeveloperRequest) (engine.DeveloperResult, error)

func (f developerFunc) Develop(ctx context.Context, r engine.DeveloperRequest) (engine.DeveloperResult, error) {
	return f(ctx, r)
}

type checkerFunc func(context.Context, engine.CheckRequest) (engine.CheckResult, error)

func (f checkerFunc) Check(ctx context.Context, r engine.CheckRequest) ([]engine.CheckResult, error) {
	result, err := f(ctx, r)
	if err != nil {
		return nil, err
	}
	return []engine.CheckResult{result}, nil
}

type reviewerFunc func(context.Context, engine.ReviewRequest) (engine.ReviewResult, error)

func (f reviewerFunc) Review(ctx context.Context, r engine.ReviewRequest) (engine.ReviewResult, error) {
	return f(ctx, r)
}

func newFeatureRepository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "Diffmill Test"}, {"config", "user.email", "diffmill@example.test"}, {"config", "commit.gpgsign", "false"}} {
		runGit(t, dir, args...)
	}
	if err := os.WriteFile(filepath.Join(dir, "greeting.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "greeting.txt")
	runGit(t, dir, "commit", "-q", "-m", "baseline")
	return dir
}
func runGitOutput(t *testing.T, dir string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(dir, "home"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_COUNT=0"}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}
func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(dir, "home"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_COUNT=0"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}
func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
