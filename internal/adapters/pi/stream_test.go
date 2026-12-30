package pi

import (
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/adapters/process"
)

func TestStreamRequiresAcceptedSettledFinal(t *testing.T) {
	s := newStream("abc", nil)
	for _, line := range strings.Split(`{"type":"response","id":"abc","command":"prompt","success":true}
{"type":"message_end","message":{"content":[{"type":"text","text":"final"}]}}
{"type":"agent_settled"}`, "\n") {
		if line != "" {
			if err := s.record([]byte(line)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.validate(); err != nil || s.final != "final" {
		t.Fatalf("validate=%v final=%q", err, s.final)
	}
}

func TestStreamRejectsMissingFinalAndTerminalError(t *testing.T) {
	s := newStream("abc", nil)
	_ = s.record([]byte(`{"type":"response","id":"abc","command":"prompt","success":true}`))
	_ = s.record([]byte(`{"type":"agent_settled"}`))
	if err := s.validate(); err == nil {
		t.Fatal("expected missing final error")
	}
	s = newStream("abc", nil)
	_ = s.record([]byte(`{"type":"agent_error"}`))
	if err := s.validate(); err == nil {
		t.Fatal("expected terminal error")
	}
}

func TestStreamReportsToolLifecycle(t *testing.T) {
	activity := make(chan process.ActivityEvent, 3)
	s := newStream("abc", activity)
	_ = s.record([]byte(`{"type":"tool_execution_start","toolCallId":"one"}`))
	_ = s.record([]byte(`{"type":"tool_execution_update","toolCallId":"one"}`))
	_ = s.record([]byte(`{"type":"tool_execution_end","toolCallId":"one"}`))
	if got := len(activity); got != 3 {
		t.Fatalf("activity events=%d, want 3", got)
	}
}
