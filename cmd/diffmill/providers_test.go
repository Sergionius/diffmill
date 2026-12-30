package main

import (
	"os"
	"path/filepath"
	"strings"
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

	paths, err := selectedProviderPaths(cli.Options{
		Planner: cli.ProviderPi, Developer: cli.ProviderPi, Reviewer: cli.ProviderPi,
	})
	if err != nil {
		t.Fatalf("Pi-only selection failed without Claude: %v", err)
	}
	if paths[cli.ProviderPi] != piPath || len(paths) != 1 {
		t.Fatalf("paths=%v", paths)
	}

	if _, err := selectedProviderPaths(cli.Options{
		Planner: cli.ProviderPi, Developer: cli.ProviderClaude, Reviewer: cli.ProviderPi,
	}); err == nil {
		t.Fatal("mixed selection unexpectedly succeeded without Claude")
	}
}

func TestUnconfiguredProviderDoesNotFallback(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"codex", "omp", "opencode"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	_, err := productionDependencies(t.Context(), cli.Options{
		Planner: cli.ProviderCodex, Developer: cli.ProviderCodex, Reviewer: cli.ProviderCodex,
	})
	if err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("error=%v, want explicit not configured error", err)
	}
}
