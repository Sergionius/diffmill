package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

type watchHistory struct {
	fakeHistory
	after    int64
	deadline time.Time
}

func (h *watchHistory) EventsAfter(_ context.Context, _ engine.RunID, after int64) ([]engine.HistoryEvent, error) {
	h.after = after
	return h.events, nil
}
func (h *watchHistory) WatchReady(context.Context, engine.RunID, int64) (bool, error) {
	return time.Now().After(h.deadline), nil
}

func rejectedRun() engine.RunDetails {
	return engine.RunDetails{RunID: "run-1", Checkpoint: engine.Checkpoint{FinalState: domain.Rejected, Verdict: domain.RequestChanges, FixContext: &engine.PersistedFixContext{Findings: []string{"PRIVATE\nfinding", "close \x1b[31mred"}}}}
}

func TestWatchCursor(t *testing.T) {
	h := &watchHistory{fakeHistory: fakeHistory{
		details: rejectedRun(),
		events:  []engine.HistoryEvent{{ID: 7, Kind: "completed", Stage: engine.StageReview, Status: engine.InvocationFinal, Outcome: engine.OutcomeFinal, Verdict: "request-changes", Message: "PRIVATE"}},
	}, deadline: time.Now().Add(20 * time.Millisecond)}
	var out bytes.Buffer
	code := Run(t.Context(), []string{"watch", "run-1", "--json", "--after", "5", "--timeout", "2s"}, ".", "dev", &out, &out, Dependencies{History: h})
	if h.after != 5 || code != 0 {
		t.Fatal(code, h.after)
	}
	var response struct {
		NextAction string `json:"next_action"`
		Data       struct {
			Cursor    int64        `json:"cursor"`
			Events    []watchEvent `json:"events"`
			Findings  int          `json:"findings_count"`
			Heartbeat bool         `json:"heartbeat"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out.Bytes(), &response); err != nil || response.NextAction != "inspect_findings" || response.Data.Cursor != 7 || response.Data.Findings != 2 || response.Data.Heartbeat || len(response.Data.Events) != 1 || response.Data.Events[0].ID != 7 || strings.Contains(out.String(), "PRIVATE") {
		t.Fatal(err, out.String())
	}
	// Nothing new and the worker still holds the lock: a heartbeat, not an error.
	h = &watchHistory{fakeHistory: fakeHistory{details: engine.RunDetails{RunID: "run-1", Active: true}}, deadline: time.Now().Add(20 * time.Millisecond)}
	out.Reset()
	code = Run(t.Context(), []string{"watch", "run-1", "--json", "--after", "7", "--timeout", "2s"}, ".", "dev", &out, &out, Dependencies{History: h})
	if err := json.Unmarshal(out.Bytes(), &response); err != nil || code != 0 || !response.Data.Heartbeat || response.Data.Cursor != 7 || len(response.Data.Events) != 0 || response.NextAction != "wait" {
		t.Fatal(code, err, out.String())
	}
	for _, args := range [][]string{{"watch"}, {"watch", "run-1", "--after", "1"}, {"watch", "run-1", "--json", "--after"}, {"watch", "run-1", "--json", "--timeout", "0s"}, {"watch", "run-1", "--json", "--after", "-1"}, {"watch", "run-1", "--json", "--after", "1", "--after", "2"}, {"findings", "run-1", "--json"}} {
		if _, err := ParseOptions(args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	if _, err := ParseOptions([]string{"watch", "run-1", "--json", "--timeout", "45s", "--after", "9"}); err != nil {
		t.Fatal(err)
	}
}

func TestFindingsArePrivateTextOnly(t *testing.T) {
	h := &watchHistory{fakeHistory: fakeHistory{details: rejectedRun()}}
	var out, errOut bytes.Buffer
	// Untrusted review text: terminal controls and embedded newlines are quoted.
	if code := Run(t.Context(), []string{"findings", "run-1"}, ".", "dev", &out, &errOut, Dependencies{History: h}); code != 0 || out.String() != "1. \"PRIVATE\\nfinding\"\n2. \"close \\x1b[31mred\"\n" {
		t.Fatal(code, out.String())
	}
	// No findings without a terminal reviewer rejection.
	h.details.Checkpoint.FixContext = nil
	out.Reset()
	if code := Run(t.Context(), []string{"findings", "run-1"}, ".", "dev", &out, &errOut, Dependencies{History: h}); code != 1 || out.String() != "" {
		t.Fatal(code, out.String())
	}
	// An active run never exposes findings.
	h.details = rejectedRun()
	h.details.Active = true
	out.Reset()
	if code := Run(t.Context(), []string{"findings", "run-1"}, ".", "dev", &out, &errOut, Dependencies{History: h}); code != 1 || out.String() != "" {
		t.Fatal("active run exposed findings", code, out.String())
	}
}
