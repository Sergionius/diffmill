package pi

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Sergionius/diffmill/internal/adapters/process"
	"github.com/Sergionius/diffmill/internal/engine"
)

type stream struct {
	requestID     string
	expectedModel string
	final         string
	settled       bool
	accepted      bool
	terminal      error
	retrying      bool
	activity      chan<- process.ActivityEvent
	progress      func(engine.Progress)
}

func newStream(requestID string, activity chan<- process.ActivityEvent) *stream {
	return newStreamWithModel(requestID, "", activity)
}

func newStreamWithModel(requestID, expectedModel string, activity chan<- process.ActivityEvent) *stream {
	return &stream{requestID: requestID, expectedModel: expectedModel, activity: activity}
}

func (s *stream) record(line []byte) error {
	if len(strings.TrimSpace(string(line))) == 0 {
		return nil
	}
	var event map[string]any
	if err := json.Unmarshal(line, &event); err != nil {
		return fmt.Errorf("decode Pi JSONL event: %w", err)
	}
	if err := checkModel(event, s.expectedModel); err != nil {
		return err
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
			return errors.New("Pi prompt was not accepted")
		}
		s.accepted = true
	case "tool_execution_start":
		if s.progress != nil {
			args, _ := event["args"].(map[string]any)
			s.progress(engine.Progress{
				Tool: stringField(event, "toolName"), Path: stringField(args, "path"),
				Command: stringField(args, "command"), Pattern: stringField(args, "pattern"),
			})
		}
		return s.send(process.ActivityEvent{Kind: process.ActivityToolStarted, ToolID: stringField(event, "toolCallId")})
	case "tool_execution_update":
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "tool_execution_end":
		return s.send(process.ActivityEvent{Kind: process.ActivityToolFinished, ToolID: stringField(event, "toolCallId")})
	case "agent_start", "turn_start", "message_start":
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "message_end":
		message, _ := event["message"].(map[string]any)
		if role, _ := message["role"].(string); role == "assistant" {
			if s.settled {
				return errors.New("Pi assistant message after settlement")
			}
			s.final = ""
			switch message["stopReason"] {
			case "stop", "completed":
				s.final = messageText(message)
			case "toolUse":
				// Only visible text blocks, never thinking or tool payloads.
				if s.progress != nil {
					if text := messageText(message); text != "" {
						s.progress(engine.Progress{Message: text})
					}
				}
			case "error":
				s.terminal = errors.New("Pi assistant failed")
			default:
				return errors.New("Pi assistant did not complete successfully")
			}
		}
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "turn_end":
		// turn_end is lifecycle bookkeeping and is never the role result.
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "agent_settled":
		s.settled = true
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "agent_error", "terminal_error", "fatal_error":
		s.terminal = providerError(event, "Pi reported a terminal error")
	case "error":
		if terminalError(event) {
			s.terminal = providerError(event, "Pi reported a terminal error")
		}
	case "auto_retry_start":
		s.final = ""
		s.retrying = true
		s.terminal = nil
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "auto_retry_end":
		if exhausted, _ := event["exhausted"].(bool); exhausted {
			s.terminal = errors.New("Pi exhausted internal retries")
		} else if success, ok := event["success"].(bool); !ok || !success {
			s.terminal = errors.New("Pi exhausted internal retries")
		} else if s.retrying {
			s.terminal = nil
		}
		s.retrying = false
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	}
	return nil
}

func (s *stream) send(event process.ActivityEvent) error {
	if s.activity == nil {
		return nil
	}
	select {
	case s.activity <- event:
		return nil
	default:
		return errors.New("Pi activity event queue overflow")
	}
}

func (s *stream) validate() error {
	if s.terminal != nil {
		return s.terminal
	}
	if !s.accepted {
		return errors.New("Pi prompt acceptance response is missing")
	}
	if s.retrying {
		return errors.New("Pi retry did not complete")
	}
	if !s.settled {
		return errors.New("Pi agent_settled event is missing")
	}
	if strings.TrimSpace(s.final) == "" {
		return errors.New("Pi final response is missing")
	}
	return nil
}

func checkModel(event map[string]any, expected string) error {
	if expected == "" {
		return nil
	}
	provider, id, _ := strings.Cut(expected, "/")
	matches := func(fields map[string]any) bool {
		if p := stringField(fields, "provider"); p != "" && p != provider {
			return false
		}
		model, present := fields["model"]
		return !present || model == expected || model == id
	}
	if _, present := event["model"]; present && !matches(event) {
		return engine.ErrModelMismatch
	}
	message, _ := event["message"].(map[string]any)
	if stringField(message, "role") == "assistant" && !matches(message) {
		return engine.ErrModelMismatch
	}
	return nil
}

func stringField(event map[string]any, name string) string {
	value, _ := event[name].(string)
	return value
}

func providerError(event map[string]any, fallback string) error {
	code, _ := event["code"].(string)
	if nested, ok := event["error"].(map[string]any); ok {
		code, _ = nested["code"].(string)
	}
	switch strings.ToLower(code) {
	case "model_not_found", "invalid_model", "unknown_model":
		return engine.ErrUnknownModel
	case "authentication_error", "unauthorized", "auth_error":
		return engine.ErrAuthorization
	default:
		return errors.New(fallback)
	}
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
