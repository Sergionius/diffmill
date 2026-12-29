package domain

import "testing"

func TestPolicyBudget(t *testing.T) {
	tests := []struct {
		name       string
		policy     Policy
		used       int
		wantBudget int
		canFix     bool
	}{
		{"default", Policy{}, 1, DefaultMaxFixes, true},
		{"explicit zero", WithMaxFixes(0), 0, 0, false},
		{"explicit one", WithMaxFixes(1), 0, 1, true},
		{"used budget", WithMaxFixes(2), 2, 2, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.policy.Budget(); got != tt.wantBudget {
				t.Fatalf("Budget()=%d, want %d", got, tt.wantBudget)
			}
			if got := tt.policy.CanFix(tt.used); got != tt.canFix {
				t.Fatalf("CanFix()=%v, want %v", got, tt.canFix)
			}
		})
	}
}

func TestEvaluateAcceptance(t *testing.T) {
	validReview := Review{Verdict: Approve}
	requestChanges := Review{Verdict: RequestChanges, Findings: []string{"fix"}}
	tests := []struct {
		name  string
		input AcceptanceInput
		want  State
	}{
		{"accepted", AcceptanceInput{Diff: "diff", Checks: []Check{{ExitCode: 0}}, HasReview: true, Review: validReview, CurrentSnapshot: true}, Accepted},
		{"executor success does not override failed check", AcceptanceInput{Diff: "diff", Checks: []Check{{ExitCode: 1}}, HasReview: true, Review: validReview, CurrentSnapshot: true}, Rejected},
		{"skipped check is unverified", AcceptanceInput{Diff: "diff", Checks: []Check{{Skipped: true}}, HasReview: true, Review: validReview, CurrentSnapshot: true}, Unverified},
		{"partially skipped checks are unverified", AcceptanceInput{Diff: "diff", Checks: []Check{{ExitCode: 0}, {Skipped: true}}, HasReview: true, Review: validReview, CurrentSnapshot: true}, Unverified},
		{"no checks is unverified", AcceptanceInput{Diff: "diff", HasReview: true, Review: validReview, CurrentSnapshot: true}, Unverified},
		{"empty diff is rejected", AcceptanceInput{Diff: " ", Checks: []Check{{ExitCode: 0}}, HasReview: true, Review: validReview, CurrentSnapshot: true}, Rejected},
		{"invalid approve is rejected", AcceptanceInput{Diff: "diff", Checks: []Check{{ExitCode: 0}}, HasReview: true, Review: Review{Verdict: Approve, Findings: []string{"finding"}}, CurrentSnapshot: true}, Rejected},
		{"missing review is rejected", AcceptanceInput{Diff: "diff", Checks: []Check{{ExitCode: 0}}, CurrentSnapshot: true}, Rejected},
		{"request-changes without executed checks is not unverified", AcceptanceInput{Diff: "diff", HasReview: true, Review: requestChanges, CurrentSnapshot: true}, Rejected},
		{"stale snapshot is a technical failure, not a rejection", AcceptanceInput{Diff: "diff", Checks: []Check{{ExitCode: 0}}, HasReview: true, Review: validReview, CurrentSnapshot: false}, Failed},
		{"stale snapshot with approval and skipped checks is failed, not unverified", AcceptanceInput{Diff: "diff", Checks: []Check{{Skipped: true}}, HasReview: true, Review: validReview, CurrentSnapshot: false}, Failed},
		{"empty diff, missing review and stale snapshot together are not accepted", AcceptanceInput{Diff: " ", Checks: []Check{{ExitCode: 0}}, CurrentSnapshot: false}, Rejected},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := EvaluateAcceptance(tt.input); got != tt.want {
				t.Fatalf("EvaluateAcceptance()=%s, want %s", got, tt.want)
			}
		})
	}
}
