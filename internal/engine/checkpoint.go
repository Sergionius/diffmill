package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Sergionius/diffmill/internal/domain"
)

// ContractVersion identifies the persisted Engine contract. It must change
// whenever persisted values cease to be safely interpretable by a newer build.
const ContractVersion = 1

type RunID string
type AttemptID string
type StageID string
type InvocationID string

type LogicalAttempt int
type FixNumber int

type StageKind string

type InvocationStatus string

type NextAction string

type WorkflowOutcome string

const (
	StagePlan      StageKind = "plan"
	StageImplement StageKind = "implement"
	StageCheck     StageKind = "check"
	StageReview    StageKind = "review"
	StageFix       StageKind = "fix"

	InvocationStarted        InvocationStatus = "started"
	InvocationConfirmed      InvocationStatus = "confirmed"
	InvocationTechnicalError InvocationStatus = "technical-error"
	InvocationInterrupted    InvocationStatus = "interrupted"
	InvocationFinal          InvocationStatus = "final"

	OutcomeStarted        WorkflowOutcome = "started"
	OutcomeConfirmed      WorkflowOutcome = "confirmed"
	OutcomeTechnicalError WorkflowOutcome = "technical-error"
	OutcomeInterrupted    WorkflowOutcome = "interrupted"
	OutcomeFinal          WorkflowOutcome = "final"

	ActionPlan        NextAction = "plan"
	ActionImplement   NextAction = "implement"
	ActionContinue    NextAction = "continue-partial"
	ActionCheck       NextAction = "check"
	ActionReview      NextAction = "review"
	ActionFix         NextAction = "fix"
	ActionFinalAccept NextAction = "final-acceptance"
	ActionNone        NextAction = "none"
)

func (id RunID) Valid() bool        { return validIdentifier(string(id)) }
func (id AttemptID) Valid() bool    { return validIdentifier(string(id)) }
func (id StageID) Valid() bool      { return validIdentifier(string(id)) }
func (id InvocationID) Valid() bool { return validIdentifier(string(id)) }
func validIdentifier(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			continue
		}
		return false
	}
	return true
}

// RunConfig is the immutable user-facing configuration needed to resume a run.
// Provider names are opaque registry keys; no executable path or adapter is
// persisted here.
type RunConfig struct {
	Task              string `json:"task"`
	Planner           string `json:"planner"`
	Developer         string `json:"developer"`
	Reviewer          string `json:"reviewer"`
	MaxFixes          int    `json:"max_fixes"`
	ContractVersion   int    `json:"contract_version"`
	ChecksFingerprint string `json:"checks_fingerprint"`
	CheckCount        int    `json:"check_count"`
}

func NewRunConfig(task, planner, developer, reviewer string, maxFixes int, checks []CheckSpec) (RunConfig, error) {
	if strings.TrimSpace(task) == "" || planner == "" || developer == "" || reviewer == "" || maxFixes < 0 {
		return RunConfig{}, errors.New("invalid run configuration")
	}
	fingerprint, err := ChecksFingerprint(checks)
	if err != nil {
		return RunConfig{}, err
	}
	return RunConfig{Task: task, Planner: planner, Developer: developer, Reviewer: reviewer, MaxFixes: maxFixes, ContractVersion: ContractVersion, ChecksFingerprint: fingerprint, CheckCount: len(checks)}, nil
}

// ChecksFingerprint hashes a canonical JSON array of {name, argv} values. JSON
// arrays preserve command boundaries, empty arguments, and declaration order.
func ChecksFingerprint(checks []CheckSpec) (string, error) {
	canonical := make([]struct {
		Name string   `json:"name"`
		Argv []string `json:"argv"`
	}, len(checks))
	for i, check := range checks {
		if strings.TrimSpace(check.Name) == "" || len(check.Argv) == 0 {
			return "", fmt.Errorf("invalid check %d", i+1)
		}
		canonical[i].Name = check.Name
		canonical[i].Argv = append([]string(nil), check.Argv...)
	}
	data, err := json.Marshal(canonical)
	if err != nil {
		return "", fmt.Errorf("encode checks: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

type PersistedCheckResult struct {
	Index    int  `json:"index"`
	ExitCode int  `json:"exit_code"`
	Skipped  bool `json:"skipped"`
}

type PersistedFixContext struct {
	Check    *PersistedCheckFailure `json:"check,omitempty"`
	Findings []string               `json:"findings,omitempty"`
}
type PersistedCheckFailure struct {
	CheckIndex  int    `json:"check_index"`
	ExitCode    int    `json:"exit_code"`
	Diagnostics string `json:"diagnostics,omitempty"`
}

type Checkpoint struct {
	Baseline         Baseline               `json:"baseline"`
	Plan             string                 `json:"plan,omitempty"`
	PlannedOutput    []PlannedOutput        `json:"planned_output,omitempty"`
	PreviousSnapshot Snapshot               `json:"previous_snapshot"`
	CurrentSnapshot  Snapshot               `json:"current_snapshot"`
	Attempt          LogicalAttempt         `json:"attempt"`
	FixesUsed        FixNumber              `json:"fixes_used"`
	ConfirmedChecks  []PersistedCheckResult `json:"confirmed_checks,omitempty"`
	FinalState       domain.State           `json:"final_state,omitempty"`
	ArtifactVersion  int                    `json:"artifact_version,omitempty"`
	Verdict          domain.Verdict         `json:"verdict,omitempty"`
	FixContext       *PersistedFixContext   `json:"fix_context,omitempty"`
	NextAction       NextAction             `json:"next_action"`
	Outcome          WorkflowOutcome        `json:"outcome"`
	ContractVersion  int                    `json:"contract_version"`
}

func (c Checkpoint) Terminal() bool {
	return c.NextAction == ActionNone || c.Outcome == OutcomeFinal
}

// StageStart is written before an external executor is called. It contains no
// context, writers, adapter implementation, or raw StageRecord payload.
type StageStart struct {
	RunID        RunID          `json:"run_id"`
	AttemptID    AttemptID      `json:"attempt_id"`
	StageID      StageID        `json:"stage_id"`
	InvocationID InvocationID   `json:"invocation_id"`
	Kind         StageKind      `json:"kind"`
	Attempt      LogicalAttempt `json:"attempt"`
	Fix          FixNumber      `json:"fix"`
}

type StageResult struct {
	Status     InvocationStatus `json:"status"`
	Outcome    WorkflowOutcome  `json:"outcome"`
	Checkpoint Checkpoint       `json:"checkpoint"`
}

type RunArtifact struct {
	Name    string
	Content []byte
	Private bool
}

// PlanArtifact is the private, validated planning result needed by resume.
type PlanArtifact struct {
	Plan    string          `json:"plan"`
	Outputs []PlannedOutput `json:"outputs"`
}

// AttemptArtifact is an immutable recovery record for one logical writing
// attempt. Patch is the complete Git patch from Baseline to Snapshot.
type AttemptArtifact struct {
	Version      int      `json:"version,omitempty"`
	Snapshot     Snapshot `json:"snapshot"`
	Baseline     Baseline `json:"baseline"`
	Previous     Snapshot `json:"previous_snapshot"`
	ChangedPaths []string `json:"changed_paths"`
	Patch        []byte   `json:"-"`
	PatchSHA256  string   `json:"patch_sha256"`
}

type StageHistoryEntry struct {
	RunID        RunID
	AttemptID    AttemptID
	StageID      StageID
	InvocationID InvocationID
	Kind         StageKind
	Attempt      LogicalAttempt
	Fix          FixNumber
	Status       InvocationStatus
	Outcome      WorkflowOutcome
}

type RunSummary struct {
	RunID            RunID
	State, CreatedAt string
	Stage            StageKind
	Attempt          LogicalAttempt
	Active           bool
}

type RunDetails struct {
	RunID         RunID
	Config        RunConfig
	Baseline      Baseline
	History       []StageHistoryEntry
	Checkpoint    Checkpoint
	HasCheckpoint bool
	Active        bool
	Checks        int
}

type HistoryEvent struct {
	ID                                                      int64
	RunID                                                   RunID
	Attempt                                                 LogicalAttempt
	InvocationID                                            InvocationID
	Kind                                                    string
	Stage                                                   StageKind
	Status                                                  InvocationStatus
	Outcome                                                 WorkflowOutcome
	CheckIndex, ExitCode                                    int
	Verdict, ErrorCategory, OccurredAt, SnapshotID, Message string
}

type HistoryReader interface {
	ListRuns(context.Context) ([]RunSummary, error)
	LoadRunDetails(context.Context, RunID) (RunDetails, error)
	Events(context.Context, RunID, *LogicalAttempt) ([]HistoryEvent, error)
}
