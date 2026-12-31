package omp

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
	final         strings.Builder
	assistant     bool
	messageDone   bool
	agentDone     bool
	promptDone    bool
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
		return fmt.Errorf("decode Oh My Pi JSONL event: %w", err)
	}
	if err := checkModel(event, s.expectedModel); err != nil {
		return err
	}
	typ, _ := event["type"].(string)
	switch typ {
	case "response":
		if event["command"] == "prompt" && event["success"] != true {
			s.terminal = providerError(event, "Oh My Pi prompt was not accepted")
		}
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "ready", "available_commands_update", "session_settled":
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "tool_execution_start":
		if s.progress != nil {
			tool, _ := event["toolName"].(string)
			args, _ := event["args"].(map[string]any)
			path, _ := args["path"].(string)
			command, _ := args["command"].(string)
			pattern, _ := args["pattern"].(string)
			s.progress(engine.Progress{Tool: tool, Path: path, Command: command, Pattern: pattern})
		}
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
		s.terminal = providerError(event, "Oh My Pi reported a terminal error")
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "tool_execution_update", "tool_stream_update", "agent_start", "turn_start", "turn_end", "message_start", "message_update":
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	default:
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
