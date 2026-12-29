package engine

import (
	"testing"

	"github.com/Sergionius/diffmill/internal/domain"
)

func TestParseReviewStrict(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want domain.Verdict
		ok   bool
	}{
		{"approve", `{"verdict":"approve","findings":[]}`, domain.Approve, true},
		{"request changes", `{"verdict":"request-changes","findings":["fix it"]}`, domain.RequestChanges, true},
		{"missing verdict", `{"findings":[]}`, "", false},
		{"missing findings", `{"verdict":"approve"}`, "", false},
		{"null verdict", `{"verdict":null,"findings":[]}`, "", false},
		{"null findings", `{"verdict":"approve","findings":null}`, "", false},
		{"wrong findings type", `{"verdict":"approve","findings":"none"}`, "", false},
		{"unknown field", `{"verdict":"approve","findings":[],"extra":1}`, "", false},
		{"unknown verdict", `{"verdict":"reject","findings":[]}`, "", false},
		{"markdown", "```json\n{\"verdict\":\"approve\",\"findings\":[]}\n```", "", false},
		{"second object", `{"verdict":"approve","findings":[]}{}`, "", false},
		{"trailing text", `{"verdict":"approve","findings":[]} trailing`, "", false},
		{"truncated", `{"verdict":"approve","findings":[]`, "", false},
		{"empty", " \n", "", false},
		{"approve findings", `{"verdict":"approve","findings":["not empty"]}`, "", false},
		{"request changes empty", `{"verdict":"request-changes","findings":[]}`, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseReview(tt.raw)
			if tt.ok {
				if err != nil || got.Verdict != tt.want {
					t.Fatalf("parseReview() = %+v, %v; want %q", got, err, tt.want)
				}
			} else if err == nil {
				t.Fatalf("parseReview(%q) unexpectedly succeeded: %+v", tt.raw, got)
			}
		})
	}
}
