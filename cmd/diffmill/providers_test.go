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

func TestUnavailableSelectedProviderFailsWithoutFallback(t *testing.T) {
	dir := t.TempDir()
	write := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("pi")
	t.Setenv("PATH", dir)
	for _, provider := range []cli.Provider{cli.ProviderClaude, cli.ProviderCodex, cli.ProviderOMP, cli.ProviderOpenCode} {
		_, err := selectedProviderPaths(cli.Options{Planner: provider, Developer: cli.ProviderPi, Reviewer: cli.ProviderPi})
		if err == nil {
			t.Fatalf("%s unexpectedly succeeded without its executable", provider)
		}
	}
}

func TestConfiguredOpenCodeDoesNotFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	deps, err := productionDependencies(t.Context(), cli.Options{
		Planner: cli.ProviderOpenCode, Developer: cli.ProviderOpenCode, Reviewer: cli.ProviderOpenCode,
	})
	if err != nil || deps.Planner == nil || deps.Developer == nil || deps.Reviewer == nil {
		t.Fatalf("deps=%+v error=%v", deps, err)
	}
}

func TestConfiguredOMPDoesNotFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "omp")
	if err := os.WriteFile(path, []byte("#!/bin/sh\\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	deps, err := productionDependencies(t.Context(), cli.Options{
		Planner: cli.ProviderOMP, Developer: cli.ProviderOMP, Reviewer: cli.ProviderOMP,
	})
	if err != nil || deps.Planner == nil || deps.Developer == nil || deps.Reviewer == nil {
		t.Fatalf("deps=%+v error=%v", deps, err)
	}
}

func TestConfiguredCodexDoesNotFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "codex")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	deps, err := productionDependencies(t.Context(), cli.Options{
		Planner: cli.ProviderCodex, Developer: cli.ProviderCodex, Reviewer: cli.ProviderCodex,
	})
	if err != nil || deps.Planner == nil || deps.Developer == nil || deps.Reviewer == nil {
		t.Fatalf("deps=%+v error=%v", deps, err)
	}
}
