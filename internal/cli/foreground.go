package cli

import (
	"context"
	"io"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

// Foreground executes one validated feature request without owning process
// lifecycle or starting background work. It is the reusable boundary for CLI
// callers and future detached orchestration.
func Foreground(ctx context.Context, options Options, workdir string, deps Dependencies, warnings io.Writer, onRunCreated func(engine.RunID)) engine.Result {
	if deps.Checks == nil {
		deps.Checks = options.Checks
	}
	policy := domain.DefaultPolicy()
	if deps.RunConfig.ConfigVersion != 0 {
		policy = domain.WithMaxFixes(deps.RunConfig.MaxFixes)
	}
	return engine.Run(ctx, engine.RunRequest{Task: options.Task, Workdir: workdir, Policy: policy, Warnings: warnings, OnRunCreated: onRunCreated}, deps)
}

func ForegroundResume(ctx context.Context, options Options, workdir string, deps Dependencies, warnings io.Writer) engine.Result {
	return engine.Resume(ctx, engine.RunRequest{Task: deps.RunConfig.Task, Workdir: workdir, RunID: options.RunID, Policy: domain.WithMaxFixes(deps.RunConfig.MaxFixes), Warnings: warnings, ContinuePartial: options.ContinuePartial}, deps)
}
