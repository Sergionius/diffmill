package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/config"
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
	if mode == "replace" && current {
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
		report["items"] = []any{map[string]any{"id": "fixture.check", "status": "passed", "issues": []any{}}}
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
if [ "$n" -eq 1 ]; then printf 'baseline\n'; exit 1; fi
printf 'current\n'
if [ "$DIFFMILL_EVIDENCE_MODE" = "resolve" ]; then exit 0; fi
exit 1
`)
	t.Setenv("DIFFMILL_EVIDENCE_HELPER", "1")
	t.Setenv("DIFFMILL_EVIDENCE_MODE", mode)
	t.Setenv("DIFFMILL_EVIDENCE_MARKER", log+".processor")
	contents := evidenceProjectYAML(t, os.Args[0], maxFixes)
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
