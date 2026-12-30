package codex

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

func codexScript(t *testing.T, events string, exit string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-codex")
	contents := "#!/bin/sh\nprompt=$(cat)\nif printf '%s' \"$prompt\" | grep -q 'Diffmill Planner'; then\n  printf '%s\\n' " + shellQuoteLines(strings.Replace(events, `"text":"final"`, `"text":"{\"plan\":\"final\",\"outputs\":[{\"path\":\"result.txt\",\"kind\":\"tracked\"}]}"`, 1)) + "\nelse\n  printf '%s\\n' " + shellQuoteLines(events) + "\nfi\n" + exit + "\n"
	if err := os.WriteFile(path, []byte(contents), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func shellQuoteLines(events string) string {
	lines := strings.Split(strings.TrimSuffix(events, "\n"), "\n")
	quoted := make([]string, len(lines))
	for i, line := range lines {
		quoted[i] = "'" + line + "'"
	}
	return strings.Join(quoted, " ")
}

func codexRunner() process.Runner {
	return process.NewRunner(process.TimeoutPolicy{CallTimeout: 5 * time.Second, GracePeriod: 10 * time.Millisecond})
}

const successEvents = `{"type":"thread.started","thread_id":"t"}
{"type":"turn.started"}
{"type":"item.started","item":{"id":"c","type":"command_execution"}}
{"type":"item.completed","item":{"id":"c","type":"command_execution"}}
{"type":"item.completed","item":{"id":"m","type":"agent_message","text":"final"}}
{"type":"turn.completed"}
`

func TestAdapterAllRolesAndDeveloperPhases(t *testing.T) {
	script := codexScript(t, successEvents, "exit 0")
	adapter := New(script, codexRunner())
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

func TestExplicitModelArgs(t *testing.T) {
	got := strings.Join(codexArgs("gpt-5.2", sandboxReadOnly), " ")
	want := "exec --json --ephemeral --model gpt-5.2 --sandbox read-only -"
	if got != want {
		t.Fatalf("args=%q, want %q", got, want)
	}
}

func TestAdapterRejectsMissingFinalAndTerminalError(t *testing.T) {
	missing := codexScript(t, `{"type":"thread.started","thread_id":"t"}
{"type":"turn.started"}
`, "exit 0")
	_, err := New(missing, codexRunner()).Plan(context.Background(), engine.PlanRequest{Task: "task", Workdir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "turn.completed") {
		t.Fatalf("missing error=%v", err)
	}
	terminal := codexScript(t, `{"type":"error","message":"denied"}
{"type":"turn.completed"}
`, "exit 0")
	_, err = New(terminal, codexRunner()).Review(context.Background(), engine.ReviewRequest{Task: "task", Plan: "plan", Diff: "diff", Workdir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Fatalf("terminal error=%v", err)
	}
}

func TestAdapterRejectsNonZeroExit(t *testing.T) {
	script := codexScript(t, "", "exit 7")
	_, err := New(script, codexRunner()).Review(context.Background(), engine.ReviewRequest{Task: "task", Plan: "plan", Diff: "diff", Workdir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "exit") {
		t.Fatalf("error=%v", err)
	}
}

func TestAdapterUsesRoleSandboxes(t *testing.T) {
	readOnly := filepath.Join(t.TempDir(), "read-only")
	if err := os.WriteFile(readOnly, []byte("#!/bin/sh\ncase \"$*\" in *'--sandbox read-only'*) ;; *) exit 9;; esac\ncat >/dev/null\nprintf '%s\\n' "+shellQuoteLines(successEvents)+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := New(readOnly, codexRunner()).Review(context.Background(), engine.ReviewRequest{Task: "task", Plan: "plan", Diff: "diff", Workdir: t.TempDir()}); err != nil {
		t.Fatalf("read-only review: %v", err)
	}
	write := filepath.Join(t.TempDir(), "workspace-write")
	if err := os.WriteFile(write, []byte("#!/bin/sh\ncase \"$*\" in *'--sandbox workspace-write'*) ;; *) exit 9;; esac\ncat >/dev/null\nprintf '%s\\n' "+shellQuoteLines(successEvents)+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := New(write, codexRunner()).Develop(context.Background(), engine.DeveloperRequest{Task: "task", Plan: "plan", Phase: engine.Implement, Workdir: t.TempDir()}); err != nil {
		t.Fatalf("workspace-write implement: %v", err)
	}
}

func TestAdapterCancellation(t *testing.T) {
	script := filepath.Join(t.TempDir(), "sleeping-codex")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 2\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := New(script, codexRunner()).Review(ctx, engine.ReviewRequest{Task: "task", Plan: "plan", Diff: "diff", Workdir: t.TempDir()})
	if err == nil {
		t.Fatal("canceled Codex call unexpectedly succeeded")
	}
}
