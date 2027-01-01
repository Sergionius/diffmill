package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sergionius/diffmill/internal/adapters/storage"
	"github.com/Sergionius/diffmill/internal/cli"
	"github.com/Sergionius/diffmill/internal/engine"
)

// Stop after the actual SQLite commit, without running cleanup or releasing
// the workspace lock in Go. The parent starts a fresh production invocation.
type stopAfterCommit struct{ *storage.SQLiteStore }

func (s stopAfterCommit) CompleteStage(ctx context.Context, id engine.RunID, inv engine.InvocationID, r engine.StageResult) error {
	if err := s.SQLiteStore.CompleteStage(ctx, id, inv, r); err != nil {
		return err
	}
	c := r.Checkpoint
	if os.Getenv("DIFFMILL_TEST_STOP") == "task-approved" && c.TaskIndex == 1 && c.NextAction == engine.ActionImplement {
		os.Exit(81)
	}
	if string(c.NextAction) == os.Getenv("DIFFMILL_TEST_STOP") && (c.NextAction != engine.ActionCheck || len(c.ConfirmedChecks) == 1) {
		os.Exit(81)
	}
	return nil
}

func TestWorkflowCrashHelper(t *testing.T) {
	if os.Getenv("DIFFMILL_TEST_STOP") == "" {
		return
	}
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	code := cli.RunWithFactory(context.Background(), []string{"run", "feature", "recover", "--check", "fake-check first", "--check", "fake-check second"}, dir, "test", os.Stdout, os.Stderr, func(ctx context.Context, dir string, opts cli.Options) (cli.Dependencies, func() error, error) {
		deps, close, err := productionRuntimeDependencies(ctx, dir, opts)
		if err == nil {
			deps.Persistence = stopAfterCommit{deps.Persistence.(*storage.SQLiteStore)}
		}
		return deps, close, err
	})
	t.Fatalf("did not stop at checkpoint, exit=%d", code)
}

func workflowCLI(t *testing.T, want int, args ...string) string {
	t.Helper()
	var out, stderr bytes.Buffer
	if code := runContext(context.Background(), args, &out, &stderr); code != want {
		t.Fatalf("%v: exit=%d stdout=%s stderr=%s", args, code, out.String(), stderr.String())
	}
	return out.String() + stderr.String()
}
func workflowID(t *testing.T, out string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if id, ok := strings.CutPrefix(line, "run: "); ok && engine.RunID(id).Valid() {
			return id
		}
	}
	t.Fatalf("no ID: %s", out)
	return ""
}

func TestProductionResumeApprovedTask(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, log := newProviderDoubles(t, "staged")
	withPath(t, bin)
	cmd := exec.Command(os.Args[0], "-test.run=^TestWorkflowCrashHelper$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "DIFFMILL_TEST_STOP=task-approved")
	data, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState.ExitCode() != 81 {
		t.Fatalf("crash: %v %s", err, data)
	}
	id := workflowID(t, string(data))
	t.Chdir(dir)
	if status := workflowCLI(t, 0, "status", id); !strings.Contains(status, "tasks-approved: 1/2") || !strings.Contains(status, "action: implement") {
		t.Fatal(status)
	}
	workflowCLI(t, 0, "resume", id, "--check", "fake-check first", "--check", "fake-check second")
	if status := workflowCLI(t, 0, "status", id); !strings.Contains(status, "tasks-approved: 2/2") || !strings.Contains(status, "state: accepted") {
		t.Fatal(status)
	}
	calls := string(mustProductionRead(t, log))
	for call, want := range map[string]int{"Diffmill Planner": 1, "Diffmill Implementer": 2, "fake-check first": 2, "fake-check second": 2, "Diffmill Reviewer": 3, "FINAL INTEGRATION:": 1} {
		if got := strings.Count(calls, call); got != want {
			t.Errorf("%s: %d want %d", call, got, want)
		}
	}
}

func TestProductionResumeConfirmedBoundaries(t *testing.T) {
	if os.Getenv("DIFFMILL_TEST_CASE") == "" {
		t.Parallel()
	}
	for _, stop := range []string{"implement", "check", "final-acceptance"} {
		t.Run(stop, func(t *testing.T) {
			if isolated(t) {
				return
			}
			dir := newProductionRepository(t)
			bin, log := newProviderDoubles(t, "accept")
			withPath(t, bin)
			cmd := exec.Command(os.Args[0], "-test.run=^TestWorkflowCrashHelper$")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "DIFFMILL_TEST_STOP="+stop)
			data, err := cmd.CombinedOutput()
			if err == nil || cmd.ProcessState.ExitCode() != 81 {
				t.Fatalf("crash: %v %s", err, data)
			}
			id := workflowID(t, string(data))
			nested := filepath.Join(dir, "nested")
			if err := os.Mkdir(nested, 0755); err != nil {
				t.Fatal(err)
			}
			t.Chdir(nested)
			args := []string{"resume", id, "--check", "fake-check first", "--check", "fake-check second"}
			if stop == "check" {
				file := filepath.Join(dir, "greeting.txt")
				before := mustProductionRead(t, file)
				if err := os.WriteFile(file, []byte("external change"), 0644); err != nil {
					t.Fatal(err)
				}
				workflowCLI(t, 1, args...)
				if string(mustProductionRead(t, file)) != "external change" {
					t.Fatal("external change overwritten")
				}
				if err := os.WriteFile(file, before, 0644); err != nil {
					t.Fatal(err)
				}
				patch := filepath.Join(dir, ".diffmill", "runs", id, "attempts", "0001", "changes.patch")
				saved := mustProductionRead(t, patch)
				if err := os.WriteFile(patch, []byte("bad"), 0600); err != nil {
					t.Fatal(err)
				}
				workflowCLI(t, 1, args...)
				if err := os.WriteFile(patch, saved, 0600); err != nil {
					t.Fatal(err)
				}
			}
			workflowCLI(t, 0, args...)
			if out := workflowCLI(t, 0, "status", id); !strings.Contains(out, "state: accepted") || !strings.Contains(out, "action: none") {
				t.Fatal(out)
			}
			if out := workflowCLI(t, 1, args...); !strings.Contains(out, "already complete") {
				t.Fatal(out)
			}
			calls := string(mustProductionRead(t, log))
			for _, call := range []string{"Diffmill Planner", "Diffmill Implementer", "fake-check first", "fake-check second", "Diffmill Reviewer"} {
				if strings.Count(calls, call) != 1 {
					t.Fatalf("%s count=%d", call, strings.Count(calls, call))
				}
			}
		})
	}
}

func TestProductionResumeEmptyPartialImplementation(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, log := newProviderDoubles(t, "accept")
	withPath(t, bin)
	t.Chdir(dir)
	path := filepath.Join(bin, "claude")
	original := string(mustProductionRead(t, path))
	writeExecutable(t, path, "#!/bin/sh\ncat >/dev/null\nexit 1\n")
	id := workflowID(t, workflowCLI(t, 1, "run", "feature", "recover", "--developer", "claude", "--developer-model", "test/developer", "--reviewer", "pi", "--reviewer-model", "test/reviewer"))
	writeExecutable(t, path, original)
	if out := workflowCLI(t, 1, "resume", id); !strings.Contains(out, "--continue-partial") {
		t.Fatal(out)
	}
	if out := workflowCLI(t, 3, "resume", id, "--continue-partial"); !strings.Contains(out, "state: unverified") {
		t.Fatal(out)
	}
	if out := workflowCLI(t, 0, "status"); !strings.Contains(out, "state=unverified") {
		t.Fatal(out)
	}
	if out := workflowCLI(t, 0, "logs", id); !strings.Contains(out, "status=final") {
		t.Fatal(out)
	}
	workflowCLI(t, 1, "resume", id)
	if calls := string(mustProductionRead(t, log)); strings.Count(calls, "Diffmill Implementer") != 1 || strings.Count(calls, "Diffmill Planner") != 1 {
		t.Fatal(calls)
	}
}

func TestProductionResumeTwiceInterruptedFix(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, log := newProviderDoubles(t, "accept")
	withPath(t, bin)
	t.Chdir(dir)
	writeExecutable(t, filepath.Join(bin, "fake-check"), `#!/bin/sh
printf 'check-run\n' >> "$FAKE_LOG"
grep -q '^finished$' greeting.txt
`)
	path := filepath.Join(bin, "claude")
	writeExecutable(t, path, `#!/bin/sh
prompt=$(cat)
printf '%s\n' "$prompt" >> "$FAKE_LOG"
if printf '%s' "$prompt" | grep -q 'Diffmill Fixer'; then
 case "$FAKE_MODE" in
 accept) echo partial1 > greeting.txt; exit 1;;
 again) echo partial2 > greeting.txt; exit 1;;
 *) echo finished > greeting.txt;;
 esac
else echo v1 > greeting.txt; fi
printf '%s\n' '{"type":"system"}' '{"type":"result","subtype":"success","is_error":false,"result":"done"}'
`)
	id := workflowID(t, workflowCLI(t, 1, "run", "feature", "fix", "--developer", "claude", "--developer-model", "test/developer", "--reviewer", "pi", "--reviewer-model", "test/reviewer", "--check", "fake-check"))
	args := []string{"resume", id, "--check", "fake-check"}
	if out := workflowCLI(t, 1, args...); !strings.Contains(out, "--continue-partial") {
		t.Fatal(out)
	}
	args = append(args, "--continue-partial")
	t.Setenv("FAKE_MODE", "again")
	workflowCLI(t, 1, args...)
	t.Setenv("FAKE_MODE", "finish")
	workflowCLI(t, 0, args...)
	if out := workflowCLI(t, 0, "status", id); !strings.Contains(out, "fixes-used: 1") || !strings.Contains(out, "state: accepted") {
		t.Fatal(out)
	}
	calls := string(mustProductionRead(t, log))
	if strings.Count(calls, "Diffmill Fixer") != 3 || strings.Count(calls, "check-run") != 2 || !strings.Contains(calls, "+partial1") || !strings.Contains(calls, "+partial2") {
		t.Fatalf("unexpected calls: %s", calls)
	}
}
