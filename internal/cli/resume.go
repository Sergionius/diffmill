package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/Sergionius/diffmill/internal/engine"
)

// ResumeChecksMatch applies the same check identity rules to foreground and detached runs.
func ResumeChecksMatch(options Options, deps Dependencies) bool {
	fingerprint, err := engine.ChecksFingerprint(deps.Checks)
	return err == nil && fingerprint == deps.RunConfig.ChecksFingerprint && len(deps.Checks) == deps.RunConfig.CheckCount && len(options.Checks) == deps.RunConfig.CLIChecks
}

func runResume(ctx context.Context, options Options, workdir string, out, errOut io.Writer, deps Dependencies) int {
	if deps.Persistence == nil || !ResumeChecksMatch(options, deps) {
		code, reason := "resume_validation_failed", "checks do not match original run"
		if deps.Persistence == nil {
			code, reason = "persistence_unavailable", "persistence unavailable"
		}
		if options.JSON {
			jsonError(out, code, 1)
		} else {
			fmt.Fprintln(out, "state: failed\nreason: "+reason)
		}
		return 1
	}
	if options.JSON {
		errOut = io.Discard
	}
	ctx, live := startProgress(ctx, errOut, options, deps)
	result := ForegroundResume(ctx, options, workdir, deps, errOut)
	live.stop()
	if options.JSON {
		return jsonResult(out, result)
	}
	fmt.Fprint(out, Report(live.compact(out, options.Quiet, result)))
	return ResultExitCode(result)
}
