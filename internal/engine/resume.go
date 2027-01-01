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
	if c.ContractVersion != ContractVersion || c.Baseline != s.baseline || c.Outcome != OutcomeConfirmed || c.FixesUsed < 0 || int(c.FixesUsed) > s.req.Policy.Budget() || !validTaskCursor(c) || c.ArtifactVersion < 0 || strings.TrimSpace(c.Plan) == "" {
		return false
	}
	if s.hasEvidenceChecks() {
		indexes := s.evidenceIndexes()
		if c.BaselineContract != EvidenceContractVersion || len(c.BaselineChecks) > len(indexes) {
			return false
		}
		for i, result := range c.BaselineChecks {
			if i >= len(indexes) || result.Index != indexes[i] || result.EvidenceRef == "" {
				return false
			}
		}
	} else if len(c.BaselineChecks) != 0 || c.BaselineContract != 0 {
		return false
	}
	if c.NextAction == ActionBaseline && len(c.BaselineChecks) == 0 && !s.hasEvidenceChecks() {
		return false
	}
	if c.NextAction == ActionBaseline && len(c.BaselineChecks) >= len(s.evidenceIndexes()) {
		return false
	}
	if c.NextAction == ActionImplement && s.hasEvidenceChecks() && len(c.BaselineChecks) != len(s.evidenceIndexes()) {
		return false
	}
	n := len(c.ConfirmedChecks)
	if n > len(s.deps.Checks) {
		return false
	}
	for i, r := range c.ConfirmedChecks {
		if r.Index != i || r.Skipped {
			return false
		}
		if len(s.deps.Checks) <= i || len(s.deps.Checks[i].Processor) == 0 {
			if r.ExitCode != 0 || r.ComparisonKind != "" {
				return false
			}
			continue
		}
		if r.EvidenceRef == "" || (r.ComparisonKind != string(domain.EvidencePassedResult) && r.ComparisonKind != string(domain.EvidenceBaselineOnly)) {
			return false
		}
		if r.ComparisonKind == string(domain.EvidencePassedResult) && r.ExitCode != 0 {
			return false
		}
		if r.ComparisonKind == string(domain.EvidenceBaselineOnly) && r.ExitCode == 0 {
			return false
		}
	}
	if c.NextAction == ActionBaseline {
		return c.Attempt == 1 && n == 0 && c.CurrentSnapshot.ID == ""
	}
	if c.NextAction == ActionImplement {
		if c.TaskIndex > 0 {
			return c.TaskIndex < len(c.Tasks) && c.Verdict == domain.Approve && c.FixesUsed == 0 && n == 0 && c.CurrentSnapshot.ID != "" && c.CurrentSnapshot.ID != s.baseline.Index
		}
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
		return c.TaskIndex == len(c.Tasks) && n == len(s.deps.Checks) && c.Verdict == domain.Approve
	case ActionFix:
		if c.FixContext == nil {
			return false
		}
		if len(c.FixContext.MissingOutputs) > 0 {
			return n == 0 && c.Verdict == "" && c.FixContext.Check == nil && len(c.FixContext.Findings) == 0
		}
		if failed := c.FixContext.Check; failed != nil {
			if failed.CheckIndex != n || n >= len(s.deps.Checks) {
				return false
			}
			if len(s.deps.Checks[n].Processor) == 0 {
				return failed.ExitCode != 0
			}
			return failed.ComparisonKind == string(domain.EvidenceRegression) || failed.ComparisonKind == string(domain.EvidenceCoverageLoss)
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
	if !last.InvocationID.Valid() || last.Attempt < 1 || last.Fix < 0 || ((c == nil || len(c.Tasks) == 0) && last.Attempt != LogicalAttempt(last.Fix)+1) || int(last.Fix) > s.req.Policy.Budget() {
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
	if len(c.Tasks) > 0 && !validTaskHistory(*c, history) {
		return false
	}
	// A JSON prefix alone is not evidence that the checks actually ran.
	var confirmed, previous StageKind
	var checks, baselines int
	for _, e := range history {
		if e.Status == InvocationFinal {
			return false
		}
		if e.Status != InvocationConfirmed {
			continue
		}
		// Baseline evidence is collected once, before the first implementation.
		if e.Kind == StageBaseline {
			if e.Attempt != 1 || e.Fix != 0 || (previous != StagePlan && previous != StageBaseline) {
				return false
			}
			baselines++
		}
		previous = e.Kind
		if e.Attempt != c.Attempt {
			continue
		}
		confirmed = e.Kind
		if e.Kind == StageCheck {
			checks++
		}
	}
	wantChecks := len(c.ConfirmedChecks)
	wantBaselines := len(c.BaselineChecks)
	expectedStage := StageCheck
	switch c.NextAction {
	case ActionImplement:
		if c.TaskIndex > 0 {
			expectedStage = StageReview
			wantChecks = len(s.deps.Checks)
			break
		}
		expectedStage = StagePlan
		if wantBaselines > 0 {
			expectedStage = StageBaseline
		}
	case ActionBaseline:
		expectedStage = StagePlan
		if wantBaselines > 0 {
			expectedStage = StageBaseline
		}
	case ActionCheck:
		if wantChecks == 0 {
			expectedStage = StageImplement
			if c.FixesUsed > 0 {
				expectedStage = StageFix
			}
		}
	case ActionReview:
		if c.TaskIndex > 0 && c.TaskIndex == len(c.Tasks) && c.Verdict == domain.Approve {
			expectedStage = StageReview
		}
	case ActionFix:
		if len(c.FixContext.MissingOutputs) > 0 {
			expectedStage = StageImplement
			if c.FixesUsed > 0 {
				expectedStage = StageFix
			}
		} else if c.FixContext.Check != nil {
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
	if checks != wantChecks || baselines != wantBaselines || expectedStage != confirmed {
		return false
	}
	if last.Status == InvocationConfirmed {
		return last.Attempt == c.Attempt
	}
	if last.Status != InvocationStarted && last.Status != InvocationTechnicalError && last.Status != InvocationInterrupted {
		return false
	}
	if last.Kind == StageFix {
		return c.NextAction == ActionFix && last.Attempt == c.Attempt+1 && last.Fix == c.FixesUsed+1
	}
	if last.Kind == StageImplement && c.TaskIndex > 0 {
		return c.NextAction == ActionImplement && last.Attempt == c.Attempt+1 && last.Fix == 0
	}
	return last.Attempt == c.Attempt && NextAction(last.Kind) == c.NextAction
}

// validCheckpoint has checked the index against the caller's command list.
func (s *runState) restoredFix() *FixContext {
	reason := s.loadedCheckpoint.FixContext
	if f := reason.Check; f != nil {
		return &FixContext{Check: &CheckFailure{Argv: append([]string(nil), s.deps.Checks[f.CheckIndex].Argv...), ExitCode: f.ExitCode, Diagnostics: f.Diagnostics, ComparisonKind: f.ComparisonKind, ExistingIssues: f.ExistingIssues, NewIssues: f.NewIssues, ResolvedIssues: f.ResolvedIssues, MissingItems: f.MissingItems, NewIssueIDs: append([]string(nil), f.NewIssueIDs...), MissingItemIDs: append([]string(nil), f.MissingItemIDs...)}}
	}
	return &FixContext{MissingOutputs: append([]string(nil), reason.MissingOutputs...), Findings: append([]string(nil), reason.Findings...)}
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
			if err := plans.VerifyPlan(ctx, s.runID, PlanArtifact{Plan: c.Plan, Outputs: c.PlannedOutput, Tasks: c.Tasks}); err != nil {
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
