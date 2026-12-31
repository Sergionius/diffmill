package config

import (
	"reflect"
	"testing"
	"time"
)

func str(v string) *string { return &v }
func project(planner, developer, reviewer string, max *int) *ProjectConfig {
	return &ProjectConfig{Agents: AgentsConfig{
		Planner: AgentConfig{Engine: planner}, Developer: AgentConfig{Engine: developer}, Reviewer: AgentConfig{Engine: reviewer},
	}, Workflows: WorkflowsConfig{Feature: FeatureConfig{Steps: []Step{{Agent: "planner"}, {Agent: "developer"}, {Run: []string{"go", "test"}}, {Agent: "reviewer"}}, MaxFixes: max}}}
}

func TestQualifiedModelIDs(t *testing.T) {
	for _, provider := range []Provider{ProviderPi, ProviderOMP, ProviderOpenCode} {
		for _, model := range []string{"/", "p/", "/id", "p//id", "p/id/", "p/*", "p/model?"} {
			if ValidateModel(provider, model) == nil {
				t.Errorf("%s accepted %q", provider, model)
			}
		}
		if err := ValidateModel(provider, "p/org/model"); err != nil {
			t.Error(err)
		}
	}
}

func TestResolvePriorityPerRole(t *testing.T) {
	global := &GlobalConfig{Agents: AgentsConfig{
		Planner:   AgentConfig{Engine: string(ProviderPi), Model: str("pi/global")},
		Developer: AgentConfig{Engine: string(ProviderClaude), Model: str("global-dev")},
		Reviewer:  AgentConfig{Engine: string(ProviderClaude), Model: str("global-review")},
	}}
	project := project(string(ProviderPi), string(ProviderClaude), string(ProviderClaude), nil)
	project.Agents.Planner.Model = str("pi/project")
	project.Agents.Developer.Model = str("project-dev")
	cliModel := "cli-dev"
	got, err := Resolve(ResolveInput{Global: global, Project: project, CLI: CLIOverrides{DeveloperModel: &cliModel}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Planner.Model != "pi/project" || got.Developer.Model != "cli-dev" || got.Reviewer.Model != "global-review" {
		t.Fatalf("roles = %+v", got)
	}
}

func TestResolveProviderChangeDropsModel(t *testing.T) {
	global := &GlobalConfig{Agents: AgentsConfig{Planner: AgentConfig{Engine: string(ProviderClaude), Model: str("claude-model")}, Developer: AgentConfig{Engine: string(ProviderPi), Model: str("pi/dev")}, Reviewer: AgentConfig{Engine: string(ProviderClaude), Model: str("claude/review")}}}
	p := ProviderCodex
	got, err := Resolve(ResolveInput{Global: global, CLI: CLIOverrides{Planner: &p}})
	if err == nil || got.Planner.Model != "" {
		t.Fatalf("expected missing planner model after provider change: %+v, %v", got, err)
	}
}

func TestResolveKeepsSameProviderModelAndOrdersChecks(t *testing.T) {
	max := 0
	p := project(string(ProviderPi), string(ProviderPi), string(ProviderClaude), &max)
	p.Agents.Planner.Model, p.Agents.Developer.Model, p.Agents.Reviewer.Model = str("pi/p"), str("pi/d"), str("claude/r")
	got, err := Resolve(ResolveInput{Project: p, CLI: CLIOverrides{Checks: []Check{{Name: "extra", Argv: []string{"go", "vet"}}, {Name: "extra", Argv: []string{"go", "vet"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if got.MaxFixes != 0 || got.StepTimeout != 15*time.Minute {
		t.Fatalf("defaults = %+v", got)
	}
	want := []Check{{Name: "go", Argv: []string{"go", "test"}}, {Name: "extra", Argv: []string{"go", "vet"}}, {Name: "extra", Argv: []string{"go", "vet"}}}
	if !reflect.DeepEqual(got.Checks, want) {
		t.Fatalf("checks = %#v, want %#v", got.Checks, want)
	}
}

func TestResolveCopiesProcessorArgv(t *testing.T) {
	p := project(string(ProviderPi), string(ProviderPi), string(ProviderClaude), nil)
	p.Agents.Planner.Model, p.Agents.Developer.Model, p.Agents.Reviewer.Model = str("pi/p"), str("pi/d"), str("claude/r")
	p.Workflows.Feature.Steps[2].Processor = []string{"parse", "--stable"}
	got, err := Resolve(ResolveInput{Project: p})
	if err != nil {
		t.Fatal(err)
	}
	p.Workflows.Feature.Steps[2].Processor[0] = "changed"
	if got.Checks[0].Processor[0] != "parse" {
		t.Fatal("processor argv was not copied")
	}
}

func TestResolveNoYAMLRequiresModels(t *testing.T) {
	p, d, r := "pi/p", "pi/d", "claude/r"
	got, err := Resolve(ResolveInput{CLI: CLIOverrides{PlannerModel: &p, DeveloperModel: &d, ReviewerModel: &r}})
	if err != nil {
		t.Fatal(err)
	}
	if got.MaxFixes != 2 || got.Planner.Provider != ProviderPi {
		t.Fatalf("effective = %+v", got)
	}
}
