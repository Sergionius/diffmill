package engine

import (
	"context"
	"time"
)

// Publication is separate from the durable decision on the reviewed code.
type Publication struct {
	Status string `json:"status"`
	Commit string `json:"commit,omitempty"`
}

func (p Publication) Failed() bool {
	return p.Status != "" && p.Status != "committed" && p.Status != "pushed"
}

type Publisher interface {
	Commit(context.Context, Baseline, Snapshot, []string, RunID) (string, error)
	PushEnabled() bool
	Push(context.Context, string) error
}

func (s *runState) publish(ctx context.Context) Publication {
	pub := s.deps.Publisher
	record := s.deps.RecordPublication
	result := Publication{Status: "committing"}
	if record == nil || record(s.runID, result) != nil {
		return Publication{Status: "publication_unknown"}
	}
	step := func(stage StageKind, call func(context.Context) error) bool {
		emit := ProgressSink(ctx)
		if emit != nil {
			emit(Progress{Stage: stage, Status: InvocationStarted})
		}
		timeout := s.deps.RunConfig.StepTimeout
		if timeout <= 0 {
			timeout = 15 * time.Minute
		}
		c, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		err := call(c)
		status := InvocationConfirmed
		if err != nil {
			status = InvocationTechnicalError
		}
		if emit != nil {
			emit(Progress{Stage: stage, Status: status})
		}
		return err == nil
	}
	ok := step("commit", func(c context.Context) error {
		var err error
		result.Commit, err = pub.Commit(c, s.baseline, s.expected, s.paths, s.runID)
		return err
	})
	switch {
	case !ok:
		result.Status = "commit_failed"
	case !pub.PushEnabled():
		result.Status = "committed"
	default:
		result.Status = "pushing"
		if record(s.runID, result) != nil {
			result.Status = "publication_unknown"
			return result
		}
		if step("push", func(c context.Context) error { return pub.Push(c, result.Commit) }) {
			result.Status = "pushed"
		} else {
			result.Status = "push_failed"
		}
	}
	if record(s.runID, result) != nil {
		result.Status = "publication_unknown"
	}
	return result
}
