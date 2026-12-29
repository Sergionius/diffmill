package git

import (
	"context"
	"github.com/Sergionius/diffmill/internal/engine"
)

func (Workspace) Diff(ctx context.Context, dir string, baseline engine.Baseline) (string, error) {
	return command(ctx, dir, "diff", "--no-ext-diff", "--no-textconv", baseline.Head, "--")
}
