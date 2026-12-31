package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

func ReportRun(r engine.Result, duration time.Duration) string {
	return Report(r) + "duration: " + durationText(duration) + "\n"
}

func durationText(d time.Duration) string {
	minutes := fmt.Sprintf("%dm %ds", d/time.Minute%60, d/time.Second%60)
	if d >= time.Hour {
		return fmt.Sprintf("%dh %s", d/time.Hour, minutes)
	}
	return minutes
}

func ResultExitCode(r engine.Result) int {
	if r.Publication.Failed() {
		return 1
	}
	return ExitCode(r.State)
}

func publicationText(p engine.Publication) string {
	if p.Status == "" {
		return ""
	}
	text := "git: " + p.Status + "\n"
	if p.Commit != "" {
		text += "commit: " + p.Commit + "\n"
	}
	if p.Status == "push_failed" {
		text += "Local commit retained. Check the upstream before retrying git push.\n"
	}
	if p.Status == "commit_failed" || p.Status == "publication_unknown" {
		text += "Check git status and git log before retrying manually.\n"
	}
	return text
}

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
	b.WriteString(publicationText(r.Publication))
	legacyCommands := map[int]int{}
	for _, stage := range r.History {
		fmt.Fprintf(&b, "stage: %s", stage.Stage)
		if stage.Attempt > 0 {
			fmt.Fprintf(&b, " attempt=%d", stage.Attempt)
		}
		// Even the program name or a check label can contain secrets.
		if (stage.Stage == "check" || stage.Stage == "baseline") && stage.Check != nil && !stage.Check.Skipped {
			index := stage.Check.Index
			if index == 0 && stage.CheckIndex == 0 {
				// Pre-M5 callers did not persist an effective index. Keep their
				// historical sequential rendering without affecting new records.
				index = legacyCommands[stage.Attempt]
				legacyCommands[stage.Attempt]++
			} else if index < 0 {
				index = stage.CheckIndex
			}
			fmt.Fprintf(&b, " command=#%d", index+1)
		}
		if stage.Check != nil {
			if stage.Stage == "baseline" {
				b.WriteString(" checks: baseline")
			} else if stage.Check.Skipped {
				b.WriteString(" checks: skipped")
			} else if stage.Check.Comparison != nil {
				fmt.Fprintf(&b, " checks: %s exit=%d", stage.Check.Comparison.Kind, stage.Check.ExitCode)
			} else if stage.Check.ExitCode == 0 {
				b.WriteString(" checks: passed")
			} else {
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
	if summary := reportEvidenceSummary(r.History); summary != "" {
		b.WriteString(summary)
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

func reportEvidenceSummary(history []engine.StageRecord) string {
	latest := 0
	for _, stage := range history {
		if stage.Stage == "check" && stage.Check != nil && stage.Check.Comparison != nil && stage.Attempt > latest {
			latest = stage.Attempt
		}
	}
	var existing, added, resolved, missing int
	for _, stage := range history {
		if stage.Attempt != latest || stage.Check == nil || stage.Stage != "check" || stage.Check.Comparison == nil {
			continue
		}
		comparison := stage.Check.Comparison
		existing += len(comparison.ExistingIssues)
		added += len(comparison.NewIssues)
		resolved += len(comparison.ResolvedIssues)
		missing += len(comparison.MissingItems)
	}
	if existing == 0 && added == 0 && resolved == 0 && missing == 0 {
		return ""
	}
	return fmt.Sprintf("evidence: existing=%d new=%d resolved=%d missing=%d\n", existing, added, resolved, missing)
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
	case strings.HasPrefix(reason, "evidence processor unavailable"), strings.HasPrefix(reason, "check processor failed"), strings.HasPrefix(reason, "baseline processor failed"):
		return "evidence processor failed"
	case strings.HasPrefix(reason, "invalid check evidence"), strings.HasPrefix(reason, "invalid baseline evidence"):
		return "invalid evidence report"
	case strings.HasPrefix(reason, "processor source unavailable"), strings.HasPrefix(reason, "processor source cleanup failed"):
		return "processor source unavailable"
	case strings.HasPrefix(reason, "evidence baseline unavailable"):
		return "validation baseline unavailable"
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
	case reason == "auto_push requires a branch with a configured upstream", reason == "auto_push requires a single push URL":
		return reason
	case reason == "auto_save_plan requires a Git-ignored /docs/plans/ directory without symlinks":
		return reason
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
