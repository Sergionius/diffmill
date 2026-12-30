package pi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/Sergionius/diffmill/internal/adapters/process"
	"github.com/Sergionius/diffmill/internal/adapters/prompts"
	"github.com/Sergionius/diffmill/internal/engine"
)

const defaultExecutable = "pi"

var (
	readOnlyTools  = []string{"read", "grep", "find", "ls"}
	developerTools = []string{"read", "grep", "find", "ls", "bash", "edit", "write"}
)

type Adapter struct {
	executable string
	runner     process.Runner
}

func New(executable string, runner process.Runner) Adapter {
	if executable == "" {
		executable = defaultExecutable
	}
	return Adapter{executable: executable, runner: runner}
}

func NewAdapter(executable string, runner process.Runner) Adapter { return New(executable, runner) }

var (
	_ engine.Planner   = Adapter{}
	_ engine.Developer = Adapter{}
	_ engine.Reviewer  = Adapter{}
)

func (a Adapter) Plan(ctx context.Context, req engine.PlanRequest) (engine.PlanResult, error) {
	prompt, err := prompts.Plan(req)
	if err != nil {
		return engine.PlanResult{}, err
	}
	text, err := a.call(ctx, req.Workdir, prompt, readOnlyTools)
	if err != nil {
		return engine.PlanResult{}, err
	}
	return engine.DecodePlanResult(text)
}

func (a Adapter) Develop(ctx context.Context, req engine.DeveloperRequest) (engine.DeveloperResult, error) {
	var prompt string
	var err error
	if req.Phase == engine.Implement {
		prompt, err = prompts.Implement(req)
	} else if req.Phase == engine.Fix {
		prompt, err = prompts.Fix(req)
	} else {
		err = fmt.Errorf("unsupported developer phase %q", req.Phase)
	}
	if err != nil {
		return engine.DeveloperResult{}, err
	}
	req.Outputs = append([]engine.PlannedOutput(nil), req.Outputs...)
	text, err := a.call(ctx, req.Workdir, prompt, developerTools)
	return engine.DeveloperResult{Summary: text}, err
}

func (a Adapter) Review(ctx context.Context, req engine.ReviewRequest) (engine.ReviewResult, error) {
	prompt, err := prompts.Review(req)
	if err != nil {
		return engine.ReviewResult{}, err
	}
	text, err := a.call(ctx, req.Workdir, prompt, readOnlyTools)
	return engine.ReviewResult{Raw: text}, err
}

func (a Adapter) call(ctx context.Context, workdir, prompt string, tools []string) (string, error) {
	if strings.TrimSpace(workdir) == "" {
		return "", errors.New("Pi workdir is required")
	}
	id, err := requestID()
	if err != nil {
		return "", err
	}
	command, err := json.Marshal(map[string]any{"id": id, "type": "prompt", "message": prompt})
	if err != nil {
		return "", fmt.Errorf("encode Pi prompt: %w", err)
	}
	command = append(command, '\n')
	activity := make(chan process.ActivityEvent, 32)
	parsed := newStream(id, activity)
	type parsedResult struct {
		text string
		err  error
	}
	parsedDone := make(chan parsedResult, 1)
	var finishOnce sync.Once
	finish := func() {
		finishOnce.Do(func() {
			parsedDone <- parsedResult{text: parsed.final, err: parsed.validate()}
		})
	}
	result := a.runner.Run(ctx, process.Request{
		Executable: a.executable,
		Args: []string{
			"--mode", "rpc", "--no-session", "--no-extensions", "--no-mcp",
			"--no-skills", "--no-prompt-templates", "--no-context-files",
			"--tools", strings.Join(tools, ","),
		},
		Dir:      workdir,
		Activity: activity,
		Watchdog: true,
		Stdin: process.StdinSpec{
			Mode:     process.StdinRequired,
			KeepOpen: true,
			OnOpenContext: func(runCtx context.Context, stdin io.WriteCloser) error {
				if _, err := stdin.Write(command); err != nil {
					return fmt.Errorf("write Pi prompt: %w", err)
				}
				select {
				case result := <-parsedDone:
					return result.err
				case <-runCtx.Done():
					return runCtx.Err()
				}
			},
		},
		StdoutRecord: func(line []byte) error {
			err := parsed.record(line)
			if err != nil {
				return err
			}
			if parsed.terminal != nil || parsed.settled {
				finish()
			}
			return nil
		},
	})
	close(activity)
	if result.TechnicalError != nil {
		// A normally exited child can cancel the kept-open stdin worker while
		// its final protocol checks are still being assembled. Preserve the
		// protocol diagnosis in that narrow case; external cancellation remains
		// a technical process failure.
		if ctx.Err() == nil && strings.Contains(result.TechnicalError.Error(), "stdin callback: context canceled") {
			if protocolErr := parsed.validate(); protocolErr != nil {
				return "", protocolErr
			}
		}
		return "", fmt.Errorf("Pi process: %w", result.TechnicalError)
	}
	if result.ExitKind != process.ExitNormal || result.ExitCode != 0 {
		return "", fmt.Errorf("Pi process ended with %s (exit %d)", piExitKind(result.ExitKind), result.ExitCode)
	}
	select {
	case parsedResult := <-parsedDone:
		if parsedResult.err != nil {
			return "", parsedResult.err
		}
		return parsedResult.text, nil
	default:
		// Run has joined stdout, so this fallback is no longer concurrent.
		if err := parsed.validate(); err != nil {
			return "", err
		}
		return parsed.final, nil
	}
}

func requestID() (string, error) {
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", fmt.Errorf("generate Pi request id: %w", err)
	}
	return hex.EncodeToString(data[:]), nil
}

func piExitKind(kind process.ExitKind) string {
	switch kind {
	case process.ExitCanceled:
		return "canceled"
	case process.ExitSignaled:
		return "signaled"
	case process.ExitNotStarted:
		return "not started"
	case process.ExitTransportError:
		return "transport error"
	default:
		return "unexpected exit"
	}
}
