package pi

import (
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/adapters/process"
	"github.com/Sergionius/diffmill/internal/engine"
)

func TestAssistantModelIdentity(t *testing.T) {
	for _, tc := range []struct {
		message  string
		mismatch bool
	}{
		{`"provider":"p","model":"m"`, false},
		{`"model":"p/m"`, false},
		{`"provider":"other","model":"m"`, true},
		{`"provider":"p","model":"other"`, true},
	} {
		s := newStreamWithModel("id", "p/m", nil)
		err := s.record([]byte(`{"type":"message_end","message":{"role":"assistant","stopReason":"stop",` + tc.message + `}}`))
		if (tc.mismatch && err != engine.ErrModelMismatch) || (!tc.mismatch && err != nil) {
			t.Errorf("%s: %v", tc.message, err)
		}
	}
}

func TestStreamRequiresAcceptedSettledFinal(t *testing.T) {
	s := newStream("abc", nil)
	for _, line := range strings.Split(`{"type":"response","id":"abc","command":"prompt","success":true}
{"type":"message_end","message":{"role":"assistant","stopReason":"stop","content":[{"type":"text","text":"final"}]}}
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

func TestStreamRejectsIntermediateTextAndAcceptsRetryFinal(t *testing.T) {
	s := newStream("abc", nil)
	for _, line := range []string{
		`{"type":"response","id":"abc","command":"prompt","success":true}`,
		`{"type":"message_end","message":{"role":"user","content":"not final"}}`,
		`{"type":"turn_end","message":{"role":"assistant","content":"also not final"}}`,
		`{"type":"agent_error"}`,
		`{"type":"auto_retry_start"}`,
		`{"type":"auto_retry_end","success":true}`,
		`{"type":"message_end","message":{"role":"assistant","stopReason":"stop","content":"final"}}`,
		`{"type":"agent_settled"}`,
	} {
		if err := s.record([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.validate(); err != nil || s.final != "final" {
		t.Fatalf("validate=%v final=%q", err, s.final)
	}
}

func TestFailedAssistantCannotApprove(t *testing.T) {
	for _, reason := range []string{"error", "aborted", "length", "toolUse", ""} {
		s := newStream("id", nil)
		s.accepted, s.final = true, "previous"
		err := s.record([]byte(`{"type":"message_end","message":{"role":"assistant","stopReason":"` + reason + `","content":"approve"}}`))
		s.settled = true
		if err == nil && s.validate() == nil {
			t.Fatalf("accepted stopReason=%q", reason)
		}
	}
}

func TestStreamReportsActivityOverflow(t *testing.T) {
	activity := make(chan process.ActivityEvent, 1)
	s := newStream("abc", activity)
	_ = s.record([]byte(`{"type":"agent_start"}`))
	if err := s.record([]byte(`{"type":"agent_start"}`)); err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Fatalf("overflow error=%v", err)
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
