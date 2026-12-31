package config

import "testing"

func TestResolveEffortPrecedenceAndEngineChanges(t *testing.T) {
	globalEffort, projectEffort := "low", "high"
	global := &GlobalConfig{Agents: AgentsConfig{
		Planner:   AgentConfig{Engine: "pi", Model: stringPtr("global/model"), Effort: &globalEffort},
		Developer: AgentConfig{Engine: "pi", Model: stringPtr("global/developer")},
		Reviewer:  AgentConfig{Engine: "claude", Model: stringPtr("global/reviewer")},
	}}
	project := &ProjectConfig{Agents: AgentsConfig{Planner: AgentConfig{Engine: "pi", Model: stringPtr("project/model"), Effort: &projectEffort}}}
	got, err := Resolve(ResolveInput{Global: global, Project: project, CLI: CLIOverrides{PlannerEffort: stringPtr("off")}})
	if err != nil || got.Planner.Model != "project/model" || got.Planner.Effort == nil || *got.Planner.Effort != "off" {
		t.Fatalf("resolved=%+v err=%v", got.Planner, err)
	}
	changed := *project
	changed.Agents.Planner.Engine = "claude"
	changed.Agents.Planner.Effort = nil
	got, err = Resolve(ResolveInput{Global: global, Project: &changed})
	if err != nil || got.Planner.Effort != nil || got.Planner.Provider != ProviderClaude {
		t.Fatalf("engine change retained stale settings: %+v err=%v", got.Planner, err)
	}
}

func TestResolveRejectsEffortForNonPiRole(t *testing.T) {
	effort := "high"
	claude := ProviderClaude
	if _, err := Resolve(ResolveInput{
		Global: &GlobalConfig{Agents: AgentsConfig{
			Planner:   AgentConfig{Engine: "claude", Model: stringPtr("claude/planner")},
			Developer: AgentConfig{Engine: "pi", Model: stringPtr("pi/developer")},
			Reviewer:  AgentConfig{Engine: "claude", Model: stringPtr("claude/reviewer")},
		}},
		CLI: CLIOverrides{Planner: &claude, PlannerEffort: &effort},
	}); err == nil {
		t.Fatal("accepted effort for non-Pi role")
	}
}

func TestDecodeRejectsInvalidEffortValuesAndTypes(t *testing.T) {
	for _, data := range []string{
		"version: 1\nagents: {planner: {engine: pi, effort: bogus}}\n",
		"version: 1\nagents: {planner: {engine: pi, effort: 3}}\n",
	} {
		if _, err := DecodeGlobal([]byte(data)); err == nil {
			t.Fatalf("accepted invalid effort YAML: %s", data)
		}
	}
}

func stringPtr(value string) *string { return &value }

func TestResolveProjectRoleMayInheritGlobalEngine(t *testing.T) {
	model := "global/model"
	global := &GlobalConfig{Agents: AgentsConfig{Planner: AgentConfig{Engine: "pi", Model: &model}}}
	project := &ProjectConfig{Agents: AgentsConfig{Planner: AgentConfig{Model: &model}, Developer: AgentConfig{Engine: "pi", Model: &model}, Reviewer: AgentConfig{Engine: "claude", Model: &model}}}
	got, err := Resolve(ResolveInput{Global: global, Project: project})
	if err != nil {
		t.Fatal(err)
	}
	if got.Planner.Provider != ProviderPi {
		t.Fatalf("planner provider = %q", got.Planner.Provider)
	}
}
