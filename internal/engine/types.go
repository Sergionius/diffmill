package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/Sergionius/diffmill/internal/domain"
)

type DevelopmentPhase string

const (
	Implement DevelopmentPhase = "implement"
	Fix       DevelopmentPhase = "fix"
)

type PlanRequest struct{ Task, Workdir string }

type OutputKind string

const (
	TrackedResult OutputKind = "tracked"
	LocalMaterial OutputKind = "local"
)

type PlannedOutput struct {
	Path string     `json:"path"`
	Kind OutputKind `json:"kind"`
}

type PlanResult struct {
	Plan    string
	Outputs []PlannedOutput
	Tasks   []PlanTask
}

// DecodePlanArtifact applies the planner's schema and repository path rules
// to a persisted plan without consulting or changing recovery state.
func DecodePlanArtifact(data []byte, root string) (PlanArtifact, error) {
	result, err := DecodePlanResult(string(data))
	if err != nil {
		return PlanArtifact{}, err
	}
	outputs, err := validatePlannedOutputs(result.Outputs, root)
	if err != nil {
		return PlanArtifact{}, err
	}
	return PlanArtifact{Plan: result.Plan, Outputs: outputs, Tasks: result.Tasks}, nil
}

func DecodePlanResult(raw string) (PlanResult, error) {
	if !utf8.ValidString(raw) || validateObjectFields([]byte(raw), "plan", "outputs", "tasks") != nil {
		return PlanResult{}, errors.New("invalid plan result")
	}
	var value struct {
		Plan    string            `json:"plan"`
		Outputs []json.RawMessage `json:"outputs"`
		Tasks   json.RawMessage   `json:"tasks"`
	}
	decoder := json.NewDecoder(bytes.NewBufferString(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return PlanResult{}, fmt.Errorf("invalid plan result")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return PlanResult{}, fmt.Errorf("invalid plan result")
	}
	if strings.TrimSpace(value.Plan) == "" || len(value.Outputs) == 0 {
		return PlanResult{}, fmt.Errorf("invalid plan result")
	}
	result := PlanResult{Plan: value.Plan}
	for _, data := range value.Outputs {
		var output PlannedOutput
		if validateObjectFields(data, "path", "kind") != nil || json.Unmarshal(data, &output) != nil ||
			output.Path == "" || (output.Kind != TrackedResult && output.Kind != LocalMaterial) {
			return PlanResult{}, errors.New("invalid plan output")
		}
		result.Outputs = append(result.Outputs, output)
	}
	if value.Tasks != nil {
		var tasks []json.RawMessage
		if json.Unmarshal(value.Tasks, &tasks) != nil || len(tasks) < 2 {
			return PlanResult{}, errors.New("invalid plan tasks")
		}
		for _, raw := range tasks {
			var task PlanTask
			if validateObjectFields(raw, "goal", "acceptance", "outputs") != nil || json.Unmarshal(raw, &task) != nil {
				return PlanResult{}, errors.New("invalid plan task")
			}
			result.Tasks = append(result.Tasks, task)
		}
	}
	if !validTasks(result.Tasks, result.Outputs) {
		return PlanResult{}, errors.New("invalid plan tasks")
	}
	return result, nil
}

type DeveloperRequest struct {
	Task, Plan, Workdir, Diff string
	Outputs                   []PlannedOutput
	Phase                     DevelopmentPhase
	Attempt                   int
	// ContinuePartial tells the existing Implement or Fix provider process
	// that this is an explicit continuation of an interrupted invocation.
	ContinuePartial bool
	// FixContext is the single reason channel for a fix attempt.
	FixContext *FixContext
}

// CheckFailure is the minimal executor-facing context of one failed check
// command: the actual argv, the exit code and the tail of the assembled
// diagnostics. It never carries the raw stdout and stderr of the command;
// the full result of the executed command stays in the run history.
type CheckFailure struct {
	Argv           []string
	ExitCode       int
	Diagnostics    string
	ComparisonKind string
	ExistingIssues int
	NewIssues      int
	ResolvedIssues int
	MissingItems   int
	NewIssueIDs    []string
	MissingItemIDs []string
}

// FixContext carries exactly one reason: incomplete implementation,
// failed check or current review findings.
type FixContext struct {
	MissingOutputs []string
	Check          *CheckFailure
	Findings       []string
}

// DeveloperResult carries the executor's brief summary of what it reports
// having done. The summary is informational output for humans only: the
// engine never reads it and never uses it as evidence that the changes are
// correct — correctness is established solely by the workspace snapshot
// comparisons, the executed checks and the review verdict.
type DeveloperResult struct {
	Summary string
}

// CheckSpec is one explicitly configured check command. The configured
// checks form an ordered list that is fully known before the workflow
// starts; it is assembled by the composition root without YAML
// configuration or automatic command discovery.
type CheckSpec struct {
	Name string
	Argv []string
	// Processor is the direct argv of an optional evidence processor. An empty
	// value keeps the check on the ordinary strict path.
	Processor []string
}

// ProcessorRequest carries one completed check invocation to an evidence
// processor. Technical failures are not representable as a completed result:
// callers must not invoke a processor for a check that never produced an exit.
type ProcessorRequest struct {
	Workdir   string
	Processor []string
	Check     CheckResult
}

type ProcessorResult struct {
	Report domain.EvidenceReport
}

// CheckRequest carries exactly one configured check command: one Checker
// call corresponds to one command.
type CheckRequest struct {
	Workdir string
	Check   CheckSpec
}
type CheckResult struct {
	// Index is the zero-based position in the effective check list.
	Index       int
	Mode        string
	Argv        []string
	ExitCode    int
	Stdout      string
	Stderr      string
	Diagnostics string
	// OutputComplete is true only when Runner delivered both streams without
	// truncation or transport errors. It prevents processors from treating a
	// partial command result as evidence.
	OutputComplete bool
	Skipped        bool
	// Comparison is populated only for a completed evidence-based check.
	// Strict checks leave it nil and retain their existing exit-code policy.
	Comparison *domain.EvidenceComparison
}
type ReviewRequest struct {
	Task, Plan, Workdir, Diff string
	Checks                    []CheckResult
}
type ReviewResult struct{ Raw string }
type Baseline struct {
	Head   string `json:"head"`
	Branch string `json:"branch"`
	Index  string `json:"index"`
	// Root is the canonical repository root. An empty value is allowed for
	// lightweight test Workspaces and preserves the caller-provided directory.
	Root string `json:"root,omitempty"`
}
type Snapshot struct {
	ID string `json:"id"`
}

// AttemptNumbers keeps the durable logical attempt separate from the fix
// budget number exposed to DeveloperRequest.Attempt. Logical attempts
// increase across tasks; fix numbers reset at each task boundary.
type AttemptNumbers struct {
	Logical LogicalAttempt `json:"logical_attempt"`
	Fix     FixNumber      `json:"fix_number"`
}
type RunRequest struct {
	Task, Workdir string
	Policy        domain.Policy
	// Config carries immutable provider identities for durable runs. When it
	// is empty, the in-memory engine derives a compatibility configuration.
	Config RunConfig
	// RunID is set when continuing an existing durable run. A zero value
	// creates a new run through the persistence port.
	RunID RunID
	// Warnings receives progress warnings while the run is still executing,
	// for example the notice that no checks are configured. nil discards
	// them.
	Warnings io.Writer
	// OnRunCreated is called immediately after the durable run record is
	// committed and before any external executor is invoked.
	OnRunCreated func(RunID)
	// ContinuePartial explicitly permits resuming an interrupted implement or
	// fix invocation. It never bypasses the normal resume integrity checks.
	ContinuePartial bool
}
type StageRecord struct {
	Stage      string
	Attempt    int
	CheckIndex int
	Check      *CheckResult
	Review     *domain.Review
	// Failed marks a stage that actually started and finished with an
	// error, including a stage interrupted mid-call. Successful stages
	// carry the recorded results without this marker.
	Failed bool
	// Snapshot is the expected snapshot identifier of the attempt the
	// record belongs to. Check results and review verdicts are bound to
	// this exact snapshot and are honored only while the working copy
	// still matches it.
	Snapshot string
}

type Result struct {
	Publication   Publication
	RunID         RunID
	State         domain.State
	Diff, Reason  string
	ErrorCategory string
	ChangedPaths  []string
	Review        *domain.Review
	History       []StageRecord
}

// Safe terminal workspace conditions. Workspace implementations report
// them by wrapping these sentinels (errors.Is), and the engine maps them to
// safe report reasons instead of forwarding raw infrastructure error text
// to the user report.
var (
	// ErrCheckpointNotFound means a durable run exists but has no confirmed
	// checkpoint yet; resume may safely repeat the unfinished non-writing step.
	ErrCheckpointNotFound = errors.New("checkpoint not found")

	// Neutral timeout errors let adapters translate process watchdog causes
	// without importing the process adapter into Engine.
	ErrCallTimeout       = errors.New("call timeout")
	ErrInactivityTimeout = errors.New("inactivity timeout")
	ErrActiveToolTimeout = errors.New("active tool timeout")
	ErrUnknownModel      = errors.New("unknown model")
	ErrAuthorization     = errors.New("authorization failed")
	ErrModelMismatch     = errors.New("selected model mismatch")

	// ErrNoHead means the repository has no commit to baseline against.
	ErrNoHead = errors.New("repository has no HEAD")
	// ErrDirtyWorkspace means the working tree or index is not clean.
	ErrDirtyWorkspace = errors.New("working tree and index must be clean")
	// ErrBinaryChange means the attempt contains binary changes that the
	// engine does not support. Paths are returned separately in Comparison.
	ErrBinaryChange   = errors.New("binary changes are not supported")
	ErrOutputConflict = errors.New("required tracked result conflicts with Git ignore rules")
	ErrLocalOutput    = errors.New("local material must be ignored and untracked")
)
