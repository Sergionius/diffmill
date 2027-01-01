package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/config"
)

func TestAutoSavePlanConfig(t *testing.T) {
	for _, value := range []string{"true", "false", "1", "null", `"true"`} {
		_, err := config.DecodeProject([]byte(integrationProjectYAML + "    auto_save_plan: " + value + "\n"))
		if (err == nil) != (value == "true" || value == "false") {
			t.Fatal(value, err)
		}
	}
}

func TestAutoSavePlan(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	installProjectConfig(t, dir, integrationProjectYAML+"    auto_save_plan: true\n")
	commitProjectConfig(t, dir)
	bin, _ := newProviderDoubles(t, "accept")
	withPath(t, bin)
	if code, out, stderr := runInDirectory(t, dir, "run", "feature", "change greeting"); code == 0 || !strings.Contains(out+stderr, "auto_save_plan") {
		t.Fatalf("expected refusal for visible plans: %d %s %s", code, out, stderr)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte("/docs/plans/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	link := filepath.Join(dir, "docs")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runInDirectory(t, dir, "run", "feature", "change greeting"); code == 0 {
		t.Fatal("symlink accepted")
	}
	if files, err := os.ReadDir(outside); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	writeExecutable(t, filepath.Join(bin, "fake-check"), "#!/bin/sh\ngrep -q greeting.txt docs/plans/*.md\n")
	code, out, stderr := runInDirectory(t, dir, "run", "feature", "change greeting")
	if code != 0 {
		t.Fatal(code, out, stderr)
	}
	files, err := filepath.Glob(filepath.Join(dir, "docs", "plans", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	info, err := os.Stat(files[0])
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	text := string(mustProductionRead(t, files[0]))
	if !strings.Contains(text, "\n\nplan\n") || !strings.Contains(text, "`greeting.txt` (tracked)") {
		t.Fatal(text)
	}
	id := strings.TrimSuffix(filepath.Base(files[0])[len("2006-01-02-"):], ".md")
	if code, out, stderr := runInDirectory(t, dir, "plan", "export", id); code != 0 || stderr != "" || out != text {
		t.Fatalf("explicit export differs from private copy: %d %q", code, stderr)
	}
}

func exportRepository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := exec.Command("git", "init", "-q", dir).Run(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeExportFixture(t *testing.T, dir, id, data string) string {
	t.Helper()
	path := filepath.Join(dir, ".diffmill", "runs", id, "plan.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

const singleExport = `{"plan":"private-sentinel","outputs":[{"path":"a.go","kind":"tracked"}]}`

func TestProductionPlanExport(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := exportRepository(t)
	bin, log := newProviderDoubles(t, "fail")
	withPath(t, bin)
	before := string(mustProductionRead(t, filepath.Join(dir, ".git/info/exclude")))
	writeExportFixture(t, dir, "single", singleExport)
	writeExportFixture(t, dir, "staged", `{"plan":"private-sentinel","outputs":[{"path":"a.go","kind":"tracked"},{"path":"notes","kind":"local"},{"path":"b.go","kind":"tracked"},{"path":"c.go","kind":"tracked"}],"tasks":[{"goal":"Start","acceptance":["First","Second"],"outputs":["b.go","a.go"]},{"goal":"Finish","acceptance":["Third"],"outputs":["c.go"]}]}`)
	// Invalid configuration must not prevent a read-only export.
	if err := os.WriteFile(filepath.Join(dir, "diffmill.yaml"), []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := runInDirectory(t, dir, "plan", "export", "single")
	if code != 0 || stderr != "" || out != "# Diffmill plan · single\n\nprivate-sentinel\n\n## Planned outputs\n\n- `a.go` (tracked)\n" {
		t.Fatalf("single: %d %q %q", code, out, stderr)
	}
	docs := filepath.Join(dir, "docs/plans")
	if _, err := os.Stat(filepath.Dir(docs)); !os.IsNotExist(err) {
		t.Fatal("created docs")
	}
	if err := os.MkdirAll(docs, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "diffmill.yaml"), []byte(integrationProjectYAML+"    auto_save_plan: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr = runInDirectory(t, docs, "plan", "export", "staged")
	want := "# Diffmill plan · staged\n\nprivate-sentinel\n\n" +
		"## Task 1: Start\n\n- First\n- Second\n\nRequired: `b.go`, `a.go`\n\n" +
		"## Task 2: Finish\n\n- Third\n\nRequired: `c.go`\n\n" +
		"## Planned outputs\n\n- `a.go` (tracked)\n- `notes` (local)\n- `b.go` (tracked)\n- `c.go` (tracked)\n"
	if code != 0 || stderr != "" || out != want {
		t.Fatalf("staged: %d %q %q", code, out, stderr)
	}
	if entries, err := os.ReadDir(docs); err != nil || len(entries) != 0 {
		t.Fatal("wrote documentation", err)
	}
	if entries, err := os.ReadDir(filepath.Join(dir, ".diffmill")); err != nil || len(entries) != 1 || entries[0].Name() != "runs" {
		t.Fatal("initialized runtime storage", err)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) || before != string(mustProductionRead(t, filepath.Join(dir, ".git/info/exclude"))) {
		t.Fatal("started provider or changed Git excludes")
	}
}

func TestProductionPlanExportTrailingSpaceRoot(t *testing.T) {
	if isolated(t) {
		return
	}
	sibling := filepath.Join(t.TempDir(), "repo")
	current := sibling + " "
	for _, dir := range []string{sibling, current} {
		if err := exec.Command("git", "init", "-q", dir).Run(); err != nil {
			t.Fatal(err)
		}
	}
	writeExportFixture(t, sibling, "single", singleExport)
	writeExportFixture(t, current, "single", strings.Replace(singleExport, "private-sentinel", "current-plan", 1))
	code, out, stderr := runInDirectory(t, current, "plan", "export", "single")
	if code != 0 || stderr != "" || !strings.Contains(out, "current-plan") || strings.Contains(out, "private-sentinel") {
		t.Fatal("expected only the plan from the repository with a trailing space")
	}
}

func TestProductionPlanExportFailures(t *testing.T) {
	if isolated(t) {
		return
	}
	dir, other := exportRepository(t), exportRepository(t)
	file := writeExportFixture(t, dir, "single", singleExport)
	for _, args := range [][]string{{"plan"}, {"plan", "import", "single"}, {"plan", "export"}, {"plan", "export", "single", "private-sentinel"}, {"plan", "export", "../private-sentinel"}, {"plan", "export", ".."}, {"plan", "export", "."}} {
		if code, out, stderr := runInDirectory(t, dir, args...); code != 2 || out != "" || stderr == "" || strings.Contains(stderr, "private-sentinel") {
			t.Fatal("unsafe argument handling", args)
		}
	}
	for i := 0; i <= 3; i++ {
		args := []string{"plan", "export", "single"}
		args = slices.Insert(args, i, "--json")
		code, out, stderr := runInDirectory(t, dir, args...)
		if code != 2 || stderr != "" || out != `{"schema_version":1,"ok":false,"error_code":"invalid_arguments","exit_code":2}`+"\n" {
			t.Fatalf("unexpected JSON response at position %d", i)
		}
	}
	fail := func(root, id string) {
		t.Helper()
		code, out, stderr := runInDirectory(t, root, "plan", "export", id)
		if code != 1 || out != "" || stderr == "" || strings.Contains(stderr, "private-sentinel") || strings.Contains(stderr, root) {
			t.Fatalf("unsafe failure for %s: code %d", id, code)
		}
	}
	fail(t.TempDir(), "single")
	fail(other, "single")
	if _, err := os.Stat(filepath.Join(other, ".diffmill")); !os.IsNotExist(err) {
		t.Fatal("created storage")
	}
	if err := os.Symlink(filepath.Join(dir, ".diffmill"), filepath.Join(other, ".diffmill")); err != nil {
		t.Fatal(err)
	}
	fail(other, "single")
	fail(dir, "missing")
	writeExportFixture(t, dir, "bad", singleExport+"private-sentinel")
	fail(dir, "bad")
	writeExportFixture(t, dir, "escape", strings.Replace(singleExport, "a.go", "../private-sentinel", 1))
	fail(dir, "escape")
	if err := os.Chmod(file, 0644); err != nil {
		t.Fatal(err)
	}
	fail(dir, "single")
}
