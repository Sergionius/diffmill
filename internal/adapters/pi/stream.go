package pi

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Sergionius/diffmill/internal/adapters/process"
)

type stream struct {
	requestID string
	final     string
	settled   bool
	accepted  bool
	terminal  error
	activity  chan<- process.ActivityEvent
}

func newStream(requestID string, activity chan<- process.ActivityEvent) *stream {
	return &stream{requestID: requestID, activity: activity}
}

func (s *stream) record(line []byte) error {
	if len(strings.TrimSpace(string(line))) == 0 {
		return nil
	}
	var event map[string]any
	if err := json.Unmarshal(line, &event); err != nil {
		return fmt.Errorf("decode Pi JSONL event: %w", err)
	}
	typ, _ := event["type"].(string)
	switch typ {
	case "response":
		id, _ := event["id"].(string)
		if id != s.requestID {
			return fmt.Errorf("Pi response id mismatch: got %q", id)
		}
		command, _ := event["command"].(string)
		if command != "prompt" {
			return fmt.Errorf("unexpected Pi response command %q", command)
		}
		success, ok := event["success"].(bool)
		if !ok || !success {
			return fmt.Errorf("Pi prompt was not accepted")
		}
		s.accepted = true
	case "tool_execution_start":
		s.send(process.ActivityEvent{Kind: process.ActivityToolStarted, ToolID: stringField(event, "toolCallId")})
	case "tool_execution_update":
		s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "tool_execution_end":
		s.send(process.ActivityEvent{Kind: process.ActivityToolFinished, ToolID: stringField(event, "toolCallId")})
	case "agent_start", "turn_start", "message_start":
		s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "message_end", "turn_end":
		if text := messageText(event["message"]); text != "" {
			s.final = text
		}
		s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "agent_settled":
		s.settled = true
		s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "agent_error", "terminal_error", "fatal_error":
		s.terminal = errors.New("Pi reported a terminal error")
	case "error":
		if terminalError(event) {
			s.terminal = errors.New("Pi reported a terminal error")
		}
	case "auto_retry_start":
		s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "auto_retry_end":
		// A failed/exhausted retry sequence is terminal; a successful retry
		// remains recoverable until a settled final response arrives.
		if exhausted, _ := event["exhausted"].(bool); exhausted {
			s.terminal = errors.New("Pi exhausted internal retries")
		} else if success, ok := event["success"].(bool); ok && !success {
			s.terminal = errors.New("Pi exhausted internal retries")
		}
		s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	}
	return nil
}

func (s *stream) send(event process.ActivityEvent) {
	if s.activity == nil {
		return
	}
	select {
	case s.activity <- event:
	default:
	}
}

func (s *stream) validate() error {
	if s.terminal != nil {
		return s.terminal
	}
	if !s.accepted {
		return errors.New("Pi prompt acceptance response is missing")
	}
	if !s.settled {
		return errors.New("Pi agent_settled event is missing")
	}
	if strings.TrimSpace(s.final) == "" {
		return errors.New("Pi final response is missing")
	}
	return nil
}

func stringField(event map[string]any, name string) string {
	value, _ := event[name].(string)
	return value
}

func terminalError(event map[string]any) bool {
	for _, key := range []string{"terminal", "fatal", "isError"} {
		if value, ok := event[key].(bool); ok && value {
			return true
		}
	}
	return false
}

func messageText(value any) string {
	message, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	content, ok := message["content"]
	if !ok {
		return ""
	}
	if text, ok := content.(string); ok {
		return text
	}
	parts, ok := content.([]any)
	if !ok {
		return ""
	}
	var result strings.Builder
	for _, part := range parts {
		item, ok := part.(map[string]any)
		if !ok {
			continue
		}
		if typ, _ := item["type"].(string); typ == "text" {
			if text, ok := item["text"].(string); ok {
				result.WriteString(text)
			}
		}
	}
	return result.String()
}
