package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Sergionius/diffmill/internal/adapters/process"
)

type stream struct {
	final    string
	result   bool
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
		return fmt.Errorf("decode Claude JSONL event: %w", err)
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
			s.terminal = errors.New("Claude reported a terminal error")
		}
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	default:
		// Unknown progress envelopes are ignored for forward compatibility;
		// they cannot become the role result.
		s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	}
	return nil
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
		s.terminal = errors.New("Claude returned a terminal error")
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
