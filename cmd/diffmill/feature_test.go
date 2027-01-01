package main

import (
	"bytes"
	"context"
	"errors"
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
	// reviewRequests keeps the actual incoming requests, not only the
	// responses the test reviewer decided to produce.
	reviewRequests []engine.ReviewRequest
	workdirs       []string
}

// Different attempts change different files of a real repository through a
// real engine run: the baseline of the run stays the original commit, so the
// second review and the final changed paths describe both changes together,
// while the first review and the fix context can only describe the first
// attempt.
func TestFeatureKeepsBaselineAcrossAttempts(t *testing.T) {
	t.Parallel()
	dir := newFeatureRepository(t)
	actors := &featureActors{}
	deps := cli.Dependencies{
		Workspace: git.Workspace{},
		Planner: plannerFunc(func(context.Context, engine.PlanRequest) (engine.PlanResult, error) {
			actors.calls = append(actors.calls, "plan")
			// The reviewer discovers the second file; declaring it up front would
			// send the first attempt straight to the completeness fix instead.
			return engine.PlanResult{Plan: "Update the first file", Outputs: []engine.PlannedOutput{{Path: "first.txt", Kind: engine.TrackedResult}}}, nil
		}),
		Developer: developerFunc(func(_ context.Context, req engine.DeveloperRequest) (engine.DeveloperResult, error) {
			actors.calls = append(actors.calls, map[engine.DevelopmentPhase]string{engine.Implement: "implement", engine.Fix: "fix"}[req.Phase])
			actors.devs = append(actors.devs, req)
			if req.Phase == engine.Implement {
				if err := os.WriteFile(filepath.Join(req.Workdir, "first.txt"), []byte("one"), 0o644); err != nil {
					return engine.DeveloperResult{}, err
				}
				return engine.DeveloperResult{}, nil
			}
			if err := os.WriteFile(filepath.Join(req.Workdir, "second.txt"), []byte("two"), 0o644); err != nil {
				return engine.DeveloperResult{}, err
			}
			return engine.DeveloperResult{}, nil
		}),
		Checker: checkerFunc(func(context.Context, engine.CheckRequest) (engine.CheckResult, error) {
			actors.calls = append(actors.calls, "check")
			return engine.CheckResult{ExitCode: 0}, nil
		}),
		Checks: []engine.CheckSpec{{Name: "smoke", Argv: []string{"true"}}},
		Reviewer: reviewerFunc(func(_ context.Context, req engine.ReviewRequest) (engine.ReviewResult, error) {
			actors.calls = append(actors.calls, "review")
			actors.reviewRequests = append(actors.reviewRequests, req)
			response := `{"verdict":"request-changes","findings":["Add the second file"]}`
			if len(actors.reviewRequests) > 1 {
				response = `{"verdict":"approve","findings":[]}`
			}
			return engine.ReviewResult{Raw: response}, nil
		}),
	}
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), []string{"run", "feature", "Update two files"}, dir, "dev", &out, &errOut, deps)
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "state: accepted") {
		t.Fatalf("report=%q", out.String())
	}
	if got, want := strings.Join(actors.calls, " → "), "plan → implement → check → review → fix → check → review"; got != want {
		t.Fatalf("calls=%q, want %q", got, want)
	}
	if len(actors.reviewRequests) != 2 {
		t.Fatalf("reviews=%d", len(actors.reviewRequests))
	}
	// The first review and the fix context can only describe the first
	// attempt against the original baseline of the run.
	if !strings.Contains(actors.reviewRequests[0].Diff, "first.txt") || strings.Contains(actors.reviewRequests[0].Diff, "second.txt") {
		t.Fatalf("first review diff is not limited to the first attempt: %q", actors.reviewRequests[0].Diff)
	}
	if !strings.Contains(actors.devs[1].Diff, "first.txt") || strings.Contains(actors.devs[1].Diff, "second.txt") {
		t.Fatalf("fix context diff is not limited to the previous attempt: %q", actors.devs[1].Diff)
	}
	// The approving review still sees both changes of both attempts, relative
	// to the original baseline, not only the latest attempt.
	for _, path := range []string{"first.txt", "second.txt"} {
		if !strings.Contains(actors.reviewRequests[1].Diff, path) {
			t.Fatalf("final review diff misses %s of an earlier attempt: %q", path, actors.reviewRequests[1].Diff)
		}
	}
	// The final result exposes the changed paths of both attempts.
	changed := changedLine(out.String())
	for _, path := range []string{"first.txt", "second.txt"} {
		if !strings.Contains(changed, path) {
			t.Fatalf("changed paths %q miss %s", changed, path)
		}
	}
	if got := string(mustRead(t, filepath.Join(dir, "first.txt"))); got != "one" {
		t.Fatalf("first file=%q", got)
	}
	if got := string(mustRead(t, filepath.Join(dir, "second.txt"))); got != "two" {
		t.Fatalf("second file=%q", got)
	}
}

func TestFeatureMissingOutputsSkipReview(t *testing.T) {
	t.Parallel()
	dir := newFeatureRepository(t)
	var writes, checks, reviews int
	deps := cli.Dependencies{
		Workspace: git.Workspace{},
		Planner: plannerFunc(func(context.Context, engine.PlanRequest) (engine.PlanResult, error) {
			return engine.DecodePlanResult(`{"plan":"both","outputs":[{"path":"first.txt","kind":"tracked"},{"path":"second.txt","kind":"tracked"}]}`)
		}),
		Developer: developerFunc(func(_ context.Context, r engine.DeveloperRequest) (engine.DeveloperResult, error) {
			writes++
			path := "first.txt"
			if writes == 2 {
				if r.Phase != engine.Fix || r.FixContext == nil || !reflect.DeepEqual(r.FixContext.MissingOutputs, []string{"second.txt"}) {
					t.Fatal("missing continuation context")
				}
				path = "second.txt"
			}
			return engine.DeveloperResult{}, os.WriteFile(filepath.Join(dir, path), []byte(path), 0644)
		}),
		Checks: []engine.CheckSpec{{Name: "test", Argv: []string{"true"}}},
		Checker: checkerFunc(func(context.Context, engine.CheckRequest) (engine.CheckResult, error) {
			checks++
			return engine.CheckResult{}, nil
		}),
		Reviewer: reviewerFunc(func(_ context.Context, r engine.ReviewRequest) (engine.ReviewResult, error) {
			reviews++
			if !strings.Contains(r.Diff, "first.txt") || !strings.Contains(r.Diff, "second.txt") {
				t.Fatal("reviewed incomplete work")
			}
			return engine.ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
	}
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), []string{"run", "feature", "both"}, dir, "dev", &out, &errOut, deps)
	if code != 0 || writes != 2 || checks != 1 || reviews != 1 {
		t.Fatalf("writes=%d checks=%d reviews=%d %s %s", writes, checks, reviews, out.String(), errOut.String())
	}
}

// A fix that leaves the working copy at the confirmed snapshot of the
// previous attempt has made no progress: the run is rejected with the
// already performed changes still reported, without a new review and
// without any further attempt.
func TestFeatureRejectsFixWithoutProgressAgainstPreviousSnapshot(t *testing.T) {
	t.Parallel()
	dir := newFeatureRepository(t)
	actors := &featureActors{}
	deps := cli.Dependencies{
		Workspace: git.Workspace{},
		Planner: plannerFunc(func(context.Context, engine.PlanRequest) (engine.PlanResult, error) {
			actors.calls = append(actors.calls, "plan")
			return engine.PlanResult{Plan: "Update the file", Outputs: []engine.PlannedOutput{{Path: "changed.txt", Kind: engine.TrackedResult}}}, nil
		}),
		Developer: developerFunc(func(_ context.Context, req engine.DeveloperRequest) (engine.DeveloperResult, error) {
			actors.calls = append(actors.calls, map[engine.DevelopmentPhase]string{engine.Implement: "implement", engine.Fix: "fix"}[req.Phase])
			actors.devs = append(actors.devs, req)
			if req.Phase == engine.Implement {
				if err := os.WriteFile(filepath.Join(req.Workdir, "changed.txt"), []byte("changed"), 0o644); err != nil {
					return engine.DeveloperResult{}, err
				}
			}
			// The fix runs but does not move the working copy away from the
			// confirmed snapshot of the previous attempt; its summary claims
			// progress that the snapshot comparison must disprove.
			return engine.DeveloperResult{Summary: "Reviewed the feedback"}, nil
		}),
		Checker: checkerFunc(func(context.Context, engine.CheckRequest) (engine.CheckResult, error) {
			actors.calls = append(actors.calls, "check")
			return engine.CheckResult{ExitCode: 0}, nil
		}),
		Checks: []engine.CheckSpec{{Name: "smoke", Argv: []string{"true"}}},
		Reviewer: reviewerFunc(func(_ context.Context, req engine.ReviewRequest) (engine.ReviewResult, error) {
			actors.calls = append(actors.calls, "review")
			actors.reviewRequests = append(actors.reviewRequests, req)
			return engine.ReviewResult{Raw: `{"verdict":"request-changes","findings":["Rewrite this section"]}`}, nil
		}),
	}
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), []string{"run", "feature", "Update the file"}, dir, "dev", &out, &errOut, deps)
	if code != 1 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "state: rejected") || !strings.Contains(out.String(), "reason: fix made no changes") {
		t.Fatalf("report=%q", out.String())
	}
	// Exactly the initial attempt and one fix: no further attempt runs.
	if got, want := strings.Join(actors.calls, " → "), "plan → implement → check → review → fix"; got != want {
		t.Fatalf("calls=%q, want %q", got, want)
	}
	if len(actors.devs) != 2 {
		t.Fatalf("development attempts=%d", len(actors.devs))
	}
	// No new review: the reviewer saw only the previous successful attempt.
	if len(actors.reviewRequests) != 1 {
		t.Fatalf("reviews=%d", len(actors.reviewRequests))
	}
	// The accessible failure result keeps the changed paths of the already
	// performed changes.
	if changed := changedLine(out.String()); !strings.Contains(changed, "changed.txt") {
		t.Fatalf("changed paths=%q", changed)
	}
	if got := string(mustRead(t, filepath.Join(dir, "changed.txt"))); got != "changed" {
		t.Fatalf("content=%q", got)
	}
}

// changedLine returns the changed-paths line of a CLI report.
func changedLine(report string) string {
	for _, line := range strings.Split(report, "\n") {
		if strings.HasPrefix(line, "changed: ") {
			return line
		}
	}
	return ""
}

func TestFeatureFixesThenApproves(t *testing.T) {
	t.Parallel()
	dir := newFeatureRepository(t)
	actors := &featureActors{}
	deps := cli.Dependencies{
		Workspace: git.Workspace{},
		Planner: plannerFunc(func(ctx context.Context, req engine.PlanRequest) (engine.PlanResult, error) {
			actors.calls = append(actors.calls, "plan")
			actors.plans = append(actors.plans, req)
			return engine.PlanResult{Plan: "Add a name and a greeting"}, nil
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
			actors.reviewRequests = append(actors.reviewRequests, req)
			response := `{"verdict":"request-changes","findings":["Add an exclamation mark"]}`
			if len(actors.reviews) > 0 {
				response = `{"verdict":"approve","findings":[]}`
			}
			actors.reviews = append(actors.reviews, response)
			return engine.ReviewResult{Raw: response}, nil
		}),
	}
	// The run must leave HEAD, the branch reference and the real index
	// exactly as they were before it started.
	headBefore := strings.TrimSpace(string(runGitOutput(t, dir, "rev-parse", "HEAD")))
	branchBefore := strings.TrimSpace(string(runGitOutput(t, dir, "symbolic-ref", "--short", "HEAD")))
	indexBefore := strings.TrimSpace(string(runGitOutput(t, dir, "write-tree")))
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), []string{"run", "feature", "Greet the user by name"}, dir, "dev", &out, &errOut, deps)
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
	canonicalDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if actors.plans[0].Task != "Greet the user by name" || actors.plans[0].Workdir != canonicalDir {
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
	if reviewFix == nil || reviewFix.Check != nil || !reflect.DeepEqual(reviewFix.Findings, []string{"Add an exclamation mark"}) {
		t.Fatalf("review fix context=%+v", reviewFix)
	}
	if !strings.Contains(actors.devs[1].Diff, "Ada") || !strings.Contains(actors.devs[2].Diff, "hello Ada") || actors.devs[2].Task == "" || actors.devs[2].Plan == "" {
		t.Fatalf("incomplete fix context: %+v", actors.devs[2])
	}
	if len(actors.reviews) != 2 || actors.reviews[0] != `{"verdict":"request-changes","findings":["Add an exclamation mark"]}` || actors.reviews[1] != `{"verdict":"approve","findings":[]}` {
		t.Fatalf("reviews=%v", actors.reviews)
	}
	if !reflect.DeepEqual(actors.checks, []engine.CheckResult{{ExitCode: 1, Diagnostics: "missing greeting"}, {ExitCode: 0}, {ExitCode: 0}}) {
		t.Fatalf("checks=%+v", actors.checks)
	}
	if strings.Contains(errOut.String(), "missing greeting") {
		t.Fatalf("raw diagnostics leaked: %q", errOut.String())
	}
	// Every reviewer claim is proven from the actual incoming request: the
	// original task, the exact plan, the full diff of the attempt against
	// the original baseline and the results of the current check pass.
	wantChecks := []engine.CheckResult{{Argv: []string{"diffmill-test", "check-greeting"}, ExitCode: 0, Mode: "strict"}}
	if len(actors.reviewRequests) != 2 {
		t.Fatalf("review requests=%d", len(actors.reviewRequests))
	}
	for i, req := range actors.reviewRequests {
		if req.Task != "Greet the user by name" || req.Plan != "Add a name and a greeting" {
			t.Fatalf("review %d lost the task or the plan: %+v", i, req)
		}
		if !strings.Contains(req.Diff, "greeting.txt") || !strings.Contains(req.Diff, "-hello") {
			t.Fatalf("review %d diff is not relative to the original baseline: %q", i, req.Diff)
		}
		if !reflect.DeepEqual(req.Checks, wantChecks) {
			t.Fatalf("review %d checks=%+v, want the single passed check of the current pass", i, req.Checks)
		}
	}
	if !strings.Contains(actors.reviewRequests[0].Diff, "+hello Ada") || strings.Contains(actors.reviewRequests[0].Diff, "hello Ada!") {
		t.Fatalf("first review diff does not describe exactly its own attempt: %q", actors.reviewRequests[0].Diff)
	}
	if !strings.Contains(actors.reviewRequests[1].Diff, "+hello Ada!") {
		t.Fatalf("second review diff misses the final content: %q", actors.reviewRequests[1].Diff)
	}
	// The result exposes the changed paths of the accepted attempt.
	if !strings.Contains(out.String(), "changed: greeting.txt") {
		t.Fatalf("report misses the changed paths: %q", out.String())
	}
	if head := strings.TrimSpace(string(runGitOutput(t, dir, "rev-parse", "HEAD"))); head != headBefore {
		t.Fatalf("HEAD changed: %q -> %q", headBefore, head)
	}
	if branch := strings.TrimSpace(string(runGitOutput(t, dir, "symbolic-ref", "--short", "HEAD"))); branch != branchBefore {
		t.Fatalf("branch ref changed: %q -> %q", branchBefore, branch)
	}
	if index := strings.TrimSpace(string(runGitOutput(t, dir, "write-tree"))); index != indexBefore {
		t.Fatalf("real index changed: %q -> %q", indexBefore, index)
	}
	if status := strings.TrimSpace(string(runGitOutput(t, dir, "status", "--porcelain"))); status != "M greeting.txt" {
		t.Fatalf("unexpected worktree status: %q", status)
	}
}

func TestFeatureRunFromNestedDirectoryControlsWholeRepository(t *testing.T) {
	if isolated(t) {
		return
	}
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
			actors.workdirs = append(actors.workdirs, req.Workdir)
			return engine.PlanResult{Plan: "Update both modules", Outputs: []engine.PlannedOutput{{Path: "svc/api.txt", Kind: engine.TrackedResult}, {Path: "app/ui.txt", Kind: engine.TrackedResult}}}, nil
		}),
		Developer: developerFunc(func(ctx context.Context, req engine.DeveloperRequest) (engine.DeveloperResult, error) {
			actors.calls = append(actors.calls, map[engine.DevelopmentPhase]string{engine.Implement: "implement", engine.Fix: "fix"}[req.Phase])
			actors.workdirs = append(actors.workdirs, req.Workdir)
			version := "v2"
			if req.Phase == engine.Fix {
				version = "v3"
			}
			// Changes land in the launch directory and in a sibling of it.
			if err := os.WriteFile(filepath.Join(dir, "svc", "api.txt"), []byte("api "+version+"\n"), 0o644); err != nil {
				return engine.DeveloperResult{}, err
			}
			if err := os.WriteFile(filepath.Join(dir, "app", "ui.txt"), []byte("ui "+version+"\n"), 0o644); err != nil {
				return engine.DeveloperResult{}, err
			}
			return engine.DeveloperResult{}, nil
		}),
		Checker: checkerFunc(func(ctx context.Context, req engine.CheckRequest) (engine.CheckResult, error) {
			actors.calls = append(actors.calls, "check")
			actors.workdirs = append(actors.workdirs, req.Workdir)
			return engine.CheckResult{ExitCode: 0}, nil
		}),
		Checks: []engine.CheckSpec{{Name: "smoke", Argv: []string{"true"}}},
		Reviewer: reviewerFunc(func(ctx context.Context, req engine.ReviewRequest) (engine.ReviewResult, error) {
			actors.calls = append(actors.calls, "review")
			actors.workdirs = append(actors.workdirs, req.Workdir)
			reviewDiffs = append(reviewDiffs, req.Diff)
			if len(reviewDiffs) == 1 {
				return engine.ReviewResult{Raw: `{"verdict":"request-changes","findings":["Clarify the change"]}`}, nil
			}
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
	if got, want := strings.Join(actors.calls, " → "), "plan → implement → check → review → fix → check → review"; got != want {
		t.Fatalf("calls=%q, want %q", got, want)
	}
	if len(reviewDiffs) != 2 {
		t.Fatalf("reviews=%d", len(reviewDiffs))
	}
	if len(actors.workdirs) != 7 {
		t.Fatalf("workdir calls=%v", actors.workdirs)
	}
	canonicalDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, workdir := range actors.workdirs {
		if workdir != canonicalDir {
			t.Fatalf("stage received workdir %q, want repository root %q", workdir, canonicalDir)
		}
	}
	// The change outside the original subdirectory is captured and approved.
	for _, path := range []string{"svc/api.txt", "app/ui.txt"} {
		if !strings.Contains(reviewDiffs[0], path) {
			t.Fatalf("review diff misses %s outside the launch directory: %q", path, reviewDiffs[0])
		}
	}
	if got := string(mustRead(t, filepath.Join(dir, "app", "ui.txt"))); got != "ui v3\n" {
		t.Fatalf("sibling content=%q", got)
	}
	if got := string(mustRead(t, filepath.Join(dir, "svc", "api.txt"))); got != "api v3\n" {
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
	t.Parallel()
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
	t.Parallel()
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
	result, err := f(ctx, r)
	if err == nil && result.Outputs == nil {
		result.Outputs = []engine.PlannedOutput{{Path: "greeting.txt", Kind: engine.TrackedResult}}
	}
	return result, err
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
	t.Parallel()
	dir := newFeatureRepository(t)
	headBefore := strings.TrimSpace(string(runGitOutput(t, dir, "rev-parse", "HEAD")))
	indexBefore := strings.TrimSpace(string(runGitOutput(t, dir, "write-tree")))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reviewCalls := 0
	deps := cli.Dependencies{
		Workspace: git.Workspace{},
		Planner: plannerFunc(func(context.Context, engine.PlanRequest) (engine.PlanResult, error) {
			return engine.PlanResult{Plan: "Write the greeting"}, nil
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
	code := cli.Run(ctx, []string{"run", "feature", "Write the greeting"}, dir, "dev", &out, &errOut, deps)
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

// A technical error after a partially performed implement keeps the written
// file, ends the run as failed without any automatic re-implementation, and
// calls no later executor. HEAD and the real index stay untouched.
func TestFeaturePartialImplementErrorPreservesPartialWrite(t *testing.T) {
	t.Parallel()
	dir := newFeatureRepository(t)
	headBefore := strings.TrimSpace(string(runGitOutput(t, dir, "rev-parse", "HEAD")))
	indexBefore := strings.TrimSpace(string(runGitOutput(t, dir, "write-tree")))
	checkCalls, reviewCalls := 0, 0
	deps := cli.Dependencies{
		Workspace: git.Workspace{},
		Planner: plannerFunc(func(context.Context, engine.PlanRequest) (engine.PlanResult, error) {
			return engine.PlanResult{Plan: "Write the greeting"}, nil
		}),
		Developer: developerFunc(func(ctx context.Context, req engine.DeveloperRequest) (engine.DeveloperResult, error) {
			// The agent writes part of the work, then fails technically
			// instead of reporting completion.
			if err := os.WriteFile(filepath.Join(req.Workdir, "greeting.txt"), []byte("half"), 0o644); err != nil {
				return engine.DeveloperResult{}, err
			}
			return engine.DeveloperResult{}, errors.New("agent crashed")
		}),
		Checker: checkerFunc(func(context.Context, engine.CheckRequest) (engine.CheckResult, error) {
			checkCalls++
			return engine.CheckResult{ExitCode: 0}, nil
		}),
		Reviewer: reviewerFunc(func(context.Context, engine.ReviewRequest) (engine.ReviewResult, error) {
			reviewCalls++
			return engine.ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
	}
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), []string{"run", "feature", "Write the greeting"}, dir, "dev", &out, &errOut, deps)
	if code != 1 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "state: failed") || !strings.Contains(out.String(), "reason: implementation failed") {
		t.Fatalf("report=%q", out.String())
	}
	if strings.Contains(out.String(), "crashed") {
		t.Fatalf("raw error text leaked into the report: %q", out.String())
	}
	// The partial write is preserved, not rolled back and not redone.
	if got := string(mustRead(t, filepath.Join(dir, "greeting.txt"))); got != "half" {
		t.Fatalf("partial write lost: %q", got)
	}
	// No later executor runs after the terminal error.
	if checkCalls != 0 || reviewCalls != 0 {
		t.Fatalf("check=%d review=%d ran after the failed implement", checkCalls, reviewCalls)
	}
	if head := strings.TrimSpace(string(runGitOutput(t, dir, "rev-parse", "HEAD"))); head != headBefore {
		t.Fatalf("HEAD changed: %q -> %q", headBefore, head)
	}
	if index := strings.TrimSpace(string(runGitOutput(t, dir, "write-tree"))); index != indexBefore {
		t.Fatalf("real index changed: %q -> %q", indexBefore, index)
	}
}

// Changed paths with special characters survive a whole run against a real
// repository and are displayed verbatim in the report.
func TestFeatureBinaryFailureEscapesPaths(t *testing.T) {
	t.Parallel()
	dir := newFeatureRepository(t)
	name := "file-Ω\nstate: accepted\x1b[31m.bin"
	deps := cli.Dependencies{
		Workspace: git.Workspace{},
		Planner: plannerFunc(func(context.Context, engine.PlanRequest) (engine.PlanResult, error) {
			return engine.PlanResult{Plan: "plan"}, nil
		}),
		Developer: developerFunc(func(_ context.Context, req engine.DeveloperRequest) (engine.DeveloperResult, error) {
			return engine.DeveloperResult{}, os.WriteFile(filepath.Join(req.Workdir, name), []byte{0, 1, 2}, 0o644)
		}),
		Reviewer: reviewerFunc(func(context.Context, engine.ReviewRequest) (engine.ReviewResult, error) {
			t.Fatal("binary diff reached review")
			return engine.ReviewResult{}, nil
		}),
	}
	var out, stderr bytes.Buffer
	code := cli.Run(context.Background(), []string{"run", "feature", "task"}, dir, "dev", &out, &stderr, deps)
	report := out.String()
	if code != 1 || !strings.Contains(report, "reason: binary changes are not supported\n") ||
		!strings.Contains(changedLine(report), `file-Ω\nstate: accepted\x1b[31m.bin`) ||
		strings.Contains(report, "\nstate: accepted") || strings.Contains(report, "\x1b") {
		t.Fatalf("exit=%d report=%q", code, report)
	}
}

func TestFeatureReportDisplaysSpecialCharacterPaths(t *testing.T) {
	t.Parallel()
	dir := newFeatureRepository(t)
	name := "July report Ω.txt"
	deps := cli.Dependencies{
		Workspace: git.Workspace{},
		Planner: plannerFunc(func(context.Context, engine.PlanRequest) (engine.PlanResult, error) {
			return engine.PlanResult{Plan: "Add a report", Outputs: []engine.PlannedOutput{{Path: name, Kind: engine.TrackedResult}}}, nil
		}),
		Developer: developerFunc(func(ctx context.Context, req engine.DeveloperRequest) (engine.DeveloperResult, error) {
			if err := os.WriteFile(filepath.Join(req.Workdir, name), []byte("data Ω"), 0o644); err != nil {
				return engine.DeveloperResult{}, err
			}
			return engine.DeveloperResult{}, nil
		}),
		Checker: checkerFunc(func(context.Context, engine.CheckRequest) (engine.CheckResult, error) {
			return engine.CheckResult{ExitCode: 0}, nil
		}),
		Checks: []engine.CheckSpec{{Name: "smoke", Argv: []string{"true"}}},
		Reviewer: reviewerFunc(func(context.Context, engine.ReviewRequest) (engine.ReviewResult, error) {
			return engine.ReviewResult{Raw: `{"verdict":"approve","findings":[]}`}, nil
		}),
	}
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), []string{"run", "feature", "Add a report"}, dir, "dev", &out, &errOut, deps)
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "state: accepted") {
		t.Fatalf("report=%q", out.String())
	}
	if changed := changedLine(out.String()); !strings.Contains(changed, name) {
		t.Fatalf("changed paths=%q, want %q", changed, name)
	}
	if got := string(mustRead(t, filepath.Join(dir, name))); got != "data Ω" {
		t.Fatalf("content=%q", got)
	}
}
