package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/Sergionius/diffmill/internal/engine"
)

func runStatus(ctx context.Context, options Options, out io.Writer, deps Dependencies) int {
	if deps.History == nil {
		fmt.Fprintln(out, "state: failed\nreason: history unavailable")
		return 1
	}
	if !options.RunID.Valid() {
		runs, err := deps.History.ListRuns(ctx)
		if err != nil {
			fmt.Fprintln(out, "state: failed\nreason: unable to read history")
			return 1
		}
		if len(runs) == 0 {
			fmt.Fprintln(out, "no runs found")
			return 0
		}
		for _, run := range runs {
			active := ""
			if run.Active {
				active = " active"
			}
			fmt.Fprintf(out, "%s state=%s time=%s stage=%s attempt=%d%s\n", run.RunID, run.State, run.CreatedAt, run.Stage, run.Attempt, active)
		}
		return 0
	}
	details, err := deps.History.LoadRunDetails(ctx, options.RunID)
	if err != nil {
		fmt.Fprintln(out, "state: failed\nreason: unable to read run history")
		return 1
	}
	checks := fmt.Sprint(details.Checks)
	if details.Checks < 0 {
		checks = "unknown"
	}
	fmt.Fprintf(out, "run: %s\nhead: %s\nplanner: %s\ndeveloper: %s\nreviewer: %s\nchecks: %s\nfixes: %d\n", details.RunID, details.Baseline.Head, details.Config.Planner, details.Config.Developer, details.Config.Reviewer, checks, details.Config.MaxFixes)
	state := "unknown"
	if details.Active {
		state = "active"
	} else if details.Checkpoint.FinalState != "" {
		state = string(details.Checkpoint.FinalState)
	} else if len(details.History) > 0 {
		state = string(details.History[len(details.History)-1].Outcome)
		if details.History[len(details.History)-1].Status == engine.InvocationStarted {
			state = "interrupted"
		}
	}
	fmt.Fprintf(out, "state: %s\n", state)
	for _, entry := range details.History {
		fmt.Fprintf(out, "stage: %s attempt=%d status=%s outcome=%s\n", entry.Kind, entry.Attempt, entry.Status, entry.Outcome)
	}
	if events, err := deps.History.Events(ctx, options.RunID, nil); err == nil {
		for _, event := range events {
			if event.Stage != engine.StageCheck && event.Stage != engine.StageBaseline || event.Kind != "completed" {
				continue
			}
			fmt.Fprintf(out, "check: command=#%d stage=%s exit=%d", event.CheckIndex, event.Stage, event.ExitCode)
			if event.ComparisonKind != "" {
				fmt.Fprintf(out, " result=%s existing=%d new=%d resolved=%d missing=%d", event.ComparisonKind, event.ExistingIssues, event.NewIssues, event.ResolvedIssues, event.MissingItems)
			}
			fmt.Fprintln(out)
		}
	}
	if details.HasCheckpoint {
		fmt.Fprintf(out, "snapshot: %s\n", details.Checkpoint.CurrentSnapshot.ID)
		fmt.Fprintf(out, "fixes-used: %d\n", details.Checkpoint.FixesUsed)
		fmt.Fprintf(out, "action: %s\n", details.Checkpoint.NextAction)
	} else {
		fmt.Fprintln(out, "action: plan")
	}
	if len(details.History) > 0 && details.History[len(details.History)-1].UnfinishedWrite() {
		fmt.Fprintln(out, "continue: explicit continuation required (--continue-partial)")
	}
	return 0
}

func statusState(details engine.RunDetails) string {
	if details.Active {
		return "active"
	}
	return strings.TrimSpace(string(details.Checkpoint.Outcome))
}
