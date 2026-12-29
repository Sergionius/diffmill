package git

import (
	"context"
	"fmt"
	"github.com/Sergionius/diffmill/internal/engine"
	"os/exec"
	"strings"
)

type Workspace struct{}

func (Workspace) Baseline(ctx context.Context, dir string) (engine.Baseline, error) {
	head, err := command(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return engine.Baseline{}, fmt.Errorf("no Git HEAD: %w", err)
	}
	branch, err := command(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return engine.Baseline{}, err
	}
	if status, err := command(ctx, dir, "status", "--porcelain"); err != nil || strings.TrimSpace(status) != "" {
		return engine.Baseline{}, fmt.Errorf("working tree is not clean")
	}
	index, err := command(ctx, dir, "write-tree")
	if err != nil {
		return engine.Baseline{}, err
	}
	return engine.Baseline{Head: strings.TrimSpace(head), Branch: strings.TrimSpace(branch), Index: strings.TrimSpace(index)}, nil
}

func (Workspace) Snapshot(ctx context.Context, dir string, b engine.Baseline) (engine.Snapshot, error) {
	d, err := (Workspace{}).Diff(ctx, dir, b)
	return engine.Snapshot{ID: d}, err
}
func (Workspace) Unchanged(ctx context.Context, dir string, b engine.Baseline) (bool, error) {
	d, err := (Workspace{}).Diff(ctx, dir, b)
	return d == "", err
}

func command(ctx context.Context, dir string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, "git", args...)
	c.Dir = dir
	out, err := c.Output()
	return string(out), err
}
