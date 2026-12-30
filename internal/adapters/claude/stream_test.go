package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/adapters/process"
)

func TestStreamReadsOnlySuccessfulResult(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "stream-success.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	s := newStream(nil)
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if err := s.record([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.validate(); err != nil || s.final != "Review complete" {
		t.Fatalf("validate=%v final=%q", err, s.final)
	}
}

func TestStreamRejectsMissingAndAmbiguousResult(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "synthetic-invalid", "missing-result.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	s := newStream(nil)
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if err := s.record([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.validate(); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("validate=%v, want empty result", err)
	}
	s = newStream(nil)
	if err := s.record([]byte(`{"type":"result","subtype":"success","is_error":false,"result":"one"}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.record([]byte(`{"type":"result","subtype":"success","is_error":false,"result":"two"}`)); err == nil {
		t.Fatal("expected ambiguous result")
	}
}

func TestStreamReportsToolsAndRecoveredError(t *testing.T) {
	activity := make(chan process.ActivityEvent, 8)
	s := newStream(activity)
	for _, line := range []string{
		`{"type":"error","recoverable":true}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"tool-1"}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tool-1"}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"result":"done"}`,
	} {
		if err := s.record([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.validate(); err != nil {
		t.Fatal(err)
	}
	var kinds []process.ActivityKind
	for len(activity) > 0 {
		kinds = append(kinds, (<-activity).Kind)
	}
	if len(kinds) < 3 || kinds[0] != process.ActivityProgress || kinds[1] != process.ActivityToolStarted || kinds[2] != process.ActivityToolFinished {
		t.Fatalf("activity=%v", kinds)
	}
}

func TestStreamReportsActivityOverflow(t *testing.T) {
	activity := make(chan process.ActivityEvent, 1)
	s := newStream(activity)
	_ = s.record([]byte(`{"type":"system"}`))
	if err := s.record([]byte(`{"type":"system"}`)); err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Fatalf("overflow error=%v", err)
	}
}

func TestStreamRejectsTerminalResultAtExitZero(t *testing.T) {
	s := newStream(nil)
	if err := s.record([]byte(`{"type":"result","subtype":"error","is_error":true,"result":"permission denied"}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.validate(); err == nil {
		t.Fatal("expected terminal result error")
	}
}
