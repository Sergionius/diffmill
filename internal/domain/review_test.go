package domain

import "testing"

func TestReviewValidation(t *testing.T) {
	tests := []struct {
		name   string
		review Review
		valid  bool
	}{
		{"approve without findings", Review{Verdict: Approve}, true},
		{"approve with findings", Review{Verdict: Approve, Findings: []string{"change it"}}, false},
		{"request changes with findings", Review{Verdict: RequestChanges, Findings: []string{"change it"}}, true},
		{"request changes without findings", Review{Verdict: RequestChanges}, false},
		{"unknown verdict", Review{Verdict: "later"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.review.Valid(); got != tt.valid {
				t.Fatalf("Valid()=%v, want %v", got, tt.valid)
			}
		})
	}
}
