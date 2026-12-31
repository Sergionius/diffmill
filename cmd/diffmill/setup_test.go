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
	if code != 0 || errOut != "" || !strings.Contains(out, ".git/info/exclude") || !strings.Contains(out, "diffmill trust") {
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

func TestInitLocalConfigDoesNotBypassTrust(t *testing.T) {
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
	if code != 1 || !strings.Contains(out, "trust_required") {
		t.Fatal(code, out)
	}
}

func TestProductionTrustPipedYesStillRefusesNonTTY(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	installProjectConfig(t, dir, integrationProjectYAML)
	commitProjectConfig(t, dir)
	old := os.Stdin
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := write.WriteString("y\n"); err != nil {
		t.Fatal(err)
	}
	_ = write.Close()
	os.Stdin = read
	t.Cleanup(func() { _ = read.Close(); os.Stdin = old })
	code, out, errOut := runInDirectory(t, dir, "trust")
	if code != 1 || errOut != "" || strings.Contains(out, "trust recorded") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	if strings.Contains(out, "Source tree") || strings.Contains(out, "Trust this configuration") {
		t.Fatalf("non-TTY prompt leaked: %q", out)
	}
}

func TestProductionPreflightJSONRefusesWithoutPrompt(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, _ := newProviderDoubles(t, "fail")
	withPath(t, bin)
	snapshot := installProjectConfig(t, dir, integrationProjectYAML)
	commitProjectConfig(t, dir)
	_ = snapshot
	code, out, errOut := runInDirectory(t, dir, "preflight", "--json")
	if code != 1 || errOut != "" {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	var envelope map[string]any
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatalf("not one JSON envelope: %q: %v", out, err)
	}
	if envelope["error_code"] != "trust_required" {
		t.Fatalf("envelope=%v", envelope)
	}
	if strings.Contains(out, "Trust project") || strings.Contains(out, "[y/N]") {
		t.Fatalf("prompt leaked into JSON: %q", out)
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

func TestProductionPreflightBindsExactProcessorTree(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, _ := newProviderDoubles(t, "fail")
	withPath(t, bin)
	snapshot := installProjectConfig(t, dir, processorSetupYAML)
	commitProjectConfig(t, dir)
	tree := gitTreeForSetupTest(t, dir)
	userDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	paths, err := config.NewPaths(userDir, dir)
	if err != nil {
		t.Fatal(err)
	}
	store := config.NewTrustStore(paths.TrustDir())
	if err := store.SaveWithSourceTree(dir, snapshot.Hash(), tree); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runInDirectory(t, dir, "preflight", "--json")
	if code != 0 || errOut != "" || !strings.Contains(out, `"trusted":true`) || !strings.Contains(out, `"model":"test/planner"`) || !strings.Contains(out, `"effort":"high"`) {
		t.Fatalf("exact approval code=%d out=%q err=%q", code, out, errOut)
	}
	if err := store.SaveWithSourceTree(dir, snapshot.Hash(), "stale-tree"); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runInDirectory(t, dir, "preflight", "--json")
	if code != 1 || !strings.Contains(out, `"error_code":"trust_required"`) {
		t.Fatalf("stale approval: %d %q", code, out)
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
	if err := store.SaveWithSourceTree(dir, snapshot.Hash(), tree); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runInDirectory(t, dir, "preflight", "--json")
	if code != 1 || !strings.Contains(out, `"error_code":"trust_required"`) {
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
