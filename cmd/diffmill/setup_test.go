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

func TestProductionPreflightAutoSavePlan(t *testing.T) {
	if isolated(t) {
		return
	}
	for _, tc := range []struct {
		name, setting, component, kind string
		ignored, ok                    bool
	}{
		{"visible", "true", "", "", false, false},
		{"visible existing", "true", "docs/plans", "dir", false, false},
		{"absent", "true", "", "", true, true},
		{"parent only", "true", "docs", "dir", true, true},
		{"existing", "true", "docs/plans", "dir", true, true},
		{"linked parent", "true", "docs", "link", true, false},
		{"dangling destination", "true", "docs/plans", "dangling", true, false},
		{"parent file", "true", "docs", "file", true, false},
		{"destination file", "true", "docs/plans", "file", true, false},
		{"disabled", "false", "", "", false, true},
		{"default", "", "", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newProductionRepository(t)
			yaml := integrationProjectYAML
			if tc.setting != "" {
				yaml += "    auto_save_plan: " + tc.setting + "\n"
			}
			installProjectConfig(t, dir, yaml)
			commitProjectConfig(t, dir)
			if tc.ignored {
				if err := os.WriteFile(filepath.Join(dir, ".git/info/exclude"), []byte("/docs/plans/\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(dir, tc.component)
			if tc.component == "docs/plans" {
				if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
			}
			outside := t.TempDir()
			var err error
			switch tc.kind {
			case "dir":
				err = os.Mkdir(path, 0700)
			case "file":
				err = os.WriteFile(path, nil, 0600)
			case "link":
				err = os.Symlink(outside, path)
			case "dangling":
				err = os.Symlink(filepath.Join(outside, "missing"), path)
			}
			if err != nil {
				t.Fatal(err)
			}
			bin, log := newProviderDoubles(t, "fail")
			withPath(t, bin)
			if tc.name == "visible" {
				// Destination errors must take precedence over missing providers.
				git, err := exec.LookPath("git")
				if err != nil {
					t.Fatal(err)
				}
				onlyGit := t.TempDir()
				if err := os.Symlink(git, filepath.Join(onlyGit, "git")); err != nil {
					t.Fatal(err)
				}
				t.Setenv("PATH", onlyGit)
			}
			for _, args := range [][]string{{"preflight"}, {"preflight", "--json"}} {
				code, out, stderr := runInDirectory(t, dir, args...)
				if stderr != "" || (tc.ok && code != 0) || (!tc.ok && code != 1) {
					t.Fatalf("%v: code=%d out=%q stderr=%q", args, code, out, stderr)
				}
				if len(args) == 2 {
					var response map[string]any
					if json.Unmarshal([]byte(out), &response) != nil || response["schema_version"] != float64(1) || response["ok"] != tc.ok || response["exit_code"] != float64(code) {
						t.Fatalf("unexpected JSON: %s", out)
					}
				}
				if !tc.ok {
					for _, want := range []string{"plan_destination_invalid", "next_action", "ignore /docs/plans/", "symlinks", "disable auto_save_plan"} {
						if !strings.Contains(out, want) {
							t.Fatalf("missing %q in %s", want, out)
						}
					}
				}
			}
			absent := []string{log, filepath.Join(dir, ".diffmill")}
			if tc.component == "" {
				absent = append(absent, filepath.Join(dir, "docs"))
			} else if tc.component == "docs" && tc.kind == "dir" {
				absent = append(absent, filepath.Join(dir, "docs/plans"))
			}
			for _, p := range absent {
				if _, err := os.Lstat(p); !os.IsNotExist(err) {
					t.Fatalf("expected %s to remain absent: %v", p, err)
				}
			}
			if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
				t.Fatal(entries, err)
			}
		})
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
