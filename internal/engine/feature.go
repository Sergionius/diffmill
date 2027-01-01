package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Sergionius/diffmill/internal/domain"
)

// runState carries the state shared by the internal stage operations of one
// Run invocation: the request, the assembled dependencies, the immutable
// baseline, the plan and the growing run history. It is a plain value
// grouping for the sequential workflow, not a workflow framework.
type runState struct {
	req                    RunRequest
	deps                   Dependencies
	baseline               Baseline
	plan                   string
	outputs                []PlannedOutput
	fixes                  int
	tasks                  []PlanTask
	taskIndex, attemptBase int
	previous, expected     Snapshot
	lastInvocation         InvocationID
	artifactVersion        int
	paths                  []string
	history                []StageRecord
	runID                  RunID
	implementInvocation    InvocationID
	fixInvocation          InvocationID
	loadedCheckpoint       *Checkpoint
	partial                *StageHistoryEntry
	partialVersion         int
	resumed                bool
	confirmedChecks        []PersistedCheckResult
	baselineChecks         []PersistedCheckResult
	baselineReports        map[int]domain.EvidenceReport
	currentComparisons     map[int]*domain.EvidenceComparison
	pendingInvocation      bool
}

func Run(ctx context.Context, req RunRequest, deps Dependencies) (result Result) {
	if ctx == nil {
		ctx = context.Background()
	}
	state := &runState{req: req, deps: deps, history: make([]StageRecord, 0)}
	defer func() {
		result = state.finish(ctx, result)
		result.RunID = state.runID
		result.History = state.history
		result.ChangedPaths = state.paths
	}()
	// Plan once. Each writer starts a new attempt against the original baseline.
	if fail, done := state.prepare(ctx); done {
		return fail
	}
	if state.partial != nil {
		if fail, done := state.continuePartial(ctx); done {
			return fail
		}
	} else {
		if state.loadedCheckpoint == nil || state.loadedCheckpoint.NextAction == ActionPlan {
			if fail, done := state.planStage(ctx); done {
				return fail
			}
		}
		if state.loadedCheckpoint == nil || state.loadedCheckpoint.NextAction == ActionPlan || state.loadedCheckpoint.NextAction == ActionBaseline {
			if fail, done := state.baselineStage(ctx); done {
				return fail
			}
		}
		if state.loadedCheckpoint == nil || state.loadedCheckpoint.NextAction == ActionPlan || state.loadedCheckpoint.NextAction == ActionBaseline || state.loadedCheckpoint.NextAction == ActionImplement {
			if fail, done := state.implementStage(ctx); done {
				return fail
			}
		}
	}
	if state.loadedCheckpoint != nil && state.loadedCheckpoint.NextAction == ActionFinalAccept {
		// A resumed run has no in-memory StageRecord history. Keep the final
		// acceptance boundary observable before finalizeResult accesses it.
		state.history = append(state.history, StageRecord{Stage: string(StageReview), Attempt: int(state.loadedCheckpoint.Attempt)})
		comparison, fail, done := state.resumeComparison(ctx)
		if done {
			return fail
		}
		review := domain.Review{Verdict: state.loadedCheckpoint.Verdict}
		return state.finalizeResult(ctx, state.expected, comparison, state.checkResultsFromCheckpoint(), review)
	}
	if state.loadedCheckpoint != nil && state.loadedCheckpoint.NextAction == ActionFix {
		comparison, fail, done := state.resumeComparison(ctx)
		if done {
			return fail
		}
		reason := state.restoredFix()
		if len(reason.MissingOutputs) > 0 {
			reason = state.incomplete(comparison.ChangedPaths)
			if reason == nil {
				return Result{State: domain.Failed, Reason: "invalid resume history"}
			}
			if !state.req.Policy.CanFix(state.fixes) {
				return Result{State: domain.Rejected, Diff: comparison.Diff, Reason: "required tracked changes missing"}
			}
		}
		if !state.req.Policy.CanFix(state.fixes) {
			result := Result{State: domain.Rejected, Diff: comparison.Diff, Reason: "fix limit reached"}
			if len(reason.Findings) > 0 {
				result.Review = &domain.Review{Verdict: domain.RequestChanges, Findings: reason.Findings}
			}
			return result
		}
		if result, done := state.fixAttempt(ctx, comparison, state.expected, reason); done {
			return result
		}
	}
	for {
		if result, done := contextResult(ctx); done {
			return result
		}
		var comparison Comparison
		var fail Result
		var done bool
		if state.loadedCheckpoint != nil && (state.loadedCheckpoint.NextAction == ActionCheck || state.loadedCheckpoint.NextAction == ActionReview) {
			comparison, fail, done = state.resumeComparison(ctx)
		} else {
			comparison, fail, done = state.captureAttempt(ctx)
		}
		if done {
			return fail
		}
		expected := state.expected
		if reason := state.incomplete(comparison.ChangedPaths); reason != nil {
			if !state.req.Policy.CanFix(state.fixes) {
				return Result{State: domain.Rejected, Diff: comparison.Diff, Reason: "required tracked changes missing"}
			}
			if result, done := state.fixAttempt(ctx, comparison, expected, reason); done {
				return result
			}
			continue
		}
		var passed []CheckResult
		var failure *CheckResult
		resumeReview := state.loadedCheckpoint != nil && state.loadedCheckpoint.NextAction == ActionReview
		state.loadedCheckpoint = nil
		if resumeReview {
			passed = state.checkResultsFromCheckpoint()
		} else {
			passed, failure, fail, done = state.executeChecks(ctx, expected)
			if done {
				return fail
			}
		}
		if failure != nil {
			if !state.req.Policy.CanFix(state.fixes) {
				return Result{State: domain.Rejected, Diff: comparison.Diff, Reason: "fix limit reached"}
			}
			if result, done := state.fixAttempt(ctx, comparison, expected, &FixContext{Check: boundedFailure(*failure)}); done {
				return result
			}
			// The next attempt restarts the checks from the first command.
			continue
		}

		// A run without configured checks is not an executed check pass: the
		// reviewer receives one explicit skipped status and the domain policy
		// turns an approval into an unverified result.
		reviewChecks := passed
		if len(state.deps.Checks) == 0 {
			reviewChecks = []CheckResult{{Skipped: true}}
			state.history = append(state.history, StageRecord{Stage: "check", Attempt: state.attempt(), Check: &reviewChecks[0], Snapshot: expected.ID})
			if p := state.persistent(); p != nil && !resumeReview {
				invocation, err := p.begin(ctx, StageCheck, LogicalAttempt(state.attempt()), FixNumber(state.fixes))
				if err != nil {
					return persistenceFailure(ctx, err)
				}
				if err := p.complete(ctx, invocation, InvocationConfirmed, OutcomeConfirmed, state.checkpoint(ActionReview, OutcomeConfirmed)); err != nil {
					return persistenceFailure(ctx, err)
				}
			}
		}
		review, fail, done := state.reviewStage(ctx, expected, comparison.Diff, reviewChecks)
		if done {
			return fail
		}
		if review.Verdict == domain.Approve && state.scoped() {
			state.advanceTask()
			if state.scoped() {
				if fail, done := state.implementStage(ctx); done {
					return fail
				}
				continue
			}
			// The last task just ran every configured check on this exact tree.
			review, fail, done = state.reviewStage(ctx, expected, comparison.Diff, reviewChecks)
			if done {
				return fail
			}
		}
		if review.Verdict == domain.Approve {
			return state.finalizeResult(ctx, expected, comparison, reviewChecks, review)
		}
		if !state.req.Policy.CanFix(state.fixes) {
			// The terminal checkpoint must retain the reviewer's findings.
			return Result{State: domain.Rejected, Diff: comparison.Diff, Review: &review, Reason: "fix limit reached"}
		}
		if result, done := state.fixAttempt(ctx, comparison, expected, &FixContext{Findings: append([]string(nil), review.Findings...)}); done {
			result.Review = &review
			return result
		}
	}
}

func (s *runState) resumeComparison(ctx context.Context) (Comparison, Result, bool) {
	if err := stableStage(ctx, s.req.Workdir, s.baseline, s.expected, s.deps.Workspace); err != nil {
		return Comparison{}, terminalError(ctx, err, "workspace changed unexpectedly"), true
	}
	comparison, err := s.deps.Workspace.Diff(ctx, s.req.Workdir, s.baseline, s.expected)
	if err != nil || strings.TrimSpace(comparison.Diff) == "" {
		return Comparison{}, terminalError(ctx, err, "diff failed"), true
	}
	s.paths = comparison.ChangedPaths
	return comparison, Result{}, false
}

// prepare validates the request, captures the immutable baseline of the run
// and confirms that the working copy is stable before any executor runs.
func (s *runState) prepare(ctx context.Context) (Result, bool) {
	if err := validate(s.req, s.deps); err != nil {
		return Result{State: domain.Failed, Reason: err.Error()}, true
	}
	if result, done := contextResult(ctx); done {
		return result, true
	}
	if s.req.RunID.Valid() {
		if s.deps.Persistence == nil {
			return Result{State: domain.Failed, Reason: "persistence unavailable"}, true
		}
		s.runID = s.req.RunID
		if rp, ok := s.deps.Persistence.(ResumePersistence); ok {
			config, baseline, err := rp.LoadRun(ctx, s.req.RunID)
			if err != nil {
				return persistenceFailure(ctx, err), true
			}
			if s.deps.RunConfig.ConfigVersion != 0 && config != s.deps.RunConfig {
				return Result{State: domain.Failed, Reason: "resume configuration mismatch"}, true
			}
			if ValidateRunConfig(config) != nil || config.Task != s.req.Task || config.MaxFixes != s.req.Policy.Budget() {
				return Result{State: domain.Failed, Reason: "resume configuration mismatch"}, true
			}
			if config.ConfigVersion == 0 {
				return Result{State: domain.Failed, Reason: "resume requires an M4 run with saved models; start a new run"}, true
			}
			fingerprint, err := ChecksFingerprint(s.deps.Checks)
			if err != nil || fingerprint != config.ChecksFingerprint {
				return Result{State: domain.Failed, Reason: "resume checks mismatch"}, true
			}
			if roots, ok := s.deps.Workspace.(interface {
				Root(context.Context, string) (string, error)
			}); ok {
				root, err := roots.Root(ctx, s.req.Workdir)
				if err != nil || root != baseline.Root {
					return Result{State: domain.Failed, Reason: "workspace changed unexpectedly"}, true
				}
				s.req.Workdir = root
			}
			s.baseline = baseline
			if config.EvidenceEnabled && config.ProcessorSourceTree != s.baseline.Index {
				return Result{State: domain.Failed, Reason: "processor source tree does not match saved run"}, true
			}
		}
		checkpoint, err := s.deps.Persistence.LoadCheckpoint(ctx, s.req.RunID)
		if err != nil && !errors.Is(err, ErrCheckpointNotFound) {
			return persistenceFailure(ctx, err), true
		}
		s.resumed = true
		if err == nil {
			if checkpoint.Terminal() {
				return Result{State: domain.Failed, Reason: "run is already complete"}, true
			}
			if !s.validCheckpoint(checkpoint) {
				return Result{State: domain.Failed, Reason: "invalid resume checkpoint"}, true
			}
			s.plan, s.outputs = checkpoint.Plan, append([]PlannedOutput(nil), checkpoint.PlannedOutput...)
			s.fixes, s.expected = int(checkpoint.FixesUsed), checkpoint.CurrentSnapshot
			s.tasks, s.taskIndex = checkpoint.Tasks, checkpoint.TaskIndex
			s.attemptBase = int(checkpoint.Attempt) - 1 - s.fixes
			if checkpoint.NextAction == ActionImplement && s.taskIndex > 0 {
				s.attemptBase++
			}
			s.confirmedChecks = append([]PersistedCheckResult(nil), checkpoint.ConfirmedChecks...)
			s.baselineChecks = append([]PersistedCheckResult(nil), checkpoint.BaselineChecks...)
			if s.hasEvidenceChecks() {
				if checkpoint.NextAction != ActionPlan && checkpoint.NextAction != ActionBaseline && len(checkpoint.BaselineChecks) != len(s.evidenceIndexes()) {
					return Result{State: domain.Failed, Reason: "incomplete resume baseline evidence"}, true
				}
				s.baselineReports = make(map[int]domain.EvidenceReport)
				s.currentComparisons = make(map[int]*domain.EvidenceComparison)
				if evidence, ok := s.deps.Persistence.(EvidencePersistence); ok {
					for _, item := range s.baselineChecks {
						record, loadErr := evidence.LoadEvidence(ctx, s.req.RunID, 1, "baseline", item.Index)
						digest, digestErr := domain.EvidenceDigest(record.Report)
						processor := strings.Join(s.deps.Checks[item.Index].Processor, "\x00")
						if loadErr != nil || record.RunID != s.req.RunID || record.Attempt != 1 || record.CheckIndex != item.Index || record.SnapshotID != s.baseline.Index || record.SourceTree != sourceTreeDigest(s.baseline.Index) || record.Processor != processor || record.ExitCode != item.ExitCode || record.Digest != item.EvidenceRef || digestErr != nil || digest != item.EvidenceRef {
							return Result{State: domain.Failed, Reason: "invalid resume baseline evidence"}, true
						}
						s.baselineReports[item.Index] = record.Report
					}
					for _, item := range s.confirmedChecks {
						if item.Index < 0 || item.Index >= len(s.deps.Checks) {
							return Result{State: domain.Failed, Reason: "invalid resume current evidence"}, true
						}
						if len(s.deps.Checks[item.Index].Processor) == 0 {
							continue
						}
						record, loadErr := evidence.LoadEvidence(ctx, s.req.RunID, checkpoint.Attempt, "current", item.Index)
						processor := strings.Join(s.deps.Checks[item.Index].Processor, "\x00")
						if loadErr != nil || record.RunID != s.req.RunID || record.Attempt != checkpoint.Attempt || record.CheckIndex != item.Index || record.SnapshotID != checkpoint.CurrentSnapshot.ID || record.SourceTree != sourceTreeDigest(s.baseline.Index) || record.Processor != processor || record.ExitCode != item.ExitCode || record.Digest != item.EvidenceRef {
							return Result{State: domain.Failed, Reason: "invalid resume current evidence"}, true
						}
						comparison := CompareEvidence(s.baselineReports[item.Index], record.Report, s.baselineExit(item.Index), item.ExitCode)
						if comparison.Error != nil || string(comparison.Comparison.Kind) != item.ComparisonKind {
							return Result{State: domain.Failed, Reason: "invalid resume current evidence"}, true
						}
						s.currentComparisons[item.Index] = &comparison.Comparison
					}
				} else if len(s.baselineChecks) > 0 {
					return Result{State: domain.Failed, Reason: "baseline evidence unavailable"}, true
				}
			}
			s.loadedCheckpoint = &checkpoint
			s.previous, s.artifactVersion = checkpoint.PreviousSnapshot, checkpoint.ArtifactVersion
		}
		if s.baseline.Head == "" {
			return Result{State: domain.Failed, Reason: "missing resume baseline"}, true
		}
		history, historyErr := s.deps.Persistence.History(ctx, s.req.RunID)
		if historyErr != nil {
			return persistenceFailure(ctx, historyErr), true
		}
		if !s.validHistory(history) {
			return Result{State: domain.Failed, Reason: "invalid resume history"}, true
		}
		if len(history) > 0 {
			last := history[len(history)-1]
			s.lastInvocation = last.InvocationID
			if last.UnfinishedWrite() {
				if !s.req.ContinuePartial {
					if s.req.Warnings != nil {
						fmt.Fprintf(s.req.Warnings, "warning: run %s may contain partial work from %s attempt %d; no changes were made by Developer\n", s.req.RunID, last.Kind, last.Attempt)
						fmt.Fprintln(s.req.Warnings, "resume again with --continue-partial after reviewing the working copy")
					}
					return Result{State: domain.Failed, Reason: fmt.Sprintf("partial %s attempt %d requires --continue-partial", last.Kind, last.Attempt)}, true
				}
				s.partial = &last
				// Reserve separate slots for the partial and completed trees of each retry.
				s.partialVersion = -1
				for _, entry := range history {
					if entry.Kind == last.Kind && entry.Attempt == last.Attempt {
						s.partialVersion += 2
					}
				}
			}
		}
		if err := s.deps.Workspace.Verify(ctx, s.req.Workdir, s.baseline); err != nil {
			return terminalError(ctx, err, "workspace changed unexpectedly"), true
		}
		if s.req.ContinuePartial && s.partial == nil {
			return Result{State: domain.Failed, Reason: "--continue-partial requires an unfinished implement or fix stage"}, true
		}
		if err := s.verifyRecovery(ctx); err != nil {
			return terminalError(ctx, err, "invalid recovery artifacts or workspace changed unexpectedly"), true
		}
		if s.deps.Ready != nil {
			if err := s.deps.Ready(ctx, s.runID); err != nil {
				return Result{State: domain.Failed, Reason: "readiness failed"}, true
			}
		}
		return Result{}, false
	}
	baseline, err := s.deps.Workspace.Baseline(ctx, s.req.Workdir)
	if err != nil {
		return terminalError(ctx, err, "workspace unavailable"), true
	}
	if err := stableStage(ctx, s.req.Workdir, baseline, Snapshot{ID: baseline.Index}, s.deps.Workspace); err != nil {
		return terminalError(ctx, err, "workspace changed unexpectedly"), true
	}
	if result, done := contextResult(ctx); done {
		return result, true
	}
	s.baseline = baseline
	if err := s.ensurePersistentRun(ctx); err != nil {
		return persistenceFailure(ctx, err), true
	}
	if s.deps.Ready != nil {
		if err := s.deps.Ready(ctx, s.runID); err != nil {
			return Result{State: domain.Failed, Reason: "readiness failed"}, true
		}
	}
	if strings.TrimSpace(baseline.Root) != "" {
		s.req.Workdir = baseline.Root
	}
	warnings := s.req.Warnings
	if warnings == nil {
		warnings = io.Discard
	}
	// A run without configured checks never executes or simulates a check
	// command. The warning is observable before the first planner call so
	// the user sees it before any executor runs.
	if len(s.deps.Checks) == 0 {
		fmt.Fprint(warnings, "checks: skipped\n")
	}
	return Result{}, false
}

// planStage obtains the plan once for the whole run and confirms that the
// working copy still matches the baseline after the planner call.
func (s *runState) planStage(ctx context.Context) (Result, bool) {
	if result, done := contextResult(ctx); done {
		return result, true
	}
	var planInvocation InvocationID
	if p := s.persistent(); p != nil {
		var err error
		planInvocation, err = p.begin(ctx, StagePlan, 1, 0)
		if err != nil {
			return persistenceFailure(ctx, err), true
		}
	}
	planned, err := s.deps.Planner.Plan(ctx, PlanRequest{Task: s.req.Task, Workdir: s.req.Workdir})
	planText := strings.TrimSpace(planned.Plan)
	s.history = append(s.history, StageRecord{Stage: "plan", Attempt: 1})
	if err != nil || ctx.Err() != nil || planText == "" {
		s.history[len(s.history)-1].Failed = true
		return terminalError(ctx, err, "planning failed"), true
	}
	if err := stableStage(ctx, s.req.Workdir, s.baseline, Snapshot{ID: s.baseline.Index}, s.deps.Workspace); err != nil {
		s.history[len(s.history)-1].Failed = true
		return terminalError(ctx, err, "workspace changed unexpectedly"), true
	}
	outputs := planned.Outputs
	var statuses []PathStatus
	outputWorkspace, hasOutputStatus := s.deps.Workspace.(OutputWorkspace)
	if hasOutputStatus {
		outputs, err = validatePlannedOutputs(planned.Outputs, s.baseline.Root)
		if err != nil {
			s.history[len(s.history)-1].Failed = true
			return terminalError(ctx, err, "invalid plan outputs"), true
		}
		statuses, err = outputWorkspace.PathStatus(ctx, s.req.Workdir, s.baseline, outputPaths(outputs))
		if err != nil {
			s.history[len(s.history)-1].Failed = true
			return terminalError(ctx, err, "cannot inspect planned outputs"), true
		}
	}
	if hasOutputStatus && len(statuses) != len(outputs) {
		s.history[len(s.history)-1].Failed = true
		return terminalError(ctx, nil, "cannot inspect planned outputs"), true
	}
	for i, status := range statuses {
		local := status.Ignored && !status.Tracked
		switch {
		case status.Path != outputs[i].Path:
			s.history[len(s.history)-1].Failed = true
			return terminalError(ctx, nil, "cannot inspect planned outputs"), true
		case local && outputs[i].Kind == TrackedResult:
			err = ErrOutputConflict
		case !local && outputs[i].Kind == LocalMaterial:
			err = ErrLocalOutput
		}
		if err != nil {
			s.history[len(s.history)-1].Failed = true
			return terminalError(ctx, err, "invalid plan outputs"), true
		}
	}
	if !validTasks(planned.Tasks, outputs) {
		s.history[len(s.history)-1].Failed = true
		return terminalError(ctx, nil, "invalid plan outputs"), true
	}
	s.plan, s.outputs, s.tasks = planText, outputs, planned.Tasks
	if p := s.persistent(); p != nil && planInvocation.Valid() {
		if durable, ok := p.store.(DurableSnapshotStore); ok {
			if err := durable.SavePlan(ctx, p.runID, PlanArtifact{Plan: planText, Outputs: outputs, Tasks: s.tasks}); err != nil {
				return persistenceFailure(ctx, err), true
			}
		} else if err := p.store.SaveArtifact(ctx, p.runID, 1, RunArtifact{Name: "plan", Content: []byte(planText), Private: true}); err != nil {
			return persistenceFailure(ctx, err), true
		}
		next := ActionImplement
		if s.hasEvidenceChecks() {
			next = ActionBaseline
		}
		if err := p.complete(ctx, planInvocation, InvocationConfirmed, OutcomeConfirmed, s.checkpoint(next, OutcomeConfirmed)); err != nil {
			return persistenceFailure(ctx, err), true
		}
	}
	return Result{}, false
}

// implementStage starts the first write of a task on the approved tree.
func (s *runState) implementStage(ctx context.Context) (Result, bool) {
	if result, done := contextResult(ctx); done {
		return result, true
	}
	if s.taskIndex > 0 {
		if err := stableStage(ctx, s.req.Workdir, s.baseline, s.expected, s.deps.Workspace); err != nil {
			return terminalError(ctx, err, "workspace changed unexpectedly"), true
		}
		s.paths = nil
	}
	if p := s.persistent(); p != nil {
		var err error
		s.implementInvocation, err = p.begin(ctx, StageImplement, LogicalAttempt(s.attempt()), 0)
		if err != nil {
			return persistenceFailure(ctx, err), true
		}
	}
	s.artifactVersion = 0
	if _, err := s.deps.Developer.Develop(ctx, DeveloperRequest{Task: s.req.Task, Plan: s.activePlan(), Outputs: s.dueOutputs(), Workdir: s.req.Workdir, Phase: Implement}); err != nil {
		s.history = append(s.history, StageRecord{Stage: "implement", Attempt: s.attempt(), Failed: true})
		return terminalError(ctx, err, "implementation failed"), true
	}
	s.history = append(s.history, StageRecord{Stage: "implement", Attempt: s.attempt()})
	// A workspace written during cancellation must not proceed to the
	// verification stages, even though the executor returned success.
	if result, done := contextResult(ctx); done {
		s.history[len(s.history)-1].Failed = true
		return result, true
	}
	return Result{}, false
}

// continuePartial records the current working copy as an immutable version of
// the interrupted writing attempt, then starts the same provider phase in a
// fresh process. The logical attempt and fix budget are deliberately reused.
func (s *runState) continuePartial(ctx context.Context) (Result, bool) {
	if s.partial == nil || s.deps.Persistence == nil {
		return Result{State: domain.Failed, Reason: "partial continuation is unavailable"}, true
	}
	if err := s.deps.Workspace.Verify(ctx, s.req.Workdir, s.baseline); err != nil {
		return terminalError(ctx, err, "workspace changed unexpectedly"), true
	}
	partial, err := s.deps.Workspace.Snapshot(ctx, s.req.Workdir, s.baseline)
	if err != nil {
		return terminalError(ctx, err, "snapshot failed"), true
	}
	comparison, err := s.deps.Workspace.Diff(ctx, s.req.Workdir, s.baseline, partial)
	if err != nil {
		return terminalError(ctx, err, "diff failed"), true
	}
	for _, path := range comparison.ChangedPaths {
		if outputKind(s.outputs, path) == LocalMaterial {
			return terminalError(ctx, ErrLocalOutput, "invalid plan outputs"), true
		}
	}
	s.paths = append([]string(nil), comparison.ChangedPaths...)
	s.fixes = int(s.partial.Fix)
	s.history = append(s.history, StageRecord{Stage: string(s.partial.Kind), Attempt: int(s.partial.Attempt), Snapshot: partial.ID})
	p := s.persistent()
	// Reserve this invocation's version numbers before publishing any files.
	kind := s.partial.Kind
	invocation, err := p.begin(ctx, kind, s.partial.Attempt, s.partial.Fix)
	if err != nil {
		return persistenceFailure(ctx, err), true
	}
	if durable, ok := p.store.(DurableSnapshotStore); ok {
		previous := Snapshot{}
		if s.loadedCheckpoint != nil {
			previous = s.loadedCheckpoint.CurrentSnapshot
		}
		artifact := AttemptArtifact{Snapshot: partial, Baseline: s.baseline, Previous: previous, ChangedPaths: append([]string(nil), comparison.ChangedPaths...), Patch: []byte(comparison.Diff)}
		if err := durable.SaveAttemptVersion(ctx, p.runID, s.partial.Attempt, s.partialVersion, artifact); err != nil {
			return persistenceFailure(ctx, err), true
		}
	}
	if err := stableStage(ctx, s.req.Workdir, s.baseline, partial, s.deps.Workspace); err != nil {
		return terminalError(ctx, err, "workspace changed unexpectedly"), true
	}
	var fixContext *FixContext
	if kind == StageFix {
		fixContext = s.restoredFix()
	}
	if kind == StageImplement {
		s.implementInvocation = invocation
	} else {
		s.fixInvocation = invocation
	}
	request := DeveloperRequest{Task: s.req.Task, Plan: s.activePlan(), Outputs: s.dueOutputs(), Workdir: s.req.Workdir, Diff: comparison.Diff, Phase: DevelopmentPhase(kind), Attempt: int(s.partial.Fix), FixContext: fixContext, ContinuePartial: true}
	if _, err := s.deps.Developer.Develop(ctx, request); err != nil {
		s.history[len(s.history)-1].Failed = true
		return terminalError(ctx, err, "partial continuation failed"), true
	}
	if result, done := contextResult(ctx); done {
		s.history[len(s.history)-1].Failed = true
		return result, true
	}
	s.partial = nil
	s.loadedCheckpoint = nil
	s.confirmedChecks = nil
	s.artifactVersion = s.partialVersion + 1
	return Result{}, false
}

// captureAttempt records the one immutable expected snapshot of the current
// attempt and derives the full comparison against the original baseline
// from the recorded tree instead of an independent reread of the mutable
// working copy. The baseline itself never changes during the run, and a fix
// gets a fresh expected snapshot on the next loop iteration.
func (s *runState) captureAttempt(ctx context.Context) (Comparison, Result, bool) {
	stage := &s.history[len(s.history)-1]
	if err := s.deps.Workspace.Verify(ctx, s.req.Workdir, s.baseline); err != nil || ctx.Err() != nil {
		stage.Failed = true
		return Comparison{}, terminalError(ctx, err, "workspace changed unexpectedly"), true
	}
	expected, err := s.deps.Workspace.Snapshot(ctx, s.req.Workdir, s.baseline)
	if err != nil || ctx.Err() != nil || expected.ID == "" {
		stage.Failed = true
		return Comparison{}, terminalError(ctx, err, "snapshot failed"), true
	}
	stage.Snapshot = expected.ID
	if expected.ID == s.baseline.Index {
		return Comparison{}, Result{State: domain.Rejected, Reason: "no changes"}, true
	}
	comparison, err := s.deps.Workspace.Diff(ctx, s.req.Workdir, s.baseline, expected)
	s.paths = comparison.ChangedPaths
	if err != nil || ctx.Err() != nil || strings.TrimSpace(comparison.Diff) == "" {
		stage.Failed = true
		return Comparison{}, terminalError(ctx, err, "diff failed"), true
	}
	for _, path := range comparison.ChangedPaths {
		if outputKind(s.outputs, path) == LocalMaterial {
			stage.Failed = true
			return Comparison{}, terminalError(ctx, ErrLocalOutput, "invalid plan outputs"), true
		}
	}
	if s.attempt() > 1 && expected.ID == s.expected.ID {
		reason := "fix made no changes"
		if s.fixes == 0 {
			reason = "no changes"
		}
		return Comparison{}, Result{State: domain.Rejected, Diff: comparison.Diff, Reason: reason}, true
	}
	if p := s.persistent(); p != nil {
		if durable, ok := p.store.(DurableSnapshotStore); ok {
			if err := durable.SaveAttemptVersion(ctx, p.runID, LogicalAttempt(s.attempt()), s.artifactVersion, AttemptArtifact{Snapshot: expected, Baseline: s.baseline, Previous: s.expected, ChangedPaths: append([]string(nil), comparison.ChangedPaths...), Patch: []byte(comparison.Diff)}); err != nil {
				stage.Failed = true
				return Comparison{}, persistenceFailure(ctx, err), true
			}
		} else if err := p.store.SaveArtifact(ctx, p.runID, LogicalAttempt(s.attempt()), RunArtifact{Name: fmt.Sprintf("snapshot-%s", expected.ID), Content: []byte(comparison.Diff), Private: true}); err != nil {
			stage.Failed = true
			return Comparison{}, persistenceFailure(ctx, err), true
		}
		s.previous, s.expected = s.expected, expected
		if s.implementInvocation.Valid() {
			if err := p.complete(ctx, s.implementInvocation, InvocationConfirmed, OutcomeConfirmed, s.writeCheckpoint(comparison.ChangedPaths)); err != nil {
				stage.Failed = true
				return Comparison{}, persistenceFailure(ctx, err), true
			}
			s.implementInvocation = ""
		} else if s.fixInvocation.Valid() {
			if err := p.complete(ctx, s.fixInvocation, InvocationConfirmed, OutcomeConfirmed, s.writeCheckpoint(comparison.ChangedPaths)); err != nil {
				stage.Failed = true
				return Comparison{}, persistenceFailure(ctx, err), true
			}
			s.fixInvocation = ""
		}
	}
	s.expected = expected
	return comparison, Result{}, false
}

// executeChecks runs the configured commands in declaration order under
// engine control: the working copy must match the expected snapshot before
// and after every command, and no further command starts after the first
// failing one. The original result of every executed command is kept in the
// run history; any bounded view for the executor is derived from it
// separately and never aliases this record.
func (s *runState) executeChecks(ctx context.Context, expected Snapshot) ([]CheckResult, *CheckResult, Result, bool) {
	var passed []CheckResult
	for index, spec := range s.deps.Checks {
		if s.resumed {
			if result, ok := s.confirmedCheck(index); ok {
				result.Argv = append([]string(nil), spec.Argv...)
				if result.ExitCode != 0 && (result.Comparison == nil || result.Comparison.Kind == domain.EvidenceRegression || result.Comparison.Kind == domain.EvidenceCoverageLoss) {
					return passed, &result, Result{}, false
				}
				passed = append(passed, result)
				continue
			}
		}
		if result, done := contextResult(ctx); done {
			return nil, nil, result, true
		}
		if err := stableStage(ctx, s.req.Workdir, s.baseline, expected, s.deps.Workspace); err != nil {
			return nil, nil, terminalError(ctx, err, "workspace changed unexpectedly"), true
		}
		var checkInvocation InvocationID
		if p := s.persistent(); p != nil {
			var beginErr error
			checkInvocation, beginErr = p.beginNumbered(ctx, StageCheck, LogicalAttempt(s.attempt()), FixNumber(s.fixes), index+1)
			if beginErr != nil {
				return nil, nil, persistenceFailure(ctx, beginErr), true
			}
		}
		check, err := s.deps.Checker.Check(ctx, CheckRequest{Workdir: s.req.Workdir, Check: spec})
		if err != nil {
			// A command that never ran is a technical failure, not a
			// quality verdict: it stops the run without consuming the
			// fix budget and without a review. The started stage is kept
			// in the history as failed.
			s.history = append(s.history, StageRecord{Stage: "check", Attempt: s.attempt(), Snapshot: expected.ID, Failed: true})
			return nil, nil, terminalError(ctx, err, "check failed"), true
		}
		if ctx.Err() != nil || check.Skipped {
			// A configured command must produce a real result; the
			// skipped status is reserved for runs without configured
			// checks.
			s.history = append(s.history, StageRecord{Stage: "check", Attempt: s.attempt(), Check: &check, Snapshot: expected.ID, Failed: true})
			return nil, nil, terminalError(ctx, nil, "check failed"), true
		}
		check.Index = index
		if len(spec.Processor) > 0 {
			check.Mode = "evidence"
		} else {
			check.Mode = "strict"
		}
		check.Argv = append([]string(nil), spec.Argv...)
		s.history = append(s.history, StageRecord{Stage: "check", Attempt: s.attempt(), CheckIndex: index, Check: &check, Snapshot: expected.ID})
		if err := stableStage(ctx, s.req.Workdir, s.baseline, expected, s.deps.Workspace); err != nil {
			s.history[len(s.history)-1].Failed = true
			return nil, nil, terminalError(ctx, err, "workspace changed unexpectedly"), true
		}

		var evidenceRecord *EvidenceRecord
		if len(spec.Processor) > 0 {
			if s.deps.Processor == nil || s.deps.ProcessorSource == nil {
				return nil, nil, terminalError(ctx, errors.New("evidence processor is not configured"), "evidence processor unavailable"), true
			}
			copy, acquireErr := s.deps.ProcessorSource.Acquire(ctx, s.baseline)
			if acquireErr != nil {
				return nil, nil, terminalError(ctx, acquireErr, "processor source unavailable"), true
			}
			processed, processErr := s.deps.Processor.Process(ctx, ProcessorRequest{Workdir: copy.Workdir(), Processor: append([]string(nil), spec.Processor...), Check: check})
			closeErr := copy.Close()
			if processErr != nil {
				return nil, nil, terminalError(ctx, processErr, "check processor failed"), true
			}
			if closeErr != nil {
				return nil, nil, terminalError(ctx, closeErr, "processor source cleanup failed"), true
			}
			if err := stableStage(ctx, s.req.Workdir, s.baseline, expected, s.deps.Workspace); err != nil {
				s.history[len(s.history)-1].Failed = true
				return nil, nil, terminalError(ctx, err, "workspace changed unexpectedly"), true
			}
			if err := domain.ValidateEvidenceReport(processed.Report, check.ExitCode); err != nil {
				return nil, nil, terminalError(ctx, err, "invalid check evidence"), true
			}
			baselineReport, ok := s.baselineReports[index]
			if !ok {
				return nil, nil, terminalError(ctx, errors.New("missing validation baseline"), "evidence baseline unavailable"), true
			}
			evidence := CompareEvidence(baselineReport, processed.Report, s.baselineExit(index), check.ExitCode)
			if evidence.Error != nil {
				return nil, nil, terminalError(ctx, evidence.Error, "invalid check evidence"), true
			}
			check.Comparison = &evidence.Comparison
			ref, digestErr := domain.EvidenceDigest(processed.Report)
			if digestErr != nil {
				return nil, nil, terminalError(ctx, digestErr, "invalid check evidence"), true
			}
			record := EvidenceRecord{ContractVersion: EvidenceContractVersion, RunID: s.runID, Attempt: LogicalAttempt(s.attempt()), CheckIndex: index, Phase: "current", SnapshotID: expected.ID, ExitCode: check.ExitCode, SourceTree: sourceTreeDigest(s.baseline.Index), Processor: strings.Join(spec.Processor, "\x00"), Report: processed.Report, Digest: ref}
			evidenceRecord = &record
		}
		s.history[len(s.history)-1].Check = &check
		persisted := PersistedCheckResult{Index: index, ExitCode: check.ExitCode, Skipped: check.Skipped}
		if check.Comparison != nil {
			persisted.ComparisonKind = string(check.Comparison.Kind)
			persisted.EvidenceRef = evidenceRecord.Digest
			persisted.BaselineItems = len(check.Comparison.BaselineItems)
			persisted.CurrentItems = len(check.Comparison.CurrentItems)
			persisted.ExistingIssues = len(check.Comparison.ExistingIssues)
			persisted.NewIssues = len(check.Comparison.NewIssues)
			persisted.ResolvedIssues = len(check.Comparison.ResolvedIssues)
			persisted.MissingItems = len(check.Comparison.MissingItems)
		}
		blocking := check.ExitCode != 0
		if check.Comparison != nil {
			blocking = check.Comparison.Kind == domain.EvidenceRegression || check.Comparison.Kind == domain.EvidenceCoverageLoss
		}
		if !blocking {
			s.confirmedChecks = append(s.confirmedChecks, persisted)
		}
		if p := s.persistent(); p != nil && checkInvocation.Valid() {
			next := ActionCheck
			if index+1 == len(s.deps.Checks) {
				next = ActionReview
			}
			if blocking {
				next = ActionFix
			}
			checkpoint := s.checkpoint(next, OutcomeConfirmed)
			if blocking {
				checkpoint.FixContext = &PersistedFixContext{Check: persistedFailure(index, check, check.Comparison)}
			}
			var evidence []EvidenceRecord
			if evidenceRecord != nil {
				evidence = []EvidenceRecord{*evidenceRecord}
			}
			if err := p.completeWithEvidence(ctx, checkInvocation, checkpoint, evidence); err != nil {
				return nil, nil, persistenceFailure(ctx, err), true
			}
		}
		if blocking {
			return passed, &check, Result{}, false
		}
		passed = append(passed, check)
	}
	return passed, nil, Result{}, false
}

func (s *runState) baselineExit(index int) int {
	for _, result := range s.baselineChecks {
		if result.Index == index {
			return result.ExitCode
		}
	}
	return 0
}

func persistedFailure(index int, check CheckResult, comparison *domain.EvidenceComparison) *PersistedCheckFailure {
	failure := &PersistedCheckFailure{CheckIndex: index, ExitCode: check.ExitCode, Diagnostics: utf8Tail(streamDiagnostics(check.Stdout, check.Stderr), maxDiagnosticsBytes)}
	if comparison != nil {
		failure.ComparisonKind = string(comparison.Kind)
		failure.ExistingIssues = len(comparison.ExistingIssues)
		failure.NewIssues = len(comparison.NewIssues)
		failure.ResolvedIssues = len(comparison.ResolvedIssues)
		failure.MissingItems = len(comparison.MissingItems)
		failure.NewIssueIDs = evidenceIssueIDs(comparison.NewIssues)
		failure.MissingItemIDs = boundedIDs(comparison.MissingItems)
	}
	return failure
}

func evidenceIssueIDs(issues []domain.EvidenceIssueIdentity) []string {
	const maxIDs = 16
	ids := make([]string, 0, min(len(issues), maxIDs))
	for _, issue := range issues {
		if len(ids) == maxIDs {
			break
		}
		id := issue.ItemID + ":" + issue.IssueID + ":" + issue.Fingerprint
		ids = append(ids, utf8Tail(id, 256))
	}
	return ids
}

func boundedIDs(values []string) []string {
	const maxIDs = 16
	ids := make([]string, 0, min(len(values), maxIDs))
	for _, value := range values {
		if len(ids) == maxIDs {
			break
		}
		ids = append(ids, utf8Tail(value, 256))
	}
	return ids
}

func (s *runState) confirmedCheck(index int) (CheckResult, bool) {
	for _, result := range s.confirmedChecks {
		if result.Index == index {
			var comparison *domain.EvidenceComparison
			if s.currentComparisons != nil {
				comparison = s.currentComparisons[index]
			}
			return CheckResult{ExitCode: result.ExitCode, Skipped: result.Skipped, Comparison: comparison}, true
		}
	}
	return CheckResult{}, false
}

func (s *runState) checkResultsFromCheckpoint() []CheckResult {
	results := make([]CheckResult, 0, len(s.confirmedChecks))
	for _, persisted := range s.confirmedChecks {
		if persisted.Index >= 0 && persisted.Index < len(s.deps.Checks) {
			var comparison *domain.EvidenceComparison
			if s.currentComparisons != nil {
				comparison = s.currentComparisons[persisted.Index]
			}
			results = append(results, CheckResult{Argv: append([]string(nil), s.deps.Checks[persisted.Index].Argv...), ExitCode: persisted.ExitCode, Skipped: persisted.Skipped, Comparison: comparison})
		}
	}
	return results
}

// reviewStage hands the attempt diff and the check outcomes to the reviewer
// and parses the structured verdict. The verdict is written directly into
// the history record of this review stage instead of being searched across
// the whole history afterwards.
func (s *runState) reviewStage(ctx context.Context, expected Snapshot, diff string, checks []CheckResult) (domain.Review, Result, bool) {
	if err := stableStage(ctx, s.req.Workdir, s.baseline, expected, s.deps.Workspace); err != nil {
		return domain.Review{}, terminalError(ctx, err, "workspace changed unexpectedly"), true
	}
	// The history record of this stage is reserved before the reviewer call,
	// so every outcome below marks exactly its own record.
	record := len(s.history)
	s.history = append(s.history, StageRecord{Stage: "review", Attempt: s.attempt(), Snapshot: expected.ID})
	var reviewInvocation InvocationID
	if p := s.persistent(); p != nil {
		var beginErr error
		reviewInvocation, beginErr = p.begin(ctx, StageReview, LogicalAttempt(s.attempt()), FixNumber(s.fixes))
		if beginErr != nil {
			return domain.Review{}, persistenceFailure(ctx, beginErr), true
		}
	}
	raw, err := s.deps.Reviewer.Review(ctx, ReviewRequest{Task: s.req.Task, Plan: s.activePlan(), Workdir: s.req.Workdir, Diff: diff, Checks: checks})
	if err != nil {
		s.history[record].Failed = true
		return domain.Review{}, terminalError(ctx, err, "review failed"), true
	}
	// A verdict delivered during cancellation is not honored, even when
	// the reviewer returned approve: an interrupted run never ends in
	// accepted or unverified.
	if result, done := contextResult(ctx); done {
		s.history[record].Failed = true
		return domain.Review{}, result, true
	}
	// Freshness after the review stage: the verdict is bound to the
	// expected snapshot of this attempt and is not honored once the
	// working copy has moved away from it.
	if err := stableStage(ctx, s.req.Workdir, s.baseline, expected, s.deps.Workspace); err != nil {
		s.history[record].Failed = true
		return domain.Review{}, terminalError(ctx, err, "workspace changed unexpectedly"), true
	}
	review, err := parseReview(raw.Raw)
	if err != nil || ctx.Err() != nil {
		s.history[record].Failed = true
		return domain.Review{}, terminalError(ctx, err, "invalid review"), true
	}
	s.history[record].Review = &review
	if p := s.persistent(); p != nil && reviewInvocation.Valid() {
		checkpoint := s.reviewCheckpoint(review)
		if err := p.complete(ctx, reviewInvocation, InvocationConfirmed, OutcomeConfirmed, checkpoint); err != nil {
			s.history[record].Failed = true
			return domain.Review{}, persistenceFailure(ctx, err), true
		}
	}
	return review, Result{}, false
}

// finalizeResult runs the final gate of an approved attempt and forms the
// result: HEAD, branch, the real index and the working copy content are
// re-checked once more, and the domain policy decides the state.
func (s *runState) finalizeResult(ctx context.Context, expected Snapshot, comparison Comparison, checks []CheckResult, review domain.Review) Result {
	// Final gate before issuing the result: re-check HEAD, branch,
	// the real index and the working copy content one more time.
	final, err := verifiedSnapshot(ctx, s.req.Workdir, s.baseline, s.deps.Workspace)
	record := &s.history[len(s.history)-1]
	if err != nil {
		record.Failed, record.Review = true, nil
		return terminalError(ctx, err, "workspace changed unexpectedly")
	}
	state := domain.EvaluateAcceptance(domain.AcceptanceInput{
		Diff: comparison.Diff, Checks: checkDomains(checks), Review: review,
		HasReview: true, CurrentSnapshot: final.ID == expected.ID,
	})
	if state == domain.Failed || ctx.Err() != nil {
		record.Failed, record.Review = true, nil
		return terminalError(ctx, nil, "workspace changed unexpectedly")
	}
	if len(s.outputs) > 0 && !requiredOutputsPresent(s.outputs, comparison.ChangedPaths) {
		return Result{State: domain.Rejected, Diff: comparison.Diff, Review: &review, Reason: "required tracked changes missing"}
	}
	return Result{State: state, Diff: comparison.Diff, Review: &review}
}

// fixAttempt hands the attempt context to the next writing attempt. Progress
// is measured against expected, the last confirmed snapshot of the previous
// attempt; no replacement snapshot is captured before the executor runs.
func (s *runState) fixAttempt(ctx context.Context, comparison Comparison, expected Snapshot, reason *FixContext) (Result, bool) {
	if err := stableStage(ctx, s.req.Workdir, s.baseline, expected, s.deps.Workspace); err != nil {
		return terminalError(ctx, err, "workspace changed unexpectedly"), true
	}
	s.paths = nil // The next write may invalidate the previous comparison.
	s.confirmedChecks = nil
	s.artifactVersion = 0
	s.loadedCheckpoint = nil
	s.fixes++
	if p := s.persistent(); p != nil {
		var err error
		s.fixInvocation, err = p.begin(ctx, StageFix, LogicalAttempt(s.attempt()), FixNumber(s.fixes))
		if err != nil {
			return persistenceFailure(ctx, err), true
		}
	}
	// The structured fix context is the single reason channel: the original
	// task, scoped plan, fix number and the full current diff are repeated on every
	// attempt, and the bounded context never aliases the run history.
	request := DeveloperRequest{Task: s.req.Task, Plan: s.activePlan(), Outputs: s.dueOutputs(), Workdir: s.req.Workdir, Diff: comparison.Diff, Phase: Fix, Attempt: s.fixes, FixContext: reason}
	if _, err := s.deps.Developer.Develop(ctx, request); err != nil {
		s.history = append(s.history, StageRecord{Stage: "fix", Attempt: s.fixes, Failed: true})
		return terminalError(ctx, err, "fix failed"), true
	}
	s.history = append(s.history, StageRecord{Stage: "fix", Attempt: s.fixes})
	// A fix written during cancellation is not verified or reviewed: the
	// run stops as interrupted without running further stages.
	if result, done := contextResult(ctx); done {
		s.history[len(s.history)-1].Failed = true
		return result, true
	}
	return Result{}, false
}

func verifiedSnapshot(ctx context.Context, dir string, baseline Baseline, workspace Workspace) (Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if err := workspace.Verify(ctx, dir, baseline); err != nil {
		return Snapshot{}, err
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	actual, err := workspace.Snapshot(ctx, dir, baseline)
	if err != nil {
		return Snapshot{}, err
	}
	return actual, ctx.Err()
}

func stableStage(ctx context.Context, dir string, baseline Baseline, expected Snapshot, workspace Workspace) error {
	actual, err := verifiedSnapshot(ctx, dir, baseline, workspace)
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
	failure := &CheckFailure{
		Argv:        append([]string(nil), check.Argv...),
		ExitCode:    check.ExitCode,
		Diagnostics: utf8Tail(diagnostics, maxDiagnosticsBytes),
	}
	if check.Comparison != nil {
		failure.ComparisonKind = string(check.Comparison.Kind)
		failure.ExistingIssues = len(check.Comparison.ExistingIssues)
		failure.NewIssues = len(check.Comparison.NewIssues)
		failure.ResolvedIssues = len(check.Comparison.ResolvedIssues)
		failure.MissingItems = len(check.Comparison.MissingItems)
		failure.NewIssueIDs = evidenceIssueIDs(check.Comparison.NewIssues)
		failure.MissingItemIDs = boundedIDs(check.Comparison.MissingItems)
		failure.Diagnostics = utf8Tail(failure.Diagnostics, 8*1024)
	}
	return failure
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
		result = append(result, domain.Check{
			ExitCode:   check.ExitCode,
			Skipped:    check.Skipped,
			Comparison: check.Comparison,
		})
	}
	return result
}

func terminalError(ctx context.Context, err error, fallback string) Result {
	// The context is inspected first: a canceled context must win over any
	// dependency error, because a killed child Git process surfaces as a
	// process error ("signal: killed") instead of a wrapped
	// context.Canceled. Wrapped context errors are recognized separately
	// through errors.Is, so an adapter may also translate cancellation
	// itself.
	if ctxErr := ctx.Err(); ctxErr != nil {
		err = ctxErr
	}
	if errors.Is(err, context.Canceled) {
		return Result{State: domain.Interrupted, Reason: "context canceled", ErrorCategory: "canceled"}
	}
	switch {
	case errors.Is(err, ErrInactivityTimeout):
		return Result{State: domain.Failed, Reason: "inactivity timeout", ErrorCategory: "inactivity_timeout"}
	case errors.Is(err, ErrActiveToolTimeout):
		return Result{State: domain.Failed, Reason: "active tool timeout", ErrorCategory: "active_tool_timeout"}
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, ErrCallTimeout):
		return Result{State: domain.Failed, Reason: "timeout", ErrorCategory: "call_timeout"}
	}
	reason := safeFailure(err, fallback)
	return Result{State: domain.Failed, Reason: reason, ErrorCategory: failureCategory(err, reason)}
}

func contextResult(ctx context.Context) (Result, bool) {
	if err := ctx.Err(); err != nil {
		return terminalError(ctx, err, "context error"), true
	}
	return Result{}, false
}

// safeFailure resolves the report reason of a technical failure. Recognized
// workspace conditions map to their safe, specific reason; the fallback must
// itself be a safe reason, so raw infrastructure error text never reaches
// the user report through this path.
func safeFailure(err error, fallback string) string {
	switch {
	case errors.Is(err, ErrNoHead):
		return ErrNoHead.Error()
	case errors.Is(err, ErrDirtyWorkspace):
		return ErrDirtyWorkspace.Error()
	case errors.Is(err, ErrBinaryChange):
		return ErrBinaryChange.Error()
	case errors.Is(err, ErrLocalOutput):
		return ErrLocalOutput.Error()
	case errors.Is(err, ErrOutputConflict):
		return ErrOutputConflict.Error()
	case errors.Is(err, ErrUnknownModel):
		return ErrUnknownModel.Error()
	case errors.Is(err, ErrAuthorization):
		return ErrAuthorization.Error()
	case errors.Is(err, ErrModelMismatch):
		return ErrModelMismatch.Error()
	default:
		return fallback
	}
}

func requiredOutputsPresent(outputs []PlannedOutput, paths []string) bool {
	changed := make(map[string]bool, len(paths))
	for _, path := range paths {
		changed[path] = true
	}
	required := false
	for _, output := range outputs {
		if output.Kind == TrackedResult {
			required = true
			if !changed[output.Path] {
				return false
			}
		}
	}
	return required
}

func outputPaths(outputs []PlannedOutput) []string {
	paths := make([]string, len(outputs))
	for i, output := range outputs {
		paths[i] = output.Path
	}
	return paths
}

func outputKind(outputs []PlannedOutput, path string) OutputKind {
	for _, output := range outputs {
		if output.Path == path {
			return output.Kind
		}
	}
	return ""
}

func validatePlannedOutputs(outputs []PlannedOutput, root string) ([]PlannedOutput, error) {
	if len(outputs) == 0 || strings.TrimSpace(root) == "" {
		return nil, errors.New("plan outputs are required")
	}
	canonical, err := filepath.Abs(root)
	if err != nil {
		return nil, errors.New("plan outputs are invalid")
	}
	seen := make(map[string]struct{}, len(outputs))
	validated := make([]PlannedOutput, 0, len(outputs))
	for _, output := range outputs {
		path := output.Path
		if component, _, _ := strings.Cut(path, "/"); strings.EqualFold(component, ".diffmill") {
			return nil, errors.New("reserved storage path")
		}
		if strings.TrimSpace(path) == "" || strings.ContainsRune(path, 0) || path == ".git" || strings.HasPrefix(path, ".git/") || filepath.IsAbs(path) || filepath.Clean(path) != path || path == "." || strings.HasPrefix(path, ".."+string(filepath.Separator)) || path == ".." {
			return nil, errors.New("plan outputs are invalid")
		}
		full, err := filepath.Abs(filepath.Join(canonical, filepath.FromSlash(path)))
		if err != nil || full != canonical && !strings.HasPrefix(full, canonical+string(filepath.Separator)) {
			return nil, errors.New("plan outputs are invalid")
		}
		if _, ok := seen[path]; ok || (output.Kind != TrackedResult && output.Kind != LocalMaterial) {
			return nil, errors.New("plan outputs are invalid")
		}
		seen[path] = struct{}{}
		validated = append(validated, PlannedOutput{Path: path, Kind: output.Kind})
	}
	return validated, nil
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
		for _, check := range d.Checks {
			if len(check.Processor) > 0 && (d.Processor == nil || d.ProcessorSource == nil) {
				return errors.New("evidence processor mode is not connected")
			}
		}
	}
	return nil
}

// validateCheckSpecs rejects malformed command specifications before any
// executor runs: every configured check needs a program and a complete
// argument vector.
func validateCheckSpecs(checks []CheckSpec) error {
	for i, spec := range checks {
		label := fmt.Sprintf("#%d", i+1)
		if len(spec.Argv) == 0 {
			return fmt.Errorf("invalid check command %s: argv is required", label)
		}
		if strings.TrimSpace(spec.Argv[0]) == "" {
			return fmt.Errorf("invalid check command %s: program name is required", label)
		}
		if len(spec.Processor) > 0 && strings.TrimSpace(spec.Processor[0]) == "" {
			return fmt.Errorf("invalid evidence processor %s: program name is required", label)
		}
		for _, arg := range spec.Argv[1:] {
			if arg == "" {
				return fmt.Errorf("invalid check command %s: arguments must not be empty", label)
			}
		}
	}
	return nil
}
