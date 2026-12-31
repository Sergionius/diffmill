package codex

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Sergionius/diffmill/internal/adapters/process"
	"github.com/Sergionius/diffmill/internal/engine"
)

type stream struct {
	expectedModel string
	final         string
	turnDone      bool
	terminal      error
	activity      chan<- process.ActivityEvent
	progress      func(engine.Progress)
	tools         map[string]bool
}

func newStream(activity chan<- process.ActivityEvent) *stream {
	return newStreamWithModel("", activity)
}

func newStreamWithModel(expectedModel string, activity chan<- process.ActivityEvent) *stream {
	return &stream{expectedModel: expectedModel, activity: activity, tools: make(map[string]bool)}
}

func (s *stream) record(line []byte) error {
	if len(strings.TrimSpace(string(line))) == 0 {
		return nil
	}
	var event map[string]any
	if err := json.Unmarshal(line, &event); err != nil {
		return fmt.Errorf("decode Codex JSONL event: %w", err)
	}
	if err := checkModel(event, s.expectedModel); err != nil {
		return err
	}
	typ, _ := event["type"].(string)
	switch typ {
	case "thread.started", "turn.started":
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "item.started":
		return s.recordItem(event, true)
	case "item.completed":
		return s.recordItem(event, false)
	case "turn.completed":
		s.turnDone = true
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "turn.failed", "error":
		s.terminal = providerError(event, "Codex reported a terminal error")
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	default:
		// Unknown events are progress only. They cannot establish a final result
		// or a tool lifecycle transition without a confirmed Codex event type.
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	}
}

func checkModel(event map[string]any, expected string) error {
	actual, ok := event["model"].(string)
	if expected != "" && ok && actual != expected {
		return engine.ErrModelMismatch
	}
	return nil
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

func (s *stream) recordItem(event map[string]any, started bool) error {
	item, _ := event["item"].(map[string]any)
	typ, _ := item["type"].(string)
	id, _ := item["id"].(string)
	if isToolItem(typ) {
		if started {
			if s.progress != nil {
				command, _ := item["command"].(string)
				s.progress(engine.Progress{Tool: typ, Command: command})
			}
			if id != "" {
				s.tools[id] = true
			}
			return s.send(process.ActivityEvent{Kind: process.ActivityToolStarted, ToolID: id})
		}
		if id != "" && s.tools[id] {
			delete(s.tools, id)
			return s.send(process.ActivityEvent{Kind: process.ActivityToolFinished, ToolID: id})
		}
		// Do not invent a start for an unpaired completion.
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	}
	if !started && typ == "agent_message" {
		text, _ := item["text"].(string)
		if strings.TrimSpace(text) != "" {
			s.final = text
		}
	}
	return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
}

func isToolItem(typ string) bool {
	switch typ {
	case "command_execution", "file_change", "mcp_tool_call", "web_search_call":
		return true
	default:
		return false
	}
}

func (s *stream) send(event process.ActivityEvent) error {
	if s.activity == nil {
		return nil
	}
	select {
	case s.activity <- event:
		return nil
	default:
		return errors.New("Codex activity event queue overflow")
	}
}

func (s *stream) validate() error {
	if s.terminal != nil {
		return s.terminal
	}
	if !s.turnDone {
		return errors.New("Codex turn.completed event is missing")
	}
	if strings.TrimSpace(s.final) == "" {
		return errors.New("Codex final response is missing")
	}
	return nil
}
