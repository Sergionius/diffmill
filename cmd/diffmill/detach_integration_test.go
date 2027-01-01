//go:build unix

package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/cli"
	"github.com/Sergionius/diffmill/internal/engine"
)

// Exercise the real child process and SQLite, not just argument parsing. Build
// before replacing HOME so that Go never downloads modules into the fixture.
func TestDetachedCompiledLifecycleFromSubdirectory(t *testing.T) {
	if isolated(t) {
		return
	}
	bin := filepath.Join(t.TempDir(), "diffmill")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	dir := newProductionRepository(t)
	installProjectConfig(t, dir, integrationProjectYAML)
	commitProjectConfig(t, dir)
	providers, log := newProviderDoubles(t, "accept")
	withPath(t, providers)
	marker := log + ".checking"
	t.Setenv("CHECK_MARKER", marker)
	writeExecutable(t, filepath.Join(providers, "wait-once"), `#!/bin/sh
if [ ! -f "$CHECK_MARKER" ]; then
  touch "$CHECK_MARKER"
  exec sleep 25
fi
`)
	subdir := filepath.Join(dir, "nested")
	if err := os.Mkdir(subdir, 0755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	call := func(cwd string, want int, args ...string) cli.JSONResponse {
		t.Helper()
		cmd := exec.CommandContext(ctx, bin, append(args, "--json")...)
		cmd.Dir = cwd
		cmd.Stdin = strings.NewReader("Implement detached task SECRET-CONTROL\n")
		out, err := cmd.CombinedOutput()
		var r cli.JSONResponse
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want || strings.Contains(string(out), "SECRET-CONTROL") || json.Unmarshal(out, &r) != nil || r.SchemaVersion != 1 || r.ExitCode != want || r.OK != (want == 0) {
			t.Fatalf("%v: %v response %s", args, err, out)
		}
		return r
	}
	start := call(subdir, 0, "run", "feature", "--task-file", "-", "--detach", "--check", "wait-once")
	id := start.RunID
	if id == "" {
		t.Fatal("no run ID")
	}
	defer func() { _ = requestStop(dir, engine.RunID(id)) }()
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("check never started")
		case <-time.After(50 * time.Millisecond):
		}
	}
	if r := call(dir, 1, "status", id, "--wait", "--timeout", "50ms"); r.ErrorCode != "timeout" {
		t.Fatal(r)
	}
	call(dir, 1, "stop", strings.Repeat("f", 32))
	call(dir, 0, "stop", id)
	wait := func() cli.JSONResponse { return call(subdir, 0, "status", id, "--wait", "--timeout", "15s") }
	if r := wait(); r.RunID != id || r.State != "interrupted" {
		t.Fatal(r)
	}
	call(dir, 1, "resume", id, "--detach", "--check", "fake-check")
	if r := call(dir, 0, "resume", id, "--detach", "--check", "wait-once"); r.RunID != id {
		t.Fatal(r)
	}
	if r := wait(); r.RunID != id || r.State != "accepted" {
		t.Fatal(r)
	}
	call(dir, 0, "logs", id, "--tail", "2")
	call(dir, 0, "history")
	call(dir, 0, "recover", id)

	// A fresh worktree must also run the committed checks without a TTY.
	t.Setenv("TMPDIR", t.TempDir())
	fresh := call(dir, 0, "run", "feature", "--task-file", "-", "--detach", "--isolated")
	if fresh.WorktreePath == "" || fresh.RunID == "" {
		t.Fatal(fresh)
	}
	if r := call(fresh.WorktreePath, 0, "status", fresh.RunID, "--wait", "--timeout", "15s"); r.State != "accepted" {
		t.Fatal(r)
	}
}
