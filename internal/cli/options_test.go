package cli

import (
	"reflect"
	"testing"

	"github.com/Sergionius/diffmill/internal/engine"
)

func TestParseOptionsIsolatedIsRunOnlyAndUnique(t *testing.T) {
	opts, err := ParseOptions([]string{"run", "feature", "task", "--isolated"})
	if err != nil || !opts.Isolated {
		t.Fatalf("isolated options = %+v, err=%v", opts, err)
	}
	if _, err := ParseOptions([]string{"run", "feature", "task", "--isolated", "--isolated"}); err == nil {
		t.Fatal("duplicate --isolated accepted")
	}
	if _, err := ParseOptions([]string{"status", "--isolated"}); err == nil {
		t.Fatal("--isolated accepted outside run")
	}
}

func TestParseOptionsDefaults(t *testing.T) {
	opts, err := ParseOptions([]string{"run", "feature", "Add an email field"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.Task != "Add an email field" || opts.Planner != ProviderPi || opts.Developer != ProviderPi || opts.Reviewer != ProviderClaude {
		t.Fatalf("options = %+v", opts)
	}
	if len(opts.Checks) != 0 || opts.PlannerSet || opts.DeveloperSet || opts.ReviewerSet {
		t.Fatalf("defaults = %+v", opts)
	}
}

func TestParseOptionsAllowsIndependentProviders(t *testing.T) {
	opts, err := ParseOptions([]string{
		"run", "feature", "task",
		"--planner", "codex", "--developer", "omp", "--reviewer", "opencode",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := []Provider{opts.Planner, opts.Developer, opts.Reviewer}; !reflect.DeepEqual(got, []Provider{ProviderCodex, ProviderOMP, ProviderOpenCode}) {
		t.Fatalf("providers = %v", got)
	}
}

func TestParseOptionsModelsAndExplicitProviders(t *testing.T) {
	opts, err := ParseOptions([]string{"run", "feature", "task", "--developer", "codex", "--developer-model", "gpt-5.2", "--reviewer-model", "claude-opus"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.DeveloperSet || opts.PlannerSet || opts.DeveloperModel == nil || *opts.DeveloperModel != "gpt-5.2" || opts.ReviewerModel == nil {
		t.Fatalf("options = %+v", opts)
	}
	if _, err := ParseOptions([]string{"run", "feature", "task", "--planner-model", "bad model"}); err == nil {
		t.Fatal("whitespace model accepted")
	}
	if _, err := ParseOptions([]string{"run", "feature", "task", "--planner-model", "pi/x", "--planner-model", "pi/y"}); err == nil {
		t.Fatal("duplicate model accepted")
	}
}

func TestParseOptionsPreservesCheckOrderAndLiteralArgv(t *testing.T) {
	opts, err := ParseOptions([]string{
		"run", "feature", "task",
		"--check", `go test "./pkg with space"`,
		"--check", `printf '%s' '$HOME' '*.go'`,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []engine.CheckSpec{
		{Name: "go", Argv: []string{"go", "test", "./pkg with space"}},
		{Name: "printf", Argv: []string{"printf", "%s", "$HOME", "*.go"}},
	}
	if !reflect.DeepEqual(opts.Checks, want) {
		t.Fatalf("checks = %#v, want %#v", opts.Checks, want)
	}
}

func TestParseCommandLineSupportsEscapingAndQuotes(t *testing.T) {
	got, err := parseCommandLine(`tool one\ two "three four" 'five six' \|`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"tool", "one two", "three four", "five six", "|"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("argv = %#v, want %#v", got, want)
	}
}

func TestParseOptionsRejectsInvalidInput(t *testing.T) {
	cases := [][]string{
		{"run", "feature", "task", "--planner", "gemini"},
		{"run", "feature", "task", "--planner", "pi", "--planner", "claude"},
		{"run", "feature", "task", "--unknown"},
		{"run", "feature", "task", "--check"},
		{"run", "feature", "task", "--check", ""},
		{"run", "feature", "task", "--check", `tool ''`},
		{"run", "feature", "task", "--check", `tool "unterminated`},
		{"run", "feature", "task", "--check", `tool trailing\`},
		{"run", "feature", "task", "--check", `tool | other`},
		{"run", "feature", "task", "extra"},
	}
	for _, args := range cases {
		if _, err := ParseOptions(args); err == nil {
			t.Errorf("ParseOptions(%q) succeeded", args)
		}
	}
}

func TestParseHistoryOptions(t *testing.T) {
	status, err := ParseOptions([]string{"status"})
	if err != nil || status.Command != "status" {
		t.Fatalf("status=%+v err=%v", status, err)
	}
	logs, err := ParseOptions([]string{"logs", "abcdef0123456789", "--attempt", "2"})
	if err != nil || logs.Command != "logs" || logs.Attempt != 2 {
		t.Fatalf("logs=%+v err=%v", logs, err)
	}
	if _, err := ParseOptions([]string{"logs", "abcdef0123456789", "--attempt", "0"}); err == nil {
		t.Fatal("zero attempt accepted")
	}
}

func TestParseOptionsRejectsRemovedTrust(t *testing.T) {
	if _, err := ParseOptions([]string{"trust"}); err == nil {
		t.Fatal("accepted removed trust command")
	}
	if _, err := ParseOptions([]string{"preflight", "--trust"}); err == nil {
		t.Fatal("preflight accepted removed --trust flag")
	}
}

func TestParseOptionsDoesNotExecuteCommandSubstitution(t *testing.T) {
	opts, err := ParseOptions([]string{"run", "feature", "task", "--check", `printf '$(touch should-not-exist)'`})
	if err != nil {
		t.Fatal(err)
	}
	if got := opts.Checks[0].Argv; !reflect.DeepEqual(got, []string{"printf", "$(touch should-not-exist)"}) {
		t.Fatalf("argv = %#v", got)
	}
}
