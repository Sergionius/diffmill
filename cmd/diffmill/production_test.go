package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These tests exercise the production composition root with local protocol
// doubles. They never resolve or contact an installed provider.
func TestProductionCompositionRootPiClaudeAndReverse(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		planner, developer, reviewer string
		wantAccepted                 bool
	}{
		{"pi-planner-claude-reviewer", "pi", "pi", "claude", true},
		{"claude-planner-claude-developer-pi-reviewer", "claude", "claude", "pi", true},
		{"pi-only", "pi", "pi", "pi", true},
		{"claude-only", "claude", "claude", "claude", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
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
				"run", "feature", "Изменить greeting Ω", "--planner", tc.planner,
				"--developer", tc.developer, "--reviewer", tc.reviewer,
				"--check", "fake-check аргумент с пробелом Ω",
			}, &out, &errOut)
			if code != 0 || !strings.Contains(out.String(), "state: accepted") {
				t.Fatalf("code=%d out=%q err=%q", code, out.String(), errOut.String())
			}
			if !tc.wantAccepted {
				t.Fatal("scenario unexpectedly accepted")
			}
			if got := string(mustProductionRead(t, filepath.Join(dir, "greeting.txt"))); got != "v1\n" {
				t.Fatalf("file=%q", got)
			}
			logData := string(mustProductionRead(t, log))
			if !strings.Contains(logData, "fake-check") || !strings.Contains(logData, "аргумент с пробелом Ω") {
				t.Fatalf("checker argv was not captured: %q", logData)
			}
			if strings.Contains(out.String()+errOut.String(), "SECRET-CONTROL") {
				t.Fatal("secret control value leaked into CLI output")
			}
		})
	}
}

func TestProductionFixBudgetAndOrderedChecks(t *testing.T) {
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
		"run", "feature", "Исправить Ω", "--planner", "pi", "--developer", "claude", "--reviewer", "pi",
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
}

func TestProductionUnverifiedAndNestedWorkdir(t *testing.T) {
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
	code := runContext(context.Background(), []string{"run", "feature", "Без проверок", "--planner", "pi", "--developer", "pi", "--reviewer", "claude"}, &out, &errOut)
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
line=$(IFS= read -r x; printf '%s' "$x")
printf 'pi %s\n' "$line" >> "$FAKE_LOG"
id=$(printf '%s' "$line" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
printf '{"type":"response","id":"%s","command":"prompt","success":true}\n' "$id"
if printf '%s' "$line" | grep -Eq 'Diffmill Implementer|Diffmill Fixer'; then printf 'v1\n' > greeting.txt; fi
if printf '%s' "$line" | grep -q 'Diffmill Planner'; then plan='{"plan":"plan","outputs":[{"path":"greeting.txt","kind":"tracked"}]}' ; else plan='plan'; fi
escaped=$(printf '%s' "$plan" | sed 's/\\/\\\\/g; s/"/\\"/g')
printf '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"%s"}]}}\n' "$escaped"
if printf '%s' "$line" | grep -q 'Diffmill Reviewer'; then
  if [ "$FAKE_MODE" = budget ]; then
    n=$(grep -c 'Diffmill Reviewer' "$FAKE_LOG" 2>/dev/null || true)
    if [ "$n" -lt 3 ]; then
      printf '%s\n' '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"{\"verdict\":\"request-changes\",\"findings\":[\"again\"]}"}]}}'
    else
      printf '%s\n' '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"{\"verdict\":\"request-changes\",\"findings\":[\"again\"]}"}]}}'
    fi
  else
    printf '%s\n' '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"{\"verdict\":\"approve\",\"findings\":[]}"}]}}'
  fi
fi
printf '%s\n' '{"type":"agent_settled"}'
`
	claude := `#!/bin/sh
prompt=$(cat)
printf 'claude %s\n' "$prompt" >> "$FAKE_LOG"
if printf '%s' "$prompt" | grep -Eq 'Diffmill Implementer|Diffmill Fixer'; then
  if printf '%s' "$prompt" | grep -q '^2$'; then printf 'v3\n' > greeting.txt; elif printf '%s' "$prompt" | grep -q '^1$'; then printf 'v2\n' > greeting.txt; else printf 'v1\n' > greeting.txt; fi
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
	writeExecutable(t, filepath.Join(bin, "pi"), pi)
	writeExecutable(t, filepath.Join(bin, "claude"), claude)
	writeExecutable(t, filepath.Join(bin, "fake-check"), check)
	if err := os.Setenv("FAKE_LOG", log); err != nil {
		t.Fatal(err)
	}
	if err := os.Setenv("FAKE_MODE", mode); err != nil {
		t.Fatal(err)
	}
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
