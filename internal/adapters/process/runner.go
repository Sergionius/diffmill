// Package process provides bounded, shell-free execution of external programs.
package process

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// DefaultMaxStdoutRecordBytes bounds one streamed stdout record.
	DefaultMaxStdoutRecordBytes = 1 << 20
	// DefaultMaxOutputBytes bounds each captured output stream.
	DefaultMaxOutputBytes = 16 << 20
)

// StdinMode describes how stdin is attached to a process.
type StdinMode uint8

const (
	StdinAbsent StdinMode = iota
	StdinOptional
	StdinRequired
)

// StdinSpec is the input supplied to a process. KeepOpen is intended for a
// bidirectional protocol; the caller must close the returned process stdin
// through the streaming API before waiting for a protocol final response.
type StdinSpec struct {
	Mode     StdinMode
	Data     []byte
	KeepOpen bool
	// OnOpen is used by a bidirectional protocol to write commands and then
	// close stdin at its protocol-defined point. It runs in the stdin worker.
	OnOpen func(io.WriteCloser) error
	// OnOpenContext is the cancellation-aware form used by protocols that keep
	// stdin open until a response arrives. The context includes watchdog causes.
	OnOpenContext func(context.Context, io.WriteCloser) error
}

// Request contains all process parameters. Args are passed directly to
// Executable; no shell, quoting, expansion, or global directory change is
// involved.
type Request struct {
	Executable string
	Args       []string
	Dir        string
	Stdin      StdinSpec
	// Activity is used by agent protocols to report confirmed progress and
	// tool lifecycle events. It is ignored unless Watchdog is enabled.
	Activity <-chan ActivityEvent
	Watchdog bool

	// StdoutRecord is called synchronously, in the stdout reader goroutine,
	// for each newline-delimited record (or the final unterminated record).
	StdoutRecord func([]byte) error
	MaxRecord    int
	MaxStdout    int
	MaxStderr    int
}

// StdinResult records the outcome of transmitting the requested input.
type StdinResult struct {
	Mode           StdinMode
	Bytes          int
	Complete       bool
	Closed         bool
	TechnicalError error
}

// ExitKind distinguishes process termination from launch and transport failures.
type ExitKind uint8

const (
	ExitUnknown ExitKind = iota
	ExitNormal
	ExitSignaled
	ExitNotStarted
	ExitCanceled
	ExitTransportError
)

// Result is returned even for process and transport failures. ExitCode is -1
// when the process did not produce an exit status.
type Result struct {
	ExitCode       int
	ExitKind       ExitKind
	Stdout         string
	Stderr         string
	Stdin          StdinResult
	TechnicalError error
}

// Runner executes one process invocation with explicitly injected timeout
// values. The zero value uses the production M2 policy.
type Runner struct{ Policy TimeoutPolicy }

func NewRunner(policy TimeoutPolicy) Runner { return Runner{Policy: policy.withDefaults()} }

// Run executes req and waits exactly once for the process and its I/O workers.
func (r Runner) Run(ctx context.Context, req Request) Result {
	return runWithPolicy(ctx, req, r.Policy.withDefaults())
}

// Run is the package-level convenience form of Runner.Run.
func Run(ctx context.Context, req Request) Result {
	return runWithPolicy(ctx, req, DefaultTimeoutPolicy())
}

func runWithPolicy(ctx context.Context, req Request, policy TimeoutPolicy) Result {
	result := Result{ExitCode: -1, ExitKind: ExitUnknown, Stdin: StdinResult{Mode: req.Stdin.Mode}}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := validateProcessTreeSupport(); err != nil {
		result.ExitKind = ExitNotStarted
		result.TechnicalError = err
		return result
	}
	if req.Executable == "" {
		result.ExitKind = ExitNotStarted
		result.TechnicalError = errors.New("process executable is empty")
		return result
	}
	if req.Stdin.Mode == StdinAbsent && len(req.Stdin.Data) != 0 {
		result.ExitKind = ExitNotStarted
		result.TechnicalError = errors.New("stdin data supplied with absent stdin")
		return result
	}
	maxRecord := req.MaxRecord
	if maxRecord <= 0 {
		maxRecord = DefaultMaxStdoutRecordBytes
	}
	maxStdout, maxStderr := req.MaxStdout, req.MaxStderr
	if maxStdout <= 0 {
		maxStdout = DefaultMaxOutputBytes
	}
	if maxStderr <= 0 {
		maxStderr = DefaultMaxOutputBytes
	}

	if err := ctx.Err(); err != nil {
		result.ExitKind = ExitCanceled
		result.TechnicalError = err
		return result
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	watchPolicy := policy
	if !req.Watchdog {
		watchPolicy.InactivityTimeout = 0
		watchPolicy.ActiveToolTimeout = 0
	}
	watchCtx, stopWatchdog := NewWatchdog(watchPolicy).Start(runCtx, req.Activity)
	defer stopWatchdog()
	cmd := exec.Command(req.Executable, req.Args...)
	cmd.Dir = req.Dir
	// Do not let inherited Git environment variables redirect a check or an
	// agent away from the explicit working directory. Git itself is still free
	// to use ordinary inherited environment such as PATH and locale.
	cmd.Env = sanitizedEnvironment(os.Environ())
	configureProcessTree(cmd)

	var stdin io.WriteCloser
	if req.Stdin.Mode != StdinAbsent {
		var err error
		stdin, err = cmd.StdinPipe()
		if err != nil {
			result.ExitKind = ExitNotStarted
			result.TechnicalError = fmt.Errorf("create stdin pipe: %w", err)
			return result
		}
	}
	// Own the read ends: cmd.Wait closes StdoutPipe/StderrPipe even when
	// the reader has not yet consumed the last protocol record.
	stdout, stdoutWriter, err := os.Pipe()
	if err != nil {
		result.ExitKind = ExitNotStarted
		result.TechnicalError = fmt.Errorf("create stdout pipe: %w", err)
		return result
	}
	defer stdout.Close()
	defer stdoutWriter.Close()
	stderr, stderrWriter, err := os.Pipe()
	if err != nil {
		result.TechnicalError = fmt.Errorf("create stderr pipe: %w", err)
		return result
	}
	defer stderr.Close()
	defer stderrWriter.Close()
	cmd.Stdout, cmd.Stderr = stdoutWriter, stderrWriter
	if err := cmd.Start(); err != nil {
		result.ExitKind = ExitNotStarted
		if ctxErr := ctx.Err(); ctxErr != nil {
			result.ExitKind = ExitCanceled
			result.TechnicalError = ctxErr
		} else {
			result.TechnicalError = fmt.Errorf("start %q: %w", req.Executable, err)
		}
		return result
	}

	_ = stdoutWriter.Close()
	_ = stderrWriter.Close()
	tree, treeErr := newProcessTree(cmd.Process.Pid, policy.GracePeriod)
	if treeErr != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		result.ExitKind = ExitTransportError
		result.TechnicalError = treeErr
		return result
	}
	var stopOnce sync.Once
	var stopErr error
	stopTree := func() { stopOnce.Do(func() { stopErr = tree.stopProcessesOnce() }) }
	go func() {
		select {
		case <-watchCtx.Done():
			stopTree()
		case <-tree.done:
		}
	}()

	var readers, writers sync.WaitGroup
	var mu sync.Mutex
	var streamErr error
	setStreamErr := func(err error) {
		if err == nil {
			return
		}
		mu.Lock()
		if streamErr == nil {
			streamErr = err
			cancel()
		}
		mu.Unlock()
	}
	var out, errOut strings.Builder
	readers.Add(2)
	go func() {
		defer readers.Done()
		setStreamErr(readStdout(stdout, &out, maxStdout, maxRecord, req.StdoutRecord))
	}()
	go func() { defer readers.Done(); setStreamErr(readOutput(stderr, &errOut, maxStderr)) }()

	if stdin != nil {
		writers.Add(1)
		go func() {
			defer writers.Done()
			defer func() { _ = stdin.Close(); result.Stdin.Closed = true }()
			if req.Stdin.OnOpenContext != nil {
				if callbackErr := req.Stdin.OnOpenContext(watchCtx, stdin); callbackErr != nil {
					result.Stdin.TechnicalError = fmt.Errorf("stdin callback: %w", callbackErr)
					setStreamErr(result.Stdin.TechnicalError)
				}
				return
			}
			if req.Stdin.OnOpen != nil {
				if callbackErr := req.Stdin.OnOpen(stdin); callbackErr != nil {
					result.Stdin.TechnicalError = fmt.Errorf("stdin callback: %w", callbackErr)
					setStreamErr(result.Stdin.TechnicalError)
				}
				return
			}
			if req.Stdin.KeepOpen {
				<-watchCtx.Done()
				return
			}
			n, writeErr := stdin.Write(req.Stdin.Data)
			result.Stdin.Bytes = n
			if writeErr == nil && n == len(req.Stdin.Data) {
				result.Stdin.Complete = true
				return
			}
			if (errors.Is(writeErr, io.ErrClosedPipe) || errors.Is(writeErr, syscall.EPIPE) || errors.Is(writeErr, os.ErrClosed)) && req.Stdin.Mode == StdinOptional {
				return
			}
			if writeErr == nil && n != len(req.Stdin.Data) {
				writeErr = io.ErrShortWrite
			}
			if writeErr != nil {
				result.Stdin.TechnicalError = fmt.Errorf("write stdin: %w", writeErr)
				setStreamErr(result.Stdin.TechnicalError)
			}
		}()
	}

	waitErr := cmd.Wait()
	stopTree()
	// Drain final output before releasing a kept-open RPC callback. An
	// undiscovered descendant may still hold a writer; never accept truncation.
	drain := time.AfterFunc(policy.GracePeriod+time.Second, func() {
		_ = stdout.Close()
		_ = stderr.Close()
	})
	readers.Wait()
	if !drain.Stop() {
		setStreamErr(errors.New("process output did not close after exit"))
	}
	cancel()
	writers.Wait()
	result.Stdout, result.Stderr = out.String(), errOut.String()
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
			result.ExitKind = ExitNormal
			if status, ok := exitErr.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
				result.ExitKind = ExitSignaled
			}
		}
	} else {
		result.ExitCode, result.ExitKind = 0, ExitNormal
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		result.ExitKind = ExitCanceled
		result.TechnicalError = ctxErr
	} else if cause := context.Cause(watchCtx); cause != nil && !errors.Is(cause, context.Canceled) {
		result.ExitKind = ExitTransportError
		result.TechnicalError = cause
	} else {
		mu.Lock()
		result.TechnicalError = streamErr
		mu.Unlock()
		if result.TechnicalError == nil && result.Stdin.TechnicalError != nil {
			result.TechnicalError = result.Stdin.TechnicalError
		}
		if result.TechnicalError == nil {
			result.TechnicalError = tree.observationError()
		}
		if result.TechnicalError == nil && stopErr != nil {
			result.TechnicalError = stopErr
		}
		if result.TechnicalError != nil {
			result.ExitKind = ExitTransportError
		}
	}
	return result
}

var ErrOutputLimit = errors.New("process output limit")

func readStdout(r io.Reader, dst *strings.Builder, maxOutput, maxRecord int, callback func([]byte) error) error {
	br := bufio.NewReader(r)
	total := 0
	for {
		record, err := br.ReadBytes('\n')
		if len(record) > 0 {
			total += len(record)
			if total > maxOutput {
				return fmt.Errorf("%w: stdout exceeds %d bytes", ErrOutputLimit, maxOutput)
			}
			if len(record) > maxRecord {
				return fmt.Errorf("%w: stdout record exceeds %d bytes", ErrOutputLimit, maxRecord)
			}
			_, _ = dst.Write(record)
			if callback != nil {
				payload := record
				if payload[len(payload)-1] == '\n' {
					payload = payload[:len(payload)-1]
				}
				if err := callback(payload); err != nil {
					return fmt.Errorf("stdout callback: %w", err)
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, os.ErrClosed) {
				return nil
			}
			return fmt.Errorf("read stdout: %w", err)
		}
	}
}

var redirectedGitEnvPrefixes = []string{
	"GIT_DIR=",
	"GIT_WORK_TREE=",
	"GIT_INDEX_FILE=",
	"GIT_COMMON_DIR=",
	"GIT_OBJECT_DIRECTORY=",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES=",
	"GIT_CONFIG=",
	"GIT_CONFIG_SYSTEM=",
	"GIT_CONFIG_GLOBAL=",
	"GIT_CONFIG_COUNT=",
	"GIT_CONFIG_KEY_",
	"GIT_CONFIG_VALUE_",
	"GIT_CONFIG_PARAMETERS=",
}

func sanitizedEnvironment(environment []string) []string {
	result := make([]string, 0, len(environment))
	for _, value := range environment {
		redirected := false
		for _, prefix := range redirectedGitEnvPrefixes {
			if strings.HasPrefix(value, prefix) {
				redirected = true
				break
			}
		}
		if !redirected {
			result = append(result, value)
		}
	}
	return result
}

func readOutput(r io.Reader, dst *strings.Builder, max int) error {
	limited := io.LimitReader(r, int64(max)+1)
	data, err := io.ReadAll(limited)
	if len(data) > max {
		return fmt.Errorf("%w: stderr exceeds %d bytes", ErrOutputLimit, max)
	}
	_, _ = dst.Write(data)
	if err != nil && !errors.Is(err, os.ErrClosed) {
		return fmt.Errorf("read stderr: %w", err)
	}
	return nil
}
