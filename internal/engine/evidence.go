package engine

import (
	"errors"
	"fmt"

	"github.com/Sergionius/diffmill/internal/domain"
)

// EvidenceResult keeps infrastructure failures separate from a validated
// quality comparison. A nil Error is required before the comparison can
// influence workflow routing.
type EvidenceResult struct {
	Comparison domain.EvidenceComparison
	Error      error
}

// CompareEvidence compares one check's baseline and current reports. Check
// identity belongs to the caller: reports from different commands must not be
// combined even when their item IDs happen to match.
func CompareEvidence(baseline, current domain.EvidenceReport, baselineExit, currentExit int) EvidenceResult {
	comparison, err := domain.CompareEvidence(baseline, current, baselineExit, currentExit)
	if err != nil {
		return EvidenceResult{Error: fmt.Errorf("%w: %v", ErrEvidenceTechnical, err)}
	}
	return EvidenceResult{Comparison: comparison}
}

// IsEvidenceTechnicalError makes the separation explicit for engine callers
// and leaves the underlying cause available for internal diagnostics.
func IsEvidenceTechnicalError(result EvidenceResult) bool { return result.Error != nil }

var ErrEvidenceTechnical = errors.New("evidence technical failure")
