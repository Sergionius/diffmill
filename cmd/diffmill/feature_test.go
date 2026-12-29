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
	// The recorded snapshot stays immutable: its diff describes only the
	// state captured for it, not the later working copy change.
	firstComparison, err := workspace.Diff(context.Background(), dir, baseline, first)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == baseline.Index || !strings.Contains(firstComparison.Diff, "first.txt") || strings.Contains(firstComparison.Diff, "second.txt") {
		t.Fatalf("snapshot was not immutable: first=%q diff=%q", first.ID, firstComparison.Diff)
	}
	if !reflect.DeepEqual(firstComparison.ChangedPaths, []string{"first.txt"}) {
		t.Fatalf("changed paths=%v", firstComparison.ChangedPaths)
	}
	second, err := workspace.Snapshot(context.Background(), dir, baseline)
	if err != nil {
		t.Fatal(err)
	}
	secondComparison, err := workspace.Diff(context.Background(), dir, baseline, second)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(secondComparison.Diff, "first.txt") || !strings.Contains(secondComparison.Diff, "second.txt") {
		t.Fatalf("baseline was not preserved: diff=%q", secondComparison.Diff)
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
	comparison, err := workspace.Diff(context.Background(), dir, baseline, before)
	if err != nil {
		t.Fatal(err)
	}
	if before.ID != after.ID || comparison.Diff == "" || !reflect.DeepEqual(comparison.ChangedPaths, []string{"changed.txt"}) {
		t.Fatalf("expected unchanged attempt with non-empty baseline diff: before=%q after=%q diff=%q paths=%v", before.ID, after.ID, comparison.Diff, comparison.ChangedPaths)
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
		Checks: []engine.CheckSpec{{Name: "greeting", Argv: []string{"diffmill-test", "check-greeting"}}},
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
	code := cli.Run(context.Background(), []string{"run", "feature", "Добавить приветствие по имени"}, dir, "dev", &out, &errOut, deps)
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
	// The fix after the failed check carries the bounded check context with
	// the actual argv, exit and the assembled diagnostics, and no findings.
	checkFix := actors.devs[1].FixContext
	if checkFix == nil || checkFix.Check == nil || len(checkFix.Findings) != 0 || checkFix.Check.ExitCode != 1 || checkFix.Check.Diagnostics != "missing greeting" {
		t.Fatalf("check fix context=%+v", checkFix)
	}
	if !reflect.DeepEqual(checkFix.Check.Argv, []string{"diffmill-test", "check-greeting"}) {
		t.Fatalf("fix context argv=%v", checkFix.Check.Argv)
	}
	// The fix after the review carries only the current findings.
	reviewFix := actors.devs[2].FixContext
	if reviewFix == nil || reviewFix.Check != nil || !reflect.DeepEqual(reviewFix.Findings, []string{"Добавить !"}) {
		t.Fatalf("review fix context=%+v", reviewFix)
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

func TestFeatureRunFromNestedDirectoryControlsWholeRepository(t *testing.T) {
	dir := newFeatureRepository(t)
	for _, rel := range []string{"svc/api.txt", "svc/nested/launch.txt", "app/ui.txt"} {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(rel+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, dir, "add", "svc", "app")
	runGit(t, dir, "commit", "-q", "-m", "modules")
	nested := filepath.Join(dir, "svc", "nested")

	foreign := filepath.Join(dir, ".git", "foreign-index")
	if err := os.WriteFile(foreign, []byte("not a real index\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	foreignBefore, err := os.ReadFile(foreign)
	if err != nil {
		t.Fatal(err)
	}
	// Planted environment is visible to the production Git adapter used by
	// the engine run below; it must not leak into any Git operation.
	t.Setenv("GIT_INDEX_FILE", foreign)

	headBefore := string(runGitOutput(t, dir, "rev-parse", "HEAD"))
	treeBefore := string(runGitOutput(t, dir, "write-tree"))

	actors := &featureActors{}
	var reviewDiffs []string
	deps := cli.Dependencies{
		Workspace: git.Workspace{},
		Planner: plannerFunc(func(ctx context.Context, req engine.PlanRequest) (engine.PlanResult, error) {
			actors.calls = append(actors.calls, "plan")
			return engine.PlanResult{Plan: "Update both modules"}, nil
		}),
		Developer: developerFunc(func(ctx context.Context, req engine.DeveloperRequest) (engine.DeveloperResult, error) {
			actors.calls = append(actors.calls, "implement")
			// Changes land in the launch directory and in a sibling of it.
			if err := os.WriteFile(filepath.Join(dir, "svc", "api.txt"), []byte("api v2\n"), 0o644); err != nil {
				return engine.DeveloperResult{}, err
			}
			if err := os.WriteFile(filepath.Join(dir, "app", "ui.txt"), []byte("ui v2\n"), 0o644); err != nil {
				return engine.DeveloperResult{}, err
			}
			return engine.DeveloperResult{}, nil
		}),
		Checker: checkerFunc(func(ctx context.Context, req engine.CheckRequest) (engine.CheckResult, error) {
			actors.calls = append(actors.calls, "check")
			return engine.CheckResult{ExitCode: 0}, nil
		}),
		Checks: []engine.CheckSpec{{Name: "smoke", Argv: []string{"true"}}},
		Reviewer: reviewerFunc(func(ctx context.Context, req engine.ReviewRequest) (engine.ReviewResult, error) {
			actors.calls = append(actors.calls, "review")
			reviewDiffs = append(reviewDiffs, req.Diff)
			return engine.ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
	}
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), []string{"run", "feature", "Update both modules"}, nested, "dev", &out, &errOut, deps)
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "state: accepted") {
		t.Fatalf("report=%q", out.String())
	}
	if got, want := strings.Join(actors.calls, " → "), "plan → implement → check → review"; got != want {
		t.Fatalf("calls=%q, want %q", got, want)
	}
	if len(reviewDiffs) != 1 {
		t.Fatalf("reviews=%d", len(reviewDiffs))
	}
	// The change outside the original subdirectory is captured and approved.
	for _, path := range []string{"svc/api.txt", "app/ui.txt"} {
		if !strings.Contains(reviewDiffs[0], path) {
			t.Fatalf("review diff misses %s outside the launch directory: %q", path, reviewDiffs[0])
		}
	}
	if got := string(mustRead(t, filepath.Join(dir, "app", "ui.txt"))); got != "ui v2\n" {
		t.Fatalf("sibling content=%q", got)
	}
	if got := string(mustRead(t, filepath.Join(dir, "svc", "api.txt"))); got != "api v2\n" {
		t.Fatalf("nested content=%q", got)
	}
	if headAfter := string(runGitOutput(t, dir, "rev-parse", "HEAD")); headAfter != headBefore {
		t.Fatalf("HEAD changed: before=%q after=%q", headBefore, headAfter)
	}
	if treeAfter := string(runGitOutput(t, dir, "write-tree")); treeAfter != treeBefore {
		t.Fatalf("real index changed: before=%q after=%q", treeBefore, treeAfter)
	}
	foreignAfter, err := os.ReadFile(foreign)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(foreignBefore, foreignAfter) {
		t.Fatal("planted foreign index was modified by the run")
	}
}

func TestFeatureReviewerEditInvalidatesApprovalButIsPreserved(t *testing.T) {
	dir := newFeatureRepository(t)
	actors := &featureActors{}
	deps := cli.Dependencies{
		Workspace: git.Workspace{},
		Planner: plannerFunc(func(ctx context.Context, req engine.PlanRequest) (engine.PlanResult, error) {
			actors.calls = append(actors.calls, "plan")
			return engine.PlanResult{Plan: "Add greeting by name"}, nil
		}),
		Developer: developerFunc(func(ctx context.Context, req engine.DeveloperRequest) (engine.DeveloperResult, error) {
			actors.calls = append(actors.calls, "implement")
			if err := os.WriteFile(filepath.Join(req.Workdir, "greeting.txt"), []byte("hello Ada"), 0o644); err != nil {
				return engine.DeveloperResult{}, err
			}
			return engine.DeveloperResult{}, nil
		}),
		Checker: checkerFunc(func(ctx context.Context, req engine.CheckRequest) (engine.CheckResult, error) {
			actors.calls = append(actors.calls, "check")
			return engine.CheckResult{ExitCode: 0}, nil
		}),
		Checks: []engine.CheckSpec{{Name: "smoke", Argv: []string{"true"}}},
		Reviewer: reviewerFunc(func(ctx context.Context, req engine.ReviewRequest) (engine.ReviewResult, error) {
			actors.calls = append(actors.calls, "review")
			// The reviewer edits a real file of the working copy and returns
			// approve anyway.
			if err := os.WriteFile(filepath.Join(req.Workdir, "reviewer-notes.txt"), []byte("reviewer edit"), 0o644); err != nil {
				return engine.ReviewResult{}, err
			}
			return engine.ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
	}
	headBefore := string(runGitOutput(t, dir, "rev-parse", "HEAD"))
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), []string{"run", "feature", "Add greeting"}, dir, "dev", &out, &errOut, deps)
	if code != 1 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "state: failed") || strings.Contains(out.String(), "state: accepted") || strings.Contains(out.String(), "state: unverified") {
		t.Fatalf("report=%q", out.String())
	}
	// The approval was obtained once and never honored: no fix and no second
	// review may run on top of it.
	if got, want := strings.Join(actors.calls, " → "), "plan → implement → check → review"; got != want {
		t.Fatalf("calls=%q, want %q", got, want)
	}
	// The reviewer's own change is preserved, not rolled back.
	if got := string(mustRead(t, filepath.Join(dir, "reviewer-notes.txt"))); got != "reviewer edit" {
		t.Fatalf("reviewer edit lost: %q", got)
	}
	if got := string(mustRead(t, filepath.Join(dir, "greeting.txt"))); got != "hello Ada" {
		t.Fatalf("work content lost: %q", got)
	}
	if headAfter := string(runGitOutput(t, dir, "rev-parse", "HEAD")); headAfter != headBefore {
		t.Fatalf("HEAD changed: before=%q after=%q", headBefore, headAfter)
	}
}

func TestFeatureRejectsPreexistingChangeInNeighboringDirectory(t *testing.T) {
	dir := newFeatureRepository(t)
	if err := os.MkdirAll(filepath.Join(dir, "svc", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "svc", "nested", "launch.txt"), []byte("launch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "svc")
	runGit(t, dir, "commit", "-q", "-m", "modules")
	nested := filepath.Join(dir, "svc", "nested")
	// Pre-existing modifications in directories outside the launch subtree.
	if err := os.WriteFile(filepath.Join(dir, "greeting.txt"), []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app", "untracked.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	actors := &featureActors{}
	deps := cli.Dependencies{
		Workspace: git.Workspace{},
		Planner: plannerFunc(func(ctx context.Context, req engine.PlanRequest) (engine.PlanResult, error) {
			actors.calls = append(actors.calls, "plan")
			return engine.PlanResult{Plan: "Should never run"}, nil
		}),
		Developer: developerFunc(func(ctx context.Context, req engine.DeveloperRequest) (engine.DeveloperResult, error) {
			actors.calls = append(actors.calls, "implement")
			return engine.DeveloperResult{}, nil
		}),
		Checker: checkerFunc(func(ctx context.Context, req engine.CheckRequest) (engine.CheckResult, error) {
			actors.calls = append(actors.calls, "check")
			return engine.CheckResult{ExitCode: 0}, nil
		}),
		Reviewer: reviewerFunc(func(ctx context.Context, req engine.ReviewRequest) (engine.ReviewResult, error) {
			actors.calls = append(actors.calls, "review")
			return engine.ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
	}
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), []string{"run", "feature", "Update modules"}, nested, "dev", &out, &errOut, deps)
	if code != 1 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "state: failed") || !strings.Contains(out.String(), "reason: working tree and index must be clean") {
		t.Fatalf("report=%q", out.String())
	}
	if len(actors.calls) != 0 {
		t.Fatalf("actors were invoked despite dirty neighbors: %v", actors.calls)
	}
	// Pre-existing changes are preserved, not rolled back.
	if got := string(mustRead(t, filepath.Join(dir, "greeting.txt"))); got != "tampered\n" {
		t.Fatalf("pre-existing change lost: %q", got)
	}
	if status := strings.TrimSpace(string(runGitOutput(t, dir, "status", "--porcelain=v1", "--untracked-files=all"))); !strings.Contains(status, "M greeting.txt") || !strings.Contains(status, "app/untracked.txt") {
		t.Fatalf("unexpected status: %q", status)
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

func (f checkerFunc) Check(ctx context.Context, r engine.CheckRequest) (engine.CheckResult, error) {
	return f(ctx, r)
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

// A cancellation during the implement attempt ends the run as interrupted
// with exit 130, keeps the partially written file, never rolls the working
// copy back, and leaves HEAD and the real index untouched.
func TestFeatureCancellationPreservesPartialWrite(t *testing.T) {
	dir := newFeatureRepository(t)
	headBefore := strings.TrimSpace(string(runGitOutput(t, dir, "rev-parse", "HEAD")))
	indexBefore := strings.TrimSpace(string(runGitOutput(t, dir, "write-tree")))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reviewCalls := 0
	deps := cli.Dependencies{
		Workspace: git.Workspace{},
		Planner: plannerFunc(func(context.Context, engine.PlanRequest) (engine.PlanResult, error) {
			return engine.PlanResult{Plan: "Записать приветствие"}, nil
		}),
		Developer: developerFunc(func(ctx context.Context, req engine.DeveloperRequest) (engine.DeveloperResult, error) {
			// The agent writes part of the work, then its context is
			// canceled before the attempt reports completion.
			if err := os.WriteFile(filepath.Join(req.Workdir, "greeting.txt"), []byte("half"), 0o644); err != nil {
				return engine.DeveloperResult{}, err
			}
			cancel()
			return engine.DeveloperResult{}, nil
		}),
		Reviewer: reviewerFunc(func(context.Context, engine.ReviewRequest) (engine.ReviewResult, error) {
			reviewCalls++
			return engine.ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
	}
	var out, errOut bytes.Buffer
	code := cli.Run(ctx, []string{"run", "feature", "Записать приветствие"}, dir, "dev", &out, &errOut, deps)
	if code != 130 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "state: interrupted") || !strings.Contains(out.String(), "reason: context canceled") {
		t.Fatalf("report=%q", out.String())
	}
	// The partial write is preserved, not rolled back.
	if got := string(mustRead(t, filepath.Join(dir, "greeting.txt"))); got != "half" {
		t.Fatalf("partial write lost: %q", got)
	}
	if head := strings.TrimSpace(string(runGitOutput(t, dir, "rev-parse", "HEAD"))); head != headBefore {
		t.Fatalf("HEAD changed: %q -> %q", headBefore, head)
	}
	if index := strings.TrimSpace(string(runGitOutput(t, dir, "write-tree"))); index != indexBefore {
		t.Fatalf("real index changed: %q -> %q", indexBefore, index)
	}
	// No later stage runs after the terminal outcome.
	if reviewCalls != 0 {
		t.Fatalf("review ran after cancellation: %d", reviewCalls)
	}
}
