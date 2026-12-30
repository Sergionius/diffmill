package engine

import (
	"context"
	"errors"
	"strings"

	"github.com/Sergionius/diffmill/internal/domain"
)

// Resume never executes a command from storage. Checks come from the caller.
func Resume(ctx context.Context, req RunRequest, deps Dependencies) Result {
	if !req.RunID.Valid() {
		return Result{State: domain.Failed, Reason: "invalid run ID"}
	}
	return Run(ctx, req, deps)
}

// A confirmed check prefix belongs to one snapshot and one logical attempt.
func (s *runState) validCheckpoint(c Checkpoint) bool {
	if c.ContractVersion != ContractVersion || c.Baseline != s.baseline || c.Outcome != OutcomeConfirmed || c.FixesUsed < 0 || int(c.FixesUsed) > s.req.Policy.Budget() || c.Attempt != LogicalAttempt(c.FixesUsed)+1 || c.ArtifactVersion < 0 || strings.TrimSpace(c.Plan) == "" {
		return false
	}
	n := len(c.ConfirmedChecks)
	if n > len(s.deps.Checks) {
		return false
	}
	for i, r := range c.ConfirmedChecks {
		if r.Index != i || r.Skipped || r.ExitCode != 0 {
			return false
		}
	}
	if c.NextAction == ActionImplement {
		return c.Attempt == 1 && n == 0 && c.CurrentSnapshot.ID == ""
	}
	if c.CurrentSnapshot.ID == "" || c.CurrentSnapshot.ID == s.baseline.Index {
		return false
	}
	switch c.NextAction {
	case ActionCheck:
		return n == 0 || n < len(s.deps.Checks)
	case ActionReview:
		return n == len(s.deps.Checks)
	case ActionFinalAccept:
		return n == len(s.deps.Checks) && c.Verdict == domain.Approve
	case ActionFix:
		if c.FixContext == nil {
			return false
		}
		if failed := c.FixContext.Check; failed != nil {
			return failed.CheckIndex == n && n < len(s.deps.Checks) && failed.ExitCode != 0
		}
		return c.Verdict == domain.RequestChanges && n == len(s.deps.Checks) && len(c.FixContext.Findings) > 0
	}
	return false
}

func (e StageHistoryEntry) UnfinishedWrite() bool {
	return (e.Kind == StageImplement || e.Kind == StageFix) && (e.Status == InvocationStarted || e.Status == InvocationTechnicalError || e.Status == InvocationInterrupted)
}

// Missing confirmed data must never send a previously started writer back to plan.
func (s *runState) validHistory(history []StageHistoryEntry) bool {
	c := s.loadedCheckpoint
	if len(history) == 0 {
		return c == nil
	}
	last := history[len(history)-1]
	if !last.InvocationID.Valid() || last.Attempt < 1 || last.Fix < 0 || last.Attempt != LogicalAttempt(last.Fix)+1 || int(last.Fix) > s.req.Policy.Budget() {
		return false
	}
	if c == nil {
		for _, e := range history {
			if e.Kind != StagePlan || e.Status == InvocationConfirmed || e.Status == InvocationFinal {
				return false
			}
		}
		return true
	}
	// A JSON prefix alone is not evidence that the checks actually ran.
	var confirmed StageKind
	var checks int
	for _, e := range history {
		if e.Status == InvocationFinal {
			return false
		}
		if e.Status != InvocationConfirmed || e.Attempt != c.Attempt {
			continue
		}
		confirmed = e.Kind
		if e.Kind == StageCheck {
			checks++
		}
	}
	wantChecks := len(c.ConfirmedChecks)
	expectedStage := StageCheck
	switch c.NextAction {
	case ActionImplement:
		expectedStage = StagePlan
	case ActionCheck:
		if wantChecks == 0 {
			expectedStage = StageImplement
			if c.Attempt > 1 {
				expectedStage = StageFix
			}
		}
	case ActionFix:
		if c.FixContext.Check != nil {
			wantChecks++
		} else {
			expectedStage = StageReview
		}
	case ActionFinalAccept:
		expectedStage = StageReview
	}
	if len(s.deps.Checks) == 0 && (expectedStage == StageReview || expectedStage == StageCheck) {
		wantChecks = 1
	} // skipped
	if checks != wantChecks || expectedStage != confirmed {
		return false
	}
	if last.Status == InvocationConfirmed {
		return last.Attempt == c.Attempt
	}
	if last.Status != InvocationStarted && last.Status != InvocationTechnicalError && last.Status != InvocationInterrupted {
		return false
	}
	if last.Kind == StageFix {
		return c.NextAction == ActionFix && last.Attempt == c.Attempt+1
	}
	return last.Attempt == c.Attempt && NextAction(last.Kind) == c.NextAction
}

// validCheckpoint has checked the index against the caller's command list.
func (s *runState) restoredFix() *FixContext {
	reason := s.loadedCheckpoint.FixContext
	if f := reason.Check; f != nil {
		return &FixContext{Check: &CheckFailure{Argv: append([]string(nil), s.deps.Checks[f.CheckIndex].Argv...), ExitCode: f.ExitCode, Diagnostics: f.Diagnostics}}
	}
	return &FixContext{Findings: append([]string(nil), reason.Findings...)}
}

func (s *runState) verifyRecovery(ctx context.Context) error {
	invalid := errors.New("invalid recovery material")
	c := s.loadedCheckpoint
	if c != nil {
		if _, ok := s.deps.Workspace.(OutputWorkspace); ok {
			if _, err := validatePlannedOutputs(c.PlannedOutput, s.baseline.Root); err != nil {
				return invalid
			}
		}
		if plans, ok := s.deps.Persistence.(interface {
			VerifyPlan(context.Context, RunID, PlanArtifact) error
		}); ok {
			if err := plans.VerifyPlan(ctx, s.runID, PlanArtifact{Plan: c.Plan, Outputs: c.PlannedOutput}); err != nil {
				return invalid
			}
		}
	}
	expected := Snapshot{ID: s.baseline.Index}
	if c != nil && c.CurrentSnapshot.ID != "" {
		expected = c.CurrentSnapshot
		if store, ok := s.deps.Persistence.(DurableSnapshotStore); ok {
			a, err := store.LoadAttemptVersion(ctx, s.runID, c.Attempt, c.ArtifactVersion)
			if err != nil || a.Baseline != s.baseline || a.Snapshot != expected || a.Previous != c.PreviousSnapshot {
				return invalid
			}
			if recovery, ok := s.deps.Workspace.(SnapshotRecovery); ok {
				restored, err := recovery.RestoreSnapshot(ctx, s.req.Workdir, s.baseline, expected, a.Patch)
				if err != nil || restored != expected {
					return invalid
				}
			}
		}
	}
	// Rebuilding a missing object does not establish freshness of the user files.
	if s.partial == nil {
		return stableStage(ctx, s.req.Workdir, s.baseline, expected, s.deps.Workspace)
	}
	return nil
}
