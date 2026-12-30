package pi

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

func TestAdapterAllRolesAndDeveloperPhases(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "fake-pi")
	contents := `#!/bin/sh
IFS= read -r request
id=$(printf '%s' "$request" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
printf '{"type":"response","id":"%s","command":"prompt","success":true}\n' "$id"
printf '%s\n' '{"type":"agent_start"}'
if printf '%s' "$request" | grep -q 'Diffmill Planner'; then result='{"plan":"result","outputs":[{"path":"result.txt","kind":"tracked"}]}' ; else result='result'; fi
escaped=$(printf '%s' "$result" | sed 's/\\/\\\\/g; s/"/\\"/g')
printf '{"type":"message_end","message":{"role":"assistant","stopReason":"stop","content":[{"type":"text","text":"%s"}]}}\n' "$escaped"
printf '%s\n' '{"type":"agent_settled"}'
IFS= read -r ignored || :
`
	if err := os.WriteFile(script, []byte(contents), 0o700); err != nil {
		t.Fatal(err)
	}
	runner := process.NewRunner(process.TimeoutPolicy{CallTimeout: 5 * time.Second, InactivityTimeout: 0, ActiveToolTimeout: 0, GracePeriod: 10 * time.Millisecond})
	adapter := New(script, runner)
	ctx := context.Background()
	plan, err := adapter.Plan(ctx, engine.PlanRequest{Task: "task", Workdir: dir})
	if err != nil || plan.Plan != "result" {
		t.Fatalf("plan=%q err=%v", plan.Plan, err)
	}
	for _, phase := range []engine.DevelopmentPhase{engine.Implement, engine.Fix} {
		req := engine.DeveloperRequest{Task: "task", Plan: "plan", Workdir: dir, Phase: phase}
		if phase == engine.Fix {
			req.Diff = "diff"
			req.Attempt = 1
			req.FixContext = &engine.FixContext{Findings: []string{"finding"}}
		}
		result, err := adapter.Develop(ctx, req)
		if err != nil || result.Summary != "result" {
			t.Fatalf("phase=%s summary=%q err=%v", phase, result.Summary, err)
		}
	}
	review, err := adapter.Review(ctx, engine.ReviewRequest{Task: "task", Plan: "plan", Workdir: dir, Diff: "diff"})
	if err != nil || review.Raw != "result" {
		t.Fatalf("review=%q err=%v", review.Raw, err)
	}
}

func TestExplicitModelArgs(t *testing.T) {
	got := strings.Join(piArgs("openai/gpt-5.2", []string{"read", "bash"}), " ")
	want := "--mode rpc --no-session --no-extensions --no-mcp --no-skills --no-prompt-templates --no-context-files --model openai/gpt-5.2 --tools read,bash"
	if got != want {
		t.Fatalf("args=%q, want %q", got, want)
	}
}

func TestAdapterRejectsProtocolWithoutSettled(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "bad-pi")
	contents := `#!/bin/sh
IFS= read -r request
id=$(printf '%s' "$request" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
printf '{"type":"response","id":"%s","command":"prompt","success":true}\n' "$id"
printf '%s\n' '{"type":"message_end","message":{"role":"assistant","stopReason":"stop","content":[{"type":"text","text":"result"}]}}'
`
	if err := os.WriteFile(script, []byte(contents), 0o700); err != nil {
		t.Fatal(err)
	}
	runner := process.NewRunner(process.TimeoutPolicy{CallTimeout: 5 * time.Second, InactivityTimeout: 0, ActiveToolTimeout: 0, GracePeriod: 10 * time.Millisecond})
	_, err := New(script, runner).Plan(context.Background(), engine.PlanRequest{Task: "task", Workdir: dir})
	if err == nil || !strings.Contains(err.Error(), "settled") {
		t.Fatalf("error=%v, want missing settled", err)
	}
}
