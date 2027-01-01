package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

func parseObservation(args []string, jsonMode bool) (Options, error) {
	if len(args) < 2 || !engine.RunID(args[1]).Valid() || strings.HasPrefix(args[1], "-") || args[1] == "." || args[1] == ".." {
		return Options{}, fmt.Errorf("expected a run ID")
	}
	o := Options{Command: args[0], RunID: engine.RunID(args[1]), JSON: jsonMode}
	if o.Command == "findings" {
		if jsonMode || len(args) != 2 {
			return Options{}, fmt.Errorf("expected findings RUN_ID (private text only)")
		}
		return o, nil
	}
	var afterSet bool
	for i := 2; i < len(args); i += 2 {
		if !jsonMode || i+1 == len(args) {
			return Options{}, fmt.Errorf("expected watch RUN_ID --json [--after CURSOR] [--timeout DURATION]")
		}
		switch args[i] {
		case "--after":
			n, err := strconv.ParseInt(args[i+1], 10, 64)
			if afterSet || err != nil || n < 0 {
				return Options{}, fmt.Errorf("invalid --after")
			}
			o.After, afterSet = n, true
		case "--timeout":
			d, err := time.ParseDuration(args[i+1])
			if o.Timeout != 0 || err != nil || d <= 0 {
				return Options{}, fmt.Errorf("invalid --timeout")
			}
			o.Timeout = d
		default:
			return Options{}, fmt.Errorf("unknown watch argument")
		}
	}
	if o.Timeout == 0 {
		o.Timeout = 30 * time.Second
	}
	return o, nil
}

// A viewer never owns the worker. Wait only for a new event or loss of the
// worker lock; the final drain must happen after reading the lock state.
type eventCursor interface {
	EventsAfter(context.Context, engine.RunID, int64) ([]engine.HistoryEvent, error)
	WatchReady(context.Context, engine.RunID, int64) (bool, error)
}

type watchEvent struct {
	safeEvent
	ID    int64  `json:"id"`
	Time  string `json:"occurred_at"`
	Check int    `json:"check_index,omitempty"`
}

func runWatch(ctx context.Context, o Options, out io.Writer, deps Dependencies) int {
	source, ok := deps.History.(eventCursor)
	if !ok {
		jsonError(out, "history_unavailable", 1)
		return 1
	}
	deadline := time.Now().Add(o.Timeout)
	for {
		ready, err := source.WatchReady(ctx, o.RunID, o.After)
		if ctx.Err() != nil {
			jsonError(out, "interrupted", 130)
			return 130
		}
		if err != nil {
			jsonError(out, "history_unavailable", 1)
			return 1
		}
		remaining := time.Until(deadline)
		if ready || remaining <= 0 {
			break
		}
		select {
		case <-ctx.Done():
			jsonError(out, "interrupted", 130)
			return 130
		case <-time.After(min(remaining, 500*time.Millisecond)):
		}
	}
	d, err := deps.History.LoadRunDetails(ctx, o.RunID)
	if err != nil {
		jsonError(out, "run_not_found", 1)
		return 1
	}
	events, err := source.EventsAfter(ctx, o.RunID, o.After)
	if err != nil {
		jsonError(out, "history_unavailable", 1)
		return 1
	}
	cursor := o.After
	batch := make([]watchEvent, 0, len(events))
	for _, e := range events {
		batch = append(batch, watchEvent{publicEvent(e), e.ID, e.OccurredAt, e.CheckIndex})
		cursor = e.ID
	}
	data := statusData(d)
	data["events"], data["cursor"] = batch, cursor
	data["heartbeat"] = d.Active && len(events) == 0
	if category := latestErrorCategory(d, events); category != "" {
		data["error_category"] = category
	}
	response := statusResponse(d, data)
	if len(finalFindings(d)) > 0 {
		response.NextAction = "inspect_findings"
	}
	encodeJSON(out, response)
	return 0
}

func finalFindings(d engine.RunDetails) []string {
	cp := d.Checkpoint
	if d.Active || cp.FinalState != domain.Rejected || cp.Verdict != domain.RequestChanges || cp.FixContext == nil {
		return nil
	}
	return cp.FixContext.Findings
}

func runFindings(ctx context.Context, o Options, out, errOut io.Writer, deps Dependencies) int {
	if deps.History != nil {
		d, err := deps.History.LoadRunDetails(ctx, o.RunID)
		if findings := finalFindings(d); err == nil && len(findings) > 0 {
			for i, finding := range findings {
				// Untrusted review text: quote terminal controls and embedded newlines.
				if _, err := fmt.Fprintf(out, "%d. %q\n", i+1, finding); err != nil {
					return 1
				}
			}
			return 0
		}
	}
	fmt.Fprintln(errOut, "no saved final review findings for this run")
	return 1
}
