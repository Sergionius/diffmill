package cli

import (
	"context"
	"io"

	"github.com/Sergionius/diffmill/internal/engine"
)

type safeRun struct {
	RunID     string `json:"run_id"`
	State     string `json:"state"`
	CreatedAt string `json:"created_at"`
	Stage     string `json:"stage"`
	Attempt   int    `json:"attempt"`
	Active    bool   `json:"active"`
}

func runStatusJSON(ctx context.Context, o Options, out io.Writer, deps Dependencies) int {
	if deps.History == nil {
		jsonError(out, "history_unavailable", 1)
		return 1
	}
	if !o.RunID.Valid() {
		runs, err := deps.History.ListRuns(ctx)
		if err != nil {
			jsonError(out, "history_unavailable", 1)
			return 1
		}
		data := make([]safeRun, 0, len(runs))
		for _, r := range runs {
			data = append(data, safeRun{safeID(r.RunID), r.State, r.CreatedAt, string(r.Stage), int(r.Attempt), r.Active})
		}
		encodeJSON(out, JSONResponse{OK: true, ExitCode: 0, Data: data})
		return 0
	}
	d, err := deps.History.LoadRunDetails(ctx, o.RunID)
	if err != nil {
		jsonError(out, "run_not_found", 1)
		return 1
	}
	data := statusData(d)
	if len(d.History) > 0 {
		last := d.History[len(d.History)-1]
		if last.Status == engine.InvocationTechnicalError || last.Status == engine.InvocationInterrupted {
			if events, err := deps.History.Events(ctx, o.RunID, &last.Attempt); err == nil {
				if category := latestErrorCategory(d, events); category != "" {
					data["error_category"] = category
				}
			}
		}
	}
	encodeJSON(out, statusResponse(d, data))
	return 0
}

func statusData(d engine.RunDetails) map[string]any {
	data := map[string]any{"checks": d.Checks, "max_fixes": d.Config.MaxFixes, "fixes_used": d.Checkpoint.FixesUsed, "checks_confirmed": len(d.Checkpoint.ConfirmedChecks), "active": d.Active}
	if n := len(d.Checkpoint.Tasks); n > 0 {
		data["task_count"], data["tasks_approved"] = n, d.Checkpoint.TaskIndex
	}
	if d.Publication.Status != "" {
		data["git"] = d.Publication
	}
	if len(d.History) > 0 {
		last := d.History[len(d.History)-1]
		data["stage"], data["attempt"] = last.Kind, last.Attempt
	}
	if n := len(finalFindings(d)); n > 0 {
		data["findings_count"] = n
	}
	return data
}

func statusResponse(d engine.RunDetails, data map[string]any) JSONResponse {
	next := "recover"
	if d.Active {
		next = "wait"
	} else if d.Publication.Failed() {
		next = "inspect_git"
	} else if d.Checkpoint.FinalState != "" {
		next = "none"
	}
	return JSONResponse{OK: true, RunID: safeID(d.RunID), State: statusState(d), NextAction: next, Data: data}
}

type safeEvent struct {
	Attempt       int    `json:"attempt"`
	Stage         string `json:"stage"`
	Status        string `json:"status"`
	ExitCode      *int   `json:"exit_code,omitempty"`
	Comparison    string `json:"comparison,omitempty"`
	Verdict       string `json:"verdict,omitempty"`
	ErrorCategory string `json:"error_category,omitempty"`
}

func runLogsJSON(ctx context.Context, o Options, out io.Writer, deps Dependencies) int {
	if deps.History == nil {
		jsonError(out, "history_unavailable", 1)
		return 1
	}
	if _, err := deps.History.LoadRunDetails(ctx, o.RunID); err != nil {
		jsonError(out, "run_not_found", 1)
		return 1
	}
	var a *engine.LogicalAttempt
	if o.Attempt > 0 {
		v := engine.LogicalAttempt(o.Attempt)
		a = &v
	}
	events, err := deps.History.Events(ctx, o.RunID, a)
	if err != nil {
		jsonError(out, "history_unavailable", 1)
		return 1
	}
	if o.Tail > 0 && len(events) > o.Tail {
		events = events[len(events)-o.Tail:]
	}
	encodeJSON(out, JSONResponse{OK: true, RunID: safeID(o.RunID), ExitCode: 0, Data: safeEvents(events)})
	return 0
}

func safeEvents(events []engine.HistoryEvent) []safeEvent {
	data := make([]safeEvent, 0, len(events))
	for _, e := range events {
		data = append(data, publicEvent(e))
	}
	return data
}

func publicEvent(e engine.HistoryEvent) safeEvent {
	event := safeEvent{Attempt: int(e.Attempt), Stage: string(e.Stage), Status: string(e.Status), Verdict: e.Verdict, ErrorCategory: engine.SafeErrorCategory(e.ErrorCategory), Comparison: e.ComparisonKind}
	if e.Kind == "completed" && e.Status == engine.InvocationConfirmed && (e.Stage == engine.StageCheck || e.Stage == engine.StageBaseline) {
		event.ExitCode = &e.ExitCode
	}
	return event
}
