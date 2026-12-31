package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForegroundProgressPrecedesCheckCompletion(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, log := newProviderDoubles(t, "accept")
	withPath(t, bin)
	t.Chdir(dir)
	file, err := os.Create(log + ".progress")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	t.Setenv("PROGRESS_FILE", file.Name())
	// The child cannot observe these lines if the CLI buffers until the final report.
	writeExecutable(t, filepath.Join(bin, "watch-progress"), `#!/bin/sh
set -e
grep -q 'Planner · completed' "$PROGRESS_FILE"
grep -q 'Developer · completed' "$PROGRESS_FILE"
grep -q 'Check 1/1' "$PROGRESS_FILE"
if grep -q 'Reviewer' "$PROGRESS_FILE"; then exit 1; fi
`)
	var out bytes.Buffer
	code := runContext(t.Context(), []string{"run", "feature", "change greeting", "--check", "watch-progress SECRET-CONTROL"}, &out, file)
	progress := string(mustProductionRead(t, file.Name()))
	if code != 0 || !strings.Contains(progress, "Check 1/1 · passed") || !strings.Contains(progress, "Reviewer · approved") || !strings.Contains(out.String(), "duration:") {
		t.Fatalf("exit %d, progress=%q report=%q", code, progress, out.String())
	}
	if strings.ContainsAny(progress, "\r\x1b") || strings.Contains(progress, "SECRET-CONTROL") || strings.Contains(progress, "watch-progress") {
		t.Fatalf("unsafe redirected progress: %q", progress)
	}
}
