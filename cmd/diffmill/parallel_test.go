package main

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// Production fixtures change cwd, HOME and PATH. Run each in its own test
// process so independent workflows can overlap without sharing global state.
func isolated(t *testing.T) bool {
	t.Helper()
	if os.Getenv("DIFFMILL_TEST_CASE") == t.Name() {
		return false
	}
	t.Parallel()
	parts := strings.Split(t.Name(), "/")
	for i, part := range parts {
		parts[i] = "^" + regexp.QuoteMeta(part) + "$"
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run="+strings.Join(parts, "/"))
	cmd.Env = append(os.Environ(), "DIFFMILL_TEST_CASE="+t.Name())
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("isolated workflow: %v\n%s", err, output)
	}
	return true
}
