package process

import (
	"context"
	"errors"
	"fmt"

	"github.com/Sergionius/diffmill/internal/engine"
)

// Checker executes one explicitly configured argv in the requested directory.
// It deliberately has no command discovery, shell, or diagnostic policy: the
// engine owns check ordering and decides how much output is safe to forward.
type Checker struct {
	runner Runner
}

func NewChecker(runner Runner) Checker { return Checker{runner: runner} }

var _ engine.Checker = Checker{}

func (c Checker) Check(ctx context.Context, req engine.CheckRequest) (engine.CheckResult, error) {
	if len(req.Check.Argv) == 0 || req.Check.Argv[0] == "" {
		return engine.CheckResult{}, errors.New("check command argv is empty")
	}

	argv := append([]string(nil), req.Check.Argv...)
	result := c.runner.Run(ctx, Request{
		Executable: argv[0],
		Args:       argv[1:],
		Dir:        req.Workdir,
		Stdin:      StdinSpec{Mode: StdinAbsent},
	})
	check := engine.CheckResult{
		Argv:           argv,
		ExitCode:       result.ExitCode,
		Stdout:         result.Stdout,
		Stderr:         result.Stderr,
		OutputComplete: result.TechnicalError == nil,
	}
	if result.TechnicalError != nil {
		return check, fmt.Errorf("check process: %w", result.TechnicalError)
	}
	switch result.ExitKind {
	case ExitNormal:
		// A non-zero exit is the command's quality verdict, not a transport
		// failure. The engine may use its output to request a fix.
		return check, nil
	case ExitNotStarted, ExitSignaled, ExitCanceled, ExitTransportError, ExitUnknown:
		return check, fmt.Errorf("check process ended as %s", exitKindName(result.ExitKind))
	default:
		return check, fmt.Errorf("check process ended with unknown state %d", result.ExitKind)
	}
}

func exitKindName(kind ExitKind) string {
	switch kind {
	case ExitNotStarted:
		return "not started"
	case ExitSignaled:
		return "signaled"
	case ExitCanceled:
		return "canceled"
	case ExitTransportError:
		return "transport error"
	case ExitNormal:
		return "normal"
	default:
		return "unknown"
	}
}
