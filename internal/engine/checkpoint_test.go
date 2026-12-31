package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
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

func TestChecksFingerprintIncludesProcessorAndPreservesLegacyValue(t *testing.T) {
	legacy, err := ChecksFingerprint([]CheckSpec{{Name: "test", Argv: []string{"go", "test"}}})
	if err != nil {
		t.Fatal(err)
	}
	withProcessor, err := ChecksFingerprint([]CheckSpec{{Name: "test", Argv: []string{"go", "test"}, Processor: []string{"parse"}}})
	if err != nil {
		t.Fatal(err)
	}
	if legacy == withProcessor {
		t.Fatal("processor change did not change fingerprint")
	}
	again, _ := ChecksFingerprint([]CheckSpec{{Name: "test", Argv: []string{"go", "test"}}})
	if legacy != again {
		t.Fatal("legacy fingerprint is not stable")
	}
}

func TestNewM4RunConfigPreservesEffectiveConfiguration(t *testing.T) {
	config, err := NewM4RunConfig("task", "pi", "pi", "claude", "openai-codex/model-a", "openai-codex/model-b", "claude/model-c", 0, 3*time.Minute, true, strings.Repeat("a", 64), 1, 1, []CheckSpec{{Name: "test", Argv: []string{"go", "test"}}, {Name: "lint", Argv: []string{"go", "vet"}}})
	if err != nil {
		t.Fatal(err)
	}
	if config.ConfigVersion != ConfigVersion || config.MaxFixes != 0 || config.StepTimeout != 3*time.Minute || config.ProjectChecks != 1 || config.CLIChecks != 1 || config.CheckCount != 2 || config.ProjectConfigSHA256 == "" {
		t.Fatalf("unexpected M4 config: %+v", config)
	}
	if err := ValidateRunConfig(config); err != nil {
		t.Fatal(err)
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
