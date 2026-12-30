package cli

import (
	"testing"

	"github.com/Sergionius/diffmill/internal/engine"
)

func TestParseResumeAllowsContinuePartial(t *testing.T) {
	opts, err := ParseOptions([]string{"resume", "run-1", "--continue-partial", "--check", "go test ./..."})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.ContinuePartial || len(opts.Checks) != 1 {
		t.Fatalf("options=%+v", opts)
	}
	if _, err := ParseOptions([]string{"resume", "run-1", "--continue-partial", "--continue-partial"}); err == nil {
		t.Fatal("duplicate continuation flag accepted")
	}
}

func TestParseResumePreservesCheckArgv(t *testing.T) {
	opts, err := ParseOptions([]string{"resume", "run-1", "--check", `go test "./pkg with space"`})
	if err != nil {
		t.Fatal(err)
	}
	if opts.Command != "resume" || opts.RunID != engine.RunID("run-1") {
		t.Fatalf("options=%+v", opts)
	}
	want := []string{"go", "test", "./pkg with space"}
	if len(opts.Checks) != 1 || len(opts.Checks[0].Argv) != len(want) {
		t.Fatalf("checks=%+v", opts.Checks)
	}
	for i := range want {
		if opts.Checks[0].Argv[i] != want[i] {
			t.Fatalf("argv=%v", opts.Checks[0].Argv)
		}
	}
}
