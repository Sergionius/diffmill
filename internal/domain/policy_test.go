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

func TestEvaluateAcceptanceEvidence(t *testing.T) {
	approve := Review{Verdict: Approve}
	baselineOnly := &EvidenceComparison{
		Kind: EvidenceBaselineOnly, BaselineItems: []string{"test"}, CurrentItems: []string{"test"},
		ExistingIssues:   []EvidenceIssueIdentity{{ItemID: "test", IssueID: "old", Fingerprint: "same"}},
		BaselineExitCode: 1, CurrentExitCode: 1,
	}
	passed := &EvidenceComparison{
		Kind: EvidencePassedResult, BaselineItems: []string{"test"}, CurrentItems: []string{"test"},
		BaselineExitCode: 0, CurrentExitCode: 0,
	}
	tests := []struct {
		name  string
		input AcceptanceInput
		want  State
	}{
		{"baseline only", AcceptanceInput{Diff: "diff", Checks: []Check{{ExitCode: 1, Comparison: baselineOnly}}, HasReview: true, Review: approve, CurrentSnapshot: true}, AcceptedWithBaseline},
		{"baseline plus strict success", AcceptanceInput{Diff: "diff", Checks: []Check{{ExitCode: 1, Comparison: baselineOnly}, {ExitCode: 0}}, HasReview: true, Review: approve, CurrentSnapshot: true}, AcceptedWithBaseline},
		{"all baseline issues resolved", AcceptanceInput{Diff: "diff", Checks: []Check{{ExitCode: 0, Comparison: passed}}, HasReview: true, Review: approve, CurrentSnapshot: true}, Accepted},
		{"new issue", AcceptanceInput{Diff: "diff", Checks: []Check{{ExitCode: 1, Comparison: &EvidenceComparison{Kind: EvidenceRegression, BaselineItems: []string{"test"}, CurrentItems: []string{"test"}, NewIssues: []EvidenceIssueIdentity{{ItemID: "test", IssueID: "new", Fingerprint: "new"}}, BaselineExitCode: 0, CurrentExitCode: 1}}}, HasReview: true, Review: approve, CurrentSnapshot: true}, Rejected},
		{"coverage loss at zero exit", AcceptanceInput{Diff: "diff", Checks: []Check{{ExitCode: 0, Comparison: &EvidenceComparison{Kind: EvidenceCoverageLoss, BaselineItems: []string{"test"}, CurrentItems: []string{"other"}, MissingItems: []string{"test"}, BaselineExitCode: 0, CurrentExitCode: 0}}}, HasReview: true, Review: approve, CurrentSnapshot: true}, Rejected},
		{"arbitrary passed marker", AcceptanceInput{Diff: "diff", Checks: []Check{{ExitCode: 0, Comparison: &EvidenceComparison{Kind: EvidencePassedResult}}}, HasReview: true, Review: approve, CurrentSnapshot: true}, Rejected},
		{"review rejected", AcceptanceInput{Diff: "diff", Checks: []Check{{ExitCode: 0, Comparison: passed}}, HasReview: true, Review: Review{Verdict: RequestChanges}, CurrentSnapshot: true}, Rejected},
		{"skipped", AcceptanceInput{Diff: "diff", Checks: []Check{{Skipped: true}}, HasReview: true, Review: approve, CurrentSnapshot: true}, Unverified},
		{"stale snapshot", AcceptanceInput{Diff: "diff", Checks: []Check{{ExitCode: 1, Comparison: baselineOnly}}, HasReview: true, Review: approve, CurrentSnapshot: false}, Failed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := EvaluateAcceptance(tt.input); got != tt.want {
				t.Fatalf("EvaluateAcceptance()=%s, want %s", got, tt.want)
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
