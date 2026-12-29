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
}

type AcceptanceInput struct {
	Diff            string
	Checks          []Check
	Review          Review
	HasReview       bool
	CurrentSnapshot bool
	HasChecks       bool
}

// EvaluateAcceptance applies product acceptance rules without knowing how
// checks, reviews, or snapshots were obtained.
func EvaluateAcceptance(input AcceptanceInput) State {
	if strings.TrimSpace(input.Diff) == "" {
		return Rejected
	}
	if !input.HasChecks {
		return Unverified
	}
	for _, check := range input.Checks {
		if check.ExitCode != 0 {
			return Rejected
		}
	}
	if !input.HasReview || !input.Review.Valid() {
		return Rejected
	}
	if input.Review.Verdict != Approve {
		return Rejected
	}
	if !input.CurrentSnapshot {
		return Rejected
	}
	return Accepted
}
