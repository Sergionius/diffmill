package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/Sergionius/diffmill/internal/domain"
)

func Run(ctx context.Context, req RunRequest, deps Dependencies) (result Result) {
	if ctx == nil {
		ctx = context.Background()
	}
	warnings := req.Warnings
	if warnings == nil {
		warnings = io.Discard
	}
	history := make([]StageRecord, 0)
	defer func() { result.History = history }()

	if err := validate(req, deps); err != nil {
		return Result{State: domain.Failed, Reason: err.Error()}
	}
	if result, done := contextResult(ctx); done {
		return result
	}
	baseline, err := deps.Workspace.Baseline(ctx, req.Workdir)
	if err != nil {
		return terminalError(err, "workspace unavailable")
	}
	if err := stableFiles(ctx, req.Workdir, baseline, deps.Workspace); err != nil {
		return workspaceError(ctx, err)
	}

	if result, done := contextResult(ctx); done {
		return result
	}
	// A run without configured checks never executes or simulates a check
	// command. The warning is observable before the first planner call so
	// the user sees it before any executor runs.
	if len(deps.Checks) == 0 {
		fmt.Fprint(warnings, "checks: skipped\n")
	}
	plan, err := deps.Planner.Plan(ctx, PlanRequest{Task: req.Task, Workdir: req.Workdir})
	planText := strings.TrimSpace(plan.Plan)
	if err != nil {
		return terminalError(err, "planning failed")
	}
	if planText == "" {
		return Result{State: domain.Failed, Reason: "planning failed"}
	}
	history = append(history, StageRecord{Stage: "plan", Attempt: 1})
	if err := stableFiles(ctx, req.Workdir, baseline, deps.Workspace); err != nil {
		return failedWorkspace(err)
	}

	if result, done := contextResult(ctx); done {
		return result
	}
	if _, err = deps.Developer.Develop(ctx, DeveloperRequest{Task: req.Task, Plan: planText, Workdir: req.Workdir, Phase: Implement}); err != nil {
		return terminalError(err, "implementation failed")
	}
	history = append(history, StageRecord{Stage: "implement", Attempt: 1})
	if err := deps.Workspace.Verify(ctx, req.Workdir, baseline); err != nil {
		return workspaceError(ctx, err)
	}

	fixes := 0
	for {
		if result, done := contextResult(ctx); done {
			return result
		}
		if err := deps.Workspace.Verify(ctx, req.Workdir, baseline); err != nil {
			return workspaceError(ctx, err)
		}
		// One immutable expected snapshot per attempt: the state after
		// implement or fix is captured once against the original baseline, and
		// the full diff as well as the changed paths are derived from that
		// recorded tree instead of an independent reread of the mutable
		// working copy. The baseline itself never changes during the run, and
		// a fix gets a fresh expected snapshot on the next loop iteration.
		expected, err := deps.Workspace.Snapshot(ctx, req.Workdir, baseline)
		if err != nil {
			return Result{State: domain.Failed, Reason: "snapshot failed"}
		}
		comparison, err := deps.Workspace.Diff(ctx, req.Workdir, baseline, expected)
		if err != nil {
			return Result{State: domain.Failed, Reason: "diff failed"}
		}
		// Whether the attempt changed anything is proven by comparing the
		// baseline tree identifier with the snapshot identifier; a non-empty
		// diff text is never the only evidence of a change.
		if expected.ID == baseline.Index {
			return Result{State: domain.Rejected, Reason: "no changes"}
		}
		if result, done := contextResult(ctx); done {
			return result
		}
		// Each configured command is a separate check executed under engine
		// control: commands run in declaration order, the working copy must
		// match the expected snapshot before and after every command, and no
		// further command starts after the first failing one.
		var passed []CheckResult
		var failure *CheckResult
		for _, spec := range deps.Checks {
			if result, done := contextResult(ctx); done {
				return result
			}
			if err := stableStage(ctx, req.Workdir, baseline, expected, deps.Workspace); err != nil {
				return failedWorkspace(err)
			}
			check, err := deps.Checker.Check(ctx, CheckRequest{Workdir: req.Workdir, Check: spec})
			if err != nil {
				// A command that never ran is a technical failure, not a
				// quality verdict: it stops the run without consuming the
				// fix budget and without a review.
				return terminalError(err, "check failed")
			}
			if check.Skipped {
				// A configured command must produce a real result; the
				// skipped status is reserved for runs without configured
				// checks.
				return Result{State: domain.Failed, Reason: "check failed"}
			}
			// The original result of the executed command is kept in the run
			// history; any bounded view for the executor is derived from it
			// separately and never aliases this record.
			check.Argv = append([]string(nil), spec.Argv...)
			history = append(history, StageRecord{Stage: "check", Attempt: fixes + 1, Check: &check, Snapshot: expected.ID})
			if err := stableStage(ctx, req.Workdir, baseline, expected, deps.Workspace); err != nil {
				return failedWorkspace(err)
			}
			if check.ExitCode != 0 {
				failure = &check
				break
			}
			passed = append(passed, check)
		}
		if failure != nil {
			// The working copy was confirmed against the expected snapshot
			// directly before the fix context is handed to the next writing
			// attempt.
			if !req.Policy.CanFix(fixes) {
				return Result{State: domain.Rejected, Diff: comparison.Diff, ChangedPaths: comparison.ChangedPaths, Reason: "fix limit reached"}
			}
			result, terminal := fix(ctx, req, deps, baseline, planText, comparison, expected, &FixContext{Check: boundedFailure(*failure)}, &fixes, &history)
			if terminal {
				return result
			}
			// The next attempt restarts the checks from the first command.
			continue
		}

		// A run without configured checks is not an executed check pass: the
		// reviewer receives one explicit skipped status and the domain policy
		// turns an approval into an unverified result.
		reviewChecks := passed
		if len(deps.Checks) == 0 {
			if err := stableStage(ctx, req.Workdir, baseline, expected, deps.Workspace); err != nil {
				return failedWorkspace(err)
			}
			reviewChecks = []CheckResult{{Skipped: true}}
			history = append(history, StageRecord{Stage: "check", Attempt: fixes + 1, Check: &reviewChecks[0], Snapshot: expected.ID})
		}
		if result, done := contextResult(ctx); done {
			return result
		}
		raw, err := deps.Reviewer.Review(ctx, ReviewRequest{Task: req.Task, Plan: planText, Workdir: req.Workdir, Diff: comparison.Diff, Checks: reviewChecks})
		if err != nil {
			return terminalError(err, "review failed")
		}
		history = append(history, StageRecord{Stage: "review", Attempt: fixes + 1, Snapshot: expected.ID})
		// Freshness after the review stage: the verdict is bound to the
		// expected snapshot of this attempt and is not honored once the
		// working copy has moved away from it.
		if err := stableStage(ctx, req.Workdir, baseline, expected, deps.Workspace); err != nil {
			return failedWorkspace(err)
		}
		review, err := parseReview(raw.Raw)
		if err != nil {
			return Result{State: domain.Failed, Reason: "invalid review"}
		}
		for i := range history {
			if history[i].Stage == "review" && history[i].Attempt == fixes+1 && history[i].Review == nil {
				history[i].Review = &review
				break
			}
		}
		if review.Verdict == domain.Approve {
			// Final gate before issuing the result: re-check HEAD, branch,
			// the real index and the working copy content one more time.
			if err := deps.Workspace.Verify(ctx, req.Workdir, baseline); err != nil {
				return workspaceError(ctx, err)
			}
			final, err := deps.Workspace.Snapshot(ctx, req.Workdir, baseline)
			if err != nil {
				return Result{State: domain.Failed, Reason: "snapshot failed"}
			}
			// Any unexpected divergence fails the run: the approval is never
			// used and no further stage runs.
			if final.ID != expected.ID {
				return failedWorkspace(errors.New("workspace changed before final result"))
			}
			state := domain.EvaluateAcceptance(domain.AcceptanceInput{
				Diff: comparison.Diff, Checks: checkDomains(reviewChecks), Review: review,
				HasReview: true, CurrentSnapshot: final.ID == expected.ID,
			})
			return Result{State: state, Diff: comparison.Diff, ChangedPaths: comparison.ChangedPaths, Review: &review}
		}
		if !req.Policy.CanFix(fixes) {
			return Result{State: domain.Rejected, Diff: comparison.Diff, ChangedPaths: comparison.ChangedPaths, Review: &review, Reason: "fix limit reached"}
		}
		result, terminal := fix(ctx, req, deps, baseline, planText, comparison, expected, &FixContext{Findings: append([]string(nil), review.Findings...)}, &fixes, &history)
		if terminal {
			result.Review = &review
			return result
		}
	}
}

// fix hands the attempt context to the next writing attempt. Progress is
// measured against expected, the last confirmed snapshot of the previous
// attempt; no replacement snapshot is captured before the executor runs.
func fix(ctx context.Context, req RunRequest, deps Dependencies, baseline Baseline, plan string, comparison Comparison, expected Snapshot, reason *FixContext, fixes *int, history *[]StageRecord) (Result, bool) {
	if result, done := contextResult(ctx); done {
		return result, true
	}
	(*fixes)++
	// The structured fix context is the single reason channel: the original
	// task, plan, fix number and the full current diff are repeated on every
	// attempt, and the bounded context never aliases the run history.
	request := DeveloperRequest{Task: req.Task, Plan: plan, Workdir: req.Workdir, Diff: comparison.Diff, Phase: Fix, Attempt: *fixes, FixContext: reason}
	if _, err := deps.Developer.Develop(ctx, request); err != nil {
		return terminalError(err, "fix failed"), true
	}
	*history = append(*history, StageRecord{Stage: "fix", Attempt: *fixes})
	if err := deps.Workspace.Verify(ctx, req.Workdir, baseline); err != nil {
		return workspaceError(ctx, err), true
	}
	after, err := deps.Workspace.Snapshot(ctx, req.Workdir, baseline)
	if err != nil {
		return Result{State: domain.Failed, Reason: "snapshot failed"}, true
	}
	if after.ID == expected.ID {
		return Result{State: domain.Rejected, Diff: comparison.Diff, ChangedPaths: comparison.ChangedPaths, Reason: "fix made no changes"}, true
	}
	return Result{}, false
}

func stableFiles(ctx context.Context, dir string, baseline Baseline, workspace Workspace) error {
	if err := workspace.Verify(ctx, dir, baseline); err != nil {
		return err
	}
	snapshot, err := workspace.Snapshot(ctx, dir, baseline)
	if err != nil {
		return err
	}
	if snapshot.ID != baseline.Index {
		return errors.New("workspace files changed unexpectedly")
	}
	return nil
}

func stableStage(ctx context.Context, dir string, baseline Baseline, expected Snapshot, workspace Workspace) error {
	if err := workspace.Verify(ctx, dir, baseline); err != nil {
		return err
	}
	actual, err := workspace.Snapshot(ctx, dir, baseline)
	if err != nil {
		return err
	}
	if actual.ID != expected.ID {
		return errors.New("workspace files changed unexpectedly")
	}
	return nil
}

const maxDiagnosticsBytes = 16 * 1024

// boundedFailure derives the minimal executor-facing context of one failed
// check from its full result: the actual argv, the exit code and the tail
// of the diagnostics. The raw stdout and stderr never leave the history.
func boundedFailure(check CheckResult) *CheckFailure {
	diagnostics := check.Diagnostics
	if strings.TrimSpace(diagnostics) == "" {
		// The adapter is not required to prefill the auxiliary diagnostics
		// field: the useful message is assembled from the available output
		// streams, stderr last so an error at the end survives the tail.
		diagnostics = streamDiagnostics(check.Stdout, check.Stderr)
	}
	return &CheckFailure{
		Argv:        append([]string(nil), check.Argv...),
		ExitCode:    check.ExitCode,
		Diagnostics: utf8Tail(diagnostics, maxDiagnosticsBytes),
	}
}

// streamDiagnostics joins the available command output streams into one
// diagnostic text, stdout first and stderr last.
func streamDiagnostics(stdout, stderr string) string {
	var b strings.Builder
	for _, stream := range []string{stdout, stderr} {
		if s := strings.TrimSpace(stream); s != "" {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(s)
		}
	}
	return b.String()
}

// utf8Tail returns at most maxBytes trailing bytes of value without
// splitting a multibyte UTF-8 character at the cut.
func utf8Tail(value string, maxBytes int) string {
	if len(value) <= maxBytes {
		return value
	}
	cut := len(value) - maxBytes
	for cut < len(value) && !utf8.RuneStart(value[cut]) {
		cut++
	}
	return value[cut:]
}

func checkDomains(checks []CheckResult) []domain.Check {
	result := make([]domain.Check, 0, len(checks))
	for _, check := range checks {
		result = append(result, domain.Check{ExitCode: check.ExitCode, Skipped: check.Skipped})
	}
	return result
}

func failedWorkspace(err error) Result {
	return Result{State: domain.Failed, Reason: fmt.Sprintf("workspace changed: %v", err)}
}

func workspaceError(ctx context.Context, err error) Result {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return terminalError(ctxErr, "context error")
	}
	return failedWorkspace(err)
}

func terminalError(err error, fallback string) Result {
	if errors.Is(err, context.Canceled) {
		return Result{State: domain.Interrupted, Reason: "context canceled"}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return Result{State: domain.Failed, Reason: "timeout"}
	}
	return Result{State: domain.Failed, Reason: fallback}
}

func contextResult(ctx context.Context) (Result, bool) {
	if err := ctx.Err(); err != nil {
		return terminalError(err, "context error"), true
	}
	return Result{}, false
}

func validate(req RunRequest, d Dependencies) error {
	if strings.TrimSpace(req.Task) == "" || strings.TrimSpace(req.Workdir) == "" {
		return errors.New("task and workdir are required")
	}
	if !req.Policy.Valid() {
		return fmt.Errorf("invalid fix limit")
	}
	if d.Planner == nil || d.Developer == nil || d.Reviewer == nil || d.Workspace == nil {
		return errors.New("feature adapters are not configured")
	}
	// A checker is required only when check commands are configured: a run
	// without checks performs no check commands at all. Specification
	// defects are rejected before the first executor runs.
	if len(d.Checks) > 0 {
		if d.Checker == nil {
			return errors.New("check commands are configured without a checker")
		}
		if err := validateCheckSpecs(d.Checks); err != nil {
			return err
		}
	}
	return nil
}

// validateCheckSpecs rejects malformed command specifications before any
// executor runs: every configured check needs a program and a complete
// argument vector.
func validateCheckSpecs(checks []CheckSpec) error {
	for i, spec := range checks {
		label := spec.Name
		if label == "" {
			label = fmt.Sprintf("#%d", i+1)
		}
		if len(spec.Argv) == 0 {
			return fmt.Errorf("invalid check command %s: argv is required", label)
		}
		if strings.TrimSpace(spec.Argv[0]) == "" {
			return fmt.Errorf("invalid check command %s: program name is required", label)
		}
		for _, arg := range spec.Argv[1:] {
			if arg == "" {
				return fmt.Errorf("invalid check command %s: arguments must not be empty", label)
			}
		}
	}
	return nil
}
