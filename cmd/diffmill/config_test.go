package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Sergionius/diffmill/internal/config"
)

func TestLoadProjectConfigurationUsesSnapshotBytes(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "diffmill.yaml")
	if err := os.WriteFile(path, []byte("version: 1\nagents:\n  planner: {engine: pi, model: pi/model}\n  developer: {engine: pi, model: pi/model}\n  reviewer: {engine: claude, model: claude/model}\nworkflows:\n  feature:\n    steps: [{agent: planner}, {agent: developer}, {agent: reviewer}]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	project, err := loadProjectConfiguration(t.TempDir(), root)
	if err != nil {
		t.Fatal(err)
	}
	if project == nil || project.Snapshot.Hash() == "" || project.Document.Version != config.Version {
		t.Fatalf("project=%+v", project)
	}
}

func TestLoadProjectConfigurationAllowsMissingFile(t *testing.T) {
	project, err := loadProjectConfiguration(t.TempDir(), t.TempDir())
	if err != nil || project != nil {
		t.Fatalf("project=%v err=%v", project, err)
	}
}
