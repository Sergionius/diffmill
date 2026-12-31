package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/Sergionius/diffmill/internal/engine"
)

func runLogs(ctx context.Context, options Options, out io.Writer, deps Dependencies) int {
	if deps.History == nil {
		fmt.Fprintln(out, "state: failed\nreason: history unavailable")
		return 1
	}
	if _, err := deps.History.LoadRunDetails(ctx, options.RunID); err != nil {
		fmt.Fprintln(out, "state: failed\nreason: unable to read logs")
		return 1
	}
	var attempt *engine.LogicalAttempt
	if options.Attempt > 0 {
		value := engine.LogicalAttempt(options.Attempt)
		attempt = &value
	}
	events, err := deps.History.Events(ctx, options.RunID, attempt)
	if err != nil {
		fmt.Fprintln(out, "state: failed\nreason: unable to read logs")
		return 1
	}
	if options.Tail > 0 && len(events) > options.Tail {
		events = events[len(events)-options.Tail:]
	}
	if len(events) == 0 {
		if options.Attempt > 0 {
			fmt.Fprintln(out, "state: failed\nreason: attempt not found")
			return 1
		}
		fmt.Fprintln(out, "no events found")
		return 0
	}
	current := engine.LogicalAttempt(0)
	for _, event := range events {
		if event.Attempt != current {
			fmt.Fprintf(out, "attempt: %d\n", event.Attempt)
			current = event.Attempt
		}
		fmt.Fprintf(out, "%s invocation=%s stage=%s status=%s", event.OccurredAt, event.InvocationID, event.Stage, event.Status)
		if event.CheckIndex > 0 {
			fmt.Fprintf(out, " check=%d", event.CheckIndex)
		}
		if event.ExitCode != 0 {
			fmt.Fprintf(out, " exit=%d", event.ExitCode)
		}
		if event.Verdict != "" {
			fmt.Fprintf(out, " verdict=%s", event.Verdict)
		}
		if event.ErrorCategory != "" {
			fmt.Fprintf(out, " error=%s", event.ErrorCategory)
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
	return 0
}
