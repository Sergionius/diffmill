package storage

import (
	"context"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

func evidenceRecord(t *testing.T, run engine.RunID) engine.EvidenceRecord {
	t.Helper()
	report := domain.EvidenceReport{Version: domain.EvidenceVersion, Complete: true, Items: []domain.EvidenceItem{{ID: "test", Status: domain.EvidenceFailed, Issues: []domain.EvidenceIssue{{ID: "failure", Fingerprint: "stable"}}}}}
	digest, err := domain.EvidenceDigest(report)
	if err != nil {
		t.Fatal(err)
	}
	return engine.EvidenceRecord{ContractVersion: engine.EvidenceContractVersion, RunID: run, Attempt: 1, CheckIndex: 2, Phase: "baseline", SnapshotID: "snapshot", ExitCode: 1, SourceTree: strings.Repeat("a", 64), Processor: "processor-digest", Report: report, Digest: digest}
}

func TestEvidenceRoundTripIsPrivateAndImmutable(t *testing.T) {
	ctx := context.Background()
	store, err := OpenSQLite(ctx, testLayout(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	run, err := store.CreateRun(ctx, testConfig(t), engine.Baseline{Head: "head"})
	if err != nil {
		t.Fatal(err)
	}
	// The evidence row is private runtime data and is tied to an existing attempt.
	if err := store.BeginStage(ctx, run, engine.StageStart{RunID: run, AttemptID: "attempt-1", StageID: "baseline", InvocationID: "baseline-call", Kind: engine.StageBaseline, Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	record := evidenceRecord(t, run)
	if err := store.SaveEvidence(ctx, record); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.LoadEvidence(ctx, run, 1, "baseline", 2)
	if err != nil || loaded.Digest != record.Digest || loaded.Report.Items[0].ID != "test" {
		t.Fatalf("loaded=%+v err=%v", loaded, err)
	}
	if err := store.SaveEvidence(ctx, record); err == nil {
		t.Fatal("confirmed evidence was replaced")
	}
	var publicCount int
	if err := store.db.QueryRow(`SELECT count(*) FROM evidence_records WHERE run_id=?`, string(run)).Scan(&publicCount); err != nil || publicCount != 1 {
		t.Fatalf("evidence rows=%d err=%v", publicCount, err)
	}
}

func TestEvidenceBaselineCannotBeReplacedByLaterAttempt(t *testing.T) {
	ctx := context.Background()
	store, err := OpenSQLite(ctx, testLayout(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	run, err := store.CreateRun(ctx, testConfig(t), engine.Baseline{Head: "head"})
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if err := store.BeginStage(ctx, run, engine.StageStart{RunID: run, AttemptID: engine.AttemptID("attempt-" + string(rune('0'+attempt))), StageID: engine.StageID("baseline-" + string(rune('0'+attempt))), InvocationID: engine.InvocationID("baseline-call-" + string(rune('0'+attempt))), Kind: engine.StageBaseline, Attempt: engine.LogicalAttempt(attempt)}); err != nil {
			t.Fatal(err)
		}
		record := evidenceRecord(t, run)
		record.Attempt = engine.LogicalAttempt(attempt)
		if attempt == 1 {
			if err := store.SaveEvidence(ctx, record); err != nil {
				t.Fatal(err)
			}
		} else if err := store.SaveEvidence(ctx, record); err == nil {
			t.Fatal("baseline evidence replaced on later attempt")
		}
	}
}

func TestStageCompletionRollsBackEvidenceWithCheckpoint(t *testing.T) {
	ctx := context.Background()
	store, err := OpenSQLite(ctx, testLayout(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	run, err := store.CreateRun(ctx, testConfig(t), engine.Baseline{Head: "head"})
	if err != nil {
		t.Fatal(err)
	}
	start := engine.StageStart{RunID: run, AttemptID: "attempt-1", StageID: "baseline", InvocationID: "baseline-call", Kind: engine.StageBaseline, Attempt: 1}
	if err := store.BeginStage(ctx, run, start); err != nil {
		t.Fatal(err)
	}
	record := evidenceRecord(t, run)
	result := engine.StageResult{Status: engine.InvocationConfirmed, Outcome: engine.OutcomeConfirmed, Checkpoint: engine.Checkpoint{ContractVersion: engine.ContractVersion, NextAction: engine.ActionImplement, Outcome: engine.OutcomeConfirmed}, Evidence: []engine.EvidenceRecord{record}}
	if err := store.CompleteStage(ctx, run, start.InvocationID, result); err != nil {
		t.Fatal(err)
	}
	// The same operation cannot be committed twice; the second attempt must
	// leave the stage/checkpoint state untouched.
	if err := store.BeginStage(ctx, run, engine.StageStart{RunID: run, AttemptID: "attempt-2", StageID: "baseline-2", InvocationID: "baseline-call-2", Kind: engine.StageBaseline, Attempt: 2}); err != nil {
		t.Fatal(err)
	}
	record.Attempt = 2
	if err := store.CompleteStage(ctx, run, "baseline-call-2", engine.StageResult{Status: engine.InvocationConfirmed, Outcome: engine.OutcomeConfirmed, Checkpoint: engine.Checkpoint{NextAction: engine.ActionImplement, Outcome: engine.OutcomeConfirmed}, Evidence: []engine.EvidenceRecord{record}}); err == nil {
		t.Fatal("duplicate baseline evidence committed")
	}
	var status string
	if err := store.db.QueryRow(`SELECT status FROM stages WHERE run_id=? AND invocation_id=?`, run, "baseline-call-2").Scan(&status); err != nil || status != string(engine.InvocationStarted) {
		t.Fatalf("stage status=%q err=%v", status, err)
	}
}

func TestEvidenceRejectsDigestCorruption(t *testing.T) {
	ctx := context.Background()
	store, err := OpenSQLite(ctx, testLayout(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	run, err := store.CreateRun(ctx, testConfig(t), engine.Baseline{Head: "head"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.BeginStage(ctx, run, engine.StageStart{RunID: run, AttemptID: "attempt-1", StageID: "baseline", InvocationID: "baseline-call", Kind: engine.StageBaseline, Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	record := evidenceRecord(t, run)
	if err := store.SaveEvidence(ctx, record); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE evidence_records SET digest='`+strings.Repeat("b", 64)+`' WHERE run_id=?`, string(run)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadEvidence(ctx, run, 1, "baseline", 2); err == nil {
		t.Fatal("corrupted evidence accepted")
	}
}
