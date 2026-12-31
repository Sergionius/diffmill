package codex

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Sergionius/diffmill/internal/adapters/process"
	"github.com/Sergionius/diffmill/internal/adapters/prompts"
	"github.com/Sergionius/diffmill/internal/engine"
)

const defaultExecutable = "codex"

const (
	sandboxReadOnly       = "read-only"
	sandboxWorkspaceWrite = "workspace-write"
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

// NewWithModel constructs an adapter with an explicit Codex model.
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
	text, err := a.call(ctx, req.Workdir, prompt, sandboxReadOnly)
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
	text, err := a.call(ctx, req.Workdir, prompt, sandboxWorkspaceWrite)
	return engine.DeveloperResult{Summary: text}, err
}

func (a Adapter) Review(ctx context.Context, req engine.ReviewRequest) (engine.ReviewResult, error) {
	prompt, err := prompts.Review(req)
	if err != nil {
		return engine.ReviewResult{}, err
	}
	text, err := a.call(ctx, req.Workdir, prompt, sandboxReadOnly)
	return engine.ReviewResult{Raw: text}, err
}

func (a Adapter) call(ctx context.Context, workdir, prompt, sandbox string) (string, error) {
	if strings.TrimSpace(workdir) == "" {
		return "", errors.New("Codex workdir is required")
	}
	if a.modelSet && strings.TrimSpace(a.model) == "" {
		return "", errors.New("Codex model is required")
	}
	activity := make(chan process.ActivityEvent, 32)
	parsed := newStreamWithModel(a.model, activity)
	parsed.progress = engine.ProgressSink(ctx)
	result := a.runner.Run(ctx, process.Request{
		Executable: a.executable,
		Args:       codexArgs(a.model, sandbox),
		Dir:        workdir,
		Activity:   activity,
		Watchdog:   true,
		Stdin: process.StdinSpec{
			Mode: process.StdinRequired,
			Data: []byte(prompt),
		},
		StdoutRecord: func(line []byte) error { return parsed.record(line) },
	})
	close(activity)
	if result.TechnicalError != nil {
		return "", codexProcessError(result.TechnicalError)
	}
	if result.Stdin.TechnicalError != nil || !result.Stdin.Complete {
		if result.Stdin.TechnicalError != nil {
			return "", fmt.Errorf("Codex stdin: %w", result.Stdin.TechnicalError)
		}
		return "", errors.New("Codex prompt was not fully transmitted")
	}
	if result.ExitKind != process.ExitNormal || result.ExitCode != 0 {
		return "", fmt.Errorf("Codex process ended with %s (exit %d)", codexExitKind(result.ExitKind), result.ExitCode)
	}
	if err := parsed.validate(); err != nil {
		return "", err
	}
	return parsed.final, nil
}

func codexArgs(model, sandbox string) []string {
	args := []string{"exec", "--json", "--ephemeral"}
	if model != "" {
		args = append(args, "--model", model)
	}
	return append(args, "--sandbox", sandbox, "-")
}

func codexProcessError(err error) error {
	switch {
	case errors.Is(err, process.ErrCallTimeout):
		return engine.ErrCallTimeout
	case errors.Is(err, process.ErrInactivityTimeout):
		return engine.ErrInactivityTimeout
	case errors.Is(err, process.ErrActiveToolTimeout):
		return engine.ErrActiveToolTimeout
	default:
		return fmt.Errorf("Codex process: %w", err)
	}
}

func codexExitKind(kind process.ExitKind) string {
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
