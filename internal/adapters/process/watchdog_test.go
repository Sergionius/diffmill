package process

import (
	"context"
	"errors"
	"testing"
	"time"
)

func waitCause(t *testing.T, ctx context.Context) error {
	t.Helper()
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-time.After(time.Second):
		t.Fatal("watchdog did not fire")
		return nil
	}
}

func TestWatchdogIndependentDeadlines(t *testing.T) {
	events := make(chan ActivityEvent, 8)
	ctx, stop := NewWatchdog(TimeoutPolicy{CallTimeout: 120 * time.Millisecond, InactivityTimeout: 35 * time.Millisecond, ActiveToolTimeout: 50 * time.Millisecond}).Start(context.Background(), events)
	if cause := waitCause(t, ctx); !errors.Is(cause, ErrInactivityTimeout) {
		t.Fatalf("cause=%v", cause)
	}
	stop()

	events = make(chan ActivityEvent, 8)
	ctx, stop = NewWatchdog(TimeoutPolicy{CallTimeout: 150 * time.Millisecond, InactivityTimeout: 25 * time.Millisecond, ActiveToolTimeout: 40 * time.Millisecond}).Start(context.Background(), events)
	events <- ActivityEvent{Kind: ActivityToolStarted, ToolID: "a"}
	if cause := waitCause(t, ctx); !errors.Is(cause, ErrActiveToolTimeout) {
		t.Fatalf("tool cause=%v", cause)
	}
	stop()
}

func TestWatchdogProgressAndMultipleTools(t *testing.T) {
	events := make(chan ActivityEvent, 16)
	ctx, stop := NewWatchdog(TimeoutPolicy{CallTimeout: 300 * time.Millisecond, InactivityTimeout: 45 * time.Millisecond, ActiveToolTimeout: 90 * time.Millisecond}).Start(context.Background(), events)
	defer stop()
	events <- ActivityEvent{Kind: ActivityToolStarted, ToolID: "slow"}
	time.Sleep(20 * time.Millisecond)
	events <- ActivityEvent{Kind: ActivityToolStarted, ToolID: "other"}
	// Tool output is not progress for the active-tool deadline.
	events <- ActivityEvent{Kind: ActivityProgress, ToolID: "slow"}
	time.Sleep(45 * time.Millisecond)
	select {
	case <-ctx.Done():
		t.Fatalf("context ended while the first tool was still active: %v", context.Cause(ctx))
	default:
	}
	events <- ActivityEvent{Kind: ActivityToolFinished, ToolID: "other"}
	events <- ActivityEvent{Kind: ActivityToolFinished, ToolID: "slow"}
	if cause := waitCause(t, ctx); !errors.Is(cause, ErrInactivityTimeout) {
		t.Fatalf("post-tool cause=%v", cause)
	}
}

func TestWatchdogOverallDeadlineIgnoresProgress(t *testing.T) {
	events := make(chan ActivityEvent, 32)
	ctx, stop := NewWatchdog(TimeoutPolicy{CallTimeout: 55 * time.Millisecond, InactivityTimeout: 20 * time.Millisecond, ActiveToolTimeout: 200 * time.Millisecond}).Start(context.Background(), events)
	defer stop()
	for ctx.Err() == nil {
		events <- ActivityEvent{Kind: ActivityProgress}
		time.Sleep(5 * time.Millisecond)
	}
	if cause := context.Cause(ctx); !errors.Is(cause, ErrCallTimeout) {
		t.Fatalf("cause=%v", cause)
	}
}

func TestWatchdogCancellationWins(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	ctx, stop := NewWatchdog(TimeoutPolicy{CallTimeout: time.Second}).Start(parent, nil)
	cancel()
	if cause := waitCause(t, ctx); !errors.Is(cause, context.Canceled) {
		t.Fatalf("cause=%v", cause)
	}
	stop()
}
