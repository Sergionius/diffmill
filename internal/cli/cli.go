package cli

import (
	"context"
	"fmt"
	"io"
	"os/exec"

	"github.com/Sergionius/diffmill/internal/adapters/git"
	"github.com/Sergionius/diffmill/internal/config"
	"github.com/Sergionius/diffmill/internal/domain"
	"github.com/Sergionius/diffmill/internal/engine"
)

// Dependencies are supplied by the composition root or tests.
type Dependencies = engine.Dependencies

// DependencyFactory builds production dependencies only after CLI syntax has
// been validated. Tests can continue to inject Dependencies directly through
// Run, while the composition root uses RunWithFactory.
type DependencyFactory func(context.Context, string, Options) (Dependencies, func() error, error)

func Run(ctx context.Context, args []string, workdir, version string, out, errOut io.Writer, deps Dependencies) int {
	return runParsed(ctx, args, workdir, version, out, errOut, func(context.Context, string, Options) (Dependencies, func() error, error) {
		return deps, nil, nil
	})
}

func RunWithFactory(ctx context.Context, args []string, workdir, version string, out, errOut io.Writer, factory DependencyFactory) int {
	return runParsed(ctx, args, workdir, version, out, errOut, factory)
}

func runParsed(ctx context.Context, args []string, workdir, version string, out, errOut io.Writer, factory DependencyFactory) int {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h")) {
		fmt.Fprint(out, Help)
		return 0
	}
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version") {
		fmt.Fprintln(out, "diffmill", version)
		return 0
	}
	if len(args) == 1 && args[0] == "doctor" {
		doctor(out)
		return 0
	}
	options, err := ParseOptions(args)
	if err != nil {
		fmt.Fprintln(errOut, err)
		fmt.Fprint(errOut, Help)
		return 2
	}
	if options.Command == "init" {
		root, err := (git.Workspace{}).Root(ctx, workdir)
		if err != nil {
			fmt.Fprintln(out, "state: failed")
			fmt.Fprintln(out, "reason: "+safeReason(err.Error()))
			return 1
		}
		path, err := config.CreateProjectConfig(root)
		if err != nil {
			fmt.Fprintln(out, "state: failed")
			fmt.Fprintln(out, "reason: "+safeReason(err.Error()))
			return 1
		}
		fmt.Fprintf(out, config.InitInstructions, path)
		return 0
	}
	if factory == nil {
		fmt.Fprintln(out, "state: failed")
		fmt.Fprintln(out, "reason: provider unavailable")
		return 1
	}
	deps, cleanup, err := factory(ctx, workdir, options)
	if err != nil {
		fmt.Fprintln(out, "state: failed")
		reason, ok := config.Diagnostic(err)
		if !ok {
			reason = safeReason(err.Error())
		}
		fmt.Fprintln(out, "reason: "+reason)
		return 1
	}
	if cleanup == nil {
		cleanup = func() error { return nil }
	}
	defer cleanup()
	// Progress warnings, such as the skipped-checks notice, go to stderr
	// while the run is still executing.
	if options.Command == "status" {
		return runStatus(ctx, options, out, deps)
	}
	if options.Command == "logs" {
		return runLogs(ctx, options, out, deps)
	}
	if options.Command == "resume" {
		return runResume(ctx, options, workdir, out, errOut, deps)
	}
	if options.Checks != nil && deps.Checks == nil {
		deps.Checks = options.Checks
	}
	policy := domain.DefaultPolicy()
	if deps.RunConfig.ConfigVersion != 0 {
		policy = domain.WithMaxFixes(deps.RunConfig.MaxFixes)
	}
	result := engine.Run(ctx, engine.RunRequest{
		Task: options.Task, Workdir: workdir, Policy: policy, Warnings: errOut,
		OnRunCreated: func(id engine.RunID) { fmt.Fprintf(out, "run: %s\n", id) },
	}, deps)
	fmt.Fprint(out, Report(result))
	return ExitCode(result.State)
}

const Help = `Diffmill — local-first software factory for coding agents

Usage:
  diffmill [--help | --version | doctor]
  diffmill init
  diffmill run feature <task>
      [--planner pi|claude|codex|omp|opencode]
      [--developer pi|claude|codex|omp|opencode]
      [--reviewer pi|claude|codex|omp|opencode]
      [--planner-model MODEL] [--developer-model MODEL] [--reviewer-model MODEL]
      [--check 'command [args...]']...
  diffmill status [run-id]
  diffmill logs <run-id> [--attempt N]
  diffmill resume <run-id> [--continue-partial]
      [--check 'command [args...]']...

Defaults: planner=pi, developer=pi, reviewer=claude; models must be configured
in global/project YAML or explicitly with the role model flags.
Configuration priority: defaults, global config, trusted project diffmill.yaml,
then explicit run flags. Project checks precede repeated --check values. Add an
optional processor: [program, arg...] to a project run step to enable strict,
versioned evidence comparison for that check; checks without it remain strict.
Providers are selected independently; checks execute directly from the Git root,
without shell interpretation. Run diffmill init to create the project template.
Evidence acceptance may report accepted_with_baseline (exit 0) when only confirmed
pre-existing issues remain.
`

func doctor(out io.Writer) {
	for _, tool := range []string{"git", "pi", "codex", "claude", "omp", "opencode", "grok", "orca", "cdt"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			path = "not found on PATH"
		}
		fmt.Fprintf(out, "%-10s %s\n", tool, path)
	}
}
func ExitCode(s domain.State) int {
	switch s {
	case domain.Accepted, domain.AcceptedWithBaseline:
		return 0
	case domain.Interrupted:
		return 130
	case domain.Unverified:
		return 3
	default:
		return 1
	}
}
