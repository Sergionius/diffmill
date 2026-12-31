package process

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/engine"
)

func TestProcessorRunsStrictExchangeAndPreservesInputFields(t *testing.T) {
	p := NewProcessor(NewRunner(TimeoutPolicy{CallTimeout: 2 * time.Second, GracePeriod: 10 * time.Millisecond}))
	result, err := p.Process(context.Background(), engine.ProcessorRequest{
		Workdir: t.TempDir(), Processor: checkerHelperArgv("processor"),
		Check: engine.CheckResult{ExitCode: 3, Stdout: "command out", Stderr: "command err", OutputComplete: true},
	})
	if err != nil {
		t.Fatalf("processor error: %v", err)
	}
	if result.Report.Version != 1 || len(result.Report.Items) != 1 {
		t.Fatalf("report: %+v", result.Report)
	}
}

func TestProcessorRejectsTechnicalInputAndProcessorFailures(t *testing.T) {
	p := NewProcessor(NewRunner(TimeoutPolicy{CallTimeout: 2 * time.Second, GracePeriod: 10 * time.Millisecond}))
	_, err := p.Process(context.Background(), engine.ProcessorRequest{Processor: checkerHelperArgv("processor"), Check: engine.CheckResult{ExitCode: -1, OutputComplete: false}})
	var failure *ProcessorFailure
	if !errors.As(err, &failure) || failure.Kind != ProcessorCheckInput {
		t.Fatalf("input failure: %v", err)
	}

	_, err = p.Process(context.Background(), engine.ProcessorRequest{Processor: checkerHelperArgv("processor-fail"), Check: engine.CheckResult{OutputComplete: true}})
	if !errors.As(err, &failure) || failure.Kind != ProcessorNonZeroExit {
		t.Fatalf("exit failure: %v", err)
	}
}

func TestProcessorRejectsMalformedReportsAndCancellation(t *testing.T) {
	if _, err := decodeEvidenceReport(``, 0); err == nil {
		t.Fatal("empty report accepted")
	}
	if _, err := decodeEvidenceReport(`{"version":2,"complete":true,"items":[]}`, 0); err == nil {
		t.Fatal("wrong version accepted")
	}
	p := NewProcessor(NewRunner(TimeoutPolicy{CallTimeout: 2 * time.Second, GracePeriod: 10 * time.Millisecond}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := p.Process(ctx, engine.ProcessorRequest{Workdir: t.TempDir(), Processor: checkerHelperArgv("processor"), Check: engine.CheckResult{OutputComplete: true}})
	var failure *ProcessorFailure
	if !errors.As(err, &failure) || failure.Kind != ProcessorCanceled || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel failure: %v", err)
	}
}

func TestProcessorFailureWithBrokenStdin(t *testing.T) {
	for _, tc := range []struct {
		cause error
		want  ProcessorFailureKind
	}{
		{context.Canceled, ProcessorCanceled},
		{context.DeadlineExceeded, ProcessorTimeout},
		{ErrCallTimeout, ProcessorTimeout},
		{ErrInactivityTimeout, ProcessorTimeout},
		{ErrActiveToolTimeout, ProcessorTimeout},
		{io.ErrClosedPipe, ProcessorStdin},
	} {
		result := Result{TechnicalError: tc.cause, Stdin: StdinResult{TechnicalError: io.ErrClosedPipe}}
		if got := processorFailureKind(result); got != tc.want {
			t.Errorf("cause %v with closed stdin: got %s, want %s", tc.cause, got, tc.want)
		}
	}
}
