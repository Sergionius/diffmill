package cli

import (
	"context"
	"fmt"
	"io"
	"time"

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
	fmt.Fprintf(out, "state: %s\n", statusState(details))
	fmt.Fprint(out, publicationText(details.Publication))
	if n := len(finalFindings(details)); n > 0 {
		fmt.Fprintf(out, "findings: %d (private: diffmill findings %s)\n", n, details.RunID)
	}
	for _, entry := range details.History {
		fmt.Fprintf(out, "stage: %s attempt=%d status=%s outcome=%s\n", entry.Kind, entry.Attempt, entry.Status, entry.Outcome)
	}
	if events, err := deps.History.Events(ctx, options.RunID, nil); err == nil {
		if category := latestErrorCategory(details, events); category != "" {
			fmt.Fprintln(out, "error_category:", category)
		}
		for _, event := range events {
			if event.Stage != engine.StageCheck && event.Stage != engine.StageBaseline || event.Kind != "completed" || event.Status != engine.InvocationConfirmed {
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
		if n := len(details.Checkpoint.Tasks); n > 0 {
			fmt.Fprintf(out, "tasks-approved: %d/%d\n", details.Checkpoint.TaskIndex, n)
		}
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

// A successful resume must not inherit the previous invocation's failure.
func latestErrorCategory(d engine.RunDetails, events []engine.HistoryEvent) string {
	if len(d.History) == 0 || len(events) == 0 {
		return ""
	}
	last, event := d.History[len(d.History)-1], events[len(events)-1]
	if last.InvocationID != event.InvocationID || last.Status != event.Status ||
		(last.Status != engine.InvocationTechnicalError && last.Status != engine.InvocationInterrupted) {
		return ""
	}
	return engine.SafeErrorCategory(event.ErrorCategory)
}

func runStatusWait(ctx context.Context, options Options, out io.Writer, deps Dependencies) int {
	if !options.RunID.Valid() {
		if options.JSON {
			jsonError(out, "invalid_run_id", 2)
		}
		return 2
	}
	if deps.History == nil {
		if options.JSON {
			jsonError(out, "history_unavailable", 1)
		}
		return 1
	}
	waitCtx := ctx
	cancel := func() {}
	if options.Timeout > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, options.Timeout)
		defer cancel()
	}
	for {
		d, err := deps.History.LoadRunDetails(waitCtx, options.RunID)
		if err != nil {
			if waitCtx.Err() != nil {
				if options.JSON {
					jsonError(out, "timeout", 1)
				} else {
					fmt.Fprintln(out, "state: failed\nreason: timeout")
				}
				return 1
			}
			if options.JSON {
				jsonError(out, "run_not_found", 1)
			}
			return 1
		}
		if !d.Active {
			if options.JSON {
				return runStatusJSON(ctx, options, out, deps)
			}
			return runStatus(ctx, options, out, deps)
		}
		t := time.NewTimer(100 * time.Millisecond)
		select {
		case <-waitCtx.Done():
			t.Stop()
			if options.JSON {
				jsonError(out, "timeout", 1)
			} else {
				fmt.Fprintln(out, "state: failed\nreason: timeout")
			}
			return 1
		case <-t.C:
		}
	}
}

func runStop(ctx context.Context, options Options, out io.Writer, deps Dependencies) int {
	// The production composition root supplies the local control operation. A
	// generic dependency set cannot safely infer a worker identity or signal a PID.
	if options.JSON {
		jsonError(out, "stop_unavailable", 1)
	} else {
		fmt.Fprintln(out, "state: failed\nreason: stop unavailable")
	}
	return 1
}

func statusState(details engine.RunDetails) string {
	if details.Active {
		return "active"
	}
	if details.Checkpoint.FinalState != "" {
		return string(details.Checkpoint.FinalState)
	}
	if len(details.History) == 0 {
		return "unknown"
	}
	last := details.History[len(details.History)-1]
	if last.Status == engine.InvocationStarted {
		return "interrupted"
	}
	return string(last.Outcome)
}
