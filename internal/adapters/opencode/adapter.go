package opencode

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Sergionius/diffmill/internal/adapters/process"
	"github.com/Sergionius/diffmill/internal/adapters/prompts"
	"github.com/Sergionius/diffmill/internal/engine"
)

const defaultExecutable = "opencode"

const (
	readOnlyAgent = "plan"
	writeAgent    = "build"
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

// NewWithModel constructs an adapter with an explicit OpenCode model.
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
	text, err := a.call(ctx, req.Workdir, prompt, readOnlyAgent)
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
	text, err := a.call(ctx, req.Workdir, prompt, writeAgent)
	return engine.DeveloperResult{Summary: text}, err
}

func (a Adapter) Review(ctx context.Context, req engine.ReviewRequest) (engine.ReviewResult, error) {
	prompt, err := prompts.Review(req)
	if err != nil {
		return engine.ReviewResult{}, err
	}
	text, err := a.call(ctx, req.Workdir, prompt, readOnlyAgent)
	return engine.ReviewResult{Raw: text}, err
}

func (a Adapter) call(ctx context.Context, workdir, prompt, agent string) (string, error) {
	if strings.TrimSpace(workdir) == "" {
		return "", errors.New("OpenCode workdir is required")
	}
	if a.modelSet && strings.TrimSpace(a.model) == "" {
		return "", errors.New("OpenCode model is required")
	}
	if strings.TrimSpace(prompt) == "" {
		return "", errors.New("OpenCode prompt is required")
	}
	activity := make(chan process.ActivityEvent, 32)
	parsed := newStreamWithModel(a.model, activity)
	parsed.progress = engine.ProgressSink(ctx)
	result := a.runner.Run(ctx, process.Request{
		Executable: a.executable,
		// A run without --continue or --session creates a fresh session. The
		// prompt is a positional argument: run --help documents message...;
		// stdin is not a documented prompt transport.
		Args:     opencodeArgs(a.model, agent, prompt),
		Dir:      workdir,
		Activity: activity,
		Watchdog: true,
		StdoutRecord: func(line []byte) error {
			return parsed.record(line)
		},
	})
	close(activity)
	if result.TechnicalError != nil {
		return "", opencodeProcessError(result.TechnicalError)
	}
	if result.ExitKind != process.ExitNormal || result.ExitCode != 0 {
		return "", fmt.Errorf("OpenCode process ended with %s (exit %d)", exitKind(result.ExitKind), result.ExitCode)
	}
	if err := parsed.validate(); err != nil {
		return "", err
	}
	return parsed.final.String(), nil
}

func opencodeArgs(model, agent, prompt string) []string {
	args := []string{"run", "--format", "json"}
	if model != "" {
		args = append(args, "--model", model)
	}
	return append(args, "--agent", agent, prompt)
}

func opencodeProcessError(err error) error {
	switch {
	case errors.Is(err, process.ErrCallTimeout):
		return engine.ErrCallTimeout
	case errors.Is(err, process.ErrInactivityTimeout):
		return engine.ErrInactivityTimeout
	case errors.Is(err, process.ErrActiveToolTimeout):
		return engine.ErrActiveToolTimeout
	default:
		return fmt.Errorf("OpenCode process: %w", err)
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
