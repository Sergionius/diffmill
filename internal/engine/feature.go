package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Sergionius/diffmill/internal/domain"
)

func Run(ctx context.Context, req RunRequest, deps Dependencies) (result Result) {
	if ctx == nil {
		ctx = context.Background()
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
		// The expected snapshot must still describe the working copy before
		// the non-writing check stage starts.
		if err := stableStage(ctx, req.Workdir, baseline, expected, deps.Workspace); err != nil {
			return failedWorkspace(err)
		}
		checks, err := deps.Checker.Check(ctx, CheckRequest{Workdir: req.Workdir, Diff: comparison.Diff})
		if err != nil {
			return terminalError(err, "check failed")
		}
		checks = normalizeChecks(checks)
		fixed := false
		for i := range checks {
			check := checks[i]
			history = append(history, StageRecord{Stage: "check", Attempt: fixes + 1, Check: &check, Snapshot: expected.ID})
			if check.ExitCode != 0 && !check.Skipped {
				if err := stableStage(ctx, req.Workdir, baseline, expected, deps.Workspace); err != nil {
					return failedWorkspace(err)
				}
				if !req.Policy.CanFix(fixes) {
					return Result{State: domain.Rejected, Diff: comparison.Diff, ChangedPaths: comparison.ChangedPaths, Reason: "fix limit reached"}
				}
				result, terminal := fix(ctx, req, deps, baseline, planText, comparison, expected, FixReason{Check: &check}, &fixes, &history)
				if terminal {
					return result
				}
				fixed = true
				break
			}
		}
		if fixed {
			continue
		}
		if err := stableStage(ctx, req.Workdir, baseline, expected, deps.Workspace); err != nil {
			return failedWorkspace(err)
		}

		// An empty result is an explicit skipped check pass. It may be reviewed,
		// but domain policy will make the final state unverified.
		reviewChecks := checks
		if len(reviewChecks) == 0 {
			reviewChecks = []CheckResult{{Skipped: true}}
			history = append(history, StageRecord{Stage: "check", Attempt: fixes + 1, Check: &reviewChecks[0], Snapshot: expected.ID})
		} else {
			// Preserve an explicit skipped result for reviewers even when a
			// checker chooses to return it as its only result.
			for i := range reviewChecks {
				if reviewChecks[i].Skipped {
					reviewChecks = []CheckResult{{Skipped: true}}
					break
				}
			}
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
				Diff: comparison.Diff, Checks: checkDomains(checks), Review: review,
				HasReview: true, CurrentSnapshot: final.ID == expected.ID,
			})
			return Result{State: state, Diff: comparison.Diff, ChangedPaths: comparison.ChangedPaths, Review: &review}
		}
		if !req.Policy.CanFix(fixes) {
			return Result{State: domain.Rejected, Diff: comparison.Diff, ChangedPaths: comparison.ChangedPaths, Review: &review, Reason: "fix limit reached"}
		}
		result, terminal := fix(ctx, req, deps, baseline, planText, comparison, expected, FixReason{Findings: review.Findings}, &fixes, &history)
		if terminal {
			result.Review = &review
			return result
		}
	}
}

// fix hands the attempt context to the next writing attempt. Progress is
// measured against expected, the last confirmed snapshot of the previous
// attempt; no replacement snapshot is captured before the executor runs.
func fix(ctx context.Context, req RunRequest, deps Dependencies, baseline Baseline, plan string, comparison Comparison, expected Snapshot, reason FixReason, fixes *int, history *[]StageRecord) (Result, bool) {
	if result, done := contextResult(ctx); done {
		return result, true
	}
	(*fixes)++
	request := DeveloperRequest{Task: req.Task, Plan: plan, Workdir: req.Workdir, Diff: comparison.Diff, Phase: Fix, Attempt: *fixes}
	if reason.Check != nil {
		request.Reason = reason.Check.Diagnostics
		check := *reason.Check
		check.Argv = append([]string(nil), check.Argv...)
		request.FixContext = &FixContext{Check: &check}
	} else {
		request.Reason = strings.Join(reason.Findings, "\n")
		request.FixContext = &FixContext{Findings: append([]string(nil), reason.Findings...)}
	}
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

func normalizeChecks(checks []CheckResult) []CheckResult {
	for i := range checks {
		checks[i].Diagnostics = tail(checks[i].Diagnostics, maxDiagnosticsBytes)
	}
	return checks
}

func checkDomains(checks []CheckResult) []domain.Check {
	result := make([]domain.Check, 0, len(checks))
	for _, check := range checks {
		result = append(result, domain.Check{ExitCode: check.ExitCode, Skipped: check.Skipped})
	}
	return result
}

func tail(value string, maxBytes int) string {
	if len(value) <= maxBytes {
		return value
	}
	return value[len(value)-maxBytes:]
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
	if d.Planner == nil || d.Developer == nil || d.Reviewer == nil || d.Checker == nil || d.Workspace == nil {
		return errors.New("feature adapters are not configured")
	}
	return nil
}
