package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/Sergionius/diffmill/internal/domain"
)

// persistenceState is the small, explicit adapter used by the sequential
// engine. It deliberately does not introduce a workflow framework: every
// call site still decides when a stage starts and when its result is safe to
// confirm.
type persistenceState struct {
	state *runState
	store RunPersistence
	runID RunID
}

func (s *runState) persistent() *persistenceState {
	if s.deps.Persistence == nil || !s.runID.Valid() {
		return nil
	}
	return &persistenceState{state: s, store: s.deps.Persistence, runID: s.runID}
}

func (p *persistenceState) begin(ctx context.Context, kind StageKind, attempt LogicalAttempt, fix FixNumber) (InvocationID, error) {
	return p.beginNumbered(ctx, kind, attempt, fix, 0)
}

func (p *persistenceState) beginNumbered(ctx context.Context, kind StageKind, attempt LogicalAttempt, fix FixNumber, number int) (InvocationID, error) {
	invocation, err := persistenceID("invocation")
	if err != nil {
		return "", err
	}
	start := StageStart{RunID: p.runID, AttemptID: AttemptID(fmt.Sprintf("attempt-%d", attempt)), StageID: StageID(fmt.Sprintf("%s-%d-%d", kind, attempt, time.Now().UnixNano())), InvocationID: invocation, Kind: kind, Attempt: attempt, Fix: fix}
	if err := p.store.BeginStage(ctx, p.runID, start); err != nil {
		return "", err
	}
	p.state.lastInvocation = invocation
	p.state.pendingInvocation = true
	if emit := ProgressSink(ctx); emit != nil {
		emit(Progress{Stage: kind, Status: InvocationStarted, Attempt: int(attempt), CheckNumber: number, TaskIndex: p.state.taskIndex, TaskCount: len(p.state.tasks), FixNumber: int(fix)})
	}
	return invocation, nil
}

func (p *persistenceState) complete(ctx context.Context, invocation InvocationID, status InvocationStatus, outcome WorkflowOutcome, checkpoint Checkpoint) error {
	return p.persistResult(ctx, invocation, StageResult{Status: status, Outcome: outcome, Checkpoint: checkpoint})
}

func (p *persistenceState) completeWithEvidence(ctx context.Context, invocation InvocationID, checkpoint Checkpoint, evidence []EvidenceRecord) error {
	return p.persistResult(ctx, invocation, StageResult{Status: InvocationConfirmed, Outcome: OutcomeConfirmed, Checkpoint: checkpoint, Evidence: evidence})
}

func (p *persistenceState) persistResult(ctx context.Context, invocation InvocationID, result StageResult) error {
	result.Checkpoint.ContractVersion = ContractVersion
	if err := p.store.CompleteStage(ctx, p.runID, invocation, result); err != nil {
		return err
	}
	p.state.pendingInvocation = false
	p.state.reportCompletion(ctx, result)
	return nil
}

func persistenceID(prefix string) (InvocationID, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return InvocationID(prefix + "-" + hex.EncodeToString(raw[:])), nil
}

func (s *runState) checkpoint(next NextAction, outcome WorkflowOutcome) Checkpoint {
	return Checkpoint{
		Baseline: s.baseline, Plan: s.plan,
		PlannedOutput:    append([]PlannedOutput(nil), s.outputs...),
		PreviousSnapshot: s.previous, CurrentSnapshot: s.expected, ArtifactVersion: s.artifactVersion,
		Attempt: LogicalAttempt(s.attempt()), FixesUsed: FixNumber(s.fixes), Tasks: s.tasks, TaskIndex: s.taskIndex,
		ConfirmedChecks: append([]PersistedCheckResult(nil), s.confirmedChecks...),
		BaselineChecks:  append([]PersistedCheckResult(nil), s.baselineChecks...),
		BaselineContract: func() int {
			if s.hasEvidenceChecks() {
				return EvidenceContractVersion
			}
			return 0
		}(),
		NextAction: next, Outcome: outcome, ContractVersion: ContractVersion,
	}
}

func (s *runState) ensurePersistentRun(ctx context.Context) error {
	if s.deps.Persistence == nil || s.runID.Valid() {
		return nil
	}
	config := s.req.Config
	if config.ContractVersion == 0 {
		config = s.deps.RunConfig
	}
	if config.ContractVersion == 0 {
		fingerprint, err := ChecksFingerprint(s.deps.Checks)
		if err != nil {
			return err
		}
		config = RunConfig{Task: s.req.Task, Planner: "planner", Developer: "developer", Reviewer: "reviewer", MaxFixes: s.req.Policy.Budget(), ContractVersion: ContractVersion, ChecksFingerprint: fingerprint}
	}
	config.CheckCount = len(s.deps.Checks)
	id, err := s.deps.Persistence.CreateRun(ctx, config, s.baseline)
	if err != nil {
		return err
	}
	s.runID = id
	if s.req.OnRunCreated != nil {
		s.req.OnRunCreated(id)
	}
	return nil
}

// Finish only after the final workspace gate. A crash before this write leaves
// the confirmed verdict available for revalidation, not another reviewer call.
func (s *runState) finish(ctx context.Context, result Result) Result {
	p := s.persistent()
	if p == nil {
		return result
	}
	if result.State != domain.Accepted && result.State != domain.AcceptedWithBaseline && result.State != domain.Unverified && result.State != domain.Rejected {
		if s.pendingInvocation {
			// Preserve the last confirmed checkpoint. Only close this call's invocation.
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			status, outcome := InvocationTechnicalError, OutcomeTechnicalError
			if result.State == domain.Interrupted || ctx.Err() != nil {
				status, outcome = InvocationInterrupted, OutcomeInterrupted
			}
			if err := p.persistResult(cleanup, s.lastInvocation, StageResult{Status: status, Outcome: outcome, ErrorCategory: result.ErrorCategory}); err != nil {
				return persistenceFailure(ctx, err)
			}
		}
		return result
	}
	cp := s.checkpoint(ActionNone, OutcomeFinal)
	cp.FinalState = result.State
	if result.Review != nil {
		cp.Verdict = result.Review.Verdict
		// Finalization replaces the confirmed review checkpoint. Retain its
		// private findings, but never schedule another fix on a terminal run.
		if result.State == domain.Rejected && cp.Verdict == domain.RequestChanges {
			cp.FixContext = &PersistedFixContext{Findings: append([]string(nil), result.Review.Findings...)}
		}
	}
	if err := p.complete(ctx, s.lastInvocation, InvocationFinal, OutcomeFinal, cp); err != nil {
		return persistenceFailure(ctx, err)
	}
	// Never publish a provisional decision or retry a finalized run on resume.
	if result.State == domain.Accepted && s.deps.Publisher != nil {
		result.Publication = s.publish(ctx)
	}
	return result
}

func persistenceFailure(ctx context.Context, err error) Result {
	if ctx.Err() != nil {
		return terminalError(ctx, ctx.Err(), "persistence failure")
	}
	return Result{State: domain.Failed, Reason: "persistence failure", ErrorCategory: "persistence_failed"}
}
