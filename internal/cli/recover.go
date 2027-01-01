package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/Sergionius/diffmill/internal/engine"
)

// Recovery is advisory: only the engine can revalidate the workspace, configuration,
// checks and evidence at resume time. Never return an executable command.
type RecoveryAdvice struct {
	RunID                string `json:"run_id"`
	State                string `json:"state"`
	NextAction           string `json:"next_action"`
	RequiresConfirmation bool   `json:"requires_confirmation"`
	ExtraChecks          int    `json:"extra_checks"`
}

func recoveryAdvice(ctx context.Context, id engine.RunID, h engine.HistoryReader) (RecoveryAdvice, error) {
	d, err := h.LoadRunDetails(ctx, id)
	if err != nil {
		return RecoveryAdvice{}, err
	}
	a := RecoveryAdvice{RunID: safeID(d.RunID), State: "ambiguous", NextAction: "inspect", ExtraChecks: d.Config.CLIChecks}
	switch {
	case d.Active:
		a.State, a.NextAction = "active", "wait_or_inspect"
	case d.HasCheckpoint && d.Checkpoint.Terminal():
		a.State, a.NextAction = "terminal", "none"
	case d.Config.ConfigVersion != engine.ConfigVersion:
		a.State, a.NextAction = "unsupported", "inspect"
	case len(d.History) > 0:
		last := d.History[len(d.History)-1]
		if last.UnfinishedWrite() {
			a.State, a.NextAction, a.RequiresConfirmation = "partial", "resume_with_continue_partial", true
		} else if d.HasCheckpoint || last.Kind == engine.StagePlan {
			a.State, a.NextAction = "resumable", "resume"
		}
	}
	return a, nil
}

func runRecover(ctx context.Context, o Options, out io.Writer, deps Dependencies) int {
	fail := func(code string) int {
		if o.JSON {
			jsonError(out, code, 1)
		} else {
			fmt.Fprintln(out, "state: failed\nerror_code:", code)
		}
		return 1
	}
	if deps.History == nil {
		return fail("history_unavailable")
	}
	a, err := recoveryAdvice(ctx, o.RunID, deps.History)
	if err != nil {
		return fail("run_not_found")
	}
	if !o.JSON {
		fmt.Fprintf(out, "run: %s\nstate: %s\nnext_action: %s\nrequires_confirmation: %t\nextra_checks: %d\n", a.RunID, a.State, a.NextAction, a.RequiresConfirmation, a.ExtraChecks)
	} else {
		encodeJSON(out, JSONResponse{OK: true, RunID: a.RunID, State: a.State, NextAction: a.NextAction, Data: a})
	}
	return 0
}
