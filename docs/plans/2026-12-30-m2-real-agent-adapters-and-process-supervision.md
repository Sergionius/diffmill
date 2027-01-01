<!-- ralphex-base: 3bdaea8a6f2662ebb25773bea62180f2bd3a6aaf -->

# M2 – Real Pi and Claude adapters and process control

<!-- plan-slug: m2-real-agent-adapters-and-process-supervision -->

## Goal

Turn an existing Diffmill engine into a working local tool that can autonomously perform the development task with real Pi and Claude, run user-defined checks, receive an independent review and correct comments if necessary.

Target run:

```bash
diffmill run feature "Validate email addresses" \
  --planner pi \
  --developer claude \
  --reviewer pi \
  --check 'go vet ./...' \
  --check 'go test ./...'
```

A normal run without additional flags also works:

```bash
diffmill run feature "Validate email addresses"
```

By default, Pi plans and executes the task, Claude conducts a review. No Configured Verifications After a Positive Review — `unverified`.

M2 retains the M1.1 domain guarantee and adds real execution without transferring workflow management to agents.

## contextuality

### Current status

M1 and M1.1 stabilization completed. The project is written in Go 1.26 and uses Clean Lite with Hexagonal Architecture.

Already implemented:

- `internal/domain/` — state, acceptance policy and general correction budget.
- `internal/engine/feature.go` — sequential orchestration.
- `internal/engine/ports.go` — Planner, Developer, Reviewer, Checker and Workspace interfaces.
- `internal/engine/types.go` — typed requests and results.
- `internal/engine/review.go` — Strict verification of the JSON verdict.
- `internal/adapters/git/` — baseline, immutable snapshots of attempts, full diff and validation of the working copy.
- `internal/cli/` — teamwork and secure reporting.
- `cmd/diffmill/` — composition root and integration tests.

Now `cmd/diffmill/main.go` transfers to `cli.Run` only `git.Workspace{}`. Production run deliberately ends with message `feature adapters are not configured`.

The engine can already run an orderly checklist through `Dependencies.Checks`, but the user can’t ask it yet.

`signal.NotifyContext` Ctrl-C is already accepted, but the agent's child process management infrastructure is not yet available.

Git adapter defines the canonical root of a repository within its methods. In this case, requests to agents and Checker receive the original `RunRequest.Workdir`, which can be a subdirectory. Before connecting real executors, this difference must be eliminated.

### The boundary of all tasks

Root `docs/`, including this plan, fulfillment marks and Execution Notes are only local artifacts. They remain outside of Git and are not included in the mandatory results of any task. Do not force them to be added, do not change `.gitignore`, `Makefile` or `check-docs`. No changes to the plan in Git are expected and do not block execution. Assemblies and tests are not dependent on availability `docs/`.

### Reference sources of requirements (local, read-only if available)

- `docs/mvp.md`
- `docs/architecture.md`
- `docs/contracts.md`
- `docs/ralphex-lessons.md`
- `docs/diffmill.mvp.yaml` — future configuration reference, non-current M2 format.

Key operational lessons:

| Lesson | M2 requirement |
|---|---|
| RL-002 | Transfer of the actual diagnostics to the corrector |
| RL-004 | Independent general, inactivity and active-tool timeout |
| RL-005 | Stopping Tree Processes, Including Detached Descendants |
| RL-006 | Correct EPIPE processing and incomplete stdin transmission |
| RL-007 | Terminal error takes precedence over exit 0 |
| RL-008 | Distinction between temporary error and final failure |
| RL-009 | Mandatory Confirmed Final Response |
| RL-010 | Limited context of correction |
| RL-013 | Minimizing sensitive diagnostics |
| RL-015 | Fresh sessions and the clear context of each call |
| RL-016 | Verification of the actual protocol instead of assumptions |
| RL-017 | Role prompts without copying demonstration values |

Pi and Claude installed locally. Specific flags, event formats, tool limitations and completion semantics must be confirmed for actual CLI versions before selecting the protocol.

### Decisions taken

| Parameter | Decision |
|---|---|
| Providers | Pi and Claude |
| Roles of each provider | Planner, Developer, Reviewer |
| Implement and Fix | One selected Developer |
| Planner by default | Pi |
| Developer by default | Pi |
| Reviewer by default | Claude |
| Selection of executors | `--planner`, `--developer`, `--reviewer` |
| Checks | Repeatable `--check` parsing in argv without shell |
| Planner and Reviewer | Only reading tools |
| Developer | Reading, modifying files and executing commands |
| Sessions | A new independent call for each stage and correction |
| Acceptance checks | Performed by Diffmill itself |
| Supported M2 OS | macOS Linux |
| Storage of status | Only memory of the current run |
| Models | Staff selection of installed CLI without own configuration Diffmill models |
| Automatic tests | No network, keys, real LLM and token spending |

## Volume of work

- General Infrastructure for External Process Run and Control.
- Managing stdin, stdout, stderr and event providers.
- General deadline, inactivity watchdog and active-tool deadline.
- Controlled Process Tree Stopping.
- Real Pi and Claude adapters for all three roles.
- Role prompts for plan, implement, fix and review.
- Limitation of instruments by role.
- The Real Checker.
- Selection of providers and check commands through CLI.
- Work from any Git Repository subdirectory.
- Safe diagnostics of technical failures.
- Production workflow connection.
- Regression and integration tests.

### Task structure

```text
cmd/diffmill/
  main.go
  providers.go

internal/
  domain/
  engine/
  cli/
    cli.go
    options.go
    report.go
  adapters/
    git/
    process/
      runner.go
      watchdog.go
      tree_unix.go
      checker.go
    prompts/
      prompts.go
      plan.txt
      implement.txt
      fix.txt
      review.txt
    pi/
      adapter.go
      stream.go
      testdata/
    claude/
      adapter.go
      stream.go
      testdata/
```

Tests are placed next to the corresponding packages.

`process` `pi` and `claude` are responsible for their own CLI protocols and converting the results into existing Engine contracts.

Common role-playing prompts are located inside the adapter layer so as not to duplicate business restrictions between providers. Provider instructions and matching available tools remain in specific adapters.

New interfaces are introduced only when there is an actual customer. Do not create a universal agent SDK, plugin factory or DI container.

## Out of volume

- SQLite, Run ID, run logging and artifacts on disk.
- `status`, `logs`, `resume` recovery after the fall.
- Exclusive blocking of a working copy.
- `diffmill.yaml`, `init` Configuration trust mechanism.
- Own configuration of models, cost and provider credentials.
- Automatic fallback between providers.
- Automatic Technical Repetitions by Diffmill.
- Parallel performance of roles.
- Additional providers.
- Windows.
- A complete system sandbox.
- Automatic determination of check commands.
- Changes to M1 Acceptance Policy and Correction Budget.
- Automatic rollback of user changes.

## Implementation steps

### Task 1: Protocol contracts next to existing fixtures

**Files:**
- Modify: `internal/adapters/pi/testdata/README.md`
- Modify: `internal/adapters/claude/testdata/README.md`

The study has already begun, the results below. `2978ec9` saves `rpc-success.jsonl`, `stream-success.jsonl` and negative examples in `synthetic-invalid/`. Do not recreate them and do not repeat the study from scratch. Remaining work - explanations to fixtures in two tracked README.

- [x] In README, each provider must specify the verified version, source of information, method for transmitting a mandatory request, EOF rules and finals, fresh session parameters, and tool limitations by role. Verify missing details with available documentation and implementation CLI.
- [x] Describe confirmed events of tool progress, start and end, temporary error, recovery, and terminal failure. Separate proven facts, synthetic scenarios and behaviors that require validation on a real call. Do not issue fixtures for recorded sessions.
- [x] Link existing successful and damaged examples to expected parser outcomes. Do not perform paid calls without the owner’s separate permission.

Result of the task: contracts are available next to fixtures without depending on root `docs/`.

## Execution Notes

- 2026-12-30: In local PATH confirmed by Pi `1.12.0` and Claude Code `2.1.346`; folded `--version` and `--help`. For Pi, the installed implementation of `--mode rpc` is further viewed: it uses JSONL over stdin/stdout, `prompt`/`abort` commands, `type=response` responses and events `agent_*`, `turn_*`, `message_*`, `tool_execution_*`, `auto_retry_*`.
- 2026-12-30: Claude Code provides `--print`, `--input-format text|stream-json`, `--output-format text|json|stream-json`, `--no-session-persistence`, `--safe-mode`, `--tools`, `--allowed-tools`, `--permission-mode` and `--permission-prompts`. The real LLM call was not executed: this is prohibited by the Task data without separate permission, so text error messages and specific runtime terminal result variants are not declared a stable contract.
- 2026-12-30: Pi `--no-session --no-extensions --no-mcp --no-skills --no-prompt-templates --no-context-files` and Claude `--safe-mode --no-session-persistence --strict-mcp-config --permission-prompts none` selected for autonomy; fixtures intentionally impersonalized, and damaged streams removed to the surface `testdata/synthetic-invalid/`.
- 2026-12-30: Task 1: README next to Pi and Claude fixtures describe confirmed CLI contracts, EOF/final semantics, fresh sessions, role allowlists, limits of confidence and expected outcomes of successful/damaged examples. Real LLM calls were not executed; `make check` and local version/help/JSONL reconciliation passed.

### Task 2: General start of processes and correct data transfer

- 2026-12-30: Task 2 is implemented in `internal/adapters/process/runner.go`: shell-free `os/exec` runner with limited streams, stdout streaming, stdin modes, completion classification and only `Wait`.
- 2026-12-30: Local subprocess tests cover literal arguments with spaces and Unicode, large I/O, stdout and stderr simultaneously, early EOF/EPIPE, bilateral stdin callback, cancellation and run error; `make check` passed.
- 2026-12-30: Task 3 implemented: macOS/Linux runner uses a separate process group, observes the tree through `ps` with process identity verification, saves new groups/sessions discovered and completes them through SIGTERM with limited grace period and SIGKILL. The leader's early output also closes legacy pipes through stopping discovered offspring; unsupported OSes get a clear error.
- 2026-12-30: Task 3 tested `go test ./internal/adapters/process`, `go test -race -count=10 ./internal/adapters/process` and `go test ./...`. `make check` It is based on the existing tracked `docs/plans/2026-12-30-m2-real-agent-adapters-and-process-supervision.md` in `check-docs`; file `docs/` have not been modified to circumvent this restriction.
- 2026-12-30: Task 4 added `process.TimeoutPolicy` with production values of 15 minutes/2 minutes/10 minutes/3 seconds, customizable `process.Runner`, event watchdog progress and independent tool deadlines. Normal calls without `Request.Watchdog` receive only a overall deadline. Stop timeouts use the existing single process tree mechanism; Engine received neutral sentinel errors for secure classification.
- 2026-12-30: Task 4 tested `go test ./...` and `go test -race -count=10 ./internal/adapters/process`. `make check` still ends only on pre-existing tracked root `docs/` test; this Task did not add or change the rule `check-docs`. Tree test time expectations are increased to meet the required 3-second grace period and race mode.
- 2026-12-30: Task 5 added the canonical `Baseline.Root`, switches Engine to it after baseline and checks a single Workdir Planner/Developer/Fix/Checker/Reviewer when launched from a nested directory. Test Workspace without Root retains the original directory. `go test ./...` passed. `make check` settled only on the pre-existing tracked root of `docs/` in `check-docs`; this Task did not change the check rule.
- 2026-12-30: Task 6 added shell-free `process.Checker` that executes exactly one `CheckSpec.Argv` in a given directory, returns stdout/stderr/exit code, separates quality failure and technical failure, and shared runner removes inherited Git redirect variables. Checked successful and unsuccessful exit, run from the work directory, both threads, literal arguments, missing executable, timeout, cancellation and isolation Git environment. `go test ./internal/adapters/process` and `go test ./...` passed. `make check` It is only a pre-existing tracked `docs/` in `check-docs`; starting-point `git status` Task 6 did not add tracked docs.
- 2026-12-30: Task 7 Adds Embedded Common Role-playing Plugs for Plan, Implement, Fix and Review. Requests use existing Engine types, share instructions and data, limit the context of correction to current ones `FixContext`, Provide Reviewer with minimal audit results and require rigorous JSON-verdict. `gofmt` and `go test ./internal/adapters/prompts`, also `go test ./...` passed. `make check` It is based on a well-known root tracked error `docs/` in `check-docs`; There were no changes to the rule or circumvention of the check.
- 2026-12-30: Task 8 adds Pi RPC adapter for Planner, Developer (implement/fix) and Reviewer. The adapter runs a fresh `pi --mode rpc` with role-playing allowlist tools disabled extensions/resources, checks correlation response, `agent_settled`, final text and terminal/retry errors, and the tool events are transmitted by watchdog. Tests cover all roles, both Developer modes and corrupted protocol via local subprocess. For two-way stdin, the overall runner added cancellation-aware callback. `gofmt`, `go test ./internal/adapters/pi`, `go test ./...` and `go vet ./...` passed. `make check` again settled on only pre-existing tracked root `docs/` validation in `check-docs`.
- 2026-12-30: Task 9 adds Claude Code stream-json adapter for Planner, Developer (implement/fix) and Reviewer. Each call triggers a fresh `claude --print` with closed stdin, secure session/MCP settings and role-playing allowlists of standard tools; the result is accepted only from a single successful terminal `result`. progress/tool Events, Recoverable Errors, permission/terminal Failures, Empty/Ambiguous Finales and Engine Timeout Sentinels. Fixtures and local subprocess tests cover all roles, both Developer modes, successful protocol, permission denial, non-zero exit, missing/damaged/ambiguous result and recovery. `gofmt`, `go test ./internal/adapters/claude`, `go test ./...` and `go vet ./...` passed.
- 2026-12-30: `make check` for Task 9 stopped at `check-docs` because the same plan is already tracked in base commit (`git ls-tree HEAD` confirms file); Task 9 didn't change the check rule. The remaining applicable checks have passed.
- 2026-12-30: Task 10 adds independent typed parsing CLI-choice-set Pi/Claude Repeated Roles and Shell-Free Discussion `--check` in `engine.CheckSpec`; Specific adapters and production calls are not connected. `go test ./internal/cli`, `go test ./...` and `go vet ./...` passed. `make check` It is based on a pre-existing tracked root `docs/` in `check-docs`; `git ls-tree HEAD` Confirms the basic existence of a plan, changes `docs/` There was no update to Task 10 before that.
- 2026-12-30: Task 11 plugged in `cli.RunWithFactory` and production composition root with a selection of Pi/Claude, real Checker and Git Workspace; availability checks are performed only for selected providers, and `cli.Run` kept an explicit dependency injection for tests. Updated secure error unavailable provider, Help and isolated PATH test. `go test ./...` and `go vet ./...` passed; `make check` stopped only on the unchanged base check tracked root `docs/` (`git ls-tree HEAD` confirms file).
- 2026-12-30: Task 12 adds `cmd/diffmill/production_test.go` with local Pi/Claude/check executable in isolated PATH and separate temporary Git repositories. End-to-end scenarios check all role combinations, nested Workdir, Unicode/spaces, ordered checks, two fixes and budget rejection, unverified without checks, saving partial changes, secure CLI output and no external LLM. Protocol terminal/missing-final/corrupt-review, Recovery and process-tree cancellation remain covered by existing unit/subprocess Appropriate Adapter Tests and Process Runner. `go test ./...` and `go vet ./...` passed. `make check` He stopped at the famous tracked root `docs/` in `check-docs`; `git ls-tree HEAD` Confirms that it is not added to Task 12. `go test -race -count=10 ./internal/adapters/process` Exceeding the time limit, and a single race run replicated previous 1-second timeout failures in existing checker tests; Task 12 did not change process/checker code.
- 2026-12-30: Task 13 updates `README.md` to actual M2: production Pi/Claude workflow, setup and compatible CLI modes, role-selection and ordered shell-free checks, role boundaries, fresh sessions, timeout/process-tree semantics, acceptance states, token warning, architecture, verified local scenarios, M2/future boundary, and the local `docs/` rule. The document was checked against the implemented CLI parser, adapters, process watchdog/tree support, and production tests; no provider calls were made.

**Files:**
- Create: `internal/adapters/process/runner.go`
- Create: `internal/adapters/process/runner_test.go`

- [x] Implement external program running through `os/exec` with explicit executable, argv, working directory and `context.Context`.
- [x] Eliminate implicit use of shell and global change of current directory.
- [x] Determine the minimum query and process result types: start parameters, stdin mode, exit code, data transfer status and technical error.
- [x] Maintain separate competitive reading of stdout and stderr without interlocking streams.
- [x] Ensure that stdout events can be processed sequentially directly during a process without waiting for it to be completed.
- [x] Support large events and requests without implicitly limiting standard `bufio.Scanner` to 64 KiB, set clear safe limits for provider records, and return an error when exceeded.
- [x] Separate the modes of absent, optional and mandatory stdin.
- [x] Check the completeness of the mandatory request record. For a single Claude input, close the stdin after transfer, for a two-way RPC leave open until the adapter exchange is explicitly completed. Check both modes with local subprocess, including premature EOF.
- [x] Do not turn an expected EPIPE optional input into a successful short command error.
- [x] Consider the incomplete transfer of a mandatory agency request a technical error, even if exit 0.
- [x] Distinguish between inability to start, normal non-zero exit, signal termination, read/write error and context cancellation.
- [x] Provide a single wait for process completion, correct closure of descriptors and termination of service goroutine.
- [x] Check the transfer of arguments with spaces and Unicode, large stdin, simultaneous output to both threads, early closing of stdin and startup errors through local test subprocess.

The result: the common infrastructure can run external commands and reliably transmit data without knowledge of Pi, Claude and domain rules.

### Task 3: Controlled Process Tree Stopping

**Files:**
- Modify: `internal/adapters/process/runner.go`
- Modify: `internal/adapters/process/runner_test.go`
- Create: `internal/adapters/process/tree_unix.go`
- Create: `internal/adapters/process/tree_unix_test.go`
- Create: `internal/adapters/process/tree_unsupported.go`

- [x] For macOS and Linux, run a managed process in a separate group of processes.
- [x] Implement tracking of run-owned descendants, including processes that have created their own group or session.
- [x] Begin surveillance at the start of the process, not just after a timeout has occurred, to preserve information about previously discovered offspring during early parental exit.
- [x] If a cancellation, timeout or fatal flow error occurs, initiate a stoppage of the group and detected detached descendants.
- [x] Implement the SIGTERM sequence → limited grace period → SIGKILL for remaining processes.
- [x] Continue to control descendants and inherited pipes after completion of the original leader until a call is properly completed or limited emergency closure.
- [x] Prevent the sending of signals to Diffmill’s own group and third-party processes; consider the risk of reuse PID.
- [x] Do not hide the errors of finding or stopping offspring for a successful exit parent.
- [x] For unsupported operating systems, provide a clear error instead of an uncontrolled start-up.
- [x] Check cancellation during the child process, ignoring SIGTERM, detached offspring and early leader exit with remaining open pipes.
- [x] Verify that Diffmill itself does not freeze after a forced shutdown and maintains the cause of the original cancellation.

The result of the task: controlled processes and detected descendants are completed in a controlled manner, and the limitations of system surveillance are clearly fixed.

### Task 4: Independent process, expectation and tool timeouts

**Files:**
- Modify: `internal/adapters/process/runner.go`
- Create: `internal/adapters/process/watchdog.go`
- Create: `internal/adapters/process/watchdog_test.go`
- Modify: `internal/adapters/process/runner_test.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/feature_test.go`

- [x] Add an internal call duration policy with independent total deadline, inactivity timeout and active-tool timeout values.
- [x] Accept the initial values of M2: total limit of one call - 15 minutes, inactivity - 2 minutes, active tool - 10 minutes, grace period stops - 3 seconds.
- [x] Transmit durations explicitly when creating infrastructure so that tests can use short intervals without changing production values.
- [x] Limit the total deadline to all calls regardless of incoming events.
- [x] Update the inactivity watchdog on confirmed provider progress events.
- [x] Suspend inactivity testing for the duration of the observed active instrument; after the last tool is completed, start a new waiting window.
- [x] Account for several simultaneously active instruments by event identifiers, without extending the life of one instrument by the activity of another.
- [x] Do not reset the active-tool deadline with an intermediate output tool.
- [x] For regular Checker commands, use a common deadline without agent inactivity watchdog.
- [x] Link all causes of stoppage to a single process tree completion mechanism.
- [x] Retain the M1 classification: user cancellation - `interrupted`, exceeding the limit — `failed`.
- [x] If necessary, extend the existing mechanism of safe causes through neutral Engine errors that distinguish between total timeout, inactivity and exceeding tool time without importing process adapter to Engine.
- [x] Check for silent agent, silent instrument, hovered tool, prolonged progress to overall deadline, cancellation competition with successful completion and no timer races.

Diffmill distinguishes the agent’s lack of progress from the instrument’s long-term performance and limits both cases independently.

### Task 5: Unified working directory for Git, agents and checks

**Files:**
- Modify: `internal/adapters/git/workspace.go`
- Modify: `internal/adapters/git/workspace_test.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/feature_test.go`
- Modify: `cmd/diffmill/feature_test.go`

- [x] Expand `engine.Baseline` by the field of the canonical root of a repository already defined in `git.Workspace.Baseline`.
- [x] After receiving the baseline in `runState.prepare`, use the confirmed root as a working directory of all further stages.
- [x] Maintain the compatibility of existing Workspace test sites by explicitly specifying a baseline working directory in relevant test implementations, or by maintaining the original directory without returning the root.
- [x] Make sure Planner, Developer, Fix, Checker and Reviewer all get the same root, including running from a nested directory.
- [x] Keep current Git Adapter Guarantees Related to HEAD, Index, Snapshots and No Global `os.Chdir`.
- [x] Expand integration run scenarios from the subdirectory by verifying the actual `Workdir` of all invoked executors.

Result: Agent and verification work with the same repository and file area that Git Workspace controls.

### Task 6: Real Checker for trusted commands

**Files:**
- Create: `internal/adapters/process/checker.go`
- Create: `internal/adapters/process/checker_test.go`
- Modify: `internal/adapters/process/runner.go`
- Modify: `internal/adapters/process/runner_test.go`

- [x] Implement existing `engine.Checker` over common process runner.
- [x] Execute exactly one command from `CheckRequest.Check.Argv` per call in the transmitted `Workdir`.
- [x] Do not use shell, automatic command detection or interpretation of argument content.
- [x] Eliminate the impact of legacy `GIT_DIR`, `GIT_WORK_TREE`, `GIT_INDEX_FILE` and other Git redirect variables already isolated by the current Git adapter on checks and agency processes.
- [x] Return the actual stdout, stderr and exit code to `engine.CheckResult`.
- [x] Consider a non-zero exit of an actual running command as the result of a validation rather than a technical error.
- [x] Consider run failure, transport error, forced termination and timeout technical failure.
- [x] Do not duplicate checks, correction logic and diagnostic limitation: they remain in the Engine.
- [x] Check out a successful command, non-zero exit, missing executable, gaps in arguments, withdrawal to both streams, timeout and cancellation.
- [x] Check the absence of shell substitutions and maintain the literal meaning of the transmitted arguments.

Outcome of the task: real checks connect to existing workflow without changing domain rules.

### Task 7: Common Role Prompts and Call context

**Files:**
- Create: `internal/adapters/prompts/prompts.go`
- Create: `internal/adapters/prompts/plan.txt`
- Create: `internal/adapters/prompts/implement.txt`
- Create: `internal/adapters/prompts/fix.txt`
- Create: `internal/adapters/prompts/review.txt`
- Create: `internal/adapters/prompts/prompts_test.go`

- [x] Store the prompts next to the adapters and embed them in a binary through `go:embed`.
- [x] Form queries from existing `PlanRequest`, `DeveloperRequest` and `ReviewRequest` without introducing a parallel workflow model.
- [x] Explicitly separate the role instructions from the transmitted data task, plan, diff, findings and diagnostics.
- [x] Specify the scope of the task, permitted actions, limitations and expected format of the result of each role.
- [x] For Planner to require study of the project without changes and empty text of the plan.
- [x] For Implement, transfer the original task and engine-approved plan, require direct modification of the working copy within the task and a brief final summary.
- [x] For Fix, transfer the original task, plan, full current diff, attempt number and only relevant `FixContext`.
- [x] To correct after checking, use actual argv, exit and already limited Engine diagnostics; to correct after review - only current findings.
- [x] For Reviewer to transfer the task, plan, full diff and results of current pass checks or explicit `skipped`.
- [x] Do not pass the full raw stdout/stderr checks to Reviewer unnecessarily; form a minimum presentation of results.
- [x] Require Reviewer to have exactly one JSON object of the M1 format without Markdown and accompanying text.
- [x] Prohibit agents from modifying Git history on their own, performing publishing operations, rolling back a working copy or expanding the scope of the task.
- [x] Do not include demonstration values from M1 scenarios in production-prompts.
- [x] Check for mandatory data and limitations of each role, maintaining full diff, and no outdated context between attempts.

Result: Both providers receive identical, reproducible queries that are independent of the hidden history of the dialogue.

### Task 8: Real Pi adapter for all roles

**Files:**
- Create: `internal/adapters/pi/adapter.go`
- Create: `internal/adapters/pi/stream.go`
- Create: `internal/adapters/pi/adapter_test.go`
- Create: `internal/adapters/pi/stream_test.go`
- Modify: `internal/adapters/pi/testdata/` - fixtures from Task 1.
- Modify: `internal/adapters/process/runner.go` - Added cancellation-aware callback for two-way stdin, required to correctly terminate RPC during watchdog/early exit.

- [x] Implement `engine.Planner`, `engine.Developer` and `engine.Reviewer` using common process runner.
- [x] Verify compliance with port types at the compilation stage.
- [x] Use `pi --mode rpc` with an explicit working directory. Transmit the JSONL command to `prompt`, verify the answer by identifier and keep the stdin open until the interaction is complete. At the normal end, wait for `agent_settled` and the confirmed final, then close stdin and check exit. Answering a command is not the end in itself.
- [x] Create a new session for each Plan, Implement, Fix and Review without continuing previous dialogues.
- [x] Limit the available tools by role at the level of confirmed Pi capabilities, not just the text of the prompt.
- [x] Avoid implicit extensions through automatically downloadable extensions and tools.
- [x] Handle the event stream directly during execution and transmit the confirmed activity and life cycle of watchdog tools.
- [x] Distinguish between intermediate text, tool calls, temporary errors, recovery, terminal error and final response.
- [x] Do not take the intermediate message or text of the tool as the final result.
- [x] Treat final error, cancellation and exhaustion of internal repeats as a technical failure regardless of exit code.
- [x] Not to consider a reconstituted temporary error as a final failure with confirmed subsequent success.
- [x] Require a valid final call result; damaged optional diagnostics should not destroy the correct result or hide terminal error.
- [x] Return the plan via `PlanResult.Plan`, resume through `DeveloperResult.Summary`, raw final review text through `ReviewResult.Raw`.
- [x] Do not perform your own domain interpretation of the review: `engine.parseReview` remains the only source of validation rules.
- [x] Check all roles, both Developer modes and negative protocol scenarios on fixtures and local test processes.

Result: Pi is capable of performing any Diffmill role through existing Engine ports.

### Task 9: Real Claude adapter for all roles

**Files:**
- Create: `internal/adapters/claude/adapter.go`
- Create: `internal/adapters/claude/stream.go`
- Create: `internal/adapters/claude/adapter_test.go`
- Create: `internal/adapters/claude/stream_test.go`
- Modify: `internal/adapters/claude/testdata/` - fixtures from Task 1.

- [x] Implement `engine.Planner`, `engine.Developer` and `engine.Reviewer` on top of common process runner.
- [x] Verify compliance with port types at the compilation stage.
- [x] Use the confirmed non-interactive Claude event protocol without copying assumptions about the Pi format.
- [x] Creating a fresh context for each call without repeating and continuing the dialogue.
- [x] Configure permitted tools by role, excluding the operations of writing and executing commands from Planner and Reviewer.
- [x] For Developer to allow required full-time tools without global bypassing permission checks.
- [x] Treat the denial of permission and the impossibility of non-interactive execution as a technical error, not a hung waiting for input.
- [x] Link confirmed events of Claude progress and tools to shared watchdog.
- [x] Only extract the final result of the Claude protocol.
- [x] Distinguish between temporary errors and final failure; do not accept erroneous terminal result exit 0.
- [x] Reject the absence, damage and ambiguity of the mandatory final response.
- [x] Return results through the same Engine contracts as Pi, without provider changes to the domain.
- [x] Check all roles, fixes, permissions, protocol errors, temporary recovery and no final response to fixtures and local subprocesses.

Result: Claude is interchangeable with Pi at the role level while maintaining its own protocol implementation.

### Task 10: Selection of executors and checks through CLI

**Files:**
- Create: `internal/cli/options.go`
- Create: `internal/cli/options_test.go`
- Modify: `internal/cli/cli.go`
- Modify: `internal/cli/cli_test.go`

- [x] Implement typed `run feature <task>` parameter parsing with support for flags after the task.
- [x] Add `--planner`, `--developer`, `--reviewer` with values of `pi` and `claude`.
- [x] Set the default value of Pi/Pi/Claude.
- [x] Allow independent choice of provider for each role, including one provider in all roles.
- [x] Add a repeatable `--check` that retains the original command order.
- [x] Implement a small deterministic analysis of the command line in argv with support for spaces, single and double quotation marks, screening.
- [x] Do not perform substitution of environment variables, glob expansion, command substitution, pipe and shell redirection.
- [x] Reject empty commands, empty arguments, unclosed quotation marks, incorrect shielding and unsupported unshielded shell operators.
- [x] Convert the result to an existing `engine.CheckSpec` without passing the command name or its arguments into a user report.
- [x] Reject unknown providers, unknown flags, repeat single parameters, missed values and unnecessary positional arguments before the run of executors.
- [x] Save exit 2 for user call errors.
- [x] Prepare parameter analysis as a stand-alone CLI operation that does not import specific adapters or activate new production calls prior to the composition root connection.
- [x] Check default values, provider combinations, check order, gap arguments and negative parsing scenarios.

The result of the task: CLI uniquely converts a user command into startup settings without executing commands and provider logic.

### Task 11: Connected production workflow

**Files:**
- Modify: `cmd/diffmill/main.go`
- Create: `cmd/diffmill/providers.go`
- Create: `cmd/diffmill/providers_test.go`
- Modify: `cmd/diffmill/main_test.go`
- Modify: `cmd/diffmill/feature_test.go`
- Modify: `internal/cli/cli.go`
- Modify: `internal/cli/cli_test.go`
- Modify: `internal/cli/report.go`
- Modify: `internal/cli/report_test.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/feature_test.go`

- [x] Separate CLI analysis and production dependency assembly through a minimal callback or dependency preparation function defined on the CLI side and implemented in `cmd/diffmill`.
- [x] Save the existing `cli.Run` path with explicitly implemented `engine.Dependencies` for integration tests, or synchronously update all its triggers when changing the signature.
- [x] Collect specific Pi, Claude, Checker and Git Workspace in composition root only after successful command parsing.
- [x] Verify availability through `exec.LookPath` of only those CLI agents selected for the current run.
- [x] In the absence of the required provider, complete the run before the first agency call and modify files with a secure cause.
- [x] Do not require Claude installed for a fully Pi script and vice versa.
- [x] Transfer to `engine.Dependencies` selected port implementations, real Checker and orderly checklist.
- [x] Transmit existing Ctrl-C context through CLI → Engine → process runner.
- [x] When running without checks, save the `checks: skipped` warning before the first planner call and the `unverified` result after approval.
- [x] Save the rules `accepted`, `rejected`, `failed`, `interrupted`, total limit of two fixes and no technical repeats.
- [x] Expand the safe reasons for refusal only by the necessary categories: inaccessible provider, run error, protocol error, lack of final response, permission denial and appropriate types of timeout.
- [x] Exclude raw prompts, ISP responses, stderr, stdout, argv, credentials and environment variables from reports.
- [x] Update the `Help` with real syntax, default values and a warning to run external agents and trusted commands.
- [x] Save `doctor` as PATH verification only without agent run and authorization check.
- [x] Replace the outdated `TestProductionRunFailsWithoutAgentAdapters` with an isolated test of a missing, selected provider with a controlled PATH.
- [x] Eliminate the possibility of accidentally running installed custom Pi and Claude from any automatic test.

Result of the task: production binary performs full `feature` workflow with selected real adapters.

### Task 12: M2 end-to-end regression without external LLM calls

**Files:**
- Create: `cmd/diffmill/production_test.go`
- Modify: `cmd/diffmill/feature_test.go`
- Modify: `internal/adapters/process/runner_test.go`
- Modify: `internal/adapters/process/tree_unix_test.go`
- Modify: `internal/adapters/pi/adapter_test.go`
- Modify: `internal/adapters/claude/adapter_test.go`

- [x] Organize an isolated PATH with local executable test units that reproduce confirmed Pi and Claude events without networking and credentials.
- [x] Create a separate temporary Git repository for each end-to-end scenario.
- [x] Produce through production composition root Pi Planner → Pi Developer → Real Verification → Claude Reviewer → `accepted`.
- [x] Reverse Role Combination with Claude Developer and Pi Reviewer.
- [x] Check the configurations only Pi and Claude.
- [x] Reproduce the M1 chain: failed check → first fix → successful check → request-changes → second fix → recheck → approve.
- [x] Verify the actual transmission through stdin of the original problem, plan, full diff, attempt number and only the actual reason for correction.
- [x] Check to re-run the checklist from the first command after each fix.
- [x] Verify refusal after exhaustion of general budget corrections.
- [x] Check `unverified` without commands and no simulation.
- [x] Check for exit 0 failure with terminal error, no final response and damaged JSON review.
- [x] Check recovery after a temporary error within the provider without a new call from Diffmill.
- [x] Check Cancellation and Timeout After Partial File Write: Changes saved, subsequent roles not called.
- [x] Check the immutability of HEAD and index, detecting a third-party Planner or Reviewer record, and linking results to an expected snapshot.
- [x] Check the work from the nested directory and arguments with Unicode and spaces.
- [x] Check for no secret checkpoints in both user streams CLI.
- [x] Confirm completion of test child processes after cancellation and timeout, including detached descendants from scripts RL-005.

Result: The complete production path is verified locally and in CI without actually accessing AI services.

### Task 13: Documentation of the working M2

**Files:**
- Modify: `README.md`

- [x] Replace the description of missing production adapters with actual M2 capabilities.
- [x] Describe the requirements for installed Pi and Claude, their pre-authorization and confirmed compatible modes CLI.
- [x] Add default startup examples, with role swaps, one provider and multiple checks.
- [x] Describe the `--check` parsing rules, lack of shell interpretation and trusted nature of these commands.
- [x] Document the limitations of role tools, lack of full-fledged system isolation and independence of fresh agency sessions.
- [x] Describe the values and semantics of three timeouts, Ctrl-C and stop descendants on supported OSes.
- [x] Explain the difference between `accepted` and `unverified`, technical failures, and preservation of partial changes.
- [x] Warn that real agent calls may be spending tokens and passing context on to a selected provider.
- [x] In `README.md`, update the architecture description and list verified scenarios without reference to local materials.
- [x] Separate implemented M2 warranties from future M3-M5 capabilities.
- [x] Retain the repository rule: `docs/` remains local documentation, assembly and tests are independent of its availability.

Outcome of the task: documentation conforms to actual CLI, limitations and verified M2 behavior.

## Validation

### Automatic

After each task, perform applicable checks on an existing project:

```bash
make check
```

`make check` includes locality check `docs/`, formatting Go, `go vet` and `go test ./...`.

For individual packages as they appear:

```bash
go test ./internal/adapters/process
go test ./internal/adapters/prompts
go test ./internal/adapters/pi
go test ./internal/adapters/claude
go test ./internal/adapters/git
go test ./internal/engine
go test ./internal/cli
go test ./cmd/diffmill
```

Final audit:

```bash
make check build
go test -race ./...
go test ./cmd/diffmill -run TestFeatureFixesThenApproves -v
bin/diffmill --help
bin/diffmill --version
bin/diffmill doctor
```

To identify unstable process management scenarios:

```bash
go test -race -count=10 ./internal/adapters/process
```

Check process scripts on macOS and Linux. Existing CI is executed on `ubuntu-latest`; system differences in process stops must be checked for the same macOS.

All automatic tests must be conducted without Pi and Claude installed, without access to AI services and without API keys.

### The Matrix of Compulsory Conduct

| Script | Expected output |
|---|---|
| Empty diff, successful checks, approve | `accepted`, exit 0 |
| Approve without checks | `unverified`, exit 3 |
| Empty diff | `rejected`, exit 1 |
| Failure to verify | Fix with the actual diagnostics |
| Request-changes | Fix with current findings only |
| Budget for corrections exhausted | `rejected`, exit 1 |
| There is no selected provider | `failed` file modification |
| The verification command didn't start | `failed` free-fix |
| Terminal error exit 0 | `failed` |
| Temporary error with confirmed recovery | Continuation of workflow |
| No final answer | `failed` |
| A failed JSON review | `failed` free-fix |
| Inactive agent | Inactivity timeout |
| Silent working instrument | Not interrupted by inactivity |
| Exceeding instrument time | Active-tool timeout |
| Continuous progress beyond the overall limit | Common timeout |
| Ctrl-C | `interrupted`, exit 130 |
| Error after partial recording | Changes saved |
| Modification of the working copy during a review | `failed`, Approved not used |
| Unknown provider or incorrect flag | Exit 2 |
| Incorrect `--check` | Exit 2 without launching an agent |

### Manual verification with real providers

Performed separately from automatic validation, only with the permission of the owner for real calls and expenses of tokens, in an isolated test Git repository.

Prepare a small project with an existing HEAD, a clean working copy and a local verification command.

Verify:

1. Pi Planner, Pi Developer and Claude Reviewer.
2. Run with Claude Planner, Claude Developer and Pi Reviewer.
3. Real correction after a failed check.
4. Real execution without `--check` with `unverified` result after approval.
5. Tool Limits Work with Planner and Reviewer.
6. Interruption of active call through Ctrl-C and no remaining managed processes.
7. Save the resulting diff without changing HEAD and this index.

Compilation and fixtures tests confirm the local implementation of protocols, but do not replace confirmation of compatibility with real installed and authorized protocols CLI.

## Acceptance criteria

- `diffmill run feature` It runs real-life executors instead of M1 failure.
- Pi and Claude can independently perform each of the three roles.
- Role selection is available via CLI; default values are Pi/Pi/Claude.
- Planner and Reviewer are limited to reading tools, Developer can change files and execute commands.
- Each stage is performed in a fresh session with clearly communicated context.
- `--check` commands are executed without shell in a predetermined order from the root of the repository.
- Acceptance policy, snapshot control and overall budget of two M1.1 fixes retained.
- Protocol errors are not masked by a successful exit process.
- Common deadline, inactivity watchdog and active-tool deadline work independently.
- Ctrl-C and timeout stop the controlled process tree and do not roll back partial changes.
- User reports do not disclose raw agency data and sensitive diagnostics.
- Automatic checks are performed without external AI services.
- Manual check status is listed separately from fixtures tests. Without permission for paid calls, mark “not checked”; it does not block automatic tasks and does not confirm real compatibility.
- M2 does not require YAML, database, background service or resume mechanism.
