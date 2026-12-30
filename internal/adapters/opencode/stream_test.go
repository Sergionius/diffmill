package opencode

import (
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/adapters/process"
)

func TestStreamSuccessAndToolLifecycle(t *testing.T) {
	activity := make(chan process.ActivityEvent, 8)
	s := newStream(activity)
	for _, line := range []string{
		`{"type":"step_start","part":{"type":"step-start"}}`,
		`{"type":"tool_use","part":{"type":"tool","callID":"c","state":{"status":"running"}}}`,
		`{"type":"tool_use","part":{"type":"tool","callID":"c","state":{"status":"completed"}}}`,
		`{"type":"text","part":{"type":"text","text":"final"}}`,
		`{"type":"step_finish","part":{"type":"step-finish","reason":"stop"}}`,
	} {
		if err := s.record([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.validate(); err != nil || s.final.String() != "final" {
		t.Fatalf("final=%q err=%v", s.final.String(), err)
	}
	var got []process.ActivityKind
	for len(activity) != 0 {
		got = append(got, (<-activity).Kind)
	}
	if len(got) != 5 || got[1] != process.ActivityToolStarted || got[2] != process.ActivityToolFinished {
		t.Fatalf("activity=%v", got)
	}
}

func TestToolTurnIsNotTheFinalAnswer(t *testing.T) {
	s := newStream(nil)
	for _, line := range []string{
		`{"type":"text","part":{"text":"checking"}}`,
		`{"type":"step_finish","part":{"reason":"tool-calls"}}`,
		`{"type":"step_start"}`,
		`{"type":"text","part":{"text":"answer"}}`,
		`{"type":"step_finish","part":{"reason":"stop"}}`,
	} {
		if err := s.record([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.validate(); err != nil || s.final.String() != "answer" {
		t.Fatalf("final=%q err=%v", s.final.String(), err)
	}
}

func TestStreamFailsClosed(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		want  string
	}{
		{"missing final", []string{`{"type":"text","part":{"type":"text","text":"final"}}`}, "step_finish"},
		{"nonstop final", []string{`{"type":"text","part":{"type":"text","text":"final"}}`, `{"type":"step_finish","part":{"type":"step-finish","reason":"length"}}`}, "length"},
		{"terminal wins", []string{`{"type":"error"}`, `{"type":"step_finish","part":{"type":"step-finish","reason":"stop"}}`}, "terminal error"},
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

func TestStreamDoesNotInventToolLifecycle(t *testing.T) {
	activity := make(chan process.ActivityEvent, 1)
	s := newStream(activity)
	if err := s.record([]byte(`{"type":"tool_use","part":{"type":"tool","callID":"x","state":{"status":"completed"}}}`)); err != nil {
		t.Fatal(err)
	}
	if event := <-activity; event.Kind != process.ActivityProgress {
		t.Fatalf("event=%v", event)
	}
}

func TestStreamOverflowFailsClosed(t *testing.T) {
	activity := make(chan process.ActivityEvent, 1)
	s := newStream(activity)
	if err := s.record([]byte(`{"type":"step_start"}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.record([]byte(`{"type":"text","part":{"type":"text","text":"x"}}`)); err == nil {
		t.Fatal("expected activity overflow")
	}
}
