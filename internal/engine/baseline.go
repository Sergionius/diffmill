package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/Sergionius/diffmill/internal/domain"
)

func sourceTreeDigest(index string) string {
	sum := sha256.Sum256([]byte(index))
	return hex.EncodeToString(sum[:])
}

func (s *runState) hasEvidenceChecks() bool {
	for _, check := range s.deps.Checks {
		if len(check.Processor) > 0 {
			return true
		}
	}
	return false
}

func (s *runState) evidenceIndexes() []int {
	indexes := make([]int, 0)
	for index, check := range s.deps.Checks {
		if len(check.Processor) > 0 {
			indexes = append(indexes, index)
		}
	}
	return indexes
}

// baselineStage establishes immutable evidence before Developer is called.
// Its result collection is deliberately separate from current-attempt checks.
func (s *runState) baselineStage(ctx context.Context) (Result, bool) {
	if !s.hasEvidenceChecks() {
		return Result{}, false
	}
	if s.deps.Processor == nil || s.deps.ProcessorSource == nil {
		return terminalError(ctx, errors.New("evidence processor is not configured"), "evidence processor unavailable"), true
	}
	if s.persistent() != nil {
		if _, ok := s.deps.Persistence.(EvidencePersistence); !ok {
			return terminalError(ctx, errors.New("evidence persistence is not configured"), "evidence persistence unavailable"), true
		}
	}
	if s.baseline.Index == "" {
		return terminalError(ctx, errors.New("missing Git baseline identity"), "workspace unavailable"), true
	}
	config := s.deps.RunConfig
	if s.req.Config.EvidenceEnabled {
		config = s.req.Config
	}
	if config.EvidenceEnabled && config.ProcessorSourceTree != "" && config.ProcessorSourceTree != s.baseline.Index {
		return terminalError(ctx, errors.New("processor source tree does not match Git baseline"), "workspace changed unexpectedly"), true
	}
	if s.baselineReports == nil {
		s.baselineReports = make(map[int]domain.EvidenceReport)
	}
	indexes := s.evidenceIndexes()
	confirmed := make(map[int]PersistedCheckResult, len(s.baselineChecks))
	for _, check := range s.baselineChecks {
		confirmed[check.Index] = check
	}
	for _, index := range indexes {
		if _, ok := confirmed[index]; ok {
			continue
		}
		if result, done := contextResult(ctx); done {
			return result, true
		}
		if err := stableStage(ctx, s.req.Workdir, s.baseline, Snapshot{ID: s.baseline.Index}, s.deps.Workspace); err != nil {
			return terminalError(ctx, err, "workspace changed unexpectedly"), true
		}
		var invocation InvocationID
		if p := s.persistent(); p != nil {
			var err error
			invocation, err = p.begin(ctx, StageBaseline, 1, 0)
			if err != nil {
				return persistenceFailure(ctx, err), true
			}
		}
		check, err := s.deps.Checker.Check(ctx, CheckRequest{Workdir: s.req.Workdir, Check: s.deps.Checks[index]})
		if err != nil || ctx.Err() != nil || check.Skipped || !check.OutputComplete {
			return terminalError(ctx, err, "baseline check failed"), true
		}
		check.Index = index
		check.Mode = "evidence"
		if err := stableStage(ctx, s.req.Workdir, s.baseline, Snapshot{ID: s.baseline.Index}, s.deps.Workspace); err != nil {
			return terminalError(ctx, err, "workspace changed unexpectedly"), true
		}
		copy, err := s.deps.ProcessorSource.Acquire(ctx, s.baseline)
		if err != nil {
			return terminalError(ctx, err, "processor source unavailable"), true
		}
		processed, processErr := s.deps.Processor.Process(ctx, ProcessorRequest{Workdir: copy.Workdir(), Processor: append([]string(nil), s.deps.Checks[index].Processor...), Check: check})
		closeErr := copy.Close()
		if processErr != nil {
			return terminalError(ctx, processErr, "baseline processor failed"), true
		}
		if closeErr != nil {
			return terminalError(ctx, closeErr, "processor source cleanup failed"), true
		}
		if err := domain.ValidateEvidenceReport(processed.Report, check.ExitCode); err != nil {
			return terminalError(ctx, err, "invalid baseline evidence"), true
		}
		if err := stableStage(ctx, s.req.Workdir, s.baseline, Snapshot{ID: s.baseline.Index}, s.deps.Workspace); err != nil {
			return terminalError(ctx, err, "workspace changed unexpectedly"), true
		}
		digest, err := domain.EvidenceDigest(processed.Report)
		if err != nil {
			return terminalError(ctx, err, "invalid baseline evidence"), true
		}
		persisted := PersistedCheckResult{Index: index, ExitCode: check.ExitCode, EvidenceRef: digest, ComparisonKind: "baseline", BaselineItems: len(processed.Report.Items)}
		record := EvidenceRecord{ContractVersion: EvidenceContractVersion, RunID: s.runID, Attempt: 1, CheckIndex: index, Phase: "baseline", SnapshotID: s.baseline.Index, ExitCode: check.ExitCode, SourceTree: sourceTreeDigest(s.baseline.Index), Processor: strings.Join(s.deps.Checks[index].Processor, "\x00"), Report: processed.Report, Digest: digest}
		s.baselineReports[index] = processed.Report
		s.baselineChecks = append(s.baselineChecks, persisted)
		s.history = append(s.history, StageRecord{Stage: string(StageBaseline), Attempt: 1, CheckIndex: index, Snapshot: s.baseline.Index, Check: &check})
		if p := s.persistent(); p != nil && invocation.Valid() {
			next := ActionBaseline
			if len(s.baselineChecks) == len(indexes) {
				next = ActionImplement
			}
			checkpoint := s.checkpoint(next, OutcomeConfirmed)
			if err := p.completeEvidence(ctx, invocation, checkpoint, []EvidenceRecord{record}); err != nil {
				return persistenceFailure(ctx, err), true
			}
		}
	}
	return Result{}, false
}

func (p *persistenceState) completeEvidence(ctx context.Context, invocation InvocationID, checkpoint Checkpoint, evidence []EvidenceRecord) error {
	checkpoint.ContractVersion = ContractVersion
	if err := p.store.CompleteStage(ctx, p.runID, invocation, StageResult{Status: InvocationConfirmed, Outcome: OutcomeConfirmed, Checkpoint: checkpoint, Evidence: evidence}); err != nil {
		return err
	}
	p.state.pendingInvocation = false
	return nil
}
