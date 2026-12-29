package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Sergionius/diffmill/internal/domain"
)

func Run(ctx context.Context, req RunRequest, deps Dependencies) Result {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := validate(req, deps); err != nil {
		return Result{State: domain.Failed, Reason: err.Error()}
	}
	if err := ctx.Err(); err != nil {
		return Result{State: domain.Interrupted, Reason: err.Error()}
	}
	baseline, err := deps.Workspace.Baseline(ctx, req.Workdir)
	if err != nil {
		return Result{State: domain.Failed, Reason: "workspace unavailable"}
	}
	if err := stableFiles(ctx, req.Workdir, baseline, deps.Workspace); err != nil {
		return failedWorkspace(err)
	}
	plan, err := deps.Planner.Plan(ctx, PlanRequest{Task: req.Task, Workdir: req.Workdir})
	planText := strings.TrimSpace(plan.Plan)
	if err != nil || planText == "" {
		return Result{State: domain.Failed, Reason: "planning failed"}
	}
	if err := stableFiles(ctx, req.Workdir, baseline, deps.Workspace); err != nil {
		return failedWorkspace(err)
	}
	if _, err = deps.Developer.Develop(ctx, DeveloperRequest{Task: req.Task, Plan: planText, Workdir: req.Workdir, Phase: Implement}); err != nil {
		return Result{State: domain.Failed, Reason: "implementation failed"}
	}
	if err := deps.Workspace.Verify(ctx, req.Workdir, baseline); err != nil {
		return failedWorkspace(err)
	}

	fixes := 0
	var history []attemptRecord
	for {
		if err := ctx.Err(); err != nil {
			return Result{State: domain.Interrupted, Reason: err.Error()}
		}
		if err := deps.Workspace.Verify(ctx, req.Workdir, baseline); err != nil {
			return failedWorkspace(err)
		}
		diff, err := deps.Workspace.Diff(ctx, req.Workdir, baseline)
		if err != nil {
			return Result{State: domain.Failed, Reason: "diff failed"}
		}
		if strings.TrimSpace(diff) == "" {
			return Result{State: domain.Rejected, Reason: "no changes"}
		}

		checkedSnapshot, err := deps.Workspace.Snapshot(ctx, req.Workdir, baseline)
		if err != nil {
			return Result{State: domain.Failed, Reason: "snapshot failed"}
		}
		check, err := deps.Checker.Check(ctx, CheckRequest{Workdir: req.Workdir, Diff: diff})
		if err != nil {
			return Result{State: domain.Failed, Reason: "check failed"}
		}
		check = normalizeCheck(check)
		history = append(history, attemptRecord{Check: &check})
		if err := stableStage(ctx, req.Workdir, baseline, checkedSnapshot, deps.Workspace); err != nil {
			return failedWorkspace(err)
		}
		if check.ExitCode != 0 {
			if !req.Policy.CanFix(fixes) {
				return Result{State: domain.Rejected, Diff: diff, Reason: "fix limit reached"}
			}
			result, terminal := fix(ctx, req, deps, baseline, planText, diff, FixReason{Check: &check}, &fixes)
			if terminal {
				return result
			}
			continue
		}

		raw, err := deps.Reviewer.Review(ctx, ReviewRequest{Task: req.Task, Plan: planText, Workdir: req.Workdir, Diff: diff, Checks: []CheckResult{check}})
		if err != nil {
			return Result{State: domain.Failed, Reason: "review failed"}
		}
		if err := stableStage(ctx, req.Workdir, baseline, checkedSnapshot, deps.Workspace); err != nil {
			return failedWorkspace(err)
		}
		review, err := parseReview(raw.Raw)
		if err != nil {
			return Result{State: domain.Failed, Reason: "invalid review"}
		}
		history = append(history, attemptRecord{Review: &review})
		if review.Verdict == domain.Approve {
			currentSnapshot, err := deps.Workspace.Snapshot(ctx, req.Workdir, baseline)
			if err != nil {
				return Result{State: domain.Failed, Reason: "snapshot failed"}
			}
			if currentSnapshot.ID != checkedSnapshot.ID {
				return failedWorkspace(errors.New("workspace changed before final result"))
			}
			state := domain.EvaluateAcceptance(domain.AcceptanceInput{
				Diff: diff, Checks: []domain.Check{{ExitCode: check.ExitCode}}, Review: review,
				HasReview: true, HasChecks: !check.Skipped, CurrentSnapshot: true,
			})
			return Result{State: state, Diff: diff, Review: &review}
		}
		if !req.Policy.CanFix(fixes) {
			return Result{State: domain.Rejected, Diff: diff, Review: &review, Reason: "fix limit reached"}
		}
		result, terminal := fix(ctx, req, deps, baseline, planText, diff, FixReason{Findings: review.Findings}, &fixes)
		if terminal {
			result.Review = &review
			return result
		}
	}
}

func fix(ctx context.Context, req RunRequest, deps Dependencies, baseline Baseline, plan, diff string, reason FixReason, fixes *int) (Result, bool) {
	before, err := deps.Workspace.Snapshot(ctx, req.Workdir, baseline)
	if err != nil {
		return Result{State: domain.Failed, Reason: "snapshot failed"}, true
	}
	(*fixes)++
	request := DeveloperRequest{Task: req.Task, Plan: plan, Workdir: req.Workdir, Diff: diff, Phase: Fix, Attempt: *fixes}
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
		return Result{State: domain.Failed, Reason: "fix failed"}, true
	}
	if err := deps.Workspace.Verify(ctx, req.Workdir, baseline); err != nil {
		return failedWorkspace(err), true
	}
	after, err := deps.Workspace.Snapshot(ctx, req.Workdir, baseline)
	if err != nil {
		return Result{State: domain.Failed, Reason: "snapshot failed"}, true
	}
	if after.ID == before.ID {
		return Result{State: domain.Rejected, Diff: diff, Reason: "fix made no changes"}, true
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

type attemptRecord struct {
	Check  *CheckResult
	Review *domain.Review
}

const maxDiagnosticsBytes = 16 * 1024

func normalizeCheck(check CheckResult) CheckResult {
	check.Diagnostics = tail(check.Diagnostics, maxDiagnosticsBytes)
	return check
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

func validate(req RunRequest, d Dependencies) error {
	if strings.TrimSpace(req.Task) == "" || req.Workdir == "" {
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
