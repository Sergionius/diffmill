package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// These tests exercise the production composition root with local protocol
// doubles. They never resolve or contact an installed provider.
func TestProductionCompositionRootPiClaudeAndReverse(t *testing.T) {
	if os.Getenv("DIFFMILL_TEST_CASE") == "" {
		t.Parallel()
	}
	for _, tc := range []struct {
		name                         string
		planner, developer, reviewer string
		wantAccepted                 bool
	}{
		{"pi-planner-claude-reviewer", "pi", "pi", "claude", true},
		{"claude-planner-claude-developer-pi-reviewer", "claude", "claude", "pi", true},
		{"pi-only", "pi", "pi", "pi", true},
		{"claude-only", "claude", "claude", "claude", true},
		{"codex-opencode-omp", "codex", "opencode", "omp", true},
		{"all-five", "codex", "omp", "opencode", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if isolated(t) {
				return
			}
			dir := newProductionRepository(t)
			bin, log := newProviderDoubles(t, "accept")
			withPath(t, bin)
			old, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chdir(dir); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chdir(old) })

			var out, errOut bytes.Buffer
			code := runContext(context.Background(), []string{
				"run", "feature", "Update greeting Ω", "--planner", tc.planner,
				"--developer", tc.developer, "--reviewer", tc.reviewer,
				"--planner-model", "test/planner", "--developer-model", "test/developer", "--reviewer-model", "test/reviewer",
				"--check", "fake-check argument with spaces Ω",
			}, &out, &errOut)
			if code != 0 || !strings.Contains(out.String(), "state: accepted") {
				t.Fatalf("code=%d out=%q err=%q log=%q", code, out.String(), errOut.String(), string(mustProductionRead(t, log)))
			}
			if !tc.wantAccepted {
				t.Fatal("scenario unexpectedly accepted")
			}
			if got := string(mustProductionRead(t, filepath.Join(dir, "greeting.txt"))); got != "v1\n" {
				t.Fatalf("file=%q", got)
			}
			logData := string(mustProductionRead(t, log))
			if !strings.Contains(logData, "fake-check") || !strings.Contains(logData, "argument with spaces Ω") {
				t.Fatalf("checker argv was not captured: %q", logData)
			}
			if strings.Contains(out.String()+errOut.String(), "SECRET-CONTROL") {
				t.Fatal("secret control value leaked into CLI output")
			}
		})
	}
}

func TestProductionFailedPiReviewCannotApprove(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, _ := newProviderDoubles(t, "broken-review")
	withPath(t, bin)
	t.Chdir(dir)
	var out, stderr bytes.Buffer
	code := runContext(context.Background(), []string{"run", "feature", "change", "--reviewer", "pi", "--reviewer-model", "test/reviewer", "--check", "fake-check"}, &out, &stderr)
	if code != 1 || !strings.Contains(out.String(), "reason: review failed") {
		t.Fatalf("exit=%d out=%q stderr=%q", code, out.String(), stderr.String())
	}
}

func TestProductionPartialFailureDiagnostics(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, _ := newProviderDoubles(t, "partial-error")
	withPath(t, bin)
	t.Chdir(dir)
	out := workflowCLI(t, 1, "run", "feature", "change", "--developer", "pi", "--developer-model", "test/developer", "--check", "fake-check")
	id := workflowID(t, out)
	for _, report := range []string{out, workflowCLI(t, 0, "status", id), workflowCLI(t, 0, "logs", id), workflowCLI(t, 0, "status", id, "--json"), workflowCLI(t, 0, "logs", id, "--json")} {
		if !strings.Contains(report, "provider_rate_limit") || strings.Contains(report, "PRIVATE-MARKER") {
			t.Fatalf("unsafe or missing category: %s", report)
		}
	}
	if advice := workflowCLI(t, 0, "recover", id, "--json"); !strings.Contains(advice, "resume_with_continue_partial") {
		t.Fatal(advice)
	}
	t.Setenv("FAKE_MODE", "ok")
	workflowCLI(t, 0, "resume", id, "--continue-partial", "--check", "fake-check")
	if status := workflowCLI(t, 0, "status", id, "--json"); strings.Contains(status, "error_category") || !strings.Contains(status, `"state":"accepted"`) {
		t.Fatal(status)
	}
	if logs := workflowCLI(t, 0, "logs", id, "--json"); strings.Count(logs, "provider_rate_limit") != 1 {
		t.Fatal(logs)
	}
}

func TestProductionProviderDoublesUseFreshCalls(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, log := newProviderDoubles(t, "accept")
	withPath(t, bin)
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	var out, errOut bytes.Buffer
	code := runContext(context.Background(), []string{"run", "feature", "fresh", "--planner", "codex", "--planner-model", "test/planner", "--developer", "omp", "--developer-model", "test/developer", "--reviewer", "opencode", "--reviewer-model", "test/reviewer", "--check", "fake-check"}, &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "state: accepted") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	logData := string(mustProductionRead(t, log))
	for _, provider := range []string{"codex", "omp", "opencode"} {
		if got := strings.Count(logData, provider+" "); got != 1 {
			t.Fatalf("%s calls=%d log=%q", provider, got, logData)
		}
	}
}

func TestProductionRejectsIgnoredTrackedOutputBeforeWriting(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("docs/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", ".gitignore"}, {"commit", "-q", "-m", "ignore docs"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	bin, log := newProviderDoubles(t, "conflict")
	withPath(t, bin)
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	var out, errOut bytes.Buffer
	code := runContext(context.Background(), []string{"run", "feature", "conflict", "--planner", "pi", "--developer", "pi", "--reviewer", "pi", "--reviewer-model", "test/reviewer"}, &out, &errOut)
	if code != 1 || !strings.Contains(out.String(), "state: failed") || !strings.Contains(out.String(), "conflicts with Git ignore rules") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if strings.Contains(string(mustProductionRead(t, log)), "Implementer") || string(mustProductionRead(t, filepath.Join(dir, "greeting.txt"))) != "hello\n" {
		t.Fatal("developer wrote despite ignored tracked output conflict")
	}
	status := exec.Command("git", "status", "--porcelain")
	status.Dir = dir
	if got, err := status.Output(); err != nil || len(got) != 0 {
		t.Fatalf("git status=%q err=%v", got, err)
	}
}

func TestProductionAllowsIgnoredLocalMaterialWithoutAcceptingItAsDiff(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("docs/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", ".gitignore"}, {"commit", "-q", "-m", "ignore docs"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	bin, _ := newProviderDoubles(t, "local")
	withPath(t, bin)
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	var out, errOut bytes.Buffer
	code := runContext(context.Background(), []string{"run", "feature", "local", "--planner", "pi", "--developer", "pi", "--reviewer", "pi", "--reviewer-model", "test/reviewer"}, &out, &errOut)
	if code != 3 || !strings.Contains(out.String(), "state: unverified") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "docs", "notes.md")); err != nil {
		t.Fatal(err)
	}
	status := exec.Command("git", "status", "--porcelain")
	status.Dir = dir
	got, err := status.Output()
	if err != nil || strings.Contains(string(got), "docs/notes.md") || !strings.Contains(string(got), "greeting.txt") {
		t.Fatalf("git status=%q err=%v", got, err)
	}
}

func TestProductionFixBudgetAndOrderedChecks(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, log := newProviderDoubles(t, "budget")
	withPath(t, bin)
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	var out, errOut bytes.Buffer
	code := runContext(context.Background(), []string{
		"run", "feature", "Fix Ω", "--planner", "pi", "--developer", "claude", "--developer-model", "test/developer", "--reviewer", "pi", "--reviewer-model", "test/reviewer",
		"--check", "fake-check first arg", "--check", "fake-check second arg",
	}, &out, &errOut)
	if code != 1 || !strings.Contains(out.String(), "state: rejected") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if got := string(mustProductionRead(t, filepath.Join(dir, "greeting.txt"))); got != "v3\n" {
		t.Fatalf("partial changes=%q log=%q", got, string(mustProductionRead(t, log)))
	}
	checks := 0
	for _, line := range strings.Split(string(mustProductionRead(t, log)), "\n") {
		if strings.HasPrefix(line, "fake-check ") {
			checks++
		}
	}
	if checks != 5 {
		t.Fatalf("checks=%d, want the failed first check and both checks after each fix", checks)
	}
	id := workflowID(t, out.String())
	if got := workflowCLI(t, 0, "findings", id); !strings.Contains(got, "private-final-finding") {
		t.Fatal("terminal rejection dropped review findings")
	}
	watch := workflowCLI(t, 0, "watch", id, "--json")
	var snapshot struct {
		Data struct {
			Cursor int64 `json:"cursor"`
			Events []struct {
				ID int64 `json:"id"`
			} `json:"events"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(watch), &snapshot) != nil || snapshot.Data.Cursor == 0 || len(snapshot.Data.Events) < 2 || !strings.Contains(watch, `"next_action":"inspect_findings"`) {
		t.Fatal(watch)
	}
	cursor := strconv.FormatInt(snapshot.Data.Cursor, 10)
	end := workflowCLI(t, 0, "watch", id, "--after", cursor, "--json")
	if !strings.Contains(end, `"events":[]`) || !strings.Contains(end, `"state":"rejected"`) {
		t.Fatal(end)
	}
	for _, public := range []string{watch, end, workflowCLI(t, 0, "watch", id), workflowCLI(t, 0, "status", id, "--json"), workflowCLI(t, 0, "logs", id, "--json"), workflowCLI(t, 2, "findings", id, "--json")} {
		if strings.Contains(public, "private-final-finding") {
			t.Fatal("review content leaked")
		}
	}
}

func TestProductionPersistentLifecycleAndActiveLock(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, _ := newProviderDoubles(t, "accept")
	withPath(t, bin)
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	var out, errOut bytes.Buffer
	if code := runContext(context.Background(), []string{"run", "feature", "first", "--check", "fake-check"}, &out, &errOut); code != 0 {
		t.Fatalf("first run: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "run: ") || !strings.Contains(out.String(), "state: accepted") {
		t.Fatalf("missing durable run report: %q", out.String())
	}
	resources, err := openProductionStorage(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resources.close() })
	out.Reset()
	if code := runContext(context.Background(), []string{"run", "feature", "locked"}, &out, &errOut); code != 1 || !strings.Contains(out.String(), "state: failed") {
		t.Fatalf("locked run: code=%d out=%q", code, out.String())
	}
}

func TestProductionUnverifiedAndNestedWorkdir(t *testing.T) {
	if isolated(t) {
		return
	}
	dir := newProductionRepository(t)
	bin, _ := newProviderDoubles(t, "accept")
	withPath(t, bin)
	nested := filepath.Join(dir, "nested", "launch Ω")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	old, _ := os.Getwd()
	if err := os.Chdir(nested); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	var out, errOut bytes.Buffer
	code := runContext(context.Background(), []string{"run", "feature", "Run without checks", "--planner", "pi", "--developer", "pi", "--reviewer", "claude"}, &out, &errOut)
	if code != 3 || !strings.Contains(out.String(), "state: unverified") || !strings.Contains(errOut.String(), "checks: skipped") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if strings.Contains(string(mustProductionRead(t, filepath.Join(bin, "events.log"))), "fake-check") {
		t.Fatal("checker was imitated")
	}
}

func newProviderDoubles(t *testing.T, mode string) (string, string) {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(bin, "events.log")
	pi := `#!/bin/sh
if [ -n "$FAKE_ARGS_LOG" ]; then printf 'pi-args %s\n' "$*" >> "$FAKE_ARGS_LOG"; fi
line=$(IFS= read -r x; printf '%s' "$x")
printf 'pi %s\n' "$line" >> "$FAKE_LOG"
id=$(printf '%s' "$line" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
printf '{"type":"response","id":"%s","command":"prompt","success":true}\n' "$id"
if printf '%s' "$line" | grep -Eq 'Diffmill Implementer|Diffmill Fixer'; then
  if [ "$FAKE_MODE" = partial-error ]; then
    printf 'partial\n' > greeting.txt
    printf '%s\n' '{"type":"agent_error","error":{"code":"rate_limit_exceeded","message":"PRIVATE-MARKER"}}' '{"type":"agent_settled"}'
    exit 0
  fi
  if [ "$FAKE_MODE" = staged ] && printf '%s' "$line" | grep -q 'ACTIVE TASK 2/2'; then
    printf 'v2\n' > second.txt
  else
    printf 'v1\n' > greeting.txt
  fi
  if [ "$FAKE_MODE" = local ]; then mkdir -p docs; printf 'local\n' > docs/notes.md; fi
fi
if printf '%s' "$line" | grep -q 'Diffmill Planner'; then
  if [ "$FAKE_MODE" = conflict ]; then plan='{"plan":"plan","outputs":[{"path":"docs/result.md","kind":"tracked"}]}' ; elif [ "$FAKE_MODE" = local ]; then plan='{"plan":"plan","outputs":[{"path":"docs/notes.md","kind":"local"},{"path":"greeting.txt","kind":"tracked"}]}' ; else plan='{"plan":"plan","outputs":[{"path":"greeting.txt","kind":"tracked"}]}' ; fi
  if [ "$FAKE_MODE" = staged ]; then
    plan='{"plan":"two capabilities","outputs":[{"path":"greeting.txt","kind":"tracked"},{"path":"second.txt","kind":"tracked"}],"tasks":[{"goal":"first","acceptance":["greet"],"outputs":["greeting.txt"]},{"goal":"second","acceptance":["reply"],"outputs":["second.txt"]}]}'
  fi
else plan='plan'; fi
escaped=$(printf '%s' "$plan" | sed 's/\\/\\\\/g; s/"/\\"/g')
stop=stop
if printf '%s' "$line" | grep -q 'Diffmill Reviewer'; then
  escaped='{\"verdict\":\"approve\",\"findings\":[]}'
  if [ "$FAKE_MODE" = budget ]; then escaped='{\"verdict\":\"request-changes\",\"findings\":[\"private-final-finding\"]}'; fi
  if [ "$FAKE_MODE" = broken-review ]; then stop=error; fi
fi
printf '{"type":"message_end","message":{"role":"assistant","stopReason":"%s","content":[{"type":"text","text":"%s"}]}}\n' "$stop" "$escaped"
printf '%s\n' '{"type":"agent_settled"}'
`
	claude := `#!/bin/sh
prompt=$(cat)
printf 'claude %s\n' "$prompt" >> "$FAKE_LOG"
if printf '%s' "$prompt" | grep -Eq 'Diffmill Implementer|Diffmill Fixer'; then
  if printf '%s' "$prompt" | grep -q '^2$'; then printf 'v3\n' > greeting.txt; elif printf '%s' "$prompt" | grep -q '^1$'; then printf 'v2\n' > greeting.txt; else printf 'v1\n' > greeting.txt; fi
  if [ "$FAKE_MODE" = local ]; then mkdir -p docs; printf 'local\n' > docs/notes.md; fi
fi
review=0
if printf '%s' "$prompt" | grep -q 'Diffmill Reviewer'; then review=1; fi
if [ "$review" = 1 ] && [ "$FAKE_MODE" = budget ]; then n=$(grep -c 'Diffmill Reviewer' "$FAKE_LOG" 2>/dev/null || true); if [ "$n" -lt 2 ]; then result='{"verdict":"request-changes","findings":["SECRET-CONTROL finding"]}'; else result='{"verdict":"request-changes","findings":["again"]}'; fi; else result='{"verdict":"approve","findings":[]}'; fi
printf '%s\n' '{"type":"system"}'
if printf '%s' "$prompt" | grep -q 'Diffmill Planner'; then result='{"plan":"summary","outputs":[{"path":"greeting.txt","kind":"tracked"}]}' ; fi
printf '{"type":"result","subtype":"success","is_error":false,"result":%s}\n' "$(printf '%s' "${result:-summary}" | sed 's/"/\\"/g' | sed 's/^/"/;s/$/"/')"
`
	check := `#!/bin/sh
printf 'fake-check %s\n' "$*" >> "$FAKE_LOG"
if [ "$FAKE_MODE" = budget ] && [ -f greeting.txt ] && grep -q '^v1$' greeting.txt; then exit 1; fi
exit 0
`
	codex := `#!/bin/sh
prompt=$(cat)
printf 'codex %s\n' "$prompt" >> "$FAKE_LOG"
if printf '%s' "$prompt" | grep -Eq 'Diffmill Implementer|Diffmill Fixer'; then printf 'v1\n' > greeting.txt; fi
if printf '%s' "$prompt" | grep -q 'Diffmill Planner'; then result='{"plan":"plan","outputs":[{"path":"greeting.txt","kind":"tracked"}]}' ; elif printf '%s' "$prompt" | grep -q 'Diffmill Reviewer'; then result='{"verdict":"approve","findings":[]}' ; else result='summary'; fi
printf '%s\n' '{"type":"thread.started"}' '{"type":"turn.started"}'
printf '{"type":"item.completed","item":{"type":"agent_message","id":"m1","text":"%s"}}\n' "$(printf '%s' "$result" | sed 's/\\/\\\\/g; s/"/\\"/g')"
printf '%s\n' '{"type":"turn.completed"}'
`
	opencode := `#!/bin/sh
prompt=$*
printf 'opencode %s\n' "$prompt" >> "$FAKE_LOG"
if printf '%s' "$prompt" | grep -Eq 'Diffmill Implementer|Diffmill Fixer'; then printf 'v1\n' > greeting.txt; fi
if printf '%s' "$prompt" | grep -q 'Diffmill Planner'; then result='{"plan":"plan","outputs":[{"path":"greeting.txt","kind":"tracked"}]}' ; elif printf '%s' "$prompt" | grep -q 'Diffmill Reviewer'; then result='{"verdict":"approve","findings":[]}' ; else result='summary'; fi
printf '%s\n' '{"type":"step_start","part":{}}'
printf '{"type":"text","part":{"type":"text","text":"%s"}}\n' "$(printf '%s' "$result" | sed 's/\\/\\\\/g; s/"/\\"/g')"
printf '%s\n' '{"type":"step_finish","part":{"reason":"stop"}}'
`
	omp := `#!/bin/sh
line=$(IFS= read -r x; printf '%s' "$x")
printf 'omp %s\n' "$line" >> "$FAKE_LOG"
if printf '%s' "$line" | grep -Eq 'Diffmill Implementer|Diffmill Fixer'; then printf 'v1\n' > greeting.txt; fi
if printf '%s' "$line" | grep -q 'Diffmill Planner'; then result='{"plan":"plan","outputs":[{"path":"greeting.txt","kind":"tracked"}]}' ; elif printf '%s' "$line" | grep -q 'Diffmill Reviewer'; then result='{"verdict":"approve","findings":[]}' ; else result='summary'; fi
printf '%s\n' '{"type":"ready"}'
printf '{"type":"message_end","message":{"role":"assistant","stopReason":"stop","content":[{"type":"text","text":"%s"}]}}\n' "$(printf '%s' "$result" | sed 's/\\/\\\\/g; s/"/\\"/g')"
printf '%s\n' '{"type":"prompt_result","status":"completed"}' '{"type":"agent_end","yielded":true}'
`
	writeExecutable(t, filepath.Join(bin, "pi"), pi)
	writeExecutable(t, filepath.Join(bin, "claude"), claude)
	writeExecutable(t, filepath.Join(bin, "codex"), codex)
	writeExecutable(t, filepath.Join(bin, "opencode"), opencode)
	writeExecutable(t, filepath.Join(bin, "omp"), omp)
	writeExecutable(t, filepath.Join(bin, "fake-check"), check)
	t.Setenv("FAKE_LOG", log)
	t.Setenv("FAKE_MODE", mode)
	return bin, log
}

func withPath(t *testing.T, bin string) {
	t.Helper()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func writeExecutable(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
}

func newProductionRepository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	home := t.TempDir()
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	userConfig, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(userConfig, "diffmill"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userConfig, "diffmill", "config.yaml"), []byte("version: 1\nagents:\n  planner: {engine: pi, model: test/planner}\n  developer: {engine: pi, model: test/developer}\n  reviewer: {engine: claude, model: test/reviewer}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "Diffmill Test"}, {"config", "user.email", "diffmill@example.test"}, {"config", "commit.gpgsign", "false"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "greeting.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "add", "greeting.txt")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	cmd = exec.Command("git", "commit", "-q", "-m", "baseline")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	return dir
}

func mustProductionRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
