package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Sergionius/diffmill/internal/cli"
)

func TestSelectedProviderPathsOnlyRequireChosenCLIs(t *testing.T) {
	dir := t.TempDir()
	piPath := filepath.Join(dir, "pi")
	if err := os.WriteFile(piPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	pi, claude, err := selectedProviderPaths(cli.Options{
		Planner: cli.ProviderPi, Developer: cli.ProviderPi, Reviewer: cli.ProviderPi,
	})
	if err != nil {
		t.Fatalf("Pi-only selection failed without Claude: %v", err)
	}
	if pi != piPath || claude != "" {
		t.Fatalf("paths=%q, %q", pi, claude)
	}

	if _, _, err := selectedProviderPaths(cli.Options{
		Planner: cli.ProviderPi, Developer: cli.ProviderClaude, Reviewer: cli.ProviderPi,
	}); err == nil {
		t.Fatal("mixed selection unexpectedly succeeded without Claude")
	}
}
