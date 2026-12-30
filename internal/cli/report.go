package cli

import (
	"fmt"
	"strconv"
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
	if r.RunID.Valid() {
		fmt.Fprintf(&b, "run: %s\n", r.RunID)
	}
	fmt.Fprintf(&b, "state: %s\n", state)
	var checkAttempt, command int
	for _, stage := range r.History {
		fmt.Fprintf(&b, "stage: %s", stage.Stage)
		if stage.Attempt > 0 {
			fmt.Fprintf(&b, " attempt=%d", stage.Attempt)
		}
		// Even the program name or a check label can contain secrets.
		if stage.Stage == "check" && (stage.Check == nil || !stage.Check.Skipped) {
			if checkAttempt != stage.Attempt {
				command, checkAttempt = 0, stage.Attempt
			}
			command++
			fmt.Fprintf(&b, " command=#%d", command)
		}
		if stage.Check != nil {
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
		paths := make([]string, len(r.ChangedPaths))
		for i, path := range r.ChangedPaths {
			quoted := strconv.Quote(path)
			if quoted[1:len(quoted)-1] == path && !strings.Contains(path, ",") {
				paths[i] = path
			} else {
				paths[i] = quoted
			}
		}
		fmt.Fprintf(&b, "changed: %s\n", strings.Join(paths, ", "))
	}
	if r.Reason != "" {
		fmt.Fprintf(&b, "reason: %s\n", safeReason(r.Reason))
	}
	return b.String()
}

func safeReason(reason string) string {
	switch {
	case reason == "Diffmill workspace is already locked", reason == "run is already complete", reason == "invalid resume history", reason == "invalid resume checkpoint", reason == "invalid recovery artifacts or workspace changed unexpectedly", reason == "persistence failure", reason == "partial continuation failed", reason == "--continue-partial requires an unfinished implement or fix stage":
		return reason
	case reason == "context canceled":
		return reason
	case reason == "timeout", reason == "inactivity timeout", reason == "active tool timeout":
		return reason
	case reason == "no changes":
		return reason
	case reason == "fix limit reached":
		return reason
	case reason == "fix made no changes":
		return reason
	case reason == engine.ErrOutputConflict.Error(), reason == engine.ErrLocalOutput.Error(),
		reason == "invalid plan outputs", reason == "cannot inspect planned outputs", reason == "required tracked changes missing":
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
	case reason == engine.ErrBinaryChange.Error():
		return engine.ErrBinaryChange.Error()
	case reason == "feature adapters are not configured":
		return reason
	case reason == engine.ErrUnknownModel.Error(), reason == engine.ErrAuthorization.Error(), reason == engine.ErrModelMismatch.Error():
		return reason
	case strings.HasPrefix(reason, "provider unavailable"):
		return "provider unavailable"
	case reason == "check commands are configured without a checker":
		return reason
	case strings.HasPrefix(reason, "invalid check command"):
		return "invalid check command"
	case strings.HasPrefix(reason, "workspace changed"):
		return "workspace changed unexpectedly"
	case strings.HasPrefix(reason, "workspace unavailable"):
		return "workspace unavailable"
	case strings.HasPrefix(reason, "project configuration is not trusted"):
		return "project configuration is not trusted; review diffmill.yaml and confirm it in an interactive terminal, then retry your command"
	case strings.HasPrefix(reason, "planner model is required"), strings.HasPrefix(reason, "developer model is required"), strings.HasPrefix(reason, "reviewer model is required"):
		return reason
	case strings.HasPrefix(reason, "resume requires an M4 run"):
		return "resume requires an M4 run with saved models; start a new run"
	case strings.HasPrefix(reason, "project configuration changed while trust was requested"):
		return "project configuration changed while trust was requested"
	case strings.HasPrefix(reason, "project configuration changed since the original run"):
		return "project configuration changed since the original run"
	default:
		// Arbitrary infrastructure error text is never shown: the reason
		// collapses to a fixed safe phrase.
		return "operation failed"
	}
}
