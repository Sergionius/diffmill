package domain

import (
	"errors"
	"fmt"
)

// RecoveryAction is the only action a resume operation may take from a
// validated checkpoint.
type RecoveryAction string

const (
	RecoveryNone      RecoveryAction = "none"
	RecoveryPlan      RecoveryAction = "plan"
	RecoveryImplement RecoveryAction = "implement"
	RecoveryPartial   RecoveryAction = "continue-partial"
	RecoveryCheck     RecoveryAction = "check"
	RecoveryReview    RecoveryAction = "review"
	RecoveryFix       RecoveryAction = "fix"
	RecoveryAccept    RecoveryAction = "final-acceptance"
)

var (
	ErrRecoveryTerminal        = errors.New("run is already terminal")
	ErrRecoveryContract        = errors.New("incompatible recovery contract")
	ErrRecoveryBudget          = errors.New("invalid or exhausted fix budget")
	ErrRecoveryCheckpoint      = errors.New("contradictory recovery checkpoint")
	ErrRecoveryUnfinishedStage = errors.New("unfinished stage requires explicit continuation")
)

// RecoveryInput deliberately contains only validated, non-executable metadata.
// Commands are represented by their trusted indexes and the caller compares
// the supplied check fingerprint before constructing this value.
type RecoveryInput struct {
	ContractVersion int
	MaxFixes        int
	Checkpoint      RecoveryCheckpoint
	StartedStage    *StartedStage
}

type RecoveryCheckpoint struct {
	Attempt      int
	FixesUsed    int
	Confirmed    []ConfirmedCheck
	Next         RecoveryAction
	Terminal     bool
	Contract     int
	CurrentSnap  string
	PreviousSnap string
}

type ConfirmedCheck struct {
	Index    int
	ExitCode int
	Skipped  bool
}

type StartedStage struct {
	Stage   string
	Attempt int
	Fix     int
}

type RecoveryDecision struct {
	Action         RecoveryAction
	RequirePartial bool
}

// ValidateRecovery applies the pure safety rules shared by resume and tests.
// It rejects ambiguity rather than selecting a best-effort interpretation.
func ValidateRecovery(input RecoveryInput) (RecoveryDecision, error) {
	if input.ContractVersion <= 0 || input.Checkpoint.Contract != input.ContractVersion {
		return RecoveryDecision{}, ErrRecoveryContract
	}
	if input.MaxFixes < 0 || input.Checkpoint.FixesUsed < 0 || input.Checkpoint.FixesUsed > input.MaxFixes {
		return RecoveryDecision{}, ErrRecoveryBudget
	}
	cp := input.Checkpoint
	if cp.Attempt < 0 || cp.FixesUsed > cp.Attempt || (cp.Attempt == 0 && cp.FixesUsed != 0) || (cp.Attempt > 0 && cp.FixesUsed != cp.Attempt-1) {
		return RecoveryDecision{}, ErrRecoveryCheckpoint
	}
	if cp.CurrentSnap != "" && cp.PreviousSnap != "" && cp.Attempt == 1 && cp.CurrentSnap == cp.PreviousSnap {
		return RecoveryDecision{}, ErrRecoveryCheckpoint
	}
	if err := validateChecks(cp.Confirmed); err != nil {
		return RecoveryDecision{}, err
	}
	if input.StartedStage != nil {
		if cp.Terminal || cp.Next == RecoveryNone {
			return RecoveryDecision{}, ErrRecoveryCheckpoint
		}
		if input.StartedStage.Attempt != cp.Attempt || input.StartedStage.Attempt < 1 || input.StartedStage.Fix < 0 {
			return RecoveryDecision{}, ErrRecoveryCheckpoint
		}
		if input.StartedStage.Stage == "implement" || input.StartedStage.Stage == "fix" {
			return RecoveryDecision{Action: RecoveryPartial, RequirePartial: true}, ErrRecoveryUnfinishedStage
		}
	}
	if cp.Terminal || cp.Next == RecoveryNone {
		return RecoveryDecision{Action: RecoveryNone}, ErrRecoveryTerminal
	}
	if cp.Next == RecoveryFix && cp.FixesUsed >= input.MaxFixes {
		return RecoveryDecision{}, ErrRecoveryBudget
	}
	switch cp.Next {
	case RecoveryPlan, RecoveryImplement, RecoveryCheck, RecoveryReview, RecoveryFix, RecoveryAccept:
		return RecoveryDecision{Action: cp.Next}, nil
	default:
		return RecoveryDecision{}, fmt.Errorf("%w: unknown next action %q", ErrRecoveryCheckpoint, cp.Next)
	}
}

func validateChecks(checks []ConfirmedCheck) error {
	seen := make(map[int]struct{}, len(checks))
	for i, check := range checks {
		if check.Index < 0 || check.Index != i {
			return fmt.Errorf("%w: check order", ErrRecoveryCheckpoint)
		}
		if _, ok := seen[check.Index]; ok {
			return fmt.Errorf("%w: duplicate check", ErrRecoveryCheckpoint)
		}
		seen[check.Index] = struct{}{}
	}
	return nil
}
