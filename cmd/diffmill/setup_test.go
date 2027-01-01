package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/config"
)

// These are production-dispatch regressions: providers are not involved and
// setup commands must remain inspection-only.
func TestProductionInitDetectWritesValidatedCheck(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runInDirectory(t, dir, "init", "--detect")
	if code != 0 || errOut != "" || !strings.Contains(out, ".git/info/exclude") || !strings.Contains(out, "diffmill preflight") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	data, err := os.ReadFile(filepath.Join(dir, "diffmill.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	project, err := config.DecodeProject(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(project.Workflows.Feature.Steps) != 4 || strings.Join(project.Workflows.Feature.Steps[2].Run, " ") != "go test ./..." {
		t.Fatalf("detected steps=%+v", project.Workflows.Feature.Steps)
	}
	if _, err := os.Stat(filepath.Join(dir, ".diffmill")); !os.IsNotExist(err) {
		t.Fatalf("init created runtime storage: %v", err)
	}
}

func TestInitLocalConfigRequiresCleanTree(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	code, out, _ := runInDirectory(t, dir, "init", "--detect", "--json")
	if code != 0 || !json.Valid([]byte(out)) || !strings.Contains(out, ".git/info/exclude") {
		t.Fatal(code, out)
	}
	code, out, _ = runInDirectory(t, dir, "preflight", "--json")
	if code != 1 || !strings.Contains(out, "repository_not_ready") || !strings.Contains(out, ".git/info/exclude") {
		t.Fatal(code, out)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte("/diffmill.yaml\n"), 0600); err != nil {
		t.Fatal(err)
	}
	bin, _ := newProviderDoubles(t, "accept")
	withPath(t, bin)
	code, out, _ = runInDirectory(t, dir, "preflight", "--json")
	if code != 0 || !strings.Contains(out, `"ok":true`) {
		t.Fatal(code, out)
	}
}

func TestProductionPreflightJSONWithoutPrompt(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, _ := newProviderDoubles(t, "fail")
	withPath(t, bin)
	installProjectConfig(t, dir, integrationProjectYAML)
	commitProjectConfig(t, dir)
	code, out, errOut := runInDirectory(t, dir, "preflight", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	var envelope map[string]any
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatalf("not one JSON envelope: %q: %v", out, err)
	}
	if envelope["ok"] != true || strings.Contains(out, `"trusted"`) {
		t.Fatalf("envelope=%v", envelope)
	}
	if _, err := os.Stat(filepath.Join(dir, ".diffmill")); !os.IsNotExist(err) {
		t.Fatalf("preflight created runtime storage: %v", err)
	}
}

func TestProductionConfigShowReportsModelsAndEffort(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	yaml := strings.ReplaceAll(integrationProjectYAML, "engine: pi, model: test/planner-project", "engine: pi, model: test/planner-project, effort: high")
	installProjectConfig(t, dir, yaml)
	code, out, errOut := runInDirectory(t, dir, "config", "show")
	if code != 0 || errOut != "" || !strings.Contains(out, "planner: engine=pi model=test/planner-project effort=high") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runInDirectory(t, dir, "config", "show", "--json")
	if code != 0 || errOut != "" || !strings.Contains(out, `"model":"test/planner-project"`) || !strings.Contains(out, `"effort":"high"`) {
		t.Fatalf("json code=%d out=%q err=%q", code, out, errOut)
	}
}

const processorSetupYAML = `version: 1
agents:
  planner: {engine: pi, model: test/planner, effort: high}
  developer: {engine: pi, model: test/developer}
  reviewer: {engine: pi, model: test/reviewer}
workflows:
  feature:
    steps:
      - agent: planner
      - agent: developer
      - run: [fake-check]
        processor: [fake-processor]
      - agent: reviewer
`

func TestProductionPreflightAllowsNewProcessorTree(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, _ := newProviderDoubles(t, "fail")
	withPath(t, bin)
	installProjectConfig(t, dir, processorSetupYAML)
	commitProjectConfig(t, dir)
	tree := gitTreeForSetupTest(t, dir)
	code, out, errOut := runInDirectory(t, dir, "preflight", "--json")
	if code != 0 || errOut != "" || !strings.Contains(out, `"model":"test/planner"`) || !strings.Contains(out, `"effort":"high"`) {
		t.Fatalf("initial preflight code=%d out=%q err=%q", code, out, errOut)
	}
	if err := os.WriteFile(filepath.Join(dir, "greeting.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "add", "greeting.txt")
	cmd.Dir = dir
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(string(output))
	}
	cmd = exec.Command("git", "commit", "-q", "-m", "source changed")
	cmd.Dir = dir
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(string(output))
	}
	newTree := gitTreeForSetupTest(t, dir)
	if newTree == tree {
		t.Fatal("committed source tree did not change")
	}
	code, out, _ = runInDirectory(t, dir, "preflight", "--json")
	if code != 0 || !strings.Contains(out, `"ok":true`) {
		t.Fatalf("changed source: %d %q", code, out)
	}
}

func TestProductionPreflightDirtyGitFailsClosed(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, _ := newProviderDoubles(t, "fail")
	withPath(t, bin)
	installProjectConfig(t, dir, integrationProjectYAML)
	commitProjectConfig(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "dirty.txt"), []byte("dirty"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runInDirectory(t, dir, "preflight", "--json")
	if code != 1 || errOut != "" || !strings.Contains(out, `"error_code":"repository_not_ready"`) {
		t.Fatalf("dirty code=%d out=%q err=%q", code, out, errOut)
	}
}

func gitTreeForSetupTest(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", "rev-parse", "HEAD^{tree}")
	cmd.Dir = dir
	data, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}
