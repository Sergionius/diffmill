package engine

import (
	"context"

	"github.com/Sergionius/diffmill/internal/domain"
)

// Progress is transient, never a source of workflow decisions or a durable log.
// A stage has one start and one outcome. Tool and assistant updates are optional.
type Progress struct {
	Stage                           StageKind
	Status                          InvocationStatus
	Attempt, CheckNumber, ExitCode  int
	TaskIndex, TaskCount, FixNumber int
	MissingOutputs                  int
	Skipped                         bool
	Comparison                      string
	Verdict                         domain.Verdict
	Findings                        []string
	Tool, Path, Message             string
	Command, Pattern                string // untrusted, terminal previews only
}

type progressKey struct{}

func WithProgress(ctx context.Context, emit func(Progress)) context.Context {
	return context.WithValue(ctx, progressKey{}, emit)
}

func ProgressSink(ctx context.Context) func(Progress) {
	emit, _ := ctx.Value(progressKey{}).(func(Progress))
	return emit
}

func (s *runState) reportCompletion(ctx context.Context, result StageResult) {
	status := result.Status
	emit := ProgressSink(ctx)
	if emit == nil || status == InvocationFinal {
		return
	}
	e := Progress{Status: status}
	if fix := result.Checkpoint.FixContext; fix != nil {
		e.MissingOutputs = len(fix.MissingOutputs)
	}
	if status == InvocationConfirmed && len(s.history) > 0 {
		record := s.history[len(s.history)-1]
		if c := record.Check; c != nil {
			e.ExitCode, e.Skipped = c.ExitCode, c.Skipped
			if c.Comparison != nil {
				e.Comparison = string(c.Comparison.Kind)
			}
		}
		if r := record.Review; r != nil {
			e.Verdict, e.Findings = r.Verdict, r.Findings
		}
	}
	emit(e)
}
