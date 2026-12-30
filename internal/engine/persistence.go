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
	store RunPersistence
	runID RunID
}

func (s *runState) persistent() *persistenceState {
	if s.deps.Persistence == nil || !s.runID.Valid() {
		return nil
	}
	return &persistenceState{store: s.deps.Persistence, runID: s.runID}
}

func (p *persistenceState) begin(ctx context.Context, kind StageKind, attempt LogicalAttempt, fix FixNumber) (InvocationID, error) {
	invocation, err := persistenceID("invocation")
	if err != nil {
		return "", err
	}
	start := StageStart{RunID: p.runID, AttemptID: AttemptID(fmt.Sprintf("attempt-%d", attempt)), StageID: StageID(fmt.Sprintf("%s-%d-%d", kind, attempt, time.Now().UnixNano())), InvocationID: invocation, Kind: kind, Attempt: attempt, Fix: fix}
	if err := p.store.BeginStage(ctx, p.runID, start); err != nil {
		return "", err
	}
	return invocation, nil
}

func (p *persistenceState) complete(ctx context.Context, invocation InvocationID, status InvocationStatus, outcome WorkflowOutcome, checkpoint Checkpoint) error {
	checkpoint.ContractVersion = ContractVersion
	return p.store.CompleteStage(ctx, p.runID, invocation, StageResult{Status: status, Outcome: outcome, Checkpoint: checkpoint})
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
		PreviousSnapshot: s.expected, CurrentSnapshot: s.expected,
		Attempt: LogicalAttempt(s.fixes + 1), FixesUsed: FixNumber(s.fixes),
		ConfirmedChecks: append([]PersistedCheckResult(nil), s.confirmedChecks...),
		NextAction:      next, Outcome: outcome, ContractVersion: ContractVersion,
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

func persistenceFailure(ctx context.Context, err error) Result {
	if ctx.Err() != nil {
		return terminalError(ctx, ctx.Err(), "persistence failure")
	}
	return Result{State: domain.Failed, Reason: "persistence failure"}
}
