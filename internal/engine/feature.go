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
	plan, err := deps.Planner.Plan(ctx, PlanRequest{Task: req.Task, Workdir: req.Workdir})
	if err != nil || strings.TrimSpace(plan.Plan) == "" {
		return Result{State: domain.Failed, Reason: "planning failed"}
	}
	if _, err = deps.Developer.Develop(ctx, DeveloperRequest{Task: req.Task, Plan: plan.Plan, Workdir: req.Workdir, Phase: Implement}); err != nil {
		return Result{State: domain.Failed, Reason: "implementation failed"}
	}

	fixes := 0
	var checks []CheckResult
	for {
		if err := ctx.Err(); err != nil {
			return Result{State: domain.Interrupted, Reason: err.Error()}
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
		checks = []CheckResult{check}
		if check.ExitCode != 0 {
			if !req.Policy.CanFix(fixes) {
				return Result{State: domain.Rejected, Diff: diff, Reason: "fix limit reached"}
			}
			beforeFix, err := deps.Workspace.Snapshot(ctx, req.Workdir, baseline)
			if err != nil {
				return Result{State: domain.Failed, Reason: "snapshot failed"}
			}
			fixes++
			if _, err := deps.Developer.Develop(ctx, DeveloperRequest{Task: req.Task, Plan: plan.Plan, Workdir: req.Workdir, Diff: diff, Reason: check.Diagnostics, Phase: Fix, Attempt: fixes}); err != nil {
				return Result{State: domain.Failed, Reason: "fix failed"}
			}
			afterFix, err := deps.Workspace.Snapshot(ctx, req.Workdir, baseline)
			if err != nil {
				return Result{State: domain.Failed, Reason: "snapshot failed"}
			}
			if afterFix.ID == beforeFix.ID {
				return Result{State: domain.Rejected, Diff: diff, Reason: "fix made no changes"}
			}
			continue
		}

		raw, err := deps.Reviewer.Review(ctx, ReviewRequest{Task: req.Task, Plan: plan.Plan, Workdir: req.Workdir, Diff: diff, Checks: checks})
		if err != nil {
			return Result{State: domain.Failed, Reason: "review failed"}
		}
		review, err := parseReview(raw.Raw)
		if err != nil {
			return Result{State: domain.Failed, Reason: "invalid review"}
		}
		if review.Verdict == domain.Approve {
			currentSnapshot, err := deps.Workspace.Snapshot(ctx, req.Workdir, baseline)
			if err != nil {
				return Result{State: domain.Failed, Reason: "snapshot failed"}
			}
			state := domain.EvaluateAcceptance(domain.AcceptanceInput{
				Diff: diff, Checks: []domain.Check{{ExitCode: check.ExitCode}}, Review: review,
				HasReview: true, HasChecks: !check.Skipped, CurrentSnapshot: currentSnapshot.ID == checkedSnapshot.ID,
			})
			return Result{State: state, Diff: diff, Review: &review}
		}
		if !req.Policy.CanFix(fixes) {
			return Result{State: domain.Rejected, Diff: diff, Review: &review, Reason: "fix limit reached"}
		}
		beforeFix, err := deps.Workspace.Snapshot(ctx, req.Workdir, baseline)
		if err != nil {
			return Result{State: domain.Failed, Reason: "snapshot failed"}
		}
		fixes++
		if _, err := deps.Developer.Develop(ctx, DeveloperRequest{Task: req.Task, Plan: plan.Plan, Workdir: req.Workdir, Diff: diff, Reason: strings.Join(review.Findings, "\n"), Phase: Fix, Attempt: fixes}); err != nil {
			return Result{State: domain.Failed, Reason: "fix failed"}
		}
		afterFix, err := deps.Workspace.Snapshot(ctx, req.Workdir, baseline)
		if err != nil {
			return Result{State: domain.Failed, Reason: "snapshot failed"}
		}
		if afterFix.ID == beforeFix.ID {
			return Result{State: domain.Rejected, Diff: diff, Review: &review, Reason: "fix made no changes"}
		}
	}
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
