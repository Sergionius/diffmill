package config

import (
	"strings"
	"testing"
)

func TestDecodeGlobalStrictDocument(t *testing.T) {
	model := "provider/model"
	got, err := DecodeGlobal([]byte("version: 1\nagents:\n  planner:\n    engine: pi\n    model: " + model + "\n  reviewer:\n    engine: claude\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 1 || got.Agents.Planner.Model == nil || *got.Agents.Planner.Model != model || got.Agents.Developer.Engine != "" {
		t.Fatalf("unexpected global config: %#v", got)
	}
}

func TestDecodeProjectPreservesOptionalValues(t *testing.T) {
	got, err := DecodeProject([]byte("version: 1\nagents:\n  planner: {engine: pi}\n  developer: {engine: pi, model: dev}\n  reviewer: {engine: claude}\nworkflows:\n  feature:\n    steps:\n      - agent: planner\n      - agent: developer\n      - run: [go, test, '']\n      - agent: reviewer\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Workflows.Feature.MaxFixes != nil || got.Workflows.Feature.StepTimeout != nil {
		t.Fatalf("omitted values were not preserved as omitted: %#v", got.Workflows.Feature)
	}
	if got.Workflows.Feature.EffectiveMaxFixes() != 2 || got.Workflows.Feature.EffectiveStepTimeout().String() != "15m0s" {
		t.Fatal("defaults were not applied")
	}
	if got.Workflows.Feature.Steps[2].Run[2] != "" {
		t.Fatal("empty argv argument was not preserved")
	}
}

func TestDecodeProjectAcceptsZeroBudgetAndDuration(t *testing.T) {
	got, err := DecodeProject([]byte("version: 1\nagents: {planner: {engine: pi}, developer: {engine: pi}, reviewer: {engine: claude}}\nworkflows:\n  feature:\n    steps: [{agent: planner}, {agent: developer}, {agent: reviewer}]\n    max_fixes: 0\n    step_timeout: 250ms\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Workflows.Feature.MaxFixes == nil || *got.Workflows.Feature.MaxFixes != 0 || got.Workflows.Feature.EffectiveStepTimeout().String() != "250ms" {
		t.Fatalf("unexpected explicit values: %#v", got.Workflows.Feature)
	}
}

func TestDecodeRejectsMalformedFeatures(t *testing.T) {
	tests := []struct {
		name string
		yaml string
	}{
		{"duplicate", "version: 1\nversion: 1\n"},
		{"unknown global field", "version: 1\nsecrets: nope\n"},
		{"future workflow", "version: 1\nagents: {}\nworkflows: {feature: {steps: []}, release: {}}\n"},
		{"wrong version type", "version: '1'\n"},
		{"second document", "version: 1\n---\nversion: 1\n"},
		{"anchor", "version: 1\nagents: &a {}\n"},
		{"merge", "version: 1\nagents:\n  <<: {}\n"},
		{"argv number", "version: 1\nagents: {planner: {engine: pi}, developer: {engine: pi}, reviewer: {engine: claude}}\nworkflows: {feature: {steps: [{agent: planner}, {agent: developer}, {run: [go, 1]}, {agent: reviewer}]}}}\n"},
		{"bad order", "version: 1\nagents: {planner: {engine: pi}, developer: {engine: pi}, reviewer: {engine: claude}}\nworkflows: {feature: {steps: [{agent: developer}, {agent: planner}, {agent: reviewer}]}}}\n"},
		{"bad timeout", "version: 1\nagents: {planner: {engine: pi}, developer: {engine: pi}, reviewer: {engine: claude}}\nworkflows: {feature: {steps: [{agent: planner}, {agent: developer}, {agent: reviewer}], step_timeout: 0s}}}\n"},
		{"processor without run", "version: 1\nagents: {planner: {engine: pi}, developer: {engine: pi}, reviewer: {engine: claude}}\nworkflows: {feature: {steps: [{agent: planner}, {agent: developer, processor: [tool]}, {agent: reviewer}]}}}\n"},
		{"empty processor", "version: 1\nagents: {planner: {engine: pi}, developer: {engine: pi}, reviewer: {engine: claude}}\nworkflows: {feature: {steps: [{agent: planner}, {agent: developer}, {run: [go, test], processor: []}, {agent: reviewer}]}}}\n"},
		{"processor string", "version: 1\nagents: {planner: {engine: pi}, developer: {engine: pi}, reviewer: {engine: claude}}\nworkflows: {feature: {steps: [{agent: planner}, {agent: developer}, {run: [go, test], processor: tool}, {agent: reviewer}]}}}\n"},
		{"empty processor executable", "version: 1\nagents: {planner: {engine: pi}, developer: {engine: pi}, reviewer: {engine: claude}}\nworkflows: {feature: {steps: [{agent: planner}, {agent: developer}, {run: [go, test], processor: ['', parse]}, {agent: reviewer}]}}}\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecodeProject([]byte(tc.yaml)); err == nil {
				t.Fatal("expected rejection")
			}
		})
	}
}

func TestDecodeErrorsDoNotEchoValues(t *testing.T) {
	const secret = "do-not-print-this-value"
	_, err := DecodeGlobal([]byte("version: 1\nunknown: " + secret + "\n"))
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("unsafe diagnostic: %v", err)
	}
}
