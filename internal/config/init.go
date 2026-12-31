package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const InitTemplate = `# Diffmill project configuration (MVP)
version: 1

agents:
  planner:
    engine: pi
    # model: provider/model
  developer:
    engine: pi
    # model: provider/model
  reviewer:
    engine: claude
    # model: model

workflows:
  feature:
    steps:
      - agent: planner
      - agent: developer
      # Add project checks between developer and reviewer, for example:
      # - run: [go, test, ./...]
      # Evidence mode is opt-in for a specific check:
      # - run: [go, test, ./...]
      #   processor: [./scripts/diffmill-process]
      - agent: reviewer

    max_fixes: 2
    step_timeout: 15m
`

// CreateProjectConfig creates only the project YAML and never replaces an
// existing path. O_EXCL also makes concurrent init calls safe.
func CreateProjectConfig(root string) (string, error) {
	if _, err := DecodeProject([]byte(InitTemplate)); err != nil {
		return "", fmt.Errorf("invalid built-in project template: %w", err)
	}
	canonical, err := CanonicalRoot(root)
	if err != nil {
		return "", err
	}
	path := filepath.Join(canonical, "diffmill.yaml")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("project configuration already exists: %s", path)
		}
		return "", fmt.Errorf("create project configuration: %w", err)
	}
	created := true
	ownFile, statErr := f.Stat()
	if statErr != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("inspect project configuration: %w", statErr)
	}
	defer func() {
		if !created {
			return
		}
		_ = f.Close()
		if current, err := os.Stat(path); err == nil && os.SameFile(ownFile, current) {
			_ = os.Remove(path)
		}
	}()
	if _, err := io.WriteString(f, InitTemplate); err != nil {
		return "", fmt.Errorf("write project configuration: %w", err)
	}
	if err := f.Sync(); err != nil {
		return "", fmt.Errorf("sync project configuration: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("close project configuration: %w", err)
	}
	created = false
	return path, nil
}

const InitInstructions = `Created %s.

Configure the models in diffmill.yaml and add only the project checks you want to run.
This YAML is an ordinary project file; review it like any other source file.
Before running Diffmill, prepare the working copy as required by the existing M3 policy.
The first use will ask you to confirm trust for this exact configuration version.
`
