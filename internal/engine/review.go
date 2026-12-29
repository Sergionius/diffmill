package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"github.com/Sergionius/diffmill/internal/domain"
)

func parseReview(raw string) (domain.Review, error) {
	if len(bytes.TrimSpace([]byte(raw))) == 0 {
		return domain.Review{}, fmt.Errorf("invalid review: empty response")
	}
	var wire struct {
		Verdict  *string   `json:"verdict"`
		Findings *[]string `json:"findings"`
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return domain.Review{}, fmt.Errorf("invalid review: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return domain.Review{}, fmt.Errorf("invalid review: multiple JSON values")
		}
		return domain.Review{}, fmt.Errorf("invalid review: trailing data")
	}
	if wire.Verdict == nil || wire.Findings == nil {
		return domain.Review{}, fmt.Errorf("invalid review: required fields missing or null")
	}
	r := domain.Review{Verdict: domain.Verdict(*wire.Verdict), Findings: *wire.Findings}
	if err := r.Validate(); err != nil {
		return domain.Review{}, err
	}
	return r, nil
}
