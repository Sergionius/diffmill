package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	gitadapter "github.com/Sergionius/diffmill/internal/adapters/git"
	"github.com/Sergionius/diffmill/internal/engine"
)

// EnablePlanExport is called when the project requests a private plan copy.
func (s *SQLiteStore) EnablePlanExport(ctx context.Context) error {
	if err := ValidatePlanDestination(ctx, s.layout.Root); err != nil {
		return err
	}
	s.exportPlans = true
	return nil
}

var errPlanDestination = errors.New("auto_save_plan requires a Git-ignored /docs/plans/ directory without symlinks")

// ValidatePlanDestination checks private auto-save without creating directories.
func ValidatePlanDestination(ctx context.Context, repo string) error {
	root, err := os.OpenRoot(repo)
	if err != nil {
		return errPlanDestination
	}
	defer root.Close()
	for _, dir := range []string{"docs", "docs/plans"} {
		info, err := root.Lstat(dir)
		if os.IsNotExist(err) {
			break
		}
		if err != nil || !info.IsDir() {
			return errPlanDestination
		}
	}
	return requireIgnored(ctx, repo, "docs/plans/")
}

func requireIgnored(ctx context.Context, repo, path string) error {
	ignored, err := (gitadapter.Workspace{}).IsIgnored(ctx, repo, path)
	if err != nil || !ignored {
		return errPlanDestination
	}
	return nil
}

func (s *SQLiteStore) exportPlan(ctx context.Context, id engine.RunID, plan engine.PlanArtifact) error {
	name := time.Now().Format("2006-01-02") + "-" + string(id) + ".md"
	if err := ValidatePlanDestination(ctx, s.layout.Root); err != nil {
		return err
	}
	if err := requireIgnored(ctx, s.layout.Root, "docs/plans/"+name); err != nil {
		return err
	}
	root, err := os.OpenRoot(s.layout.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, dir := range []string{"docs", "docs/plans"} {
		if err := root.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
			return err
		}
		if info, err := root.Lstat(dir); err != nil || !info.IsDir() {
			return fmt.Errorf("unsafe plan directory: %s", dir)
		}
	}
	plans, err := root.OpenRoot("docs/plans")
	if err != nil {
		return err
	}
	defer plans.Close()
	// Publish complete files only. Link never overwrites an existing user file.
	tmp := "." + name + ".tmp"
	file, err := plans.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer plans.Remove(tmp)
	_, writeErr := file.WriteString(PlanMarkdown(id, plan))
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return plans.Link(tmp, name)
}

// PlanMarkdown renders the same private content for auto-save and explicit export.
func PlanMarkdown(id engine.RunID, plan engine.PlanArtifact) string {
	var text strings.Builder
	fmt.Fprintf(&text, "# Diffmill plan · %s\n\n%s\n\n", id, strings.TrimSpace(plan.Plan))
	for i, task := range plan.Tasks {
		fmt.Fprintf(&text, "## Task %d: %s\n\n", i+1, task.Goal)
		for _, criterion := range task.Acceptance {
			fmt.Fprintf(&text, "- %s\n", criterion)
		}
		fmt.Fprintf(&text, "\nRequired: `%s`\n\n", strings.Join(task.Outputs, "`, `"))
	}
	text.WriteString("## Planned outputs\n\n")
	for _, out := range plan.Outputs {
		fmt.Fprintf(&text, "- `%s` (%s)\n", out.Path, out.Kind)
	}
	return text.String()
}
