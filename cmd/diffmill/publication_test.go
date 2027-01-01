package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/config"
	"github.com/Sergionius/diffmill/internal/engine"
)

func TestPublicationFlags(t *testing.T) {
	if _, err := config.DecodeGlobal([]byte("version: 1\nallow_auto_push: \"true\"\n")); err == nil {
		t.Fatal("accepted non-boolean push permission")
	}
	if _, err := config.DecodeProject([]byte("allow_auto_push: true\n" + integrationProjectYAML)); err == nil {
		t.Fatal("accepted global permission in project")
	}
	for _, flags := range []string{"auto_commit: 1", `auto_push: "true"`, "auto_push: true", "auto_commit: false\n    auto_push: true"} {
		if _, err := config.DecodeProject([]byte(integrationProjectYAML + "    " + flags + "\n")); err == nil {
			t.Fatal(flags)
		}
	}
}

func TestAutoCommitWithoutRemote(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	installProjectConfig(t, dir, integrationProjectYAML+"    auto_commit: true\n")
	commitProjectConfig(t, dir)
	bin, _ := newProviderDoubles(t, "accept")
	withPath(t, bin)
	code, out, stderr := runInDirectory(t, dir, "run", "feature", "change greeting")
	if code != 0 || !strings.Contains(out, "git: committed\ncommit: ") || !strings.Contains(stderr, "Git commit · completed") || strings.Contains(stderr, "Git push") {
		t.Fatal(code, out, stderr)
	}
}

func TestAutoCommitSkippedOnRejection(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	installProjectConfig(t, dir, integrationProjectYAML+"    auto_commit: true\n")
	commitProjectConfig(t, dir)
	bin, _ := newProviderDoubles(t, "budget")
	withPath(t, bin)
	writeExecutable(t, filepath.Join(bin, "fake-check"), "#!/bin/sh\nexit 0\n")
	head := func() string {
		out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	before := head()
	code, out, stderr := runInDirectory(t, dir, "run", "feature", "change greeting")
	if code != 1 || !strings.Contains(out, "state: rejected") || strings.Contains(stderr, "Git commit") || head() != before {
		t.Fatal(code, out, stderr)
	}
}

func TestProjectCannotGrantPushPermission(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	installProjectConfig(t, dir, integrationProjectYAML+"    auto_commit: true\n    auto_push: true\n")
	commitProjectConfig(t, dir)
	bin, _ := newProviderDoubles(t, "accept")
	withPath(t, bin)
	if code, out, stderr := runInDirectory(t, dir, "run", "feature", "local only", "--json"); code != 0 || !strings.Contains(out, `"status":"committed"`) {
		t.Fatal(code, out, stderr)
	}
}

func TestPublicationWorkflow(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	installProjectConfig(t, dir, integrationProjectYAML+"    auto_commit: true\n    auto_push: true\n")
	commitProjectConfig(t, dir)
	bin, _ := newProviderDoubles(t, "accept")
	withPath(t, bin)
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(args, string(out), err)
		}
		return strings.TrimSpace(string(out))
	}
	if code, out, stderr := runInDirectory(t, dir, "preflight", "--json"); code != 0 || strings.Contains(out, `"auto_push":true`) {
		t.Fatal(code, out, stderr)
	}
	userDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userDir, "diffmill", "config.yaml"), []byte("version: 1\nallow_auto_push: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	before := git("rev-parse", "HEAD")
	if code, out, stderr := runInDirectory(t, dir, "run", "feature", "change"); code == 0 || !strings.Contains(out+stderr, "auto_push requires") {
		t.Fatal(code, out, stderr)
	}
	remote := t.TempDir()
	git("init", "--bare", remote)
	git("remote", "add", "upstream", remote)
	git("push", "-u", "upstream", "HEAD:refs/heads/reviewed")
	type response struct {
		RunID string `json:"run_id"`
		State string
		Data  struct{ Git engine.Publication }
	}
	check := func(expected string, exit int) {
		t.Helper()
		code, out, stderr := runInDirectory(t, dir, "run", "feature", "PRIVATE request", "--json")
		var r response
		if code != exit || json.Unmarshal([]byte(out), &r) != nil || r.State != "accepted" || r.Data.Git.Status != expected || r.Data.Git.Commit != git("rev-parse", "HEAD") || r.Data.Git.Commit == before || strings.Contains(out+stderr, "PRIVATE") {
			t.Fatal(code, out, stderr)
		}
		if git("status", "--porcelain") != "" || strings.Contains(git("log", "-1", "--format=%B"), "PRIVATE") {
			t.Fatal("wrong index or private task exposed")
		}
		code, out, stderr = runInDirectory(t, dir, "status", r.RunID, "--json")
		var status response
		if code != 0 || json.Unmarshal([]byte(out), &status) != nil || status.Data.Git != r.Data.Git {
			t.Fatal(code, out, stderr)
		}
	}
	check("pushed", 0)
	before = git("rev-parse", "HEAD")
	if git("--git-dir="+remote, "rev-parse", "refs/heads/reviewed") != before {
		t.Fatal("missing remote commit")
	}
	writeExecutable(t, filepath.Join(remote, "hooks", "pre-receive"), "#!/bin/sh\necho PRIVATE >&2\nexit 1\n")
	if err := os.WriteFile(filepath.Join(dir, "greeting.txt"), []byte("other\n"), 0644); err != nil {
		t.Fatal(err)
	}
	git("commit", "-am", "new baseline")
	check("push_failed", 1)
	if git("--git-dir="+remote, "rev-parse", "refs/heads/reviewed") != before {
		t.Fatal("remote changed")
	}
}
