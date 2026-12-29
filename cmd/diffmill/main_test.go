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
		{[]string{"run"}, 2, "unknown command"},
		{[]string{"doctor", "extra"}, 2, "Usage:"},
	} {
		var out, stderr bytes.Buffer
		code := run(tc.args, &out, &stderr)
		if code != tc.code || (code == 0) != (stderr.Len() == 0) || !strings.Contains(out.String()+stderr.String(), tc.want) {
			t.Errorf("args=%v: code=%d stdout=%q stderr=%q", tc.args, code, out.String(), stderr.String())
		}
	}
}
