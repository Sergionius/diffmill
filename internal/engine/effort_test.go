package engine

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateRunConfigRejectsInvalidSavedEfforts(t *testing.T) {
	base := RunConfig{
		Task: "task", Planner: "pi", Developer: "pi", Reviewer: "claude",
		MaxFixes: 1, ContractVersion: ContractVersion,
	}
	if err := ValidateRunConfig(base); err != nil {
		t.Fatalf("absent efforts rejected: %v", err)
	}
	valid := base
	valid.PlannerEffort, valid.DeveloperEffort = "high", "off"
	if err := ValidateRunConfig(valid); err != nil {
		t.Fatalf("valid efforts rejected: %v", err)
	}
	for _, tc := range []struct {
		name string
		edit func(*RunConfig)
	}{
		{"invalid value", func(c *RunConfig) { c.PlannerEffort = "bogus" }},
		{"non Pi planner", func(c *RunConfig) { c.Planner = "claude"; c.PlannerEffort = "high" }},
		{"non Pi reviewer", func(c *RunConfig) { c.ReviewerEffort = "off" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base
			tc.edit(&cfg)
			if err := ValidateRunConfig(cfg); err == nil {
				t.Fatal("accepted invalid saved effort")
			}
		})
	}
}

func TestRunConfigEffortValuesAreComparableAndOptional(t *testing.T) {
	cfg := RunConfig{Task: "task", Planner: "pi", Developer: "pi", Reviewer: "claude", MaxFixes: 0, ContractVersion: ContractVersion, PlannerEffort: "high"}
	if cfg != (RunConfig{Task: "task", Planner: "pi", Developer: "pi", Reviewer: "claude", MaxFixes: 0, ContractVersion: ContractVersion, PlannerEffort: "high"}) {
		t.Fatal("run config is not value comparable")
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == "" || strings.Contains(string(data), "developer_effort") {
		t.Fatalf("unexpected JSON: %s", data)
	}
}
