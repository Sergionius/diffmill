package claude

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Sergionius/diffmill/internal/adapters/process"
	"github.com/Sergionius/diffmill/internal/adapters/prompts"
	"github.com/Sergionius/diffmill/internal/engine"
)

const defaultExecutable = "claude"

var (
	readOnlyTools  = []string{"Read", "Glob", "Grep"}
	developerTools = []string{"Read", "Glob", "Grep", "Edit", "Write", "Bash"}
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

// NewWithModel constructs an adapter with an explicit Claude model.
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
		return "", errors.New("Claude workdir is required")
	}
	if a.modelSet && strings.TrimSpace(a.model) == "" {
		return "", errors.New("Claude model is required")
	}
	activity := make(chan process.ActivityEvent, 32)
	parsed := newStreamWithModel(a.model, activity)
	parsed.progress = engine.ProgressSink(ctx)
	result := a.runner.Run(ctx, process.Request{
		Executable: a.executable,
		Args:       claudeArgs(a.model, tools),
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
		return "", claudeProcessError(result.TechnicalError)
	}
	if result.Stdin.TechnicalError != nil || !result.Stdin.Complete {
		if result.Stdin.TechnicalError != nil {
			return "", fmt.Errorf("Claude stdin: %w", result.Stdin.TechnicalError)
		}
		return "", errors.New("Claude prompt was not fully transmitted")
	}
	if result.ExitKind != process.ExitNormal || result.ExitCode != 0 {
		return "", fmt.Errorf("Claude process ended with %s (exit %d)", claudeExitKind(result.ExitKind), result.ExitCode)
	}
	if err := parsed.validate(); err != nil {
		return "", err
	}
	return parsed.final, nil
}

func claudeArgs(model string, tools []string) []string {
	args := []string{
		"--print", "--verbose", "--input-format", "text", "--output-format", "stream-json",
		"--no-session-persistence", "--safe-mode", "--strict-mcp-config",
		"--permission-prompts", "none",
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, "--tools")
	args = append(args, tools...)
	args = append(args, "--allowed-tools")
	args = append(args, tools...)
	return args
}

func claudeProcessError(err error) error {
	switch {
	case errors.Is(err, process.ErrCallTimeout):
		return engine.ErrCallTimeout
	case errors.Is(err, process.ErrInactivityTimeout):
		return engine.ErrInactivityTimeout
	case errors.Is(err, process.ErrActiveToolTimeout):
		return engine.ErrActiveToolTimeout
	default:
		return fmt.Errorf("Claude process: %w", err)
	}
}

func claudeExitKind(kind process.ExitKind) string {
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
