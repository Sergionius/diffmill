package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/adapters/storage"
	"github.com/Sergionius/diffmill/internal/cli"
	"github.com/Sergionius/diffmill/internal/config"
	"github.com/Sergionius/diffmill/internal/engine"
)

// TestEvidenceProcessorHelper is a local, deterministic processor executable
// used by production integration tests. It deliberately consumes the complete
// protocol input and emits only the universal evidence contract.
func TestEvidenceProcessorHelper(t *testing.T) {
	if os.Getenv("DIFFMILL_EVIDENCE_HELPER") != "1" {
		return
	}
	if marker := os.Getenv("DIFFMILL_EVIDENCE_MARKER"); marker != "" {
		_ = os.WriteFile(marker, []byte("called\n"), 0o600)
	}
	var input bytes.Buffer
	_, _ = input.ReadFrom(os.Stdin)
	var envelope struct {
		Stdout   string `json:"stdout"`
		ExitCode int    `json:"exit_code"`
	}
	if err := json.Unmarshal(input.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	current := strings.Contains(envelope.Stdout, "current")
	mode := os.Getenv("DIFFMILL_EVIDENCE_MODE")
	issue := "baseline-failure"
	if (mode == "replace" && current) || (mode == "fix" && strings.Contains(envelope.Stdout, "v1")) {
		issue = "replacement-failure"
	}
	report := map[string]any{
		"version":  1,
		"complete": true,
		"items": []any{map[string]any{
			"id":     "fixture.check",
			"status": "failed",
			"issues": []any{map[string]string{"id": "assertion", "fingerprint": issue}},
		}},
	}
	if envelope.ExitCode == 0 {
		items := []any{map[string]any{"id": "fixture.check", "status": "passed", "issues": []any{}}}
		if mode == "coverage-loss" && !current {
			items = append(items, map[string]any{"id": "fixture.missing", "status": "passed", "issues": []any{}})
		}
		report["items"] = items
	}
	if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
		os.Exit(2)
	}
	// Avoid the testing package appending PASS to stdout after the protocol
	// document; the processor contract requires exactly one JSON document.
	os.Exit(0)
}

func evidenceProjectYAML(t *testing.T, processor string, maxFixes int) string {
	t.Helper()
	return `version: 1
agents:
  planner: {engine: pi, model: test/planner}
  developer: {engine: pi, model: test/developer}
  reviewer: {engine: claude, model: test/reviewer}
workflows:
  feature:
    steps:
      - agent: planner
      - agent: developer
      - run: [fake-evidence-check]
        processor: [` + processor + `, -test.run=^TestEvidenceProcessorHelper$]
      - agent: reviewer
    max_fixes: ` + string(rune('0'+maxFixes)) + `
    step_timeout: 15m
`
}

func setupEvidenceProduction(t *testing.T, mode string, maxFixes int) (string, string) {
	t.Helper()
	dir := newProductionRepository(t)
	bin, log := newProviderDoubles(t, "accept")
	withPath(t, bin)
	countFile := log + ".checkcount"
	writeExecutable(t, filepath.Join(bin, "fake-evidence-check"), `#!/bin/sh
n=0
if [ -f "`+countFile+`" ]; then n=$(cat "`+countFile+`"); fi
n=$((n+1))
printf '%s' "$n" > "`+countFile+`"
if [ "$n" -eq 1 ]; then
  printf 'baseline\n'
else
  printf 'current\n'
  if [ "$DIFFMILL_EVIDENCE_MODE" = "fix" ]; then cat greeting.txt; fi
  if [ "$DIFFMILL_EVIDENCE_MODE" = "resolve" ]; then exit 0; fi
fi
if [ "$DIFFMILL_EVIDENCE_MODE" = "coverage-loss" ]; then exit 0; fi
exit 1
`)
	t.Setenv("DIFFMILL_EVIDENCE_HELPER", "1")
	t.Setenv("DIFFMILL_EVIDENCE_MODE", mode)
	t.Setenv("DIFFMILL_EVIDENCE_MARKER", log+".processor")
	contents := evidenceProjectYAML(t, os.Args[0], maxFixes)
	if mode == "fix" {
		// The Claude double writes a different greeting on Fix.
		contents = strings.Replace(contents, "developer: {engine: pi", "developer: {engine: claude", 1)
	}
	snapshot := installProjectConfig(t, dir, contents)
	commitProjectConfig(t, dir)
	cmd := exec.Command("git", "write-tree")
	cmd.Dir = dir
	tree, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	userDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	paths, err := config.NewPaths(userDir, dir)
	if err != nil {
		t.Fatal(err)
	}
	store := config.NewTrustStore(paths.TrustDir())
	if err := store.SaveWithSourceTree(dir, snapshot.Hash(), strings.TrimSpace(string(tree))); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.TrustedWithSourceTree(dir, snapshot.Hash(), strings.TrimSpace(string(tree))); err != nil || !ok {
		t.Fatalf("trust fixture: ok=%v err=%v", ok, err)
	}
	userDir, _ = os.UserConfigDir()
	if _, err := loadProjectConfiguration(userDir, dir); err != nil {
		t.Fatalf("project fixture: %v", err)
	}
	return dir, log
}

func runEvidenceProduction(t *testing.T, dir string) (int, string, string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	var out, stderr bytes.Buffer
	code := runContext(context.Background(), []string{"run", "feature", "evidence acceptance"}, &out, &stderr)
	return code, out.String(), stderr.String()
}

func TestEvidenceCrashHelper(t *testing.T) {
	if os.Getenv("DIFFMILL_TEST_STOP") != string(engine.ActionReview) {
		return
	}
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	code := cli.RunWithFactory(t.Context(), []string{"run", "feature", "recover evidence"}, dir, "test", os.Stdout, os.Stderr, func(ctx context.Context, dir string, opts cli.Options) (cli.Dependencies, func() error, error) {
		deps, close, err := productionRuntimeDependencies(ctx, dir, opts)
		if err == nil {
			deps.Persistence = stopAfterCommit{deps.Persistence.(*storage.SQLiteStore)}
		}
		return deps, close, err
	})
	t.Fatalf("did not stop before review, exit=%d", code)
}

func TestProductionEvidenceResumeBeforeReview(t *testing.T) {
	if isolated(t) {
		return
	}
	testEvidenceResume(t, "stable", 0)
}

func TestProductionEvidenceResumeAfterFix(t *testing.T) {
	if isolated(t) {
		return
	}
	testEvidenceResume(t, "fix", 1)
}

func testEvidenceResume(t *testing.T, mode string, fixes int) {
	t.Helper()
	dir, log := setupEvidenceProduction(t, mode, fixes)
	t.Chdir(dir)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestEvidenceCrashHelper$")
	cmd.Env = append(os.Environ(), "DIFFMILL_TEST_STOP="+string(engine.ActionReview))
	data, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 81 {
		t.Fatalf("crash: %v %s", err, data)
	}
	id := workflowID(t, string(data))
	assertCalls := func(reviews int) {
		t.Helper()
		if got := string(mustProductionRead(t, log+".checkcount")); got != fmt.Sprint(2+fixes) {
			t.Fatalf("check count=%s, want %d", got, 2+fixes)
		}
		calls := string(mustProductionRead(t, log))
		for role, want := range map[string]int{"Planner": 1, "Implementer": 1, "Fixer": fixes, "Reviewer": reviews} {
			if got := strings.Count(calls, "Diffmill "+role); got != want {
				t.Fatalf("%s calls=%d, want %d", role, got, want)
			}
		}
	}
	status := workflowCLI(t, 0, "status", id)
	for _, want := range []string{"action: review", "result=baseline_only", fmt.Sprintf("fixes-used: %d", fixes), fmt.Sprintf("stage: check attempt=%d status=confirmed", fixes+1)} {
		if !strings.Contains(status, want) {
			t.Fatal(status)
		}
	}
	if fixes == 1 && !strings.Contains(status, "result=regression") {
		t.Fatal(status)
	}
	assertCalls(0)
	if fixes == 0 {
		// A changed worktree must not be mistaken for the checked snapshot.
		before := mustProductionRead(t, "greeting.txt")
		if err := os.WriteFile("greeting.txt", []byte("external change"), 0644); err != nil {
			t.Fatal(err)
		}
		workflowCLI(t, 1, "resume", id)
		assertCalls(0)
		if err := os.WriteFile("greeting.txt", before, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if out := workflowCLI(t, 0, "resume", id); !strings.Contains(out, "state: accepted_with_baseline") {
		t.Fatal(out)
	}
	status = workflowCLI(t, 0, "status", id)
	for _, want := range []string{"state: accepted_with_baseline", "action: none", "result=baseline_only", fmt.Sprintf("fixes-used: %d", fixes)} {
		if !strings.Contains(status, want) {
			t.Fatal(status)
		}
	}
	assertCalls(1)
}

func TestProductionEvidenceStableBaselineAcceptedWithBaseline(t *testing.T) {
	if isolated(t) {
		return
	}
	dir, log := setupEvidenceProduction(t, "stable", 0)
	code, out, stderr := runEvidenceProduction(t, dir)
	if code != 0 || !strings.Contains(out, "state: accepted_with_baseline") || !strings.Contains(out, "baseline_only") {
		marker, _ := os.ReadFile(log + ".processor")
		logData, _ := os.ReadFile(log)
		t.Fatalf("code=%d out=%q stderr=%q log=%q processor=%q", code, out, stderr, logData, marker)
	}
	if got := workflowCLI(t, 0, "status"); !strings.Contains(got, "accepted_with_baseline") {
		t.Fatal(got)
	}
	id := workflowID(t, out)
	if got := workflowCLI(t, 0, "logs", id); !strings.Contains(got, "baseline_only") {
		t.Fatal(got)
	}
}

func TestProductionEvidenceAllBaselineErrorsResolved(t *testing.T) {
	if isolated(t) {
		return
	}
	dir, _ := setupEvidenceProduction(t, "resolve", 0)
	// The production developer double writes v1, making the check pass while
	// retaining the baseline report as the comparison source.
	code, out, stderr := runEvidenceProduction(t, dir)
	if code != 0 || !strings.Contains(out, "state: accepted") || strings.Contains(out, "accepted_with_baseline") {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
	}
}

func TestProductionEvidenceCoverageLoss(t *testing.T) {
	if isolated(t) {
		return
	}
	dir, log := setupEvidenceProduction(t, "coverage-loss", 0)
	code, out, stderr := runEvidenceProduction(t, dir)
	if code != 1 || !strings.Contains(out, "state: rejected") || !strings.Contains(out, "coverage_loss") {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
	}
	if bytes.Contains(mustProductionRead(t, log), []byte("Diffmill Reviewer")) {
		t.Fatal("unexpected reviewer invocation after coverage loss")
	}
}

func TestProductionEvidenceReplacementIsRegression(t *testing.T) {
	if isolated(t) {
		return
	}
	dir, _ := setupEvidenceProduction(t, "replace", 0)
	code, out, stderr := runEvidenceProduction(t, dir)
	if code != 1 || !strings.Contains(out, "state: rejected") || !strings.Contains(out, "regression") {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
	}
}
