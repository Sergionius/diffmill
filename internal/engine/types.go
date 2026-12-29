package engine

import (
	"context"
	"io"

	"github.com/Sergionius/diffmill/internal/domain"
)

type DevelopmentPhase string

const (
	Implement DevelopmentPhase = "implement"
	Fix       DevelopmentPhase = "fix"
)

type PlanRequest struct{ Task, Workdir string }
type PlanResult struct{ Plan string }
type DeveloperRequest struct {
	Task, Plan, Workdir, Diff, Reason string
	Phase                             DevelopmentPhase
	Attempt                           int
	FixContext                        *FixContext
}

type FixContext struct {
	Check    *CheckResult
	Findings []string
}

type FixReason struct {
	Check    *CheckResult
	Findings []string
}
type DeveloperResult struct{}

// CheckSpec is one explicitly configured check command. The configured
// checks form an ordered list that is fully known before the workflow
// starts; it is assembled by the composition root without YAML
// configuration or automatic command discovery.
type CheckSpec struct {
	Name string
	Argv []string
}

// CheckRequest carries exactly one configured check command: one Checker
// call corresponds to one command.
type CheckRequest struct {
	Workdir string
	Check   CheckSpec
}
type CheckResult struct {
	Argv        []string
	ExitCode    int
	Stdout      string
	Stderr      string
	Diagnostics string
	Skipped     bool
}
type ReviewRequest struct {
	Task, Plan, Workdir, Diff string
	Checks                    []CheckResult
}
type ReviewResult struct{ Raw string }
type Baseline struct{ Head, Branch, Index string }
type Snapshot struct{ ID string }
type RunRequest struct {
	Context       context.Context
	Task, Workdir string
	Policy        domain.Policy
	// Warnings receives progress warnings while the run is still executing,
	// for example the notice that no checks are configured. nil discards
	// them.
	Warnings io.Writer
}
type StageRecord struct {
	Stage   string
	Attempt int
	Check   *CheckResult
	Review  *domain.Review
	// Snapshot is the expected snapshot identifier of the attempt the
	// record belongs to. Check results and review verdicts are bound to
	// this exact snapshot and are honored only while the working copy
	// still matches it.
	Snapshot string
}

type Result struct {
	State        domain.State
	Diff, Reason string
	ChangedPaths []string
	Review       *domain.Review
	History      []StageRecord
}
