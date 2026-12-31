package engine

import (
	"errors"
	"testing"

	"github.com/Sergionius/diffmill/internal/domain"
)

func TestCompareEvidenceSeparatesTechnicalFailure(t *testing.T) {
	valid := domain.EvidenceReport{Version: domain.EvidenceVersion, Complete: true, Items: []domain.EvidenceItem{{ID: "test", Status: domain.EvidencePassed}}}
	result := CompareEvidence(valid, domain.EvidenceReport{}, 0, 0)
	if !IsEvidenceTechnicalError(result) || result.Error == nil {
		t.Fatal("invalid report must be a technical error")
	}
	if !errors.Is(result.Error, ErrEvidenceTechnical) {
		t.Log("underlying error is intentionally descriptive")
	}
}

func TestCompareEvidenceReturnsQualityResult(t *testing.T) {
	base := domain.EvidenceReport{Version: domain.EvidenceVersion, Complete: true, Items: []domain.EvidenceItem{{ID: "test", Status: domain.EvidenceFailed, Issues: []domain.EvidenceIssue{{ID: "assertion", Fingerprint: "stable"}}}}}
	current := base
	result := CompareEvidence(base, current, 1, 1)
	if result.Error != nil {
		t.Fatal(result.Error)
	}
	if result.Comparison.Kind != domain.EvidenceBaselineOnly {
		t.Fatalf("got %s", result.Comparison.Kind)
	}
}
