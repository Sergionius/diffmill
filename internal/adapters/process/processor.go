package process

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

// ProcessorFailureKind identifies failures of the processor protocol without
// exposing its output to callers or public reports.
type ProcessorFailureKind string

const (
	ProcessorNotStarted  ProcessorFailureKind = "not_started"
	ProcessorTimeout     ProcessorFailureKind = "timeout"
	ProcessorCanceled    ProcessorFailureKind = "canceled"
	ProcessorStdin       ProcessorFailureKind = "stdin"
	ProcessorProtocol    ProcessorFailureKind = "protocol"
	ProcessorNonZeroExit ProcessorFailureKind = "non_zero_exit"
	ProcessorCheckInput  ProcessorFailureKind = "invalid_check_input"
)

type ProcessorFailure struct {
	Kind ProcessorFailureKind
	Err  error
}

func (e *ProcessorFailure) Error() string {
	if e == nil {
		return ""
	}
	if e.Err == nil {
		return "processor " + string(e.Kind)
	}
	return "processor " + string(e.Kind) + ": " + e.Err.Error()
}
func (e *ProcessorFailure) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Processor executes a project-supplied evidence processor with a strict,
// shell-free JSON protocol.
type Processor struct{ runner Runner }

func NewProcessor(runner Runner) Processor { return Processor{runner: runner} }

var _ engine.Processor = Processor{}

func (p Processor) Process(ctx context.Context, req engine.ProcessorRequest) (engine.ProcessorResult, error) {
	if len(req.Processor) == 0 || req.Processor[0] == "" {
		return engine.ProcessorResult{}, processorError(ProcessorNotStarted, errors.New("processor argv is empty"))
	}
	if req.Check.ExitCode < 0 || !req.Check.OutputComplete || !utf8.ValidString(req.Check.Stdout) || !utf8.ValidString(req.Check.Stderr) {
		return engine.ProcessorResult{}, processorError(ProcessorCheckInput, errors.New("check result is not a complete representable process result"))
	}
	input, err := marshalEvidenceInput(req.Check)
	if err != nil {
		return engine.ProcessorResult{}, processorError(ProcessorProtocol, err)
	}
	argv := append([]string(nil), req.Processor...)
	result := p.runner.Run(ctx, Request{
		Executable: argv[0],
		Args:       argv[1:],
		Dir:        req.Workdir,
		Stdin:      StdinSpec{Mode: StdinRequired, Data: input},
		MaxStdout:  domain.EvidenceMaxDocumentBytes,
		MaxStderr:  domain.EvidenceMaxDocumentBytes,
	})
	if result.TechnicalError != nil {
		return engine.ProcessorResult{}, processorError(processorFailureKind(result), result.TechnicalError)
	}
	if result.Stdin.Mode != StdinRequired || !result.Stdin.Complete || result.Stdin.Bytes != len(input) {
		return engine.ProcessorResult{}, processorError(ProcessorStdin, errors.New("processor input was not fully delivered"))
	}
	if result.ExitKind != ExitNormal {
		return engine.ProcessorResult{}, processorError(ProcessorProtocol, fmt.Errorf("processor ended as %s", exitKindName(result.ExitKind)))
	}
	if result.ExitCode != 0 {
		return engine.ProcessorResult{}, processorError(ProcessorNonZeroExit, errors.New("processor exited unsuccessfully"))
	}
	report, err := decodeEvidenceReport(result.Stdout, req.Check.ExitCode)
	if err != nil {
		return engine.ProcessorResult{}, processorError(ProcessorProtocol, err)
	}
	return engine.ProcessorResult{Report: report}, nil
}

// Stopping the child can also break an in-flight stdin write. Preserve the
// runner's primary cancellation or timeout regardless of which worker exits first.
func processorFailureKind(result Result) ProcessorFailureKind {
	err := result.TechnicalError
	switch {
	case errors.Is(err, context.Canceled):
		return ProcessorCanceled
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, ErrCallTimeout), errors.Is(err, ErrInactivityTimeout), errors.Is(err, ErrActiveToolTimeout):
		return ProcessorTimeout
	case result.Stdin.TechnicalError != nil:
		return ProcessorStdin
	case result.ExitKind == ExitNotStarted:
		return ProcessorNotStarted
	default:
		return ProcessorProtocol
	}
}

func processorError(kind ProcessorFailureKind, err error) error {
	return &ProcessorFailure{Kind: kind, Err: err}
}
