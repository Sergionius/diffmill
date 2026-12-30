package codex

import (
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/adapters/process"
)

func TestStreamSuccessAndToolLifecycle(t *testing.T) {
	activity := make(chan process.ActivityEvent, 8)
	s := newStream(activity)
	for _, line := range []string{
		`{"type":"thread.started","thread_id":"t"}`,
		`{"type":"turn.started"}`,
		`{"type":"item.started","item":{"id":"c","type":"command_execution"}}`,
		`{"type":"item.completed","item":{"id":"c","type":"command_execution"}}`,
		`{"type":"item.completed","item":{"id":"m","type":"agent_message","text":"final"}}`,
		`{"type":"turn.completed"}`,
	} {
		if err := s.record([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.validate(); err != nil || s.final != "final" {
		t.Fatalf("final=%q err=%v", s.final, err)
	}
	var got []process.ActivityKind
	for len(activity) != 0 {
		got = append(got, (<-activity).Kind)
	}
	if len(got) != 6 || got[2] != process.ActivityToolStarted || got[3] != process.ActivityToolFinished {
		t.Fatalf("activity=%v", got)
	}
}

func TestStreamFailsClosed(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		want  string
	}{
		{"missing turn", []string{`{"type":"item.completed","item":{"type":"agent_message","text":"final"}}`}, "turn.completed"},
		{"terminal wins", []string{`{"type":"error","message":"nope"}`, `{"type":"turn.completed"}`, `{"type":"item.completed","item":{"type":"agent_message","text":"final"}}`}, "terminal error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newStream(nil)
			for _, line := range tc.lines {
				if err := s.record([]byte(line)); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestStreamDoesNotInventToolCompletion(t *testing.T) {
	activity := make(chan process.ActivityEvent, 1)
	s := newStream(activity)
	if err := s.record([]byte(`{"type":"item.completed","item":{"id":"x","type":"command_execution"}}`)); err != nil {
		t.Fatal(err)
	}
	if event := <-activity; event.Kind != process.ActivityProgress {
		t.Fatalf("event=%v", event)
	}
}
