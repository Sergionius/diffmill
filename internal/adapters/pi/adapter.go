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
	model      string
	modelSet   bool
	effort     *string
	runner     process.Runner
}

func New(executable string, runner process.Runner) Adapter {
	return newAdapter(executable, "", false, nil, runner)
}

// NewWithModel constructs an adapter with an explicit, qualified Pi model.
func NewWithModel(executable, model string, runner process.Runner) Adapter {
	return newAdapter(executable, model, true, nil, runner)
}

func NewWithModelAndEffort(executable, model string, effort *string, runner process.Runner) Adapter {
	return newAdapter(executable, model, true, effort, runner)
}

func newAdapter(executable, model string, modelSet bool, effort *string, runner process.Runner) Adapter {
	if executable == "" {
		executable = defaultExecutable
	}
	return Adapter{executable: executable, model: model, modelSet: modelSet, effort: effort, runner: runner}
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
	if a.modelSet {
		if strings.TrimSpace(a.model) == "" {
			return "", errors.New("Pi model is required")
		}
		if !strings.Contains(a.model, "/") {
			return "", errors.New("Pi model must use a provider/model identifier")
		}
	}
	command, err := json.Marshal(map[string]any{"id": id, "type": "prompt", "message": prompt})
	if err != nil {
		return "", fmt.Errorf("encode Pi prompt: %w", err)
	}
	command = append(command, '\n')
	activity := make(chan process.ActivityEvent, 32)
	parsed := newStreamWithModel(id, a.model, activity)
	parsed.progress = engine.ProgressSink(ctx)
	// Only the stdout worker owns parsed. Validate after both workers join.
	settled := make(chan struct{})
	finish := sync.OnceFunc(func() { close(settled) })
	result := a.runner.Run(ctx, process.Request{
		Executable: a.executable,
		Args:       piArgsWithEffort(a.model, a.effort, tools),
		Dir:        workdir,
		Activity:   activity,
		Watchdog:   true,
		Stdin: process.StdinSpec{
			Mode:     process.StdinRequired,
			KeepOpen: true,
			OnOpenContext: func(runCtx context.Context, stdin io.WriteCloser) error {
				if _, err := stdin.Write(command); err != nil {
					return fmt.Errorf("write Pi prompt: %w", err)
				}
				select {
				case <-settled:
				case <-runCtx.Done():
				}
				return nil
			},
		},
		StdoutRecord: func(line []byte) error {
			err := parsed.record(line)
			if err != nil {
				return fmt.Errorf("%w: %w", engine.ProviderProtocol, err)
			}
			if parsed.settled {
				finish()
			}
			return nil
		},
	})
	close(activity)
	if result.TechnicalError != nil {
		switch {
		case errors.Is(result.TechnicalError, process.ErrCallTimeout):
			return "", engine.ErrCallTimeout
		case errors.Is(result.TechnicalError, process.ErrInactivityTimeout):
			return "", engine.ErrInactivityTimeout
		case errors.Is(result.TechnicalError, process.ErrActiveToolTimeout):
			return "", engine.ErrActiveToolTimeout
		case errors.Is(result.TechnicalError, process.ErrOutputLimit):
			return "", engine.ProviderOutputLimit
		case errors.Is(result.TechnicalError, engine.ProviderProtocol):
			return "", result.TechnicalError
		}
		return "", fmt.Errorf("%w: Pi process: %w", engine.ProviderTransport, result.TechnicalError)
	}
	if result.ExitKind != process.ExitNormal || result.ExitCode != 0 {
		return "", fmt.Errorf("%w: Pi process ended with %s (exit %d)", engine.ProviderExit, piExitKind(result.ExitKind), result.ExitCode)
	}
	if err := parsed.validate(); err != nil {
		var failure engine.ProviderFailure
		if errors.As(err, &failure) {
			return "", err
		}
		return "", fmt.Errorf("%w: %w", engine.ProviderProtocol, err)
	}
	return parsed.final, nil
}

func piArgs(model string, tools []string) []string { return piArgsWithEffort(model, nil, tools) }

func piArgsWithEffort(model string, effort *string, tools []string) []string {
	args := []string{"--mode", "rpc", "--no-session", "--no-extensions", "--no-mcp", "--no-skills", "--no-prompt-templates", "--no-context-files"}
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort != nil {
		args = append(args, "--thinking", *effort)
	}
	return append(args, "--tools", strings.Join(tools, ","))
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
