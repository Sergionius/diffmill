package opencode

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

const successEvents = `{"type":"step_start","part":{"type":"step-start"}}
{"type":"tool_use","part":{"type":"tool","callID":"c","state":{"status":"running"}}}
{"type":"tool_use","part":{"type":"tool","callID":"c","state":{"status":"completed"}}}
{"type":"text","part":{"type":"text","text":"{\"plan\":\"final\",\"outputs\":[{\"path\":\"result.txt\",\"kind\":\"tracked\"}]}"}}
{"type":"step_finish","part":{"type":"step-finish","reason":"stop"}}`

func opencodeScript(t *testing.T, events string, exit string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-opencode")
	contents := "#!/bin/sh\ncat <<'EVENTS'\n" + events + "\nEVENTS\n" + exit + "\n"
	if err := os.WriteFile(path, []byte(contents), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func shellQuote(value string) string {
	return strings.ReplaceAll(value, "'", "'\\''")
}

func opencodeRunner() process.Runner {
	return process.NewRunner(process.TimeoutPolicy{CallTimeout: 5 * time.Second, GracePeriod: 10 * time.Millisecond})
}

func TestAdapterAllRolesAndDeveloperPhases(t *testing.T) {
	script := opencodeScript(t, successEvents, "exit 0")
	adapter := New(script, opencodeRunner())
	ctx := context.Background()
	plan, err := adapter.Plan(ctx, engine.PlanRequest{Task: "task", Workdir: t.TempDir()})
	if err != nil || plan.Plan != "final" {
		t.Fatalf("plan=%q err=%v", plan.Plan, err)
	}
	for _, phase := range []engine.DevelopmentPhase{engine.Implement, engine.Fix} {
		adapter = New(opencodeScript(t, successEvents, "exit 0"), opencodeRunner())
		req := engine.DeveloperRequest{Task: "task", Plan: "plan", Workdir: t.TempDir(), Phase: phase}
		if phase == engine.Fix {
			req.Diff = "diff"
			req.Attempt = 1
			req.FixContext = &engine.FixContext{Findings: []string{"finding"}}
		}
		result, err := adapter.Develop(ctx, req)
		if err != nil || !strings.Contains(result.Summary, `"plan":"final"`) {
			t.Fatalf("phase=%s summary=%q err=%v", phase, result.Summary, err)
		}
	}
	adapter = New(opencodeScript(t, successEvents, "exit 0"), opencodeRunner())
	review, err := adapter.Review(ctx, engine.ReviewRequest{Task: "task", Plan: "plan", Workdir: t.TempDir(), Diff: "diff"})
	if err != nil || !strings.Contains(review.Raw, `"plan":"final"`) {
		t.Fatalf("review=%q err=%v", review.Raw, err)
	}
}

func TestExplicitModelArgs(t *testing.T) {
	got := strings.Join(opencodeArgs("openai/gpt-5.2", readOnlyAgent, "prompt"), " ")
	want := "run --format json --model openai/gpt-5.2 --agent plan prompt"
	if got != want {
		t.Fatalf("args=%q, want %q", got, want)
	}
}

func TestAdapterRejectsMissingFinalAndProviderError(t *testing.T) {
	missing := opencodeScript(t, `{"type":"text","part":{"type":"text","text":"final"}}`, "exit 0")
	_, err := New(missing, opencodeRunner()).Develop(context.Background(), engine.DeveloperRequest{Task: "task", Plan: "plan", Diff: "diff", Phase: engine.Implement, Workdir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "step_finish") {
		t.Fatalf("missing error=%v", err)
	}
	terminal := opencodeScript(t, `{"type":"error","error":"denied"}`, "exit 0")
	_, err = New(terminal, opencodeRunner()).Develop(context.Background(), engine.DeveloperRequest{Task: "task", Plan: "plan", Diff: "diff", Phase: engine.Implement, Workdir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Fatalf("terminal error=%v", err)
	}
}

func TestAdapterRejectsNonZeroExit(t *testing.T) {
	script := opencodeScript(t, successEvents, "exit 7")
	_, err := New(script, opencodeRunner()).Review(context.Background(), engine.ReviewRequest{Task: "task", Plan: "plan", Diff: "diff", Workdir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "exit") {
		t.Fatalf("error=%v", err)
	}
}

func TestAdapterCancellation(t *testing.T) {
	script := filepath.Join(t.TempDir(), "sleeping-opencode")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 2\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := New(script, opencodeRunner()).Review(ctx, engine.ReviewRequest{Task: "task", Plan: "plan", Diff: "diff", Workdir: t.TempDir()})
	if err == nil {
		t.Fatal("canceled OpenCode call unexpectedly succeeded")
	}
}
