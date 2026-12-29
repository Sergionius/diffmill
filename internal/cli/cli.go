package cli

import (
	"context"
	"fmt"
	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
	"io"
	"os/exec"
	"strings"
)

// Dependencies are supplied by the composition root or tests.
type Dependencies = engine.Dependencies

func Run(ctx context.Context, args []string, workdir string, out, errOut io.Writer, deps Dependencies) int {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h")) {
		fmt.Fprint(out, Help)
		return 0
	}
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version") {
		fmt.Fprintln(out, "diffmill", Version)
		return 0
	}
	if len(args) == 1 && args[0] == "doctor" {
		doctor(out)
		return 0
	}
	if len(args) != 3 || args[0] != "run" || args[1] != "feature" || strings.TrimSpace(args[2]) == "" {
		fmt.Fprint(errOut, Help)
		return 2
	}
	// Progress warnings, such as the skipped-checks notice, go to stderr
	// while the run is still executing.
	result := engine.Run(ctx, engine.RunRequest{Task: args[2], Workdir: workdir, Policy: domain.DefaultPolicy(), Warnings: errOut}, deps)
	fmt.Fprint(out, Report(result))
	return ExitCode(result.State)
}

const Help = `Diffmill — local-first software factory for coding agents

Usage:
  diffmill [--help | --version | doctor]
  diffmill run feature <task>

M1 supports the feature workflow only with explicitly injected test adapters;
production agent adapters are not connected yet. No real agent is run by the
production binary.
`

var Version = "dev"

func doctor(out io.Writer) {
	for _, tool := range []string{"git", "pi", "codex", "claude", "opencode", "grok", "orca", "cdt"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			path = "not found on PATH"
		}
		fmt.Fprintf(out, "%-10s %s\n", tool, path)
	}
}
func ExitCode(s domain.State) int {
	switch s {
	case domain.Accepted:
		return 0
	case domain.Interrupted:
		return 130
	case domain.Unverified:
		return 3
	default:
		return 1
	}
}
