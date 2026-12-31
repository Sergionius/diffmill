package process

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/engine"
)

func checkerHelperArgv(mode string, args ...string) []string {
	argv := []string{os.Args[0], "-test.run=TestProcessHelper", "--", mode}
	return append(argv, args...)
}

func TestCheckerReturnsCommandResultAndLiteralArguments(t *testing.T) {
	checker := NewChecker(NewRunner(TimeoutPolicy{CallTimeout: 10 * time.Second, GracePeriod: 10 * time.Millisecond}))
	argv := checkerHelperArgv("literal", "two words", "$(not-a-command)", "Unicode Ω")
	result, err := checker.Check(context.Background(), engine.CheckRequest{
		Workdir: t.TempDir(),
		Check:   engine.CheckSpec{Argv: argv},
	})
	if err != nil {
		t.Fatalf("check error: %v", err)
	}
	if result.ExitCode != 0 || !strings.Contains(result.Stdout, "two words|$(not-a-command)|Unicode Ω") {
		t.Fatalf("result: %+v", result)
	}
	if len(result.Stderr) != 0 {
		t.Fatalf("unexpected stderr: %q", result.Stderr)
	}
}

func TestCheckerRunsInRequestedWorkdirAndPreservesNonZeroExit(t *testing.T) {
	dir := t.TempDir()
	checker := NewChecker(NewRunner(TimeoutPolicy{CallTimeout: 10 * time.Second, GracePeriod: 10 * time.Millisecond}))
	result, err := checker.Check(context.Background(), engine.CheckRequest{
		Workdir: dir,
		Check:   engine.CheckSpec{Argv: checkerHelperArgv("cwd")},
	})
	if err != nil || result.ExitCode != 0 || !strings.Contains(result.Stdout, dir) {
		t.Fatalf("cwd result: %+v, error=%v", result, err)
	}

	result, err = checker.Check(context.Background(), engine.CheckRequest{Workdir: dir, Check: engine.CheckSpec{Argv: checkerHelperArgv("fail")}})
	if err != nil {
		t.Fatalf("non-zero exit became technical error: %v", err)
	}
	if result.ExitCode != 7 || result.Stdout != "stdout failure\n" || result.Stderr != "stderr failure\n" {
		t.Fatalf("failed check result: %+v", result)
	}
}

func TestCheckerReportsStartFailure(t *testing.T) {
	checker := NewChecker(NewRunner(TimeoutPolicy{CallTimeout: 10 * time.Second, GracePeriod: 10 * time.Millisecond}))
	result, err := checker.Check(context.Background(), engine.CheckRequest{
		Workdir: t.TempDir(), Check: engine.CheckSpec{Argv: []string{filepath.Join(t.TempDir(), "missing")}},
	})
	if err == nil || result.ExitCode != -1 {
		t.Fatalf("missing executable: result=%+v error=%v", result, err)
	}
}

func TestCheckerReportsTimeoutAndCancellationAsTechnicalFailures(t *testing.T) {
	checker := NewChecker(NewRunner(TimeoutPolicy{CallTimeout: 40 * time.Millisecond, InactivityTimeout: 0, ActiveToolTimeout: 0, GracePeriod: 10 * time.Millisecond}))
	result, err := checker.Check(context.Background(), engine.CheckRequest{Workdir: t.TempDir(), Check: engine.CheckSpec{Argv: checkerHelperArgv("ignore-term")}})
	if err == nil || !errors.Is(err, ErrCallTimeout) {
		t.Fatalf("timeout: result=%+v error=%v", result, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err = checker.Check(ctx, engine.CheckRequest{Workdir: t.TempDir(), Check: engine.CheckSpec{Argv: checkerHelperArgv("slow")}})
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: result=%+v error=%v", result, err)
	}
}

func TestCheckerRejectsEmptyArgv(t *testing.T) {
	_, err := NewChecker(Runner{}).Check(context.Background(), engine.CheckRequest{Check: engine.CheckSpec{}})
	if err == nil {
		t.Fatal("empty argv was accepted")
	}
}
