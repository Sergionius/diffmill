package omp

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

func ompScript(t *testing.T, events string, exit string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-omp")
	contents := "#!/bin/sh\nIFS= read -r request || exit 8\n[ -n \"$request\" ] || exit 9\ncat <<'EVENTS'\n" + events + "\nEVENTS\n" + exit + "\n"
	if err := os.WriteFile(path, []byte(contents), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func ompRunner() process.Runner {
	return process.NewRunner(process.TimeoutPolicy{CallTimeout: 5 * time.Second, GracePeriod: 10 * time.Millisecond})
}

func TestAdapterAllRolesAndDeveloperPhases(t *testing.T) {
	events := string(mustFixture(t))
	adapter := New(ompScript(t, events, "exit 0"), ompRunner())
	ctx := context.Background()
	plan, err := adapter.Plan(ctx, engine.PlanRequest{Task: "task", Workdir: t.TempDir()})
	if err != nil || plan.Plan != "final" {
		t.Fatalf("plan=%q err=%v", plan.Plan, err)
	}
	for _, phase := range []engine.DevelopmentPhase{engine.Implement, engine.Fix} {
		adapter = New(ompScript(t, events, "exit 0"), ompRunner())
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
	adapter = New(ompScript(t, events, "exit 0"), ompRunner())
	review, err := adapter.Review(ctx, engine.ReviewRequest{Task: "task", Plan: "plan", Workdir: t.TempDir(), Diff: "diff"})
	if err != nil || !strings.Contains(review.Raw, `"plan":"final"`) {
		t.Fatalf("review=%q err=%v", review.Raw, err)
	}
}

func TestExplicitModelArgs(t *testing.T) {
	got := strings.Join(ompArgs("openai/gpt-5.2", readOnlyTools), " ")
	want := "--mode=rpc --no-session --no-tools --model=openai/gpt-5.2 --tools=read,grep,glob --no-ui"
	if got != want {
		t.Fatalf("args=%q, want %q", got, want)
	}
}

func TestAdapterRejectsExitZeroWithoutFinalAndNonZero(t *testing.T) {
	missing := ompScript(t, `{"type":"ready"}`, "exit 0")
	_, err := New(missing, ompRunner()).Develop(context.Background(), engine.DeveloperRequest{Task: "task", Plan: "plan", Phase: engine.Implement, Workdir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "prompt_result") {
		t.Fatalf("missing error=%v", err)
	}
	failed := ompScript(t, string(mustFixture(t)), "exit 7")
	_, err = New(failed, ompRunner()).Review(context.Background(), engine.ReviewRequest{Task: "task", Plan: "plan", Diff: "diff", Workdir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "exit") {
		t.Fatalf("exit error=%v", err)
	}
}

func TestRPCStdinLifetime(t *testing.T) {
	// The child must observe an open pipe before the last event and EOF
	// afterwards. Use an explicit descriptor for the background reader.
	for _, tc := range []struct{ name, first, last string }{
		{"agent first", `{"type":"agent_end","isTerminal":true}`, `{"type":"prompt_result","status":"completed"}`},
		{"prompt first", `{"type":"prompt_result","status":"completed"}`, `{"type":"agent_end","isTerminal":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "omp")
			script := `#!/bin/sh
IFS= read -r request || exit 8
exec 3<&0
(cat <&3 >/dev/null && touch eof) &
reader=$!
printf '%s\n' '{"type":"message_end","message":{"role":"assistant","stopReason":"stop","content":[{"type":"text","text":"done"}]}}' '` + tc.first + `'
sleep 0.1
[ ! -e eof ] || exit 9
printf '%s\n' '` + tc.last + `'
wait "$reader" || exit 10
[ -e eof ] || exit 11
`
			if err := os.WriteFile(path, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			got, err := New(path, ompRunner()).call(t.Context(), t.TempDir(), "task", readOnlyTools)
			if err != nil || got != "done" {
				t.Fatal(got, err)
			}
		})
	}
}

func TestRPCRejectedPromptClosesStdin(t *testing.T) {
	path := ompScript(t, `{"type":"response","command":"prompt","success":false}`, "cat >/dev/null")
	_, err := New(path, ompRunner()).call(t.Context(), t.TempDir(), "task", readOnlyTools)
	if err == nil || !strings.Contains(err.Error(), "not accepted") {
		t.Fatal(err)
	}
}

func TestAdapterCancellation(t *testing.T) {
	script := filepath.Join(t.TempDir(), "sleeping-omp")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 2\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := New(script, ompRunner()).Review(ctx, engine.ReviewRequest{Task: "task", Plan: "plan", Diff: "diff", Workdir: t.TempDir()})
	if err == nil {
		t.Fatal("canceled Oh My Pi call unexpectedly succeeded")
	}
}
