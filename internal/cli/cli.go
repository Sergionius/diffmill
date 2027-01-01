package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/Sergionius/diffmill/internal/adapters/git"
	"github.com/Sergionius/diffmill/internal/adapters/storage"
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
	return RunWithFactoryInput(ctx, args, workdir, version, out, errOut, os.Stdin, func(context.Context, string, Options) (Dependencies, func() error, error) {
		return deps, nil, nil
	})
}

func RunWithFactory(ctx context.Context, args []string, workdir, version string, out, errOut io.Writer, factory DependencyFactory) int {
	return RunWithFactoryInput(ctx, args, workdir, version, out, errOut, os.Stdin, factory)
}

func RunWithFactoryInput(ctx context.Context, args []string, workdir, version string, out, errOut io.Writer, stdin io.Reader, factory DependencyFactory) int {
	return RunWithFactoryInputAndSetup(ctx, args, workdir, version, out, errOut, stdin, factory, nil)
}

func RunWithFactoryInputAndSetup(ctx context.Context, args []string, workdir, version string, out, errOut io.Writer, stdin io.Reader, factory DependencyFactory, setup SetupHandler) int {
	return runParsed(ctx, args, workdir, version, out, errOut, stdin, factory, setup)
}

func runParsed(ctx context.Context, args []string, workdir, version string, out, errOut io.Writer, stdin io.Reader, factory DependencyFactory, setup SetupHandler) int {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h")) {
		fmt.Fprint(out, Help)
		return 0
	}
	if len(args) == 1 && (args[0] == "version" || args[0] == "--version") {
		fmt.Fprintln(out, "diffmill", version)
		return 0
	}
	if (len(args) == 1 && args[0] == "doctor") || (len(args) == 2 && args[0] == "doctor" && args[1] == "--json") {
		if hasJSONFlag(args) {
			doctorJSON(out)
			return 0
		}
		doctor(out, version)
		return 0
	}
	if args[0] == "skill" && !hasJSONFlag(args) {
		return runSkill(args[1:], out, errOut)
	}
	jsonMode := hasJSONFlag(args)
	options, err := ParseOptions(args)
	if err != nil {
		if jsonMode {
			jsonError(out, "invalid_arguments", 2)
			return 2
		}
		fmt.Fprintln(errOut, err)
		fmt.Fprint(errOut, Help)
		return 2
	}
	if options.Command == "plan export" {
		plan, err := storage.ReadRepositoryPlan(ctx, workdir, options.RunID)
		if err != nil {
			fmt.Fprintln(errOut, "plan export: saved plan missing, unsafe or invalid")
			return 1
		}
		if _, err := io.WriteString(out, storage.PlanMarkdown(options.RunID, plan)); err != nil {
			fmt.Fprintln(errOut, "plan export: could not write Markdown")
			return 1
		}
		return 0
	}
	if isSetupCommand(options.Command) && setup != nil {
		return renderSetup(out, errOut, setup(ctx, workdir, options, stdin, out, errOut), options.JSON)
	}
	if options.Command == "init" {
		root, err := (git.Workspace{}).Root(ctx, workdir)
		if err != nil {
			if options.JSON {
				jsonError(out, "repository_unavailable", 1)
				return 1
			}
			fmt.Fprintln(out, "state: failed")
			fmt.Fprintln(out, "reason: "+safeReason(err.Error()))
			return 1
		}
		path, err := config.CreateProjectConfig(root)
		if err != nil {
			if options.JSON {
				jsonError(out, "configuration_failed", 1)
				return 1
			}
			fmt.Fprintln(out, "state: failed")
			fmt.Fprintln(out, "reason: "+safeReason(err.Error()))
			return 1
		}
		if options.JSON {
			encodeJSON(out, JSONResponse{OK: true, ExitCode: 0})
			return 0
		}
		fmt.Fprintf(out, config.InitInstructions, path)
		return 0
	}
	worktreePath := ""
	var runStarted time.Time
	if options.Command == "run" {
		runStarted = time.Now()
		prepared, preparedRoot, prepareErr := PrepareIsolatedRun(ctx, options, workdir, stdin)
		if prepareErr != nil {
			path := IsolationWorktreePath(prepareErr)
			exit := 2
			code := "invalid_task"
			if IsIsolationError(prepareErr) || path != "" {
				exit, code = 1, "isolation_failed"
			}
			if options.JSON {
				encodeJSON(out, JSONResponse{OK: false, ErrorCode: code, Reason: safeJSONReason(prepareErr.Error()), WorktreePath: path, ExitCode: exit})
				return exit
			}
			fmt.Fprintln(errOut, prepareErr)
			if path != "" {
				fmt.Fprintln(out, "worktree: "+path)
			}
			return exit
		}
		options, workdir = prepared, preparedRoot
		if options.Isolated {
			worktreePath = workdir
		}
	}
	if factory == nil {
		if options.JSON {
			jsonError(out, "provider_unavailable", 1)
			return 1
		}
		fmt.Fprintln(out, "state: failed")
		fmt.Fprintln(out, "reason: provider unavailable")
		if worktreePath != "" {
			fmt.Fprintln(out, "worktree: "+worktreePath)
		}
		return 1
	}
	deps, cleanup, err := factory(ctx, workdir, options)
	if err != nil {
		if options.JSON {
			encodeJSON(out, JSONResponse{OK: false, ErrorCode: jsonErrorCode(err), Reason: safeJSONReason(err.Error()), WorktreePath: worktreePath, ExitCode: 1})
			return 1
		}
		fmt.Fprintln(out, "state: failed")
		reason, ok := config.Diagnostic(err)
		if !ok {
			reason = safeReason(err.Error())
		}
		fmt.Fprintln(out, "reason: "+reason)
		if worktreePath != "" {
			fmt.Fprintln(out, "worktree: "+worktreePath)
		}
		return 1
	}
	if cleanup == nil {
		cleanup = func() error { return nil }
	}
	defer cleanup()
	// Progress warnings, such as the skipped-checks notice, go to stderr
	// while the run is still executing.
	if options.Command == "status" || options.Command == "history" {
		if options.Wait {
			return runStatusWait(ctx, options, out, deps)
		}
		if options.JSON {
			return runStatusJSON(ctx, options, out, deps)
		}
		return runStatus(ctx, options, out, deps)
	}
	if options.Command == "stop" {
		return runStop(ctx, options, out, deps)
	}
	if options.Command == "watch" {
		if options.JSON {
			return runWatch(ctx, options, out, deps)
		}
		options.Follow = true
		return runLogs(ctx, options, out, deps)
	}
	if options.Command == "findings" {
		return runFindings(ctx, options, out, errOut, deps)
	}
	if options.Command == "logs" {
		if options.JSON {
			return runLogsJSON(ctx, options, out, deps)
		}
		return runLogs(ctx, options, out, deps)
	}
	if options.Command == "recover" {
		return runRecover(ctx, options, out, deps)
	}
	if options.Command == "resume" {
		return runResume(ctx, options, workdir, out, errOut, deps)
	}
	if options.JSON {
		errOut = io.Discard
	}
	ctx, live := startProgress(ctx, errOut, options, deps)
	result := Foreground(ctx, options, workdir, deps, errOut, func(id engine.RunID) {
		if !options.JSON && !options.Quiet {
			fmt.Fprintf(out, "run: %s\n", id)
		}
	})
	live.stop()
	if options.JSON {
		return jsonResultWithPath(out, result, worktreePath)
	}
	if worktreePath != "" {
		fmt.Fprintln(out, "worktree: "+worktreePath)
	}
	result = live.compact(out, options.Quiet, result)
	if live != nil && live.tty && terminal(out) {
		result.RunID = "" // already printed before planning
	}
	fmt.Fprint(out, ReportRun(result, time.Since(runStarted)))
	return ResultExitCode(result)
}

const Help = `Diffmill — local-first software factory for coding agents

Usage:
  diffmill [--help | --version | doctor]
  diffmill skill install|status|uninstall
  diffmill init [--detect]
  diffmill config show [--json]
  diffmill config validate [--json]
  diffmill preflight [--json]
  diffmill schema [--json]
  diffmill run feature <task> [--detach] [--isolated] [--quiet | --verbose | --json]
  diffmill run feature --task-file PATH|- [--detach] [--isolated] [--quiet | --verbose | --json]
      [--planner pi|claude|codex|omp|opencode]
      [--developer pi|claude|codex|omp|opencode]
      [--reviewer pi|claude|codex|omp|opencode]
      [--planner-model MODEL] [--developer-model MODEL] [--reviewer-model MODEL]
      [--planner-effort EFFORT] [--developer-effort EFFORT] [--reviewer-effort EFFORT]
      [--check 'command [args...]']...
  diffmill status [run-id] [--wait] [--timeout 30s] [--json]
  diffmill stop <run-id> [--json]
  diffmill logs <run-id> [--attempt N] [--tail N] [--follow | --json]
  diffmill watch RUN_ID   (live progress; Ctrl-C stops only the viewer)
  diffmill watch RUN_ID --json [--after CURSOR] [--timeout 30s]
  diffmill findings RUN_ID   (private final review findings, text only)
  diffmill history [--json]
  diffmill plan export RUN_ID   (Markdown to stdout, text only)
  diffmill recover <run-id> [--json]
  diffmill resume <run-id> [--continue-partial] [--detach] [--quiet | --verbose | --json]
      [--check 'command [args...]']...

Agent watch returns one batch of new events or a heartbeat. Reuse data.cursor
as --after while data.active is true. Read state before treating work as accepted.
Review sensitive plan content before sharing or tracking it. Example:
  diffmill plan export RUN_ID > docs/plans/reviewed-plan.md
The shell can overwrite this file even on failure. Unlike optional private
auto-save to ignored files, redirection can target tracked docs. Markdown
cannot be imported, used to replan or change resume state.

Defaults: planner=pi, developer=pi, reviewer=claude; models must be configured
in global/project YAML or explicitly with the role model flags.
Configuration priority: defaults, global config, project diffmill.yaml,
then explicit run flags. Project checks precede repeated --check values. Add an
optional processor: [program, arg...] to a project run step to enable strict,
versioned evidence comparison for that check; checks without it remain strict.
Providers are selected independently; checks execute directly from the Git root,
without shell interpretation. Run diffmill init to create the project template.
Evidence acceptance may report accepted_with_baseline (exit 0) when only confirmed
pre-existing issues remain. JSON mode emits one schema_version=1 object on stdout,
with no task, argv, provider output, raw diagnostics, or secrets. For failed stages,
inspect error_category in status and logs (also available in JSON). Task files and stdin
are bounded to 1 MiB and must contain non-empty UTF-8 text.
`

func isSetupCommand(command string) bool {
	return command == "schema" || command == "config show" || command == "config validate" || command == "preflight" || command == "init"
}

func hasJSONFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--json" {
			return true
		}
	}
	return false
}

func doctorJSON(out io.Writer) {
	type tool struct {
		Name      string `json:"name"`
		Available bool   `json:"available"`
	}
	var tools []tool
	for _, name := range []string{"git", "pi", "codex", "claude", "omp", "opencode", "grok", "orca", "cdt"} {
		_, err := exec.LookPath(name)
		tools = append(tools, tool{name, err == nil})
	}
	encodeJSON(out, JSONResponse{OK: true, ExitCode: 0, Data: tools})
}

func doctor(out io.Writer, version string) {
	fmt.Fprintln(out, "diffmill", version)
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
