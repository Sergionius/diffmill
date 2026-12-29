package domain

import "strings"

const DefaultMaxFixes = 2

type Policy struct {
	MaxFixes    int
	MaxFixesSet bool
}

func DefaultPolicy() Policy { return Policy{MaxFixes: DefaultMaxFixes, MaxFixesSet: true} }

// WithMaxFixes makes an explicitly configured limit, including zero.
func WithMaxFixes(limit int) Policy { return Policy{MaxFixes: limit, MaxFixesSet: true} }

func (p Policy) Budget() int {
	if !p.MaxFixesSet {
		return DefaultMaxFixes
	}
	return p.MaxFixes
}

func (p Policy) Valid() bool          { return p.Budget() >= 0 }
func (p Policy) CanFix(used int) bool { return used < p.Budget() }

type Check struct {
	ExitCode int
	Skipped  bool
}

type AcceptanceInput struct {
	Diff            string
	Checks          []Check
	Review          Review
	HasReview       bool
	CurrentSnapshot bool
}

// EvaluateAcceptance applies product acceptance rules without knowing how
// checks, reviews, or snapshots were obtained. It owns the check-success
// calculation: the engine passes the observed check results as they are and
// never duplicates this evaluation. A rejection is a verdict about the work
// result, while a stale snapshot is a technical violation of the working
// copy integrity and fails the run instead of rejecting the result.
// Unverified requires a valid approval over a current snapshot; it is never
// returned for a missing or invalid approval or an invalid snapshot.
func EvaluateAcceptance(input AcceptanceInput) State {
	if strings.TrimSpace(input.Diff) == "" {
		return Rejected
	}
	if !input.CurrentSnapshot {
		return Failed
	}
	if !input.HasReview || !input.Review.Valid() {
		return Rejected
	}
	if input.Review.Verdict != Approve {
		return Rejected
	}
	missing := len(input.Checks) == 0
	for _, check := range input.Checks {
		if check.Skipped {
			missing = true
			continue
		}
		if check.ExitCode != 0 {
			return Rejected
		}
	}
	if missing {
		return Unverified
	}
	return Accepted
}
