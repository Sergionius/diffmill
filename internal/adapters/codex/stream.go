package codex

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Sergionius/diffmill/internal/adapters/process"
)

type stream struct {
	final    string
	turnDone bool
	terminal error
	activity chan<- process.ActivityEvent
	tools    map[string]bool
}

func newStream(activity chan<- process.ActivityEvent) *stream {
	return &stream{activity: activity, tools: make(map[string]bool)}
}

func (s *stream) record(line []byte) error {
	if len(strings.TrimSpace(string(line))) == 0 {
		return nil
	}
	var event map[string]any
	if err := json.Unmarshal(line, &event); err != nil {
		return fmt.Errorf("decode Codex JSONL event: %w", err)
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
		s.terminal = errors.New("Codex reported a terminal error")
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	default:
		// Unknown events are progress only. They cannot establish a final result
		// or a tool lifecycle transition without a confirmed Codex event type.
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	}
}

func (s *stream) recordItem(event map[string]any, started bool) error {
	item, _ := event["item"].(map[string]any)
	typ, _ := item["type"].(string)
	id, _ := item["id"].(string)
	if isToolItem(typ) {
		if started {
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
