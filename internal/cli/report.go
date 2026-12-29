package cli

import (
	"fmt"
	"strings"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

func Report(r engine.Result) string {
	var b strings.Builder
	state := r.State
	if state == "" {
		state = domain.Failed
	}
	fmt.Fprintf(&b, "state: %s\n", state)
	for _, stage := range r.History {
		fmt.Fprintf(&b, "stage: %s", stage.Stage)
		if stage.Attempt > 0 {
			fmt.Fprintf(&b, " attempt=%d", stage.Attempt)
		}
		if stage.Check != nil {
			if len(stage.Check.Argv) > 0 {
				fmt.Fprintf(&b, " command=%q", strings.Join(stage.Check.Argv, " "))
			}
			switch {
			case stage.Check.Skipped:
				b.WriteString(" checks: skipped")
			case stage.Check.ExitCode == 0:
				b.WriteString(" checks: passed")
			default:
				fmt.Fprintf(&b, " checks: failed exit=%d", stage.Check.ExitCode)
			}
		}
		if stage.Review != nil {
			fmt.Fprintf(&b, " verdict: %s", stage.Review.Verdict)
		}
		if stage.Failed {
			b.WriteString(" failed")
		}
		b.WriteByte('\n')
	}
	if r.Review != nil {
		fmt.Fprintf(&b, "verdict: %s\n", r.Review.Verdict)
	}
	if len(r.ChangedPaths) > 0 {
		fmt.Fprintf(&b, "changed: %s\n", strings.Join(r.ChangedPaths, ", "))
	}
	if r.Reason != "" {
		fmt.Fprintf(&b, "reason: %s\n", safeReason(r.Reason))
	}
	return b.String()
}

func safeReason(reason string) string {
	switch {
	case reason == "context canceled":
		return reason
	case reason == "timeout":
		return reason
	case reason == "no changes":
		return reason
	case reason == "fix limit reached":
		return reason
	case reason == "fix made no changes":
		return reason
	case reason == "planning failed":
		return reason
	case reason == "implementation failed":
		return reason
	case reason == "check failed":
		return reason
	case reason == "review failed":
		return reason
	case reason == "fix failed":
		return reason
	case reason == "invalid review":
		return reason
	case reason == "snapshot failed":
		return reason
	case reason == "diff failed":
		return reason
	case reason == "repository has no HEAD":
		return reason
	case reason == "working tree and index must be clean":
		return reason
	case strings.HasPrefix(reason, "binary changes are not supported"):
		return reason
	case reason == "feature adapters are not configured":
		return reason
	case reason == "check commands are configured without a checker":
		return reason
	case strings.HasPrefix(reason, "invalid check command"):
		return reason
	case strings.HasPrefix(reason, "workspace changed"):
		return "workspace changed unexpectedly"
	case strings.HasPrefix(reason, "workspace unavailable"):
		return "workspace unavailable"
	default:
		// Arbitrary infrastructure error text is never shown: the reason
		// collapses to a fixed safe phrase.
		return "operation failed"
	}
}
