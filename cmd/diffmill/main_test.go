package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCLI(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 0, "Usage:"},
		{[]string{"--help"}, 0, "Usage:"},
		{[]string{"--version"}, 0, "diffmill " + version},
		{[]string{"doctor"}, 0, "not found on PATH"},
		{[]string{"run"}, 2, "Usage:"},
		{[]string{"doctor", "extra"}, 2, "Usage:"},
	} {
		var out, stderr bytes.Buffer
		code := run(tc.args, &out, &stderr)
		if code != tc.code || (code == 0) != (stderr.Len() == 0) || !strings.Contains(out.String()+stderr.String(), tc.want) {
			t.Errorf("args=%v: code=%d stdout=%q stderr=%q", tc.args, code, out.String(), stderr.String())
		}
	}
}

func TestDoctorVersionAndJSONOutput(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	var versionOut, stderr bytes.Buffer
	if code := run([]string{"--version"}, &versionOut, &stderr); code != 0 {
		t.Fatalf("version code=%d stderr=%q", code, stderr.String())
	}

	var doctorOut bytes.Buffer
	if code := run([]string{"doctor"}, &doctorOut, &stderr); code != 0 {
		t.Fatalf("doctor code=%d stderr=%q", code, stderr.String())
	}
	doctorLines := strings.Split(strings.TrimSuffix(doctorOut.String(), "\n"), "\n")
	if got, want := doctorLines[0], strings.TrimSuffix(versionOut.String(), "\n"); got != want {
		t.Fatalf("doctor version line=%q, want %q", got, want)
	}
	for _, tool := range []string{"git", "pi", "codex", "claude", "omp", "opencode", "grok", "orca", "cdt"} {
		found := false
		for _, line := range doctorLines[1:] {
			if strings.HasPrefix(line, tool) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("doctor output missing tool %q: %q", tool, doctorOut.String())
		}
	}

	var jsonOut bytes.Buffer
	if code := run([]string{"doctor", "--json"}, &jsonOut, &stderr); code != 0 {
		t.Fatalf("doctor --json code=%d stderr=%q", code, stderr.String())
	}
	var response map[string]json.RawMessage
	if err := json.Unmarshal(jsonOut.Bytes(), &response); err != nil {
		t.Fatalf("doctor --json is invalid JSON: %v", err)
	}
	if strings.HasPrefix(jsonOut.String(), "diffmill ") {
		t.Fatalf("doctor --json has text version prefix: %q", jsonOut.String())
	}
}

func TestHelpDocumentsM5Options(t *testing.T) {
	var out, stderr bytes.Buffer
	if code := run([]string{"--help"}, &out, &stderr); code != 0 {
		t.Fatalf("help code=%d stderr=%q", code, stderr.String())
	}
	for _, want := range []string{"diffmill init", "--planner-model MODEL", "--developer-model MODEL", "--reviewer-model MODEL", "--check 'command [args...]'", "processor: [program, arg...]", "accepted_with_baseline (exit 0)"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("help missing %q: %q", want, out.String())
		}
	}
}

func TestProductionRunFailsBeforeAgentWhenSelectedProviderIsMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	var out, errOut bytes.Buffer
	if code := run([]string{"run", "feature", "task", "--planner-model", "test/planner", "--developer-model", "test/developer", "--reviewer-model", "test/reviewer"}, &out, &errOut); code != 1 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "reason: operation failed") {
		t.Fatalf("report=%q", out.String())
	}
	if strings.Contains(out.String(), "pi") || strings.Contains(out.String(), "claude") {
		t.Fatalf("provider details leaked: %q", out.String())
	}
}
