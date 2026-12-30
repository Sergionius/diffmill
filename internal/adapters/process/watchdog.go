package process

import (
	"context"
	"errors"
	"time"
)

const (
	DefaultCallTimeout       = 15 * time.Minute
	DefaultInactivityTimeout = 2 * time.Minute
	DefaultActiveToolTimeout = 10 * time.Minute
	DefaultGracePeriod       = 3 * time.Second
)

var (
	ErrCallTimeout       = errors.New("process call timeout")
	ErrInactivityTimeout = errors.New("process inactivity timeout")
	ErrActiveToolTimeout = errors.New("process active tool timeout")
)

// TimeoutPolicy contains independent limits for one external invocation.
type TimeoutPolicy struct {
	CallTimeout       time.Duration
	InactivityTimeout time.Duration
	ActiveToolTimeout time.Duration
	GracePeriod       time.Duration
}

func DefaultTimeoutPolicy() TimeoutPolicy {
	return TimeoutPolicy{CallTimeout: DefaultCallTimeout, InactivityTimeout: DefaultInactivityTimeout, ActiveToolTimeout: DefaultActiveToolTimeout, GracePeriod: DefaultGracePeriod}
}

func (p TimeoutPolicy) withDefaults() TimeoutPolicy {
	d := DefaultTimeoutPolicy()
	if p.CallTimeout <= 0 {
		p.CallTimeout = d.CallTimeout
	}
	if p.InactivityTimeout < 0 {
		p.InactivityTimeout = 0
	}
	if p.ActiveToolTimeout < 0 {
		p.ActiveToolTimeout = 0
	}
	if p.GracePeriod <= 0 {
		p.GracePeriod = d.GracePeriod
	}
	return p
}

type ActivityKind uint8

const (
	ActivityProgress ActivityKind = iota + 1
	ActivityToolStarted
	ActivityToolFinished
)

type ActivityEvent struct {
	Kind   ActivityKind
	ToolID string
}

type Watchdog struct{ policy TimeoutPolicy }

func NewWatchdog(policy TimeoutPolicy) Watchdog { return Watchdog{policy: policy.withDefaults()} }

// Start returns a context canceled with a classified cause when a limit fires.
// Progress only resets inactivity while no tool is active. Tool deadlines are
// keyed independently and are never extended by output from another tool.
func (w Watchdog) Start(parent context.Context, events <-chan ActivityEvent) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	policy := w.policy.withDefaults()
	ctx, cancel := context.WithCancelCause(parent)
	go func() {
		defer cancel(nil)
		started := time.Now()
		inactivityAt := time.Time{}
		if policy.InactivityTimeout > 0 {
			inactivityAt = started.Add(policy.InactivityTimeout)
		}
		active := make(map[string]time.Time)
		for {
			next := started.Add(policy.CallTimeout)
			cause := ErrCallTimeout
			if len(active) == 0 && !inactivityAt.IsZero() && inactivityAt.Before(next) {
				next, cause = inactivityAt, ErrInactivityTimeout
			}
			for _, deadline := range active {
				if deadline.Before(next) {
					next, cause = deadline, ErrActiveToolTimeout
				}
			}
			timer := time.NewTimer(time.Until(next))
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				return
			case event, ok := <-events:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				if !ok {
					events = nil
					continue
				}
				switch event.Kind {
				case ActivityProgress:
					if len(active) == 0 && policy.InactivityTimeout > 0 {
						inactivityAt = time.Now().Add(policy.InactivityTimeout)
					}
				case ActivityToolStarted:
					if event.ToolID != "" && policy.ActiveToolTimeout > 0 {
						active[event.ToolID] = time.Now().Add(policy.ActiveToolTimeout)
					}
				case ActivityToolFinished:
					if event.ToolID != "" {
						delete(active, event.ToolID)
					}
					if len(active) == 0 && policy.InactivityTimeout > 0 {
						inactivityAt = time.Now().Add(policy.InactivityTimeout)
					}
				}
			case now := <-timer.C:
				if now.Before(next) {
					continue
				}
				cancel(cause)
				return
			}
		}
	}()
	return ctx, func() { cancel(nil) }
}
