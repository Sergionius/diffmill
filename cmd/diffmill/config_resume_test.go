package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/cli"
	"github.com/Sergionius/diffmill/internal/engine"
)

func TestM4ResumeKeepsSavedEffortsAfterGlobalChange(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, _ := newProviderDoubles(t, "accept")
	withPath(t, bin)
	argsLog := filepath.Join(t.TempDir(), "pi-args.log")
	t.Setenv("FAKE_ARGS_LOG", argsLog)
	userDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	global := filepath.Join(userDir, "diffmill", "config.yaml")
	if err := os.WriteFile(global, []byte("version: 1\nagents:\n  planner: {engine: pi, model: test/planner, effort: high}\n  developer: {engine: pi, model: test/developer, effort: off}\n  reviewer: {engine: claude, model: test/reviewer}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := execCommandForCrash(t, dir, "implement")
	data, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState.ExitCode() != 81 {
		t.Fatalf("crash=%v output=%s", err, data)
	}
	id := workflowID(t, string(data))
	store, err := openProductionStorage(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	before, _, err := store.store.LoadRun(t.Context(), mustRunID(id))
	_ = store.close()
	if err != nil || before.PlannerEffort != "high" || before.DeveloperEffort != "off" {
		t.Fatalf("saved efforts=%+v err=%v", before, err)
	}
	if err := os.WriteFile(global, []byte("version: 1\nagents:\n  planner: {engine: pi, model: test/changed, effort: low}\n  developer: {engine: pi, model: test/changed, effort: max}\n  reviewer: {engine: claude, model: test/changed}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	if out := workflowCLI(t, 0, "resume", id, "--check", "fake-check first", "--check", "fake-check second"); !strings.Contains(out, "state: accepted") {
		t.Fatal(out)
	}
	store, err = openProductionStorage(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	after, _, err := store.store.LoadRun(t.Context(), mustRunID(id))
	_ = store.close()
	if err != nil || after != before {
		t.Fatalf("resume changed saved config: before=%+v after=%+v err=%v", before, after, err)
	}
	captured := string(mustProductionRead(t, argsLog))
	if !strings.Contains(captured, "--thinking high") || !strings.Contains(captured, "--thinking off") {
		t.Fatalf("resumed Pi args lost saved efforts: %q", captured)
	}
	if strings.Contains(captured, "--thinking low") || strings.Contains(captured, "--thinking max") {
		t.Fatalf("resume consulted changed global effort: %q", captured)
	}
}

func TestM4ResumeKeepsSavedModelsAfterGlobalChange(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, _ := newProviderDoubles(t, "accept")
	withPath(t, bin)
	cmd := execCommandForCrash(t, dir, "implement")
	data, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState.ExitCode() != 81 {
		t.Fatalf("crash=%v output=%s", err, data)
	}
	id := workflowID(t, string(data))
	store, err := openProductionStorage(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	before, _, err := store.store.LoadRun(t.Context(), mustRunID(id))
	_ = store.close()
	if err != nil {
		t.Fatal(err)
	}
	if before.PlannerModel != "test/planner" || before.DeveloperModel != "test/developer" {
		t.Fatalf("saved models=%+v", before)
	}
	userDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	global := filepath.Join(userDir, "diffmill", "config.yaml")
	if err := os.WriteFile(global, []byte("version: 1\nagents:\n  planner: {engine: pi, model: test/changed}\n  developer: {engine: pi, model: test/changed}\n  reviewer: {engine: claude, model: test/changed}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	effective, _, err := loadRuntimeConfiguration(t.Context(), dir, cli.Options{Command: "resume"}, &before)
	if err != nil || effective.Planner.Model != before.PlannerModel || effective.Developer.Model != before.DeveloperModel || effective.Reviewer.Model != before.ReviewerModel {
		t.Fatalf("global overrides affected resume: %+v, %v", effective, err)
	}
	if err := os.WriteFile(global, []byte("version: [broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	if out := workflowCLI(t, 0, "resume", id, "--check", "fake-check first", "--check", "fake-check second"); !strings.Contains(out, "state: accepted") {
		t.Fatal(out)
	}
	store, err = openProductionStorage(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	after, _, err := store.store.LoadRun(t.Context(), mustRunID(id))
	_ = store.close()
	if err != nil || after.PlannerModel != before.PlannerModel || after.DeveloperModel != before.DeveloperModel {
		t.Fatalf("resume changed saved models: before=%+v after=%+v err=%v", before, after, err)
	}
}

func TestM4ResumeRejectsChangedProjectConfiguration(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	snapshot := installProjectConfig(t, dir, integrationProjectYAML)
	commitProjectConfig(t, dir)
	trustSnapshot(t, dir, snapshot)
	bin, _ := newProviderDoubles(t, "accept")
	withPath(t, bin)
	cmd := execCommandForCrash(t, dir, "implement")
	data, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState.ExitCode() != 81 {
		t.Fatalf("crash=%v output=%s", err, data)
	}
	id := workflowID(t, string(data))
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "diffmill.yaml"), []byte(integrationProjectYAML+"# changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := workflowCLI(t, 1, "resume", id, "--check", "fake-check first", "--check", "fake-check second")
	if !strings.Contains(out, "project configuration changed since the original run") {
		t.Fatalf("unexpected resume output=%q", out)
	}
}

// Keep the crash subprocess setup in one place while using the repository's
// existing local provider doubles and checkpoint helper.
func execCommandForCrash(t *testing.T, dir, stop string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestWorkflowCrashHelper$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "DIFFMILL_TEST_STOP="+stop)
	return cmd
}

func mustRunID(value string) engine.RunID { return engine.RunID(value) }
