package engine

import (
	"context"
	"testing"

	"github.com/Sergionius/diffmill/internal/domain"
)

func TestCheckpointRejectsUnprovenChecksAndInvalidFix(t *testing.T) {
	s := runState{baseline: Baseline{Head: "head", Index: "base"}, req: RunRequest{Policy: domain.WithMaxFixes(1)}, deps: Dependencies{Checks: []CheckSpec{{Name: "test", Argv: []string{"test"}}}}}
	cp := Checkpoint{Baseline: s.baseline, CurrentSnapshot: Snapshot{ID: "new"}, Attempt: 1, Plan: "plan", ContractVersion: ContractVersion, NextAction: ActionFix, Outcome: OutcomeConfirmed, FixContext: &PersistedFixContext{Check: &PersistedCheckFailure{ExitCode: 1}}}
	if !s.validCheckpoint(cp) {
		t.Fatal("valid failure rejected")
	}
	for _, index := range []int{-1, 1, 100} {
		cp.FixContext.Check.CheckIndex = index
		if s.validCheckpoint(cp) {
			t.Fatalf("invalid check %d accepted", index)
		}
	}
	cp.NextAction = ActionReview
	cp.FixContext = nil
	cp.ConfirmedChecks = []PersistedCheckResult{{Index: 0}}
	s.loadedCheckpoint = &cp
	if s.validHistory([]StageHistoryEntry{{Kind: StageReview, Status: InvocationStarted, InvocationID: "r", Attempt: 1}}) {
		t.Fatal("review allowed without confirmed check")
	}
	cp.FixesUsed = 2
	cp.Attempt = 3
	if s.validCheckpoint(cp) {
		t.Fatal("excess budget accepted")
	}
}

func TestReservedStorageIsNeverAPlannedOutput(t *testing.T) {
	for _, path := range []string{".diffmill", ".diffmill/state.db", ".DIFFMILL/runs"} {
		for _, kind := range []OutputKind{TrackedResult, LocalMaterial} {
			if _, err := validatePlannedOutputs([]PlannedOutput{{Path: path, Kind: kind}}, t.TempDir()); err == nil {
				t.Fatalf("accepted %s %s", kind, path)
			}
		}
	}
}

func TestResumeRejectsInvalidRunID(t *testing.T) {
	result := Resume(context.Background(), RunRequest{}, Dependencies{})
	if result.Reason != "invalid run ID" {
		t.Fatalf("result=%+v", result)
	}
}
