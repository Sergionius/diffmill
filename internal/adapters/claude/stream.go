package claude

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
	result        bool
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
		return fmt.Errorf("decode Claude JSONL event: %w", err)
	}
	if err := checkModel(event, s.expectedModel); err != nil {
		return err
	}
	typ, _ := event["type"].(string)
	switch typ {
	case "system":
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "assistant":
		return s.recordAssistant(event)
	case "user":
		return s.recordToolResults(event)
	case "result":
		if s.result {
			return errors.New("Claude final result is ambiguous")
		}
		return s.recordResult(event)
	case "error":
		// An error envelope is terminal unless the stream explicitly marks it
		// as recoverable. The final result remains authoritative after recovery.
		if recoverable, _ := event["recoverable"].(bool); !recoverable {
			s.terminal = providerError(event, "Claude reported a terminal error")
		}
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	default:
		// Unknown progress envelopes are ignored for forward compatibility;
		// they cannot become the role result.
		s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	}
	return nil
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

func (s *stream) recordAssistant(event map[string]any) error {
	message, _ := event["message"].(map[string]any)
	content, _ := message["content"].([]any)
	for _, raw := range content {
		item, _ := raw.(map[string]any)
		typ, _ := item["type"].(string)
		switch typ {
		case "text":
			if err := s.send(process.ActivityEvent{Kind: process.ActivityProgress}); err != nil {
				return err
			}
		case "tool_use":
			if s.progress != nil {
				tool, _ := item["name"].(string)
				input, _ := item["input"].(map[string]any)
				path, _ := input["file_path"].(string)
				command, _ := input["command"].(string)
				pattern, _ := input["pattern"].(string)
				s.progress(engine.Progress{Tool: strings.ToLower(tool), Path: path, Command: command, Pattern: pattern})
			}
			id, _ := item["id"].(string)
			if id != "" {
				s.tools[id] = true
			}
			if err := s.send(process.ActivityEvent{Kind: process.ActivityToolStarted, ToolID: id}); err != nil {
				return err
			}
		}
	}
	if len(content) == 0 {
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	}
	return nil
}

func (s *stream) recordToolResults(event map[string]any) error {
	message, _ := event["message"].(map[string]any)
	content, _ := message["content"].([]any)
	for _, raw := range content {
		item, _ := raw.(map[string]any)
		if typ, _ := item["type"].(string); typ != "tool_result" {
			continue
		}
		id, _ := item["tool_use_id"].(string)
		if id != "" && s.tools[id] {
			delete(s.tools, id)
		}
		if err := s.send(process.ActivityEvent{Kind: process.ActivityToolFinished, ToolID: id}); err != nil {
			return err
		}
	}
	return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
}

func (s *stream) recordResult(event map[string]any) error {
	s.result = true
	isError, _ := event["is_error"].(bool)
	subtype, _ := event["subtype"].(string)
	if isError || (subtype != "" && subtype != "success") {
		s.terminal = providerError(event, "Claude returned a terminal error")
		return nil
	}
	text, _ := event["result"].(string)
	s.final = text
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
		return errors.New("Claude activity event queue overflow")
	}
}

func (s *stream) validate() error {
	if s.terminal != nil {
		return s.terminal
	}
	if !s.result {
		return errors.New("Claude final result is missing")
	}
	if strings.TrimSpace(s.final) == "" {
		return errors.New("Claude final result is empty")
	}
	return nil
}
