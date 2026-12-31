package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/config"
)

const integrationProjectYAML = `version: 1
agents:
  planner: {engine: pi, model: test/planner-project}
  developer: {engine: pi, model: test/developer-project}
  reviewer: {engine: claude, model: test/reviewer-project}
workflows:
  feature:
    steps:
      - agent: planner
      - agent: developer
      - run: [fake-check, project]
      - agent: reviewer
    max_fixes: 0
    step_timeout: 15m
`

func installProjectConfig(t *testing.T, root, contents string) config.Snapshot {
	t.Helper()
	path := filepath.Join(root, "diffmill.yaml")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
	snapshot, err := config.ReadSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func commitProjectConfig(t *testing.T, root string) {
	t.Helper()
	cmd := exec.Command("git", "add", "diffmill.yaml")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v: %s", err, out)
	}
	cmd = exec.Command("git", "commit", "-q", "-m", "configure diffmill")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v: %s", err, out)
	}
}

func trustSnapshot(t *testing.T, root string, snapshot config.Snapshot) {
	t.Helper()
	userDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	paths, err := config.NewPaths(userDir, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := config.NewTrustStore(paths.TrustDir()).Save(root, snapshot.Hash()); err != nil {
		t.Fatal(err)
	}
}

func runInDirectory(t *testing.T, dir string, args ...string) (int, string, string) {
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
	code := runContext(context.Background(), args, &out, &stderr)
	return code, out.String(), stderr.String()
}

func TestConfigDiagnosticsAreActionableAndRedacted(t *testing.T) {
	dir := newProductionRepository(t)
	code, out, _ := runInDirectory(t, dir, "run", "feature", "task", "--planner-model", "private/")
	if code != 1 || !strings.Contains(out, "planner model: must use provider/model") || strings.Contains(out, "private") {
		t.Fatal(out)
	}
	installProjectConfig(t, dir, "version: 1\nsecret_key: secret_value\n")
	code, out, _ = runInDirectory(t, dir, "run", "feature", "task")
	if code != 1 || !strings.Contains(out, "invalid project configuration") || !strings.Contains(out, "unknown field") || strings.Contains(out, "secret") {
		t.Fatal(out)
	}
}

func TestM4InitConfigureTrustAndReuse(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	// The fixture starts with a global configuration; this scenario deliberately
	// uses the project file created by init as the source of role settings.
	userDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(userDir, "diffmill", "config.yaml"))
	code, out, _ := runInDirectory(t, dir, "init")
	if code != 0 || !strings.Contains(out, filepath.Join(dir, "diffmill.yaml")) {
		t.Fatalf("init code=%d output=%q", code, out)
	}
	snapshot := installProjectConfig(t, dir, integrationProjectYAML)
	commitProjectConfig(t, dir)
	trustSnapshot(t, dir, snapshot)
	bin, log := newProviderDoubles(t, "accept")
	withPath(t, bin)
	code, out, stderr := runInDirectory(t, dir, "run", "feature", "configured")
	if code != 0 || !strings.Contains(out, "state: accepted") {
		t.Fatalf("run code=%d out=%q stderr=%q", code, out, stderr)
	}
	if strings.Contains(out, "Project configuration is not trusted") {
		t.Fatal("trusted run unexpectedly prompted")
	}
	firstCalls := string(mustProductionRead(t, log))
	reset := exec.Command("git", "checkout", "--", "greeting.txt")
	reset.Dir = dir
	if output, err := reset.CombinedOutput(); err != nil {
		t.Fatalf("reset fixture output: %s: %v", output, err)
	}
	code, out, stderr = runInDirectory(t, dir, "run", "feature", "again")
	if code != 0 || !strings.Contains(out, "state: accepted") || strings.Contains(out, "Project configuration is not trusted") {
		t.Fatalf("repeat code=%d out=%q stderr=%q", code, out, stderr)
	}
	if len(string(mustProductionRead(t, log))) <= len(firstCalls) {
		t.Fatal("repeat run did not invoke local doubles")
	}
}

func TestM4NoProjectUsesGlobalOrCLIModels(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	userDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(userDir, "diffmill", "config.yaml")); err != nil {
		t.Fatal(err)
	}
	bin, _ := newProviderDoubles(t, "accept")
	withPath(t, bin)
	code, out, stderr := runInDirectory(t, dir, "run", "feature", "cli models",
		"--planner-model", "test/planner", "--developer-model", "test/developer", "--reviewer-model", "test/reviewer")
	if code != 3 || !strings.Contains(out, "state: unverified") {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
	}
}

func TestM4ProjectTrustAndOverridesAreResolvedBeforeProviders(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	snapshot := installProjectConfig(t, dir, integrationProjectYAML)
	commitProjectConfig(t, dir)
	bin, log := newProviderDoubles(t, "accept")
	withPath(t, bin)
	code, out, _ := runInDirectory(t, dir, "run", "feature", "blocked", "--planner-model", "test/override", "--developer-model", "test/override", "--reviewer-model", "test/override")
	if code != 1 || !strings.Contains(out, "project configuration is not trusted") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatalf("provider/check executed before trust: stat=%v", err)
	}
	trustSnapshot(t, dir, snapshot)
	code, out, _ = runInDirectory(t, dir, "run", "feature", "overridden", "--planner-model", "test/override", "--developer-model", "test/override", "--reviewer-model", "test/override")
	if code != 0 || !strings.Contains(out, "state: accepted") {
		t.Fatalf("trusted override code=%d out=%q", code, out)
	}
}

func TestM4MissingRoleModelStopsBeforeAnyAgent(t *testing.T) {
	dir := newProductionRepository(t)
	userDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(userDir, "diffmill", "config.yaml"))
	bin, log := newProviderDoubles(t, "accept")
	withPath(t, bin)
	code, out, _ := runInDirectory(t, dir, "run", "feature", "missing", "--planner-model", "test/planner", "--developer-model", "test/developer")
	if code != 1 || !strings.Contains(out, "reviewer model is required") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatalf("agent invoked despite incomplete configuration: stat=%v", err)
	}
}

func TestM4ProjectChecksPrecedeCLIChecks(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	project := strings.Replace(integrationProjectYAML, "[fake-check, project]", "[fake-check, project]", 1)
	snapshot := installProjectConfig(t, dir, project)
	commitProjectConfig(t, dir)
	trustSnapshot(t, dir, snapshot)
	bin, log := newProviderDoubles(t, "accept")
	withPath(t, bin)
	code, out, _ := runInDirectory(t, dir, "run", "feature", "checks", "--check", "fake-check cli")
	if code != 0 || !strings.Contains(out, "state: accepted") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	data := string(mustProductionRead(t, log))
	if strings.Index(data, "fake-check project") > strings.Index(data, "fake-check cli") {
		t.Fatalf("check order=%q", data)
	}
}
