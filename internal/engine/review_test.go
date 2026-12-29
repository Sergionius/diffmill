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
		{"invalid utf-8 in verdict", "{\"verdict\":\"appro\xffve\",\"findings\":[]}", "", false},
		{"invalid utf-8 in findings", "{\"verdict\":\"approve\",\"findings\":[\"a\xffb\"]}", "", false},
		{"invalid utf-8 in unknown field", "{\"verdict\":\"approve\",\"findings\":[],\"fi\xffeld\":1}", "", false},
		{"escaped field name is the same key", `{"\u0076erdict":"approve","findings":[]}`, domain.Approve, true},
		{"escaped replacement character in finding", `{"verdict":"request-changes","findings":["\ufffd"]}`, domain.RequestChanges, true},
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

// Ambiguous objects: the struct decoder silently keeps the last duplicate
// and matches field names case-insensitively, so every case here must be
// caught by the strict pre-decode inspection.
func TestParseReviewRejectsAmbiguousKeys(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{"duplicate verdict, same value", `{"verdict":"approve","verdict":"approve","findings":[]}`},
		{"duplicate verdict, approve first", `{"verdict":"approve","verdict":"request-changes","findings":[]}`},
		{"duplicate verdict, request-changes first", `{"verdict":"request-changes","verdict":"approve","findings":["fix"]}`},
		{"duplicate findings, same value", `{"verdict":"approve","findings":[],"findings":[]}`},
		{"duplicate findings, different values", `{"verdict":"request-changes","findings":["a"],"findings":["b"]}`},
		{"escaped duplicate verdict", `{"verdict":"approve","\u0076erdict":"request-changes","findings":[]}`},
		{"escaped duplicate findings", `{"verdict":"approve","findings":[],"\u0066indings":["x"]}`},
		{"capitalized verdict", `{"Verdict":"approve","findings":[]}`},
		{"capitalized findings", `{"verdict":"approve","Findings":[]}`},
		{"uppercase fields", `{"VERDICT":"approve","FINDINGS":[]}`},
		{"case variant before exact name", `{"Verdict":"approve","verdict":"approve","findings":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseReview(tt.raw); err == nil {
				t.Fatalf("parseReview(%q) unexpectedly succeeded", tt.raw)
			}
		})
	}
}

func TestParseReviewRejectsTruncatedData(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{"no closing brace", `{"verdict":"approve","findings":[]`},
		{"unterminated verdict value", `{"verdict":"appro`},
		{"unterminated findings array", `{"verdict":"approve","findings":["a"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseReview(tt.raw); err == nil {
				t.Fatalf("parseReview(%q) unexpectedly succeeded", tt.raw)
			}
		})
	}
}

func TestParseReviewRejectsUnknownVerdictValues(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{"unknown verb", `{"verdict":"block","findings":[]}`},
		{"capitalized approve", `{"verdict":"Approve","findings":[]}`},
		{"underscore variant", `{"verdict":"request_changes","findings":["x"]}`},
		{"empty verdict", `{"verdict":"","findings":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseReview(tt.raw); err == nil {
				t.Fatalf("parseReview(%q) unexpectedly succeeded", tt.raw)
			}
		})
	}
}
