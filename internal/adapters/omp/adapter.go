package omp

import (
	"context"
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

const defaultExecutable = "omp"

const (
	readOnlyTools = "read,grep,glob"
	writeTools    = "read,grep,glob,write,edit,bash"
)

type Adapter struct {
	executable string
	model      string
	modelSet   bool
	runner     process.Runner
}

func New(executable string, runner process.Runner) Adapter {
	return newAdapter(executable, "", false, runner)
}

// NewWithModel constructs an adapter with an explicit, qualified Oh My Pi model.
func NewWithModel(executable, model string, runner process.Runner) Adapter {
	return newAdapter(executable, model, true, runner)
}

func newAdapter(executable, model string, modelSet bool, runner process.Runner) Adapter {
	if executable == "" {
		executable = defaultExecutable
	}
	return Adapter{executable: executable, model: model, modelSet: modelSet, runner: runner}
}

func NewAdapter(executable string, runner process.Runner) Adapter { return New(executable, runner) }
func NewAdapterWithModel(executable, model string, runner process.Runner) Adapter {
	return NewWithModel(executable, model, runner)
}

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
	switch req.Phase {
	case engine.Implement:
		prompt, err = prompts.Implement(req)
	case engine.Fix:
		prompt, err = prompts.Fix(req)
	default:
		err = fmt.Errorf("unsupported developer phase %q", req.Phase)
	}
	if err != nil {
		return engine.DeveloperResult{}, err
	}
	text, err := a.call(ctx, req.Workdir, prompt, writeTools)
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

func (a Adapter) call(ctx context.Context, workdir, prompt, tools string) (string, error) {
	if strings.TrimSpace(workdir) == "" {
		return "", errors.New("Oh My Pi workdir is required")
	}
	if a.modelSet {
		if strings.TrimSpace(a.model) == "" {
			return "", errors.New("Oh My Pi model is required")
		}
		if !strings.Contains(a.model, "/") {
			return "", errors.New("Oh My Pi model must use a provider/model identifier")
		}
	}
	if strings.TrimSpace(prompt) == "" {
		return "", errors.New("Oh My Pi prompt is required")
	}
	command, err := json.Marshal(map[string]any{"id": "diffmill", "type": "prompt", "message": prompt})
	if err != nil {
		return "", fmt.Errorf("encode Oh My Pi prompt: %w", err)
	}
	activity := make(chan process.ActivityEvent, 32)
	parsed := newStreamWithModel(a.model, activity)
	parsed.progress = engine.ProgressSink(ctx)
	// OMP treats stdin EOF as a shutdown request. Keep the RPC channel open
	// until both final events arrive, regardless of their order.
	done := make(chan struct{})
	finish := sync.OnceFunc(func() { close(done) })
	result := a.runner.Run(ctx, process.Request{
		Executable: a.executable,
		Args:       ompArgs(a.model, tools),
		Dir:        workdir,
		Activity:   activity,
		Watchdog:   true,
		Stdin: process.StdinSpec{
			Mode:     process.StdinRequired,
			KeepOpen: true,
			OnOpenContext: func(runCtx context.Context, stdin io.WriteCloser) error {
				if _, err := stdin.Write(append(command, '\n')); err != nil {
					return fmt.Errorf("write Oh My Pi prompt: %w", err)
				}
				select {
				case <-done:
				case <-runCtx.Done():
				}
				return nil
			},
		},
		StdoutRecord: func(line []byte) error {
			if err := parsed.record(line); err != nil {
				return err
			}
			if parsed.terminal != nil || (parsed.agentDone && parsed.promptDone) {
				finish()
			}
			return nil
		},
	})
	close(activity)
	if result.TechnicalError != nil {
		return "", ompProcessError(result.TechnicalError)
	}
	if result.ExitKind != process.ExitNormal || result.ExitCode != 0 {
		return "", fmt.Errorf("Oh My Pi process ended with %s (exit %d)", exitKind(result.ExitKind), result.ExitCode)
	}
	if err := parsed.validate(); err != nil {
		return "", err
	}
	return parsed.final.String(), nil
}

func ompArgs(model, tools string) []string {
	args := []string{"--mode=rpc", "--no-session", "--no-tools"}
	if model != "" {
		args = append(args, "--model="+model)
	}
	return append(args, "--tools="+tools, "--no-ui")
}

func ompProcessError(err error) error {
	switch {
	case errors.Is(err, process.ErrCallTimeout):
		return engine.ErrCallTimeout
	case errors.Is(err, process.ErrInactivityTimeout):
		return engine.ErrInactivityTimeout
	case errors.Is(err, process.ErrActiveToolTimeout):
		return engine.ErrActiveToolTimeout
	default:
		return fmt.Errorf("Oh My Pi process: %w", err)
	}
}

func exitKind(kind process.ExitKind) string {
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
