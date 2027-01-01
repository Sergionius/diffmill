package engine

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Sergionius/diffmill/internal/domain"
)

// ContractVersion identifies the persisted Engine contract. It must change
// whenever persisted values cease to be safely interpretable by a newer build.
const ContractVersion = 1

// EvidenceContractVersion is independent from the SQLite schema version. It
// identifies the canonical evidence payload stored for an M5 run.
const EvidenceContractVersion = 1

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
	StageBaseline  StageKind = "baseline"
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
	ActionBaseline    NextAction = "baseline"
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
const ConfigVersion = 1

type RunConfig struct {
	Task                    string        `json:"task"`
	Planner                 string        `json:"planner"`
	Developer               string        `json:"developer"`
	Reviewer                string        `json:"reviewer"`
	PlannerModel            string        `json:"planner_model,omitempty"`
	DeveloperModel          string        `json:"developer_model,omitempty"`
	ReviewerModel           string        `json:"reviewer_model,omitempty"`
	PlannerEffort           string        `json:"planner_effort,omitempty"`
	DeveloperEffort         string        `json:"developer_effort,omitempty"`
	ReviewerEffort          string        `json:"reviewer_effort,omitempty"`
	MaxFixes                int           `json:"max_fixes"`
	StepTimeout             time.Duration `json:"step_timeout_ns,omitempty"`
	ProjectConfigPresent    bool          `json:"project_config_present"`
	ProjectConfigSHA256     string        `json:"project_config_sha256,omitempty"`
	ProjectChecks           int           `json:"project_checks"`
	CLIChecks               int           `json:"cli_checks"`
	ContractVersion         int           `json:"contract_version"`
	ConfigVersion           int           `json:"config_version,omitempty"`
	ChecksFingerprint       string        `json:"checks_fingerprint"`
	CheckCount              int           `json:"check_count"`
	ProcessorSourceTree     string        `json:"processor_source_tree,omitempty"`
	EvidenceContractVersion int           `json:"evidence_contract_version,omitempty"`
	EvidenceEnabled         bool          `json:"evidence_enabled,omitempty"`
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

// NewM4RunConfig constructs the complete versioned configuration persisted for
// new M4 runs. The older constructor intentionally remains available for M3
// fixtures and historical compatibility.
func NewM4RunConfig(task, planner, developer, reviewer, plannerModel, developerModel, reviewerModel string, maxFixes int, stepTimeout time.Duration, projectPresent bool, projectSHA256 string, projectChecks, cliChecks int, checks []CheckSpec) (RunConfig, error) {
	if strings.TrimSpace(task) == "" || planner == "" || developer == "" || reviewer == "" ||
		plannerModel == "" || developerModel == "" || reviewerModel == "" || maxFixes < 0 || stepTimeout <= 0 ||
		projectChecks < 0 || cliChecks < 0 || len(checks) != projectChecks+cliChecks {
		return RunConfig{}, errors.New("invalid M4 run configuration")
	}
	if !projectPresent && projectSHA256 != "" || projectPresent && !validSHA256(projectSHA256) {
		return RunConfig{}, errors.New("invalid project configuration identity")
	}
	fingerprint, err := ChecksFingerprint(checks)
	if err != nil {
		return RunConfig{}, err
	}
	return RunConfig{Task: task, Planner: planner, Developer: developer, Reviewer: reviewer,
		PlannerModel: plannerModel, DeveloperModel: developerModel, ReviewerModel: reviewerModel,
		MaxFixes: maxFixes, StepTimeout: stepTimeout, ProjectConfigPresent: projectPresent,
		ProjectConfigSHA256: projectSHA256, ProjectChecks: projectChecks, CLIChecks: cliChecks,
		ContractVersion: ContractVersion, ConfigVersion: ConfigVersion, ChecksFingerprint: fingerprint,
		CheckCount: len(checks)}, nil
}

// NewM5RunConfig adds the persisted identity needed by evidence-enabled runs
// while retaining the complete M4 provider configuration.
func NewM5RunConfig(task, planner, developer, reviewer, plannerModel, developerModel, reviewerModel string, maxFixes int, stepTimeout time.Duration, projectPresent bool, projectSHA256, sourceTree string, projectChecks, cliChecks int, checks []CheckSpec) (RunConfig, error) {
	config, err := NewM4RunConfig(task, planner, developer, reviewer, plannerModel, developerModel, reviewerModel, maxFixes, stepTimeout, projectPresent, projectSHA256, projectChecks, cliChecks, checks)
	if err != nil {
		return RunConfig{}, err
	}
	for _, check := range checks {
		if len(check.Processor) > 0 {
			if sourceTree == "" || !validGitObjectID(sourceTree) {
				return RunConfig{}, errors.New("invalid processor source tree")
			}
			config.EvidenceEnabled = true
			config.EvidenceContractVersion = EvidenceContractVersion
			config.ProcessorSourceTree = sourceTree
			break
		}
	}
	return config, nil
}

// ValidateRunConfig checks both legacy M3 records and complete M4 records.
// A legacy record is intentionally not upgraded with invented values.
func ValidateRunConfig(config RunConfig) error {
	for _, item := range []struct {
		provider string
		effort   string
	}{{config.Planner, config.PlannerEffort}, {config.Developer, config.DeveloperEffort}, {config.Reviewer, config.ReviewerEffort}} {
		if item.effort != "" && (item.provider != "pi" || !domain.ValidEffort(item.effort)) {
			return errors.New("invalid saved effort")
		}
	}
	if strings.TrimSpace(config.Task) == "" || config.Planner == "" || config.Developer == "" || config.Reviewer == "" || config.MaxFixes < 0 || config.ContractVersion != ContractVersion {
		return errors.New("invalid run configuration")
	}
	if config.ConfigVersion == 0 {
		return nil
	}
	if config.ConfigVersion != ConfigVersion || config.PlannerModel == "" || config.DeveloperModel == "" || config.ReviewerModel == "" || config.StepTimeout <= 0 || config.ProjectChecks < 0 || config.CLIChecks < 0 || config.CheckCount < 0 || config.CheckCount != config.ProjectChecks+config.CLIChecks {
		return errors.New("invalid M4 run configuration")
	}
	if !config.ProjectConfigPresent && config.ProjectConfigSHA256 != "" || config.ProjectConfigPresent && !validSHA256(config.ProjectConfigSHA256) {
		return errors.New("invalid project configuration identity")
	}
	if config.ChecksFingerprint == "" {
		return errors.New("missing checks fingerprint")
	}
	if config.EvidenceEnabled {
		if config.EvidenceContractVersion != EvidenceContractVersion || !validGitObjectID(config.ProcessorSourceTree) {
			return errors.New("invalid evidence configuration")
		}
	} else if config.EvidenceContractVersion != 0 || config.ProcessorSourceTree != "" {
		return errors.New("unexpected evidence identity")
	}
	return nil
}

func validSHA256(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validGitObjectID(value string) bool {
	if len(value) != sha1.Size*2 && len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// ChecksFingerprint hashes a canonical JSON array of check identities. When
// no processor is configured it retains the M4 {name, argv} encoding exactly.
func ChecksFingerprint(checks []CheckSpec) (string, error) {
	withProcessor := false
	for _, check := range checks {
		if len(check.Processor) > 0 {
			withProcessor = true
			break
		}
	}
	if !withProcessor {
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
	canonical := make([]struct {
		Name      string   `json:"name"`
		Argv      []string `json:"argv"`
		Processor []string `json:"processor,omitempty"`
	}, len(checks))
	for i, check := range checks {
		if strings.TrimSpace(check.Name) == "" || len(check.Argv) == 0 {
			return "", fmt.Errorf("invalid check %d", i+1)
		}
		canonical[i].Name = check.Name
		canonical[i].Argv = append([]string(nil), check.Argv...)
		canonical[i].Processor = append([]string(nil), check.Processor...)
	}
	data, err := json.Marshal(canonical)
	if err != nil {
		return "", fmt.Errorf("encode checks: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

type PersistedCheckResult struct {
	Index          int    `json:"index"`
	ExitCode       int    `json:"exit_code"`
	Skipped        bool   `json:"skipped"`
	EvidenceRef    string `json:"evidence_ref,omitempty"`
	ComparisonKind string `json:"comparison_kind,omitempty"`
	BaselineItems  int    `json:"baseline_items,omitempty"`
	CurrentItems   int    `json:"current_items,omitempty"`
	ExistingIssues int    `json:"existing_issues,omitempty"`
	NewIssues      int    `json:"new_issues,omitempty"`
	ResolvedIssues int    `json:"resolved_issues,omitempty"`
	MissingItems   int    `json:"missing_items,omitempty"`
}

type PersistedFixContext struct {
	MissingOutputs []string               `json:"missing_outputs,omitempty"`
	Check          *PersistedCheckFailure `json:"check,omitempty"`
	Findings       []string               `json:"findings,omitempty"`
}
type PersistedCheckFailure struct {
	CheckIndex     int      `json:"check_index"`
	ExitCode       int      `json:"exit_code"`
	Diagnostics    string   `json:"diagnostics,omitempty"`
	ComparisonKind string   `json:"comparison_kind,omitempty"`
	NewIssues      int      `json:"new_issues,omitempty"`
	MissingItems   int      `json:"missing_items,omitempty"`
	ExistingIssues int      `json:"existing_issues,omitempty"`
	ResolvedIssues int      `json:"resolved_issues,omitempty"`
	NewIssueIDs    []string `json:"new_issue_ids,omitempty"`
	MissingItemIDs []string `json:"missing_item_ids,omitempty"`
}

type Checkpoint struct {
	Baseline         Baseline               `json:"baseline"`
	Plan             string                 `json:"plan,omitempty"`
	PlannedOutput    []PlannedOutput        `json:"planned_output,omitempty"`
	Tasks            []PlanTask             `json:"tasks,omitempty"`
	TaskIndex        int                    `json:"task_index,omitempty"`
	PreviousSnapshot Snapshot               `json:"previous_snapshot"`
	CurrentSnapshot  Snapshot               `json:"current_snapshot"`
	Attempt          LogicalAttempt         `json:"attempt"`
	FixesUsed        FixNumber              `json:"fixes_used"`
	ConfirmedChecks  []PersistedCheckResult `json:"confirmed_checks,omitempty"`
	BaselineChecks   []PersistedCheckResult `json:"baseline_checks,omitempty"`
	BaselineContract int                    `json:"baseline_contract,omitempty"`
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
	ErrorCategory string           `json:"error_category,omitempty"`
	Status        InvocationStatus `json:"status"`
	Outcome       WorkflowOutcome  `json:"outcome"`
	Checkpoint    Checkpoint       `json:"checkpoint"`
	// Evidence is persisted in the same transaction as the stage completion.
	// It is omitted from public checkpoint JSON and is consumed only by the
	// storage adapter.
	Evidence []EvidenceRecord `json:"-"`
}

type RunArtifact struct {
	Name    string
	Content []byte
	Private bool
}

// EvidenceRecord is the private, versioned storage envelope for one evidence
// report. Report is canonicalized and digest-checked by the storage adapter.
type EvidenceRecord struct {
	ContractVersion int                   `json:"contract_version"`
	RunID           RunID                 `json:"run_id"`
	Attempt         LogicalAttempt        `json:"attempt"`
	CheckIndex      int                   `json:"check_index"`
	Phase           string                `json:"phase"`
	SnapshotID      string                `json:"snapshot_id"`
	ExitCode        int                   `json:"exit_code"`
	SourceTree      string                `json:"source_tree"`
	Processor       string                `json:"processor_ref"`
	Report          domain.EvidenceReport `json:"report"`
	Digest          string                `json:"digest"`
}

// PlanArtifact is the private, validated planning result needed by resume.
type PlanArtifact struct {
	Plan    string          `json:"plan"`
	Outputs []PlannedOutput `json:"outputs"`
	Tasks   []PlanTask      `json:"tasks,omitempty"`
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
	Publication   Publication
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
	Mode, ComparisonKind                                    string
	BaselineItems, CurrentItems                             int
	ExistingIssues, NewIssues, ResolvedIssues, MissingItems int
	Verdict, ErrorCategory, OccurredAt, SnapshotID, Message string
}

type HistoryReader interface {
	ListRuns(context.Context) ([]RunSummary, error)
	LoadRunDetails(context.Context, RunID) (RunDetails, error)
	Events(context.Context, RunID, *LogicalAttempt) ([]HistoryEvent, error)
}
