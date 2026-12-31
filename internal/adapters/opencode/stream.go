package opencode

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
	stepDone      bool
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
		return fmt.Errorf("decode OpenCode JSON event: %w", err)
	}
	if err := checkModel(event, s.expectedModel); err != nil {
		return err
	}
	typ, _ := event["type"].(string)
	if s.stepDone && typ != "error" {
		return errors.New("OpenCode event after final step")
	}
	part, _ := event["part"].(map[string]any)
	partType, _ := part["type"].(string)
	switch typ {
	case "step_start":
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "text":
		return s.recordText(part)
	case "tool_use":
		return s.recordTool(part)
	case "step_finish":
		reason, _ := part["reason"].(string)
		switch reason {
		case "tool-calls":
			// Tool turns may emit commentary before the final answer.
			s.final.Reset()
			s.stepDone = false
		case "stop":
			s.stepDone = true
		default:
			s.terminal = fmt.Errorf("OpenCode step finished with %s", reasonOrUnknown(reason))
		}
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	case "error":
		s.terminal = providerError(event, "OpenCode reported a terminal error")
		return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
	default:
		// Some releases use the part type as the event type. Accept only the
		// documented message-part shapes; unknown JSON never establishes finality.
		if partType == "text" {
			return s.recordText(part)
		}
		if partType == "tool" {
			return s.recordTool(part)
		}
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

func (s *stream) recordText(part map[string]any) error {
	text, _ := part["text"].(string)
	if strings.TrimSpace(text) != "" {
		s.final.WriteString(text)
	}
	return s.send(process.ActivityEvent{Kind: process.ActivityProgress})
}

func (s *stream) recordTool(part map[string]any) error {
	id, _ := part["callID"].(string)
	state, _ := part["state"].(map[string]any)
	status, _ := state["status"].(string)
	switch status {
	case "running", "pending":
		if s.progress != nil && !s.tools[id] {
			tool, _ := part["tool"].(string)
			input, _ := state["input"].(map[string]any)
			path, _ := input["filePath"].(string)
			command, _ := input["command"].(string)
			pattern, _ := input["pattern"].(string)
			s.progress(engine.Progress{Tool: tool, Path: path, Command: command, Pattern: pattern})
		}
		if id != "" {
			s.tools[id] = true
		}
		return s.send(process.ActivityEvent{Kind: process.ActivityToolStarted, ToolID: id})
	case "completed", "error":
		if id != "" && s.tools[id] {
			delete(s.tools, id)
			return s.send(process.ActivityEvent{Kind: process.ActivityToolFinished, ToolID: id})
		}
	}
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
		return errors.New("OpenCode activity event queue overflow")
	}
}

func (s *stream) validate() error {
	if s.terminal != nil {
		return s.terminal
	}
	if !s.stepDone {
		return errors.New("OpenCode successful step_finish event is missing")
	}
	if strings.TrimSpace(s.final.String()) == "" {
		return errors.New("OpenCode final response is missing")
	}
	return nil
}

func reasonOrUnknown(reason string) string {
	if reason == "" {
		return "unknown"
	}
	return reason
}
