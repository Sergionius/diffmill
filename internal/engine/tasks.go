package engine

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Sergionius/diffmill/internal/domain"
)

// PlanTask depends on all preceding tasks. Outputs name the tracked paths
// first required here, not an allowlist: later tasks may extend shared files.
type PlanTask struct {
	Goal       string   `json:"goal"`
	Acceptance []string `json:"acceptance"`
	Outputs    []string `json:"outputs"`
}

func validTasks(tasks []PlanTask, outputs []PlannedOutput) bool {
	if len(tasks) == 0 {
		return true
	}
	if len(tasks) < 2 || len(tasks) > 32 {
		return false
	}
	remaining := map[string]bool{}
	for _, o := range outputs {
		if o.Kind == TrackedResult {
			remaining[o.Path] = true
		}
	}
	for _, t := range tasks {
		if strings.TrimSpace(t.Goal) == "" || len(t.Acceptance) == 0 || len(t.Outputs) == 0 {
			return false
		}
		for _, criterion := range t.Acceptance {
			if strings.TrimSpace(criterion) == "" {
				return false
			}
		}
		for _, path := range t.Outputs {
			if !remaining[path] {
				return false
			}
			delete(remaining, path)
		}
	}
	return len(remaining) == 0
}

func validTaskCursor(c Checkpoint) bool {
	if len(c.Tasks) == 0 {
		return c.TaskIndex == 0 && c.Attempt == LogicalAttempt(c.FixesUsed)+1
	}
	return validTasks(c.Tasks, c.PlannedOutput) && c.TaskIndex >= 0 && c.TaskIndex <= len(c.Tasks) && c.Attempt > LogicalAttempt(c.FixesUsed) && (c.NextAction != ActionBaseline || c.TaskIndex == 0)
}

// Derive the number of started tasks and the current fix counter from
// confirmed writers rather than trusting a cursor in isolation.
func validTaskHistory(c Checkpoint, history []StageHistoryEntry) bool {
	var writers LogicalAttempt
	var started int
	var fixes FixNumber
	var previous StageKind
	integration := false
	for _, e := range history {
		if e.Status != InvocationConfirmed {
			continue
		}
		switch e.Kind {
		case StageImplement, StageFix:
			writers++
			if e.Attempt != writers {
				return false
			}
			if e.Kind == StageImplement {
				if started > 0 && previous != StageReview {
					return false
				}
				started++
				fixes = 0
			} else {
				if started == 0 {
					return false
				}
				fixes++
			}
			if e.Fix != fixes {
				return false
			}
		case StageReview:
			// The final integration review shares the last task's tree.
			if previous == StageReview {
				if started != len(c.Tasks) || integration {
					return false
				}
				integration = true
				fixes = 0
			}
		}
		previous = e.Kind
	}
	if writers == 0 {
		return c.TaskIndex == 0 && c.Attempt == 1 && c.FixesUsed == 0 && (c.NextAction == ActionImplement || c.NextAction == ActionBaseline)
	}
	if writers != c.Attempt {
		return false
	}
	if c.NextAction == ActionImplement || (c.NextAction == ActionReview && c.Verdict == domain.Approve) {
		return !integration && started == c.TaskIndex && c.FixesUsed == 0
	}
	if c.TaskIndex == len(c.Tasks) {
		return integration && started == c.TaskIndex && c.FixesUsed == fixes
	}
	return !integration && started == c.TaskIndex+1 && c.FixesUsed == fixes
}

// Artifact IDs increase across the run; fix budgets are local to a task.
func (s *runState) attempt() int { return s.attemptBase + s.fixes + 1 }
func (s *runState) scoped() bool { return s.taskIndex < len(s.tasks) }

func (s *runState) activePlan() string {
	if len(s.tasks) == 0 {
		return s.plan
	}
	if s.scoped() {
		task, _ := json.Marshal(s.tasks[s.taskIndex])
		return fmt.Sprintf("ACTIVE TASK %d/%d. Only this task is due. Preserve earlier work. Full request and roadmap are context, not requirements for later tasks yet.\n%s\nRoadmap: %s", s.taskIndex+1, len(s.tasks), task, s.plan)
	}
	tasks, _ := json.Marshal(s.tasks)
	return s.plan + "\nFINAL INTEGRATION: verify the entire original request, all task criteria and real end-to-end wiring.\n" + string(tasks)
}

func (s *runState) dueOutputs() []PlannedOutput {
	if !s.scoped() {
		return append([]PlannedOutput(nil), s.outputs...)
	}
	due := map[string]bool{}
	for _, t := range s.tasks[:s.taskIndex+1] {
		for _, path := range t.Outputs {
			due[path] = true
		}
	}
	var outputs []PlannedOutput
	for _, o := range s.outputs {
		if o.Kind == LocalMaterial || due[o.Path] {
			outputs = append(outputs, o)
		}
	}
	return outputs
}

func (s *runState) incomplete(paths []string) *FixContext {
	if len(s.outputs) == 0 {
		return nil
	}
	changed := map[string]bool{}
	for _, path := range paths {
		changed[path] = true
	}
	var missing []string
	for _, o := range s.dueOutputs() {
		if o.Kind == TrackedResult && !changed[o.Path] {
			missing = append(missing, o.Path)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return &FixContext{MissingOutputs: missing}
}

func (s *runState) writeCheckpoint(paths []string) Checkpoint {
	cp := s.checkpoint(ActionCheck, OutcomeConfirmed)
	if reason := s.incomplete(paths); reason != nil {
		cp.NextAction = ActionFix
		cp.FixContext = &PersistedFixContext{MissingOutputs: reason.MissingOutputs}
	}
	return cp
}

// Approval and the next cursor are persisted together. A task approval must
// never be recoverable as authorization to publish the entire run.
func (s *runState) reviewCheckpoint(review domain.Review) Checkpoint {
	cp := s.checkpoint(ActionFinalAccept, OutcomeConfirmed)
	cp.Verdict = review.Verdict
	if review.Verdict == domain.RequestChanges {
		cp.NextAction = ActionFix
		cp.FixContext = &PersistedFixContext{Findings: append([]string(nil), review.Findings...)}
	} else if s.scoped() {
		cp.TaskIndex++
		cp.FixesUsed = 0
		cp.NextAction = ActionReview
		if cp.TaskIndex < len(s.tasks) {
			cp.NextAction = ActionImplement
			cp.ConfirmedChecks = nil
		}
	}
	return cp
}

func (s *runState) advanceTask() {
	s.taskIndex++
	s.attemptBase = s.attempt() - 1
	s.fixes = 0
	if s.scoped() {
		s.attemptBase++
		s.artifactVersion = 0
		s.confirmedChecks = nil
	}
}
