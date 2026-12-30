package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

func runResume(ctx context.Context, options Options, workdir string, out, errOut io.Writer, deps Dependencies) int {
	if deps.Persistence == nil {
		fmt.Fprintln(out, "state: failed\nreason: persistence unavailable")
		return 1
	}
	fingerprint, err := engine.ChecksFingerprint(deps.Checks)
	if err != nil {
		fmt.Fprintln(out, "state: failed\nreason: invalid checks")
		return 1
	}
	if deps.RunConfig.ChecksFingerprint != fingerprint || len(deps.Checks) != deps.RunConfig.CheckCount || len(options.Checks) != deps.RunConfig.CLIChecks {
		fmt.Fprintln(out, "state: failed\nreason: checks do not match original run")
		return 1
	}
	result := engine.Resume(ctx, engine.RunRequest{
		Task: deps.RunConfig.Task, Workdir: workdir, RunID: options.RunID,
		Policy: domain.WithMaxFixes(deps.RunConfig.MaxFixes), Warnings: errOut,
		ContinuePartial: options.ContinuePartial,
	}, deps)
	fmt.Fprint(out, Report(result))
	return ExitCode(result.State)
}
