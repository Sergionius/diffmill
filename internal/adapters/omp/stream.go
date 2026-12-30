package omp

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Sergionius/diffmill/internal/adapters/process"
)

type stream struct {
	final       strings.Builder
	assistant   bool
	messageDone bool
	agentDone   bool
	promptDone  bool
	terminal    error
	activity    chan<- process.ActivityEvent
	tools       map[string]bool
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
		return fmt.Errorf("decode Oh My Pi JSONL event: %w", err)
	}
	typ, _ := event["type"].(string)
	switch typ {
	case "ready", "available_commands_update", "response", "session_settled":
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "tool_execution_start":
		id, _ := event["toolCallId"].(string)
		if id != "" {
			s.tools[id] = true
		}
		return s.send(process.ActivityEvent{Kind: process.ActivityToolStarted, ToolID: id})
	case "tool_execution_end":
		id, _ := event["toolCallId"].(string)
		if id != "" && s.tools[id] {
			delete(s.tools, id)
			return s.send(process.ActivityEvent{Kind: process.ActivityToolFinished, ToolID: id})
		}
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "message_end":
		return s.recordMessage(event["message"])
	case "agent_end":
		yielded, hasYielded := event["yielded"].(bool)
		terminal, hasTerminal := event["isTerminal"].(bool)
		if (hasTerminal && terminal) || (!hasTerminal && hasYielded && yielded) {
			s.agentDone = true
		}
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "prompt_result":
		status, _ := event["status"].(string)
		if status == "error" || status == "aborted" {
			s.terminal = fmt.Errorf("Oh My Pi prompt ended with %s", status)
		} else if status == "completed" {
			s.promptDone = true
		}
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "error", "rpc_frame_error":
		s.terminal = errors.New("Oh My Pi reported a terminal error")
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "tool_execution_update", "tool_stream_update", "agent_start", "turn_start", "turn_end", "message_start", "message_update":
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	default:
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	}
}

func (s *stream) recordMessage(value any) error {
	message, ok := value.(map[string]any)
	if !ok {
		return errors.New("Oh My Pi message_end has no message object")
	}
	role, _ := message["role"].(string)
	if role != "assistant" {
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	}
	stopReason, _ := message["stopReason"].(string)
	s.final.Reset()
	s.assistant, s.messageDone = false, false
	if stopReason == "toolUse" {
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	}
	if stopReason != "stop" && stopReason != "completed" {
		s.terminal = fmt.Errorf("Oh My Pi assistant message ended with %s", stopReason)
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	}
	content, ok := message["content"].([]any)
	if !ok {
		return errors.New("Oh My Pi assistant message has invalid content")
	}
	for _, blockValue := range content {
		block, ok := blockValue.(map[string]any)
		if !ok {
			continue
		}
		if kind, _ := block["type"].(string); kind == "text" {
			if text, _ := block["text"].(string); strings.TrimSpace(text) != "" {
				s.final.WriteString(text)
				s.assistant = true
			}
		}
	}
	s.messageDone = true
	return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
}

func (s *stream) send(event process.ActivityEvent) error {
	if s.activity == nil {
		return nil
	}
	select {
	case s.activity <- event:
		return nil
	default:
		return errors.New("Oh My Pi activity event queue overflow")
	}
}

func (s *stream) validate() error {
	if s.terminal != nil {
		return s.terminal
	}
	if !s.promptDone {
		return errors.New("Oh My Pi prompt_result completion is missing")
	}
	if !s.agentDone {
		return errors.New("Oh My Pi terminal agent_end is missing")
	}
	if !s.messageDone || !s.assistant || strings.TrimSpace(s.final.String()) == "" {
		return errors.New("Oh My Pi final assistant response is missing")
	}
	return nil
}
