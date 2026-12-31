package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

func TestReportRunFormatsDuration(t *testing.T) {
	for _, tc := range []struct {
		name     string
		duration time.Duration
		want     string
	}{
		{"zero", 0, "duration: 0m 0s"},
		{"fractional second", 999 * time.Millisecond, "duration: 0m 0s"},
		{"minute", time.Minute, "duration: 1m 0s"},
		{"eighty three seconds", 83 * time.Second, "duration: 1m 23s"},
		{"over an hour", time.Hour + 2*time.Minute + 3*time.Second, "duration: 1h 2m 3s"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ReportRun(engine.Result{State: domain.Accepted}, tc.duration)
			if !strings.Contains(got, tc.want) || strings.Count(got, "duration:") != 1 {
				t.Fatalf("report=%q, want %q once", got, tc.want)
			}
		})
	}
}

func TestReportRunIncludesDurationOnceForTerminalStates(t *testing.T) {
	for _, state := range []domain.State{domain.Accepted, domain.AcceptedWithBaseline, domain.Rejected, domain.Failed, domain.Unverified, domain.Interrupted} {
		got := ReportRun(engine.Result{State: state}, 83*time.Second)
		if strings.Count(got, "duration: 1m 23s") != 1 {
			t.Errorf("state=%s report=%q", state, got)
		}
	}
}

func TestReportDoesNotLeakDiagnostics(t *testing.T) {
	result := engine.Result{
		State:  domain.Failed,
		Reason: "check failed",
		History: []engine.StageRecord{{Stage: "check", Attempt: 1, Check: &engine.CheckResult{
			Argv:     []string{"tool", "--token", "synthetic-secret"},
			ExitCode: 1, Stdout: "RAW-STDOUT-TOKEN", Stderr: "RAW-STDERR-TOKEN", Diagnostics: "TOKEN=synthetic-secret",
		}}},
	}
	output := Report(result)
	if strings.Contains(output, "synthetic-secret") || strings.Contains(output, "TOKEN=") ||
		strings.Contains(output, "RAW-STDOUT-TOKEN") || strings.Contains(output, "RAW-STDERR-TOKEN") {
		t.Fatalf("report leaked diagnostics: %q", output)
	}
	if !strings.Contains(output, "state: failed") || !strings.Contains(output, "checks: failed exit=1") {
		t.Fatalf("report=%q", output)
	}
}

func TestReportTerminalStates(t *testing.T) {
	for _, state := range []domain.State{domain.Accepted, domain.AcceptedWithBaseline, domain.Rejected, domain.Failed, domain.Unverified, domain.Interrupted} {
		if got := Report(engine.Result{State: state}); !strings.Contains(got, "state: "+string(state)) {
			t.Errorf("state=%s report=%q", state, got)
		}
	}
}

func TestReportSkippedChecks(t *testing.T) {
	result := engine.Result{State: domain.Unverified, History: []engine.StageRecord{
		{Stage: "check", Attempt: 1, Check: &engine.CheckResult{Skipped: true}},
		{Stage: "review", Attempt: 1, Review: &domain.Review{Verdict: domain.Approve}},
	}}
	got := Report(result)
	if !strings.Contains(got, "checks: skipped") {
		t.Fatalf("report=%q", got)
	}
	if strings.Index(got, "checks: skipped") > strings.Index(got, "stage: review") {
		t.Fatalf("skipped warning appears after review: %q", got)
	}
}

// Every executed check command is reported separately under its own command
// label, so multiple commands of one attempt stay distinguishable.
func TestReportEvidenceSummaryIsSafeAndUsesEffectiveIndex(t *testing.T) {
	result := engine.Result{State: domain.AcceptedWithBaseline, History: []engine.StageRecord{
		{Stage: "baseline", Attempt: 1, CheckIndex: 1, Check: &engine.CheckResult{Index: 1, ExitCode: 1, Mode: "evidence"}},
		{Stage: "check", Attempt: 1, CheckIndex: 1, Check: &engine.CheckResult{Index: 1, ExitCode: 1, Mode: "evidence", Comparison: &domain.EvidenceComparison{Kind: domain.EvidenceBaselineOnly, ExistingIssues: []domain.EvidenceIssueIdentity{{ItemID: "secret-item", IssueID: "secret-issue", Fingerprint: "secret-fingerprint"}}, ResolvedIssues: []domain.EvidenceIssueIdentity{{ItemID: "resolved", IssueID: "issue", Fingerprint: "fp"}}}}},
	}}
	got := Report(result)
	for _, want := range []string{"state: accepted_with_baseline", "stage: baseline attempt=1 command=#2 checks: baseline", "checks: baseline_only exit=1", "evidence: existing=1 new=0 resolved=1 missing=0"} {
		if !strings.Contains(got, want) {
			t.Fatalf("report=%q missing %q", got, want)
		}
	}
	if strings.Contains(got, "secret-item") || strings.Contains(got, "secret-fingerprint") || strings.Contains(got, "checks: passed") {
		t.Fatalf("unsafe or misleading report=%q", got)
	}
}

func TestReportLabelsEachExecutedCheck(t *testing.T) {
	result := engine.Result{
		State: domain.Rejected,
		History: []engine.StageRecord{
			{Stage: "check", Attempt: 1, Check: &engine.CheckResult{Argv: []string{"go", "test", "./..."}, ExitCode: 0}},
			{Stage: "check", Attempt: 1, Check: &engine.CheckResult{Argv: []string{"go", "vet", "./..."}, ExitCode: 1}},
		},
	}
	got := Report(result)
	if !strings.Contains(got, `command=#1`) || !strings.Contains(got, `command=#2`) {
		t.Fatalf("report=%q", got)
	}
	if strings.Count(got, "stage: check") != 2 {
		t.Fatalf("report=%q", got)
	}
}

// Terminal technical failures surface only through safe reasons: specific
// phrases for recognized workspace conditions, a fixed fallback for
// arbitrary infrastructure errors.
func TestReportSafeReasonsForTerminalFailures(t *testing.T) {
	for _, tc := range []struct{ reason, want string }{
		{"context canceled", "context canceled"},
		{"timeout", "timeout"},
		{"repository has no HEAD", "repository has no HEAD"},
		{"working tree and index must be clean", "working tree and index must be clean"},
		{"binary changes are not supported", "binary changes are not supported"},
		{"binary changes are not supported: secret", "operation failed"},
		{"invalid check command secret", "invalid check command"},
		{"snapshot failed", "snapshot failed"},
		{"diff failed", "diff failed"},
		{"fix failed", "fix failed"},
		{"workspace changed unexpectedly", "workspace changed unexpectedly"},
		{"workspace unavailable", "workspace unavailable"},
		{"project configuration is not trusted: /sensitive/path", "project configuration is not trusted; review diffmill.yaml and confirm it in an interactive terminal, then retry your command"},
		{"project configuration changed while trust was requested: secret", "project configuration changed while trust was requested"},
		{"fatal: cannot read objects", "operation failed"},
	} {
		out := Report(engine.Result{State: domain.Failed, Reason: tc.reason})
		if !strings.Contains(out, "reason: "+tc.want) {
			t.Errorf("reason=%q report=%q, want reason: %s", tc.reason, out, tc.want)
		}
		if tc.reason != tc.want && strings.Contains(out, tc.reason) {
			t.Errorf("raw infrastructure reason leaked: %q in %q", tc.reason, out)
		}
	}
}

// Stages that started and finished with an error are reported as failed.
func TestReportMarksFailedStages(t *testing.T) {
	result := engine.Result{
		State:  domain.Failed,
		Reason: "planning failed",
		History: []engine.StageRecord{
			{Stage: "plan", Attempt: 1, Failed: true},
			{Stage: "check", Attempt: 1, Check: &engine.CheckResult{Skipped: true}, Failed: true},
			{Stage: "review", Attempt: 1, Review: &domain.Review{Verdict: domain.Approve}, Failed: true},
		},
	}
	out := Report(result)
	for _, want := range []string{
		"stage: plan attempt=1 failed",
		"stage: check attempt=1 checks: skipped failed",
		"stage: review attempt=1 verdict: approve failed",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("report %q misses %q", out, want)
		}
	}
}

// A failure result reached after real changes keeps the changed paths
// accessible in the report while the raw diagnostics of executed commands
// stay in the run history and never reach the user.
func TestReportShowsChangedPathsOnFailureWithoutRawDiagnostics(t *testing.T) {
	result := engine.Result{
		State:        domain.Rejected,
		Reason:       "fix limit reached",
		ChangedPaths: []string{"greeting.txt", "docs/structure-Ω.md"},
		Review:       &domain.Review{Verdict: domain.RequestChanges, Findings: []string{"Rewrite this section"}},
		History: []engine.StageRecord{{Stage: "check", Attempt: 2, Check: &engine.CheckResult{
			ExitCode: 1, Stdout: "RAW-STDOUT-TOKEN", Stderr: "RAW-STDERR-TOKEN", Diagnostics: "SECRET-DIAGNOSTICS",
		}}},
	}
	out := Report(result)
	if !strings.Contains(out, "changed: greeting.txt, docs/structure-Ω.md") {
		t.Fatalf("report=%q", out)
	}
	for _, leaked := range []string{"RAW-STDOUT-TOKEN", "RAW-STDERR-TOKEN", "SECRET-DIAGNOSTICS"} {
		if strings.Contains(out, leaked) {
			t.Fatalf("report leaked raw diagnostics %q: %q", leaked, out)
		}
	}
}

func TestReportEscapesControlCharactersInPaths(t *testing.T) {
	paths := []string{"report-Ω.txt", "with space.txt", "with\ttab.txt", "line\nbreak.txt", "\x1b[31mpath.txt"}
	out := Report(engine.Result{State: domain.Accepted, ChangedPaths: paths})
	if !strings.Contains(out, `changed: report-Ω.txt, with space.txt, "with\ttab.txt", "line\nbreak.txt", "\x1b[31mpath.txt"`) || strings.ContainsAny(out, "\t\x1b") || strings.Count(out, "\n") != 2 {
		t.Fatalf("report=%q", out)
	}
	if !strings.HasPrefix(out, "state: accepted\n") {
		t.Fatalf("report structure broken: %q", out)
	}
	if strings.Count(out, "changed: ") != 1 {
		t.Fatalf("report=%q", out)
	}
}
