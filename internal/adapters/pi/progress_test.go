package pi

import (
	"testing"

	"github.com/Sergionius/diffmill/internal/engine"
)

func TestProgressOnlyUsesVisibleToolTurnAndFileMetadata(t *testing.T) {
	var events []engine.Progress
	s := newStream("id", nil)
	s.progress = func(e engine.Progress) { events = append(events, e) }
	for _, line := range []string{
		`{"type":"message_end","message":{"role":"assistant","stopReason":"toolUse","content":[{"type":"thinking","thinking":"PRIVATE"},{"type":"text","text":"Checking tests"}]}}`,
		`{"type":"tool_execution_start","toolName":"edit","args":{"path":"a.go","newText":"PRIVATE"}}`,
		`{"type":"tool_execution_start","toolName":"bash","args":{"command":"go test ./..."}}`,
		`{"type":"tool_execution_start","toolName":"grep","args":{"pattern":"doctor","path":"cmd"}}`,
		`{"type":"message_end","message":{"role":"assistant","stopReason":"stop","content":[{"type":"text","text":"PRIVATE"}]}}`,
	} {
		if err := s.record([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if len(events) != 4 || events[2].Command != "go test ./..." || events[3].Pattern != "doctor" || events[3].Path != "cmd" || events[0].Message != "Checking tests" || events[1].Tool != "edit" || events[1].Path != "a.go" || events[2].Tool != "bash" || events[2].Path != "" {
		t.Fatalf("events=%+v", events)
	}
}
