package omp

import (
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/adapters/process"
)

func TestStreamSuccessAndToolLifecycle(t *testing.T) {
	s := newStream(make(chan process.ActivityEvent, 8))
	if err := s.record([]byte(`{"type":"message_end","message":{"role":"assistant","stopReason":"toolUse","content":[{"type":"text","text":"intermediate"}]}}`)); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(mustFixture(t))), "\n") {
		if err := s.record([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.validate(); err != nil {
		t.Fatal(err)
	}
	if s.final.String() != `{"plan":"final","outputs":[{"path":"result.txt","kind":"tracked"}]}` {
		t.Fatalf("final=%q", s.final.String())
	}
}

func TestStreamRejectsIntermediateAndTerminalErrors(t *testing.T) {
	s := newStream(nil)
	if err := s.record([]byte(`{"type":"message_end","message":{"role":"user","content":[{"type":"text","text":"not final"}]}}`)); err != nil {
		t.Fatal(err)
	}
	if s.assistant {
		t.Fatal("user message became assistant final")
	}
	if err := s.record([]byte(`{"type":"prompt_result","status":"error","error":{"message":"denied"}}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.validate(); err == nil || !strings.Contains(err.Error(), "prompt ended") {
		t.Fatalf("error=%v", err)
	}
}

func TestStreamRejectsMissingTerminalAndOverflow(t *testing.T) {
	s := newStream(make(chan process.ActivityEvent))
	if err := s.record([]byte(`{"type":"ready"}`)); err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Fatalf("overflow error=%v", err)
	}
	missing := newStream(nil)
	if err := missing.record([]byte(`{"type":"prompt_result","status":"completed"}`)); err != nil {
		t.Fatal(err)
	}
	if err := missing.validate(); err == nil || !strings.Contains(err.Error(), "agent_end") {
		t.Fatalf("missing terminal error=%v", err)
	}
}

func mustFixture(t *testing.T) []byte {
	t.Helper()
	return []byte(`{"type":"ready"}
{"type":"tool_execution_start","toolCallId":"tool-1"}
{"type":"tool_execution_end","toolCallId":"tool-1"}
{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"{\"plan\":\"final\",\"outputs\":[{\"path\":\"result.txt\",\"kind\":\"tracked\"}]}"}],"stopReason":"stop"}}
{"type":"agent_end","yielded":true,"isTerminal":true}
{"type":"prompt_result","status":"completed"}`)
}
