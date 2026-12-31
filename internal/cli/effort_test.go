package cli

import "testing"

func TestParseFeatureEffortFlags(t *testing.T) {
	o, err := ParseOptions([]string{"run", "feature", "task", "--planner-effort", "high", "--developer-effort", "off"})
	if err != nil {
		t.Fatal(err)
	}
	if o.PlannerEffort == nil || *o.PlannerEffort != "high" || o.DeveloperEffort == nil || *o.DeveloperEffort != "off" {
		t.Fatalf("efforts = %+v", o)
	}
}

func TestParseRejectsEffortOnResume(t *testing.T) {
	if _, err := ParseOptions([]string{"resume", "0123456789abcdef0123456789abcdef", "--planner-effort", "high"}); err == nil {
		t.Fatal("resume accepted run-only effort flag")
	}
}
