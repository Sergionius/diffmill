package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const InitTemplate = `# Diffmill project configuration (MVP)
version: 1

agents:
  planner:
    engine: pi
    # model: provider/model
    # effort: medium # Pi only: off, minimal, low, medium, high, xhigh, max
  developer:
    engine: pi
    # model: provider/model
    # effort: high # Pi only: off, minimal, low, medium, high, xhigh, max
  reviewer:
    engine: claude
    # model: model
    # effort: medium # Pi only: off, minimal, low, medium, high, xhigh, max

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
    # auto_save_plan: false  # Requires a Git-ignored /docs/plans/ directory.
    # auto_commit: false     # Commit only after strict acceptance.
    # auto_push: false       # Requires global allow_auto_push, auto_commit and an upstream.
`

// CreateProjectConfig creates only the project YAML and never replaces an
// existing path. O_EXCL also makes concurrent init calls safe.
func CreateProjectConfig(root string) (string, error) {
	path, _, err := createProjectConfig(root, InitTemplate, nil)
	return path, err
}

// CreateProjectConfigDetected creates the normal template with one conservative
// detected check inserted before the reviewer. Detection is performed before
// exclusive creation, so a failed or repeated init cannot modify an existing
// file.
func CreateProjectConfigDetected(root string) (string, []string, error) {
	suggestion := DetectChecks(root)
	// Keep detected projects portable: local provider choices live in global YAML.
	_, workflow, _ := strings.Cut(InitTemplate, "workflows:")
	template := "version: 1\n# Inherit personal agents from global config.yaml, or add an agents block here.\nworkflows:" + workflow
	return createProjectConfig(root, template, suggestion)
}

func createProjectConfig(root, content string, suggestion []string) (string, []string, error) {
	if len(suggestion) > 0 {
		needle := "      - agent: reviewer"
		line := fmt.Sprintf("      - run: [%s]\n", strings.Join(quoteYAMLArgs(suggestion), ", "))
		if !strings.Contains(content, needle) {
			return "", nil, fmt.Errorf("invalid built-in project template: reviewer step missing")
		}
		content = strings.Replace(content, needle, line+needle, 1)
	}
	if _, err := DecodeProject([]byte(content)); err != nil {
		return "", nil, fmt.Errorf("invalid generated project template: %w", err)
	}
	canonical, err := CanonicalRoot(root)
	if err != nil {
		return "", nil, err
	}
	path := filepath.Join(canonical, "diffmill.yaml")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", nil, fmt.Errorf("project configuration already exists: %s", path)
		}
		return "", nil, fmt.Errorf("create project configuration: %w", err)
	}
	created := true
	ownFile, statErr := f.Stat()
	if statErr != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", nil, fmt.Errorf("inspect project configuration: %w", statErr)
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
	if _, err := io.WriteString(f, content); err != nil {
		return "", nil, fmt.Errorf("write project configuration: %w", err)
	}
	if err := f.Sync(); err != nil {
		return "", nil, fmt.Errorf("sync project configuration: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", nil, fmt.Errorf("close project configuration: %w", err)
	}
	created = false
	return path, suggestion, nil
}

func quoteYAMLArgs(argv []string) []string {
	out := make([]string, len(argv))
	for i, arg := range argv {
		if strings.ContainsAny(arg, "[]{}:,#&*!|>'\"%@` ") {
			out[i] = strconv.Quote(arg)
		} else {
			out[i] = arg
		}
	}
	return out
}

// DetectChecks performs conservative, read-only root-file inspection. It never executes a command.
func DetectChecks(root string) []string {
	if info, err := os.Lstat(filepath.Join(root, "Makefile")); err == nil && info.Mode().IsRegular() && info.Size() <= 1<<20 {
		data, err := os.ReadFile(filepath.Join(root, "Makefile"))
		if err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "check:") {
					return []string{"make", "check"}
				}
			}
		}
	}
	if info, err := os.Lstat(filepath.Join(root, "go.mod")); err == nil && info.Mode().IsRegular() {
		return []string{"go", "test", "./..."}
	}
	return nil
}

const InitNextAction = "Configure all three models, review the checks and run diffmill config validate. Commit diffmill.yaml or ignore /diffmill.yaml locally in .git/info/exclude, then run diffmill preflight from a clean working tree."

const InitInstructions = `Created %s.

` + InitNextAction + "\n"
