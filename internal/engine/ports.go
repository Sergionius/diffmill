package engine

import "context"

type Planner interface {
	Plan(context.Context, PlanRequest) (PlanResult, error)
}
type Developer interface {
	Develop(context.Context, DeveloperRequest) (DeveloperResult, error)
}
type Reviewer interface {
	Review(context.Context, ReviewRequest) (ReviewResult, error)
}

// Checker executes exactly one configured check command per call: the
// request names the single command to run. A command that actually ran
// reports its result, including a non-zero exit as a quality verdict; a
// command that could not be started at all is reported as a technical
// error.
type Checker interface {
	Check(context.Context, CheckRequest) (CheckResult, error)
}

// Processor transforms one completed check result into a structured evidence
// report. It is intentionally independent of project configuration and CLI
// concerns; the composition root supplies the executable argv.
type Processor interface {
	Process(context.Context, ProcessorRequest) (ProcessorResult, error)
}

// ProcessorSource materializes the immutable project tree used to resolve and
// execute project-owned processors. Implementations must not use the mutable
// working copy or the repository's real Git index.
type ProcessorSource interface {
	Acquire(context.Context, Baseline) (ProcessorCopy, error)
}

// ProcessorCopy is a short-lived, private materialization of the baseline
// tree. Callers must close it on every path; Close is idempotent.
type ProcessorCopy interface {
	Workdir() string
	Close() error
}

// Comparison is the typed result of comparing the original baseline with one
// already captured snapshot: the full diff text and the changed paths. The
// paths are reported by the adapter in machine-readable form, never parsed
// back out of the diff text.
type Comparison struct {
	Diff         string
	ChangedPaths []string
}

type PathStatus struct {
	Path      string
	Tracked   bool
	Untracked bool
	Ignored   bool
}

// Workspace separates capturing the identifier of the current working copy
// state (Snapshot) from obtaining the details of an already captured
// snapshot (Diff). Diff receives the explicit target snapshot identifier and
// must derive the diff and changed paths from the recorded snapshot only,
// without re-reading the mutable working copy.
type Workspace interface {
	Baseline(context.Context, string) (Baseline, error)
	Verify(context.Context, string, Baseline) error
	Snapshot(context.Context, string, Baseline) (Snapshot, error)
	Diff(context.Context, string, Baseline, Snapshot) (Comparison, error)
}

type OutputWorkspace interface {
	PathStatus(context.Context, string, Baseline, []string) ([]PathStatus, error)
}

// SnapshotRecovery restores a recorded snapshot without changing the real
// working tree or index. It is deliberately separate from Workspace so small
// in-memory Workspace fakes do not need filesystem recovery operations.
type SnapshotRecovery interface {
	RestoreSnapshot(context.Context, string, Baseline, Snapshot, []byte) (Snapshot, error)
}

// DurableSnapshotStore stores private recovery material as immutable files.
// Implementations must publish a file before returning and must reject
// replacing an already confirmed version.
type DurableSnapshotStore interface {
	SavePlan(context.Context, RunID, PlanArtifact) error
	SaveAttempt(context.Context, RunID, LogicalAttempt, AttemptArtifact) error
	SaveAttemptVersion(context.Context, RunID, LogicalAttempt, int, AttemptArtifact) error
	LoadAttempt(context.Context, RunID, LogicalAttempt) (AttemptArtifact, error)
	LoadAttemptVersion(context.Context, RunID, LogicalAttempt, int) (AttemptArtifact, error)
}

// Dependencies are the explicitly assembled workflow dependencies. Checks
// is the ordered list of configured check commands, fully known before the
// workflow starts. A Checker is required only when Checks is not empty.
// RunPersistence is the Engine-consumer port for durable workflow state. A
// store must record BeginStage before invoking an external executor and must
// atomically pair a confirmed result with its next checkpoint.
// EvidencePersistence is deliberately narrower than RunPersistence. It
// exposes structured evidence operations without exposing SQL or public event
// storage to the Engine.
type EvidencePersistence interface {
	SaveEvidence(context.Context, EvidenceRecord) error
	LoadEvidence(context.Context, RunID, LogicalAttempt, string, int) (EvidenceRecord, error)
	ListEvidence(context.Context, RunID, LogicalAttempt, string) ([]EvidenceRecord, error)
}

type RunPersistence interface {
	CreateRun(context.Context, RunConfig, Baseline) (RunID, error)
	BeginStage(context.Context, RunID, StageStart) error
	CompleteStage(context.Context, RunID, InvocationID, StageResult) error
	LoadCheckpoint(context.Context, RunID) (Checkpoint, error)
	SaveArtifact(context.Context, RunID, LogicalAttempt, RunArtifact) error
	History(context.Context, RunID) ([]StageHistoryEntry, error)
}

// ResumePersistence exposes immutable run metadata without widening the
// persistence port required by lightweight M2 fakes.
type ResumePersistence interface {
	RunPersistence
	LoadRun(context.Context, RunID) (RunConfig, Baseline, error)
}

type ResumeArtifactStore interface {
	LoadAttempt(context.Context, RunID, LogicalAttempt) (AttemptArtifact, error)
}

type Dependencies struct {
	Publisher         Publisher
	RecordPublication func(RunID, Publication) error

	Planner         Planner
	Developer       Developer
	Reviewer        Reviewer
	Checker         Checker
	Processor       Processor
	ProcessorSource ProcessorSource
	Workspace       Workspace
	Checks          []CheckSpec
	// Persistence is optional for the in-memory M2 engine and is supplied by
	// production composition once durable runs are enabled.
	Persistence RunPersistence
	History     HistoryReader
	// RunConfig is the immutable production configuration used when creating
	// the durable run record.
	RunConfig RunConfig
	// Ready is called exactly once after durable run preparation and before any
	// provider invocation. Detached workers use it to complete registration.
	Ready func(context.Context, RunID) error
}
