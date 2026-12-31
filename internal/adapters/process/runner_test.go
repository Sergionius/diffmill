package process

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestProcessHelper(t *testing.T) {
	idx := 0
	for idx < len(os.Args) && os.Args[idx] != "--" {
		idx++
	}
	if idx+1 >= len(os.Args) {
		return
	}
	mode := os.Args[idx+1]
	switch mode {
	case "streams":
		data, _ := io.ReadAll(os.Stdin)
		fmt.Printf("args=%s input=%s\n", strings.Join(os.Args[idx+2:], "|"), string(data))
		fmt.Fprintln(os.Stderr, "stderr-unicode: Ω")
	case "processor":
		data, _ := io.ReadAll(os.Stdin)
		var request map[string]any
		if err := json.Unmarshal(data, &request); err != nil || request["version"] != float64(1) || request["exit_code"] != float64(3) {
			os.Exit(8)
		}
		fmt.Print(`{"version":1,"complete":true,"items":[{"id":"test","status":"failed","issues":[{"id":"failure","fingerprint":"failure"}]}]}`)
	case "processor-fail":
		// Synchronize with the required stdin writer before testing exit status.
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			os.Exit(0)
		}
		os.Exit(3)
	case "fail":
		time.Sleep(50 * time.Millisecond)
		fmt.Fprintln(os.Stdout, "stdout failure")
		fmt.Fprintln(os.Stderr, "stderr failure")
		os.Exit(7)
	case "env":
		time.Sleep(50 * time.Millisecond)
		for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_CONFIG_GLOBAL", "DIFFMILL_TEST_ENV"} {
			if value, ok := os.LookupEnv(name); ok {
				fmt.Printf("%s=%s\n", name, value)
			}
		}
	case "literal":
		time.Sleep(50 * time.Millisecond)
		fmt.Println(strings.Join(os.Args[idx+2:], "|"))
	case "large":
		fmt.Print(strings.Repeat("x", 100_000))
	case "early":
		os.Exit(0)
	case "keep":
		data, _ := io.ReadAll(os.Stdin)
		fmt.Printf("received=%s\n", data)
	case "cwd":
		time.Sleep(50 * time.Millisecond)
		wd, _ := os.Getwd()
		fmt.Println(wd)
	case "slow":
		fmt.Println("first")
		time.Sleep(150 * time.Millisecond)
		fmt.Println("second")
	case "ignore-term":
		for {
			time.Sleep(time.Second)
		}
	case "grandchild":
		time.Sleep(10 * time.Second)
	case "early-leader":
		child := exec.Command(os.Args[0], "-test.run=TestProcessHelper", "--", "grandchild")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	case "spawn-detached":
		child := exec.Command(os.Args[0], "-test.run=TestProcessHelper", "--", "grandchild")
		child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := child.Start(); err != nil {
			os.Exit(2)
		}
		if idx+2 < len(os.Args) {
			_ = os.WriteFile(os.Args[idx+2], []byte(fmt.Sprint(child.Process.Pid)), 0o600)
		}
		for {
			time.Sleep(time.Second)
		}
	}
	os.Exit(0)
}

func runHelper(ctx context.Context, req Request) Result {
	req.Args = append([]string{"-test.run=TestProcessHelper", "--"}, req.Args...)
	return Run(ctx, req)
}

func TestRunUsesLiteralArgsAndSeparateStreams(t *testing.T) {
	r := runHelper(context.Background(), Request{
		Executable: os.Args[0],
		Args:       []string{"streams", "two words", "Unicode Ω"},
		Stdin:      StdinSpec{Mode: StdinRequired, Data: []byte("payload")},
	})
	if r.TechnicalError != nil || r.ExitCode != 0 {
		t.Fatalf("result: %+v", r)
	}
	if !strings.Contains(r.Stdout, "args=two words|Unicode Ω") || !strings.Contains(r.Stdout, "input=payload") {
		t.Fatalf("stdout: %q", r.Stdout)
	}
	if !strings.Contains(r.Stderr, "stderr-unicode") {
		t.Fatalf("stderr: %q", r.Stderr)
	}
	if !r.Stdin.Complete || r.Stdin.Bytes != len("payload") {
		t.Fatalf("stdin: %+v", r.Stdin)
	}
}

func TestRunStreamsStdoutBeforeExitAndSupportsLargeRecord(t *testing.T) {
	seen := make(chan string, 2)
	r := runHelper(context.Background(), Request{
		Executable: os.Args[0], Args: []string{"slow"},
		StdoutRecord: func(record []byte) error { seen <- string(record); return nil },
	})
	select {
	case got := <-seen:
		if got != "first" {
			t.Fatalf("first record %q", got)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("stdout was not streamed")
	}
	if r.TechnicalError != nil || r.ExitCode != 0 {
		t.Fatalf("result: %+v", r)
	}

	large := runHelper(context.Background(), Request{Executable: os.Args[0], Args: []string{"large"}, MaxRecord: 200_000, MaxStdout: 200_000})
	if large.TechnicalError != nil || len(large.Stdout) != 100_000 {
		t.Fatalf("large result: %+v, len=%d", large, len(large.Stdout))
	}
	tooLarge := runHelper(context.Background(), Request{Executable: os.Args[0], Args: []string{"large"}, MaxRecord: 1_000})
	if tooLarge.TechnicalError == nil {
		t.Fatal("expected record limit error")
	}
}

func TestRunStdinModesAndEarlyEOF(t *testing.T) {
	required := runHelper(context.Background(), Request{Executable: os.Args[0], Args: []string{"keep"}, Stdin: StdinSpec{Mode: StdinRequired, Data: []byte("ok")}})
	if required.TechnicalError != nil || !required.Stdin.Complete {
		t.Fatalf("required: %+v", required)
	}

	optional := runHelper(context.Background(), Request{Executable: os.Args[0], Args: []string{"early"}, Stdin: StdinSpec{Mode: StdinOptional, Data: []byte(strings.Repeat("x", 1<<20))}})
	if optional.ExitCode != 0 || optional.TechnicalError != nil {
		t.Fatalf("optional early EOF: %+v", optional)
	}

	mandatory := runHelper(context.Background(), Request{Executable: os.Args[0], Args: []string{"early"}, Stdin: StdinSpec{Mode: StdinRequired, Data: []byte(strings.Repeat("x", 1<<20))}})
	if mandatory.TechnicalError == nil {
		t.Fatal("mandatory early EOF was not reported")
	}
}

func TestRunBidirectionalStdinCallbackAndContext(t *testing.T) {
	r := runHelper(context.Background(), Request{
		Executable: os.Args[0], Args: []string{"keep"},
		Stdin: StdinSpec{Mode: StdinRequired, KeepOpen: true, OnOpen: func(w io.WriteCloser) error {
			_, err := w.Write([]byte("rpc"))
			if err == nil {
				err = w.Close()
			}
			return err
		}},
	})
	if r.TechnicalError != nil || !strings.Contains(r.Stdout, "received=rpc") {
		t.Fatalf("rpc: %+v", r)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := runHelper(ctx, Request{Executable: os.Args[0], Args: []string{"slow"}})
	if cancelled.TechnicalError != context.Canceled {
		t.Fatalf("cancel: %+v", cancelled)
	}
}

func TestRunnerWatchdogStopsSilentAgentAndUsesOverallDeadline(t *testing.T) {
	policy := TimeoutPolicy{CallTimeout: 250 * time.Millisecond, InactivityTimeout: 40 * time.Millisecond, ActiveToolTimeout: 80 * time.Millisecond, GracePeriod: 10 * time.Millisecond}
	runner := NewRunner(policy)
	result := runner.Run(context.Background(), Request{Executable: os.Args[0], Args: []string{"ignore-term"}, Watchdog: true})
	if !errors.Is(result.TechnicalError, ErrInactivityTimeout) {
		t.Fatalf("silent agent result=%+v", result)
	}

	events := make(chan ActivityEvent, 16)
	stopEvents := make(chan struct{})
	go func() {
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				select {
				case events <- ActivityEvent{Kind: ActivityProgress}:
				default:
				}
			case <-stopEvents:
				return
			}
		}
	}()
	runner = NewRunner(TimeoutPolicy{CallTimeout: 250 * time.Millisecond, InactivityTimeout: 150 * time.Millisecond, ActiveToolTimeout: 80 * time.Millisecond, GracePeriod: 10 * time.Millisecond})
	result = runner.Run(context.Background(), Request{Executable: os.Args[0], Args: []string{"ignore-term"}, Watchdog: true, Activity: events})
	close(stopEvents)
	if !errors.Is(result.TechnicalError, ErrCallTimeout) {
		t.Fatalf("progressing agent result=%+v", result)
	}
}

func TestRunStripsGitRedirectEnvironment(t *testing.T) {
	for name, value := range map[string]string{
		"GIT_DIR": "outside.git", "GIT_WORK_TREE": "outside", "GIT_INDEX_FILE": "outside.index", "GIT_CONFIG_GLOBAL": "outside.config", "DIFFMILL_TEST_ENV": "kept",
	} {
		t.Setenv(name, value)
	}
	result := runHelper(context.Background(), Request{Executable: os.Args[0], Args: []string{"env"}})
	if result.TechnicalError != nil {
		t.Fatalf("result: %+v", result)
	}
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_CONFIG_GLOBAL"} {
		if strings.Contains(result.Stdout, name+"=") {
			t.Fatalf("redirecting variable leaked to child: %q", result.Stdout)
		}
	}
	if !strings.Contains(result.Stdout, "DIFFMILL_TEST_ENV=kept") {
		t.Fatalf("ordinary environment was not preserved: %q", result.Stdout)
	}
}

func TestRunReportsStartErrorAndNoGlobalChdir(t *testing.T) {
	before, _ := os.Getwd()
	r := Run(context.Background(), Request{Executable: filepath.Join(t.TempDir(), "missing")})
	after, _ := os.Getwd()
	if r.TechnicalError == nil || r.ExitCode != -1 {
		t.Fatalf("start: %+v", r)
	}
	if before != after {
		t.Fatalf("working directory changed: %q -> %q", before, after)
	}
}
