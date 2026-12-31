package domain

import (
	"testing"
)

func evidence(items ...EvidenceItem) EvidenceReport {
	return EvidenceReport{Version: EvidenceVersion, Complete: true, Items: items}
}
func passed(id string) EvidenceItem { return EvidenceItem{ID: id, Status: EvidencePassed} }
func failed(id string, issues ...EvidenceIssue) EvidenceItem {
	return EvidenceItem{ID: id, Status: EvidenceFailed, Issues: issues}
}
func issue(id, fingerprint string) EvidenceIssue {
	return EvidenceIssue{ID: id, Fingerprint: fingerprint}
}

func TestEvidenceValidation(t *testing.T) {
	valid := evidence(failed("a", issue("x", "one")), passed("b"))
	cases := []struct {
		name   string
		report EvidenceReport
		exit   int
	}{
		{"empty", EvidenceReport{Version: EvidenceVersion, Complete: true}, 0},
		{"incomplete", EvidenceReport{Version: EvidenceVersion, Complete: false, Items: []EvidenceItem{passed("a")}}, 0},
		{"duplicate item", evidence(passed("a"), passed("a")), 0},
		{"failed without issue", evidence(failed("a")), 1},
		{"passed with issue", evidence(EvidenceItem{ID: "a", Status: EvidencePassed, Issues: []EvidenceIssue{issue("x", "f")}}), 0},
		{"zero with failed", valid, 0},
		{"nonzero without failed", evidence(passed("a")), 1},
		{"skipped only", evidence(EvidenceItem{ID: "a", Status: EvidenceSkipped}), 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateEvidenceReport(tc.report, tc.exit); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
	if err := ValidateEvidenceReport(valid, 1); err != nil {
		t.Fatalf("valid report rejected: %v", err)
	}
}

func TestEvidenceComparisonTable(t *testing.T) {
	a := issue("failure", "a")
	b := issue("failure", "b")
	base := evidence(failed("one", a), passed("two"), passed("three"))
	cases := []struct {
		name                             string
		current                          EvidenceReport
		exit                             int
		kind                             EvidenceComparisonKind
		existing, new, resolved, missing int
	}{
		{"same errors", evidence(failed("one", a), passed("two"), passed("three")), 1, EvidenceBaselineOnly, 1, 0, 0, 0},
		{"all fixed", evidence(passed("one"), passed("two"), passed("three")), 0, EvidencePassedResult, 0, 0, 1, 0},
		{"replacement", evidence(failed("one", b), passed("two"), passed("three")), 1, EvidenceRegression, 0, 1, 1, 0},
		{"missing", evidence(passed("two"), passed("three")), 0, EvidenceCoverageLoss, 0, 0, 0, 1},
		{"skipped", evidence(EvidenceItem{ID: "one", Status: EvidenceSkipped}, passed("two"), passed("three")), 0, EvidenceCoverageLoss, 0, 0, 0, 1},
		{"new item", evidence(failed("one", a), passed("two"), passed("three"), passed("four")), 1, EvidenceBaselineOnly, 1, 0, 0, 0},
		{"new failure", evidence(failed("one", a), failed("four", b), passed("two"), passed("three")), 1, EvidenceRegression, 1, 1, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CompareEvidence(base, tc.current, 1, tc.exit)
			if err != nil {
				t.Fatal(err)
			}
			if got.Kind != tc.kind || len(got.ExistingIssues) != tc.existing || len(got.NewIssues) != tc.new || len(got.ResolvedIssues) != tc.resolved || len(got.MissingItems) != tc.missing {
				t.Fatalf("got kind=%s existing=%d new=%d resolved=%d missing=%d", got.Kind, len(got.ExistingIssues), len(got.NewIssues), len(got.ResolvedIssues), len(got.MissingItems))
			}
		})
	}
}

func TestEvidenceDigestIgnoresArrayOrder(t *testing.T) {
	a := evidence(failed("b", issue("z", "2"), issue("a", "1")), passed("a"))
	b := evidence(passed("a"), failed("b", issue("a", "1"), issue("z", "2")))
	da, err := EvidenceDigest(a)
	if err != nil {
		t.Fatal(err)
	}
	db, err := EvidenceDigest(b)
	if err != nil {
		t.Fatal(err)
	}
	if da != db {
		t.Fatalf("digests differ: %s %s", da, db)
	}
}
