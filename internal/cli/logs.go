package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/Sergionius/diffmill/internal/engine"
)

func runLogs(ctx context.Context, options Options, out io.Writer, deps Dependencies) int {
	if deps.History == nil {
		fmt.Fprintln(out, "state: failed\nreason: history unavailable")
		return 1
	}
	var attempt *engine.LogicalAttempt
	if options.Attempt > 0 {
		value := engine.LogicalAttempt(options.Attempt)
		attempt = &value
	}
	var current engine.LogicalAttempt
	var lastID int64
	lastApproved := -1
	for first := true; ; first = false {
		// Check ownership before reading events so a just-finished run gets one final drain.
		d, err := deps.History.LoadRunDetails(ctx, options.RunID)
		var events []engine.HistoryEvent
		if err == nil {
			events, err = deps.History.Events(ctx, options.RunID, attempt)
		}
		if ctx.Err() != nil {
			return 130
		}
		if err != nil {
			fmt.Fprintln(out, "state: failed\nreason: unable to read logs")
			return 1
		}
		if first && options.Tail > 0 && len(events) > options.Tail {
			events = events[len(events)-options.Tail:]
		}
		for _, event := range events {
			if !first && event.ID <= lastID {
				continue
			}
			lastID = event.ID
			if options.Follow {
				if event.Status == engine.InvocationFinal {
					continue
				} // rendered as the final state below
				stamp, _ := time.Parse(time.RFC3339Nano, event.OccurredAt)
				fmt.Fprintf(out, "%s  %s  attempt %d  %s", stamp.Local().Format("15:04:05"), stageName(event.Stage), event.Attempt, event.Status)
			} else {
				if event.Attempt != current {
					fmt.Fprintf(out, "attempt: %d\n", event.Attempt)
					current = event.Attempt
				}
				fmt.Fprintf(out, "%s invocation=%s stage=%s status=%s", event.OccurredAt, event.InvocationID, event.Stage, event.Status)
			}
			if event.CheckIndex > 0 {
				fmt.Fprintf(out, " check=%d", event.CheckIndex)
			}
			if event.ExitCode != 0 {
				fmt.Fprintf(out, " exit=%d", event.ExitCode)
			}
			if event.Verdict != "" {
				fmt.Fprintf(out, " verdict=%s", event.Verdict)
			}
			if category := engine.SafeErrorCategory(event.ErrorCategory); category != "" {
				fmt.Fprintf(out, " error=%s", category)
			}
			if event.Mode != "" {
				fmt.Fprintf(out, " mode=%s", event.Mode)
			}
			if event.ComparisonKind != "" {
				fmt.Fprintf(out, " result=%s", event.ComparisonKind)
				fmt.Fprintf(out, " existing=%d new=%d resolved=%d missing=%d", event.ExistingIssues, event.NewIssues, event.ResolvedIssues, event.MissingItems)
			}
			fmt.Fprintln(out)
		}
		if options.Command == "watch" && len(d.Checkpoint.Tasks) > 0 && lastApproved != d.Checkpoint.TaskIndex {
			lastApproved = d.Checkpoint.TaskIndex
			fmt.Fprintf(out, "tasks approved: %d/%d\n", lastApproved, len(d.Checkpoint.Tasks))
		}
		if !options.Follow || !d.Active {
			if len(events) == 0 && options.Attempt > 0 {
				fmt.Fprintln(out, "state: failed\nreason: attempt not found")
				return 1
			}
			if options.Follow {
				fmt.Fprintln(out, "state:", statusState(d))
				fmt.Fprint(out, publicationText(d.Publication))
				if n := len(finalFindings(d)); n > 0 {
					fmt.Fprintf(out, "findings: %d (private: diffmill findings %s)\n", n, d.RunID)
				}
			} else if len(events) == 0 {
				fmt.Fprintln(out, "no events found")
			}
			return 0
		}
		select {
		case <-ctx.Done():
			return 130
		case <-time.After(500 * time.Millisecond):
		}
	}
}
