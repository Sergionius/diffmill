package claude

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/adapters/process"
	"github.com/Sergionius/diffmill/internal/engine"
)

func testClaudeScript(t *testing.T, output string) string {
	t.Helper()
	script := filepath.Join(t.TempDir(), "fake-claude")
	planner := "0"
	if strings.Contains(output, `"result":"final"`) {
		planner = "1"
	}
	contents := "#!/bin/sh\nPLANNER=" + planner + "\nprompt=$(cat)\nif printf '%s' \"$prompt\" | grep -q 'Diffmill Planner' && [ \"$PLANNER\" = 1 ]; then printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"result\":\"{\\\"plan\\\":\\\"final\\\",\\\"outputs\\\":[{\\\"path\\\":\\\"result.txt\\\",\\\"kind\\\":\\\"tracked\\\"}]}\"}'; else\n" + output + "fi\n"
	if err := os.WriteFile(script, []byte(contents), 0o700); err != nil {
		t.Fatal(err)
	}
	return script
}

func testClaudeRunner() process.Runner {
	return process.NewRunner(process.TimeoutPolicy{
		CallTimeout: 5 * time.Second,
		GracePeriod: 10 * time.Millisecond,
	})
}

func TestAdapterAllRolesAndDeveloperPhases(t *testing.T) {
	script := testClaudeScript(t, "printf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\"}' '{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"intermediate\"}]}}' '{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"result\":\"final\"}'\n")
	adapter := New(script, testClaudeRunner())
	ctx := context.Background()
	plan, err := adapter.Plan(ctx, engine.PlanRequest{Task: "task", Workdir: t.TempDir()})
	if err != nil || plan.Plan != "final" {
		t.Fatalf("plan=%q err=%v", plan.Plan, err)
	}
	for _, phase := range []engine.DevelopmentPhase{engine.Implement, engine.Fix} {
		req := engine.DeveloperRequest{Task: "task", Plan: "plan", Workdir: t.TempDir(), Phase: phase}
		if phase == engine.Fix {
			req.Diff = "diff"
			req.Attempt = 1
			req.FixContext = &engine.FixContext{Findings: []string{"finding"}}
		}
		result, err := adapter.Develop(ctx, req)
		if err != nil || result.Summary != "final" {
			t.Fatalf("phase=%s summary=%q err=%v", phase, result.Summary, err)
		}
	}
	review, err := adapter.Review(ctx, engine.ReviewRequest{Task: "task", Plan: "plan", Workdir: t.TempDir(), Diff: "diff"})
	if err != nil || review.Raw != "final" {
		t.Fatalf("review=%q err=%v", review.Raw, err)
	}
}

func TestAdapterRejectsPermissionErrorAndMissingResult(t *testing.T) {
	permission := testClaudeScript(t, "printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"error\",\"is_error\":true,\"result\":\"permission denied\"}'\n")
	_, err := New(permission, testClaudeRunner()).Plan(context.Background(), engine.PlanRequest{Task: "task", Workdir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Fatalf("permission error=%v", err)
	}
	missing := testClaudeScript(t, "printf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\"}'\n")
	_, err = New(missing, testClaudeRunner()).Plan(context.Background(), engine.PlanRequest{Task: "task", Workdir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing result error=%v", err)
	}
}

func TestExplicitModelArgs(t *testing.T) {
	got := strings.Join(claudeArgs("claude-opus-4-6", []string{"Read", "Bash"}), " ")
	if !strings.Contains(got, "--model claude-opus-4-6") || !strings.Contains(got, "--safe-mode") || strings.Contains(got, "fallback-model") {
		t.Fatalf("args=%q", got)
	}
}

func TestAdapterRejectsNonZeroExit(t *testing.T) {
	script := testClaudeScript(t, "exit 7\n")
	_, err := New(script, testClaudeRunner()).Review(context.Background(), engine.ReviewRequest{Task: "task", Plan: "plan", Diff: "diff", Workdir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "exit") {
		t.Fatalf("error=%v", err)
	}
}
