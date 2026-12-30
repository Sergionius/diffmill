package cli

import (
	"context"
	"github.com/Sergionius/diffmill/internal/engine"
	"strings"
	"testing"
)

func TestLogsFiltersAttemptAndDoesNotExposePrivateFields(t *testing.T) {
	h := fakeHistory{details: engine.RunDetails{RunID: "run-1"}, events: []engine.HistoryEvent{{Attempt: 2, InvocationID: "inv-2", Stage: engine.StageCheck, Status: engine.InvocationConfirmed, OccurredAt: "now", CheckIndex: 1, ExitCode: 1, Message: "secret command"}}}
	var out strings.Builder
	if code := runLogs(context.Background(), Options{RunID: "run-1", Attempt: 2}, &out, Dependencies{History: h}); code != 0 || !strings.Contains(out.String(), "attempt: 2") || strings.Contains(out.String(), "secret command") {
		t.Fatalf("code=%d output=%q", code, out.String())
	}
}
