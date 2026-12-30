package main

import (
	"context"
	"os/exec"
	"testing"

	"github.com/Sergionius/diffmill/internal/cli"
)

func TestHistoryCommandsDoNotRequireProviders(t *testing.T) {
	dir := t.TempDir()
	if err := exec.Command("git", "init", dir).Run(); err != nil {
		t.Fatal(err)
	}
	deps, cleanup, err := productionRuntimeDependencies(context.Background(), dir, cli.Options{Command: "status"})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if deps.History == nil {
		t.Fatal("history reader is nil")
	}
}
