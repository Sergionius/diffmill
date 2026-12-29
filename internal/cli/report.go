package cli

import (
	"fmt"
	"github.com/Sergionius/diffmill/internal/engine"
)

func Report(r engine.Result) string {
	if r.State == "" {
		return "state: failed\nreason: unknown\n"
	}
	text := fmt.Sprintf("state: %s\n", r.State)
	if r.Review != nil {
		text += fmt.Sprintf("verdict: %s\n", r.Review.Verdict)
	}
	if r.Reason != "" {
		text += fmt.Sprintf("reason: %s\n", r.Reason)
	}
	return text
}
