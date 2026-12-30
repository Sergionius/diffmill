package main

import (
	"bytes"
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
