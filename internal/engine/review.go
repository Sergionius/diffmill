package engine

import (
	"encoding/json"
	"fmt"
	"github.com/Sergionius/diffmill/internal/domain"
)

func parseReview(raw string) (domain.Review, error) {
	var wire struct {
		Verdict  string   `json:"verdict"`
		Findings []string `json:"findings"`
	}
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		return domain.Review{}, fmt.Errorf("invalid review: %w", err)
	}
	var extra map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &extra); err != nil || len(extra) != 2 || extra["verdict"] == nil || extra["findings"] == nil {
		return domain.Review{}, fmt.Errorf("invalid review fields")
	}
	r := domain.Review{Verdict: domain.Verdict(wire.Verdict), Findings: wire.Findings}
	if !r.Valid() {
		return domain.Review{}, fmt.Errorf("invalid review verdict")
	}
	return r, nil
}
