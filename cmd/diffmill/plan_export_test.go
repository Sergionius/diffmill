package main

import (
	"os"
	"path/filepath"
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
	snapshot := installProjectConfig(t, dir, integrationProjectYAML+"    auto_save_plan: true\n")
	commitProjectConfig(t, dir)
	trustSnapshot(t, dir, snapshot)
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
}
