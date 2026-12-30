package engine

import (
	"context"
	"encoding/json"
	"testing"
)

func TestChecksFingerprintPreservesArgBoundariesAndOrder(t *testing.T) {
	one, err := ChecksFingerprint([]CheckSpec{{Name: "check", Argv: []string{"tool", "a b"}}})
	if err != nil {
		t.Fatal(err)
	}
	two, err := ChecksFingerprint([]CheckSpec{{Name: "check", Argv: []string{"tool", "a", "b"}}})
	if err != nil {
		t.Fatal(err)
	}
	three, err := ChecksFingerprint([]CheckSpec{{Name: "check", Argv: []string{"tool", "a b"}}, {Name: "other", Argv: []string{"x"}}})
	if err != nil {
		t.Fatal(err)
	}
	four, err := ChecksFingerprint([]CheckSpec{{Name: "other", Argv: []string{"x"}}, {Name: "check", Argv: []string{"tool", "a b"}}})
	if err != nil {
		t.Fatal(err)
	}
	if one == two || three == four || one == three {
		t.Fatalf("fingerprints collapsed boundaries or order: %q %q %q %q", one, two, three, four)
	}
}

func TestPersistedCheckpointContainsNoRawStageRecordFields(t *testing.T) {
	checkpoint := Checkpoint{Baseline: Baseline{Head: "head"}, Plan: "plan", PlannedOutput: []PlannedOutput{{Path: "x", Kind: TrackedResult}}, Attempt: 1, FixesUsed: 0, NextAction: ActionCheck, Outcome: OutcomeConfirmed, ContractVersion: ContractVersion}
	data, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == "" {
		t.Fatal("empty checkpoint")
	}
	for _, forbidden := range []string{"stdout", "stderr", "context", "writer"} {
		if contains(string(data), forbidden) {
			t.Fatalf("checkpoint contains %q: %s", forbidden, data)
		}
	}
}

func TestTypedIdentifiersAndPersistencePort(t *testing.T) {
	if !RunID("run-1").Valid() || AttemptID("attempt_1").Valid() == false || !StageID("plan").Valid() || !InvocationID("call.1").Valid() {
		t.Fatal("valid identifiers rejected")
	}
	if RunID("../outside").Valid() || StageID("").Valid() {
		t.Fatal("unsafe identifier accepted")
	}
	var _ RunPersistence = checkpointStore{}
}

type checkpointStore struct{}

func (checkpointStore) CreateRun(context.Context, RunConfig, Baseline) (RunID, error) { return "", nil }
func (checkpointStore) BeginStage(context.Context, RunID, StageStart) error           { return nil }
func (checkpointStore) CompleteStage(context.Context, RunID, InvocationID, StageResult) error {
	return nil
}
func (checkpointStore) LoadCheckpoint(context.Context, RunID) (Checkpoint, error) {
	return Checkpoint{}, nil
}
func (checkpointStore) SaveArtifact(context.Context, RunID, LogicalAttempt, RunArtifact) error {
	return nil
}
func (checkpointStore) History(context.Context, RunID) ([]StageHistoryEntry, error) { return nil, nil }

func contains(value, needle string) bool {
	for i := 0; i+len(needle) <= len(value); i++ {
		if value[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
