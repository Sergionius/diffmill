<!-- ralphex-base: c1225fd9c1b84d0ef5339376c68ccad3c3aa2cb4 -->

# Completion of M2: execution reliability and five providers

<!-- plan-slug: finish-m2-reliability-and-five-provider-support -->

## Goal

Bring M2 to verifiable state: eliminate detected races and protocol errors, prevent a conflict of mandatory results with Git rules before writing files, and support independent selection of Pi, Claude, Codex, Oh My Pi, and OpenCode for planning, implementing and reviewing.

M3 – Run Storage and Recovery – remains the next separate phase.

## Context

Diffmill - Go CLI with sequential workflow `internal/engine/feature.go`. Engine uses ports `Planner`, `Developer`, `Reviewer`, `Checker` and `Workspace` from `internal/engine/ports.go`. Git snapshots are in the `internal/adapters/git/`, role-prompts - in `internal/adapters/prompts/`, Starting processes and watchdog – in `internal/adapters/process/`. Pi and Claude are already in all three agency roles.

The choice of provider is currently limited to Pi/Claude in `internal/cli/options.go` and `cmd/diffmill/providers.go`. Existing `cli.RunWithFactory` and `productionDependencies` allow you to expand the choice without importing adapters in Engine or CLI. `PlanResult{Plan string}` does not yet contain a machine-testable list of the results of the task.

Previous testing revealed a race between stdout and stdin Pi handlers, the possibility of losing watchdog events, insufficient verification of the Pi final response, and too short timeouts for some Checker tests `-race`. `go test ./...` and `make check` They pass, but this does not eliminate the detected race errors.

Previous Git history conflict has already been fixed. Root `docs/`, including this plan, — **Local materials only**. No task requires you to add them to Git, change `.gitignore`, `Makefile`, or `check-docs`. Update user documentation in tracked `README.md`, protocol explanations next to fixtures inside `internal/adapters/`.

Locally available `codex`, `opencode` and **user-defined `omp/19.9.0`** at `~/.local/bin/omp`. Installation OMP is not planned or executed. Its `--help` confirms `--mode=rpc`, `--no-session`, `--no-tools`, `--tools`, but does not prove the compatibility of JSONL events with Pi. Installed CLI can be studied without sending model requests; real LLM calls require separate owner permission.

## Scope

- Reliability Fixes for Existing Pi/Claude and Process Runner.
- Machine-tested announcement of planned results and early verification of Git conflicts.
- General ISP Abstraction Over Existing Ports and Small Implementation Register.
- Codex, Oh My Pi and OpenCode Adapters for all three roles.
- Local fixtures and subprocess tests without network and keys.
- Extension CLI, production composition root and tracked README.

## Out of Scope

- SQLite, `status`, `logs`, `resume` Other features of the M3.
- Automated commit, Git history change and forced addition of ignored files.
- Bypassing ISP Permit Restrictions for Autonomy.
- Installing or reinstalling third-party CLI, setting up accounts and real paid calls without separate permission.
- YAML, Selection of Diffmill model, CLI configuration and automatic fallback.
- Promise to predict errors of any `--check` user commands before they are executed: Early validation covers announced results and known Git restrictions.

## Implementation Steps

### Task 1: Eliminate races and ensure accurate M2 events

**Files:**
- Modify: `internal/adapters/pi/adapter.go`
- Modify: `internal/adapters/pi/stream.go`
- Modify: `internal/adapters/pi/adapter_test.go`
- Modify: `internal/adapters/pi/stream_test.go`
- Modify: `internal/adapters/claude/stream.go`
- Modify: `internal/adapters/claude/stream_test.go`
- Modify: `internal/adapters/process/runner.go`
- Modify: `internal/adapters/process/runner_test.go`
- Modify: `internal/adapters/process/watchdog.go`
- Modify: `internal/adapters/process/watchdog_test.go`
- Modify: `internal/adapters/process/checker_test.go`
- Modify: `cmd/diffmill/production_test.go`

- [x] Transmit the Pi parsing result from a stdout worker to a stdin callback via a synchronized completed state or channel with the transfer of the result; do not read `stream` fields competitively. After normal completion, close the stdin and wait for the process to exit, maintaining the original error of transport and cancellation.
- [x] Consider only the final assistant text of the confirmed Pi move; do not accept tool text, user message, `turn_end` with intermediate text or successful response to `prompt` for a result. Process confirmed terminal/retry- events prior to finalization.
- [x] Make the delivery of start and end events without loss; when the queue is overflowing, either maintain order without mutual blocking of reading stdout and watchdog, or complete the call with a technical error. Don’t count lost events as progress. Limit flow memory.
- [x] Check cancellation, early process output, event overflows, several active tools and admissible order of final events; clarify Pi test backup.
- [x] Replace the second limits of positive checker tests for stock under `-race`; scenarios intentional timeouts save separately.
- [x] Confirm repeatability of tests with race detector without changing production limits.

### Task 2: Check the mandatory results of the plan before implementation

**Files:**
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/ports.go`
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/feature_test.go`
- Modify: `internal/adapters/git/workspace.go`
- Modify: `internal/adapters/git/workspace_test.go`
- Modify: `internal/adapters/prompts/plan.txt`
- Modify: `internal/adapters/prompts/implement.txt`
- Modify: `internal/adapters/prompts/fix.txt`
- Modify: `internal/adapters/prompts/prompts.go`
- Modify: `internal/adapters/prompts/prompts_test.go`
- Modify: `internal/adapters/pi/adapter.go`
- Modify: `internal/adapters/claude/adapter.go`
- Modify: `internal/adapters/pi/adapter_test.go`
- Modify: `internal/adapters/claude/adapter_test.go`
- Modify: `cmd/diffmill/production_test.go`

- [x] Expand Planner’s response with a structured list of expected output paths, assigning each result: the tracked outcome of the task or local support material. Save plan text for existing Developer/Reviewer; synchronize Planner test implementations and both existing adapters.
- [x] Require real planners to have a structured, unambiguous outcome; validate paths as relative paths within the canonical root of the repository. In the absence of necessary information, stop to Developer without guessing from free text and not performing technical retry.
- [x] Add to the consumed Engine Port Workspace reading Git status of declared paths: tracked/untracked/ignored, including not yet created paths under an ignored directory. Use Git as a source of truth, not your own parser `.gitignore`.
- [x] Prior to Implement, check mandatory trackable results: if a path is ignored and not tracked, complete `failed` with a safe cause of conflict requirements; do not offer `git add -f`, change `.gitignore` or bypass checks. Local ignored paths allow for reading and auxiliary writing, but do not consider diff sufficient `accepted`.
- [x] Transmit Implement/Fix the results classification and rule: local materials remain local; agent does not change index/history or remove project constraints to complete task.
- [x] Check on the temporary Git repository `/docs/` script ignored + mandatory tracked `docs/result.md`: failure to Developer, no change to HEAD/index. For `docs/notes.md` as a local material, allow further implementation without including the file in snapshot; in the absence of another diff, save the deviation of the empty result.
- [x] Check that the absence of `docs/` and non-standard `.gitignore` do not break workflow; report does not disclose raw prompts and diagnostics. Don’t promise early success/failure of an arbitrary command `--check`.

### Task 3: Introduce a general abstraction of the executor and the register

**Files:**
- Modify: `internal/cli/options.go`
- Modify: `internal/cli/options_test.go`
- Modify: `internal/cli/cli.go`
- Modify: `internal/cli/cli_test.go`
- Modify: `cmd/diffmill/providers.go`
- Modify: `cmd/diffmill/providers_test.go`
- Modify: `cmd/diffmill/main_test.go`

- [x] Define a single provider contract at the dependency assembly boundary that combines existing `engine.Planner`, `engine.Developer`, `engine.Reviewer`; do not replace these ports or add Engine dependence on specific ones CLI.
- [x] Register the designers of specific adapters in a small static registry composition root. Select only the providers used in the run and check for only their executable.
- [x] Expanding Validated Names CLI before `pi`, `claude`, `codex`, `omp`, `opencode`, persistence default Pi/Pi/Claude Opportunity of different providers for different roles.
- [x] Save the implementation of fake dependencies through `cli.Run` and the error rules CLI; unknown name is exit 2, missing selected executable - `failed` before writing files.
- [x] Do not add a universal event parser: the registry shares only choices and shared roles. Before the emergence of implementations of new providers, their registration clearly returns “not configured”, without replacing Pi or Claude.

### Task 4: Confirm the protocol and implement the Codex adapter

**Files:**
- Create: `internal/adapters/codex/adapter.go`
- Create: `internal/adapters/codex/stream.go`
- Create: `internal/adapters/codex/adapter_test.go`
- Create: `internal/adapters/codex/stream_test.go`
- Create: `internal/adapters/codex/testdata/README.md`
- Create: `internal/adapters/codex/testdata/success.jsonl`
- Modify: `cmd/diffmill/providers.go`
- Modify: `cmd/diffmill/providers_test.go`

- [x] Verify established `codex exec --help` and available documentation for `--json`, promptly, `--ephemeral`, Sandbox, session endings, errors and events tools. Fix the origin of impersonal fixtures and the boundary between confirmed behavior and synthetic errors.
- [x] For Planner/Reviewer, use confirmed read-only mode, for Developer - limited entry in workspace; do not use `dangerously-bypass-approvals-and-sandbox`, cloud or resume mode. If it is impossible to autonomous safe mode to refuse explicitly.
- [x] Implement three existing roles on the overall process runner, a fresh call for each stage, a rigorous result and priority terminal error over exit 0. Convert tool events into authentic watchdog events; in the absence of a confirmed feature, do not simulate completion.
- [x] Register Codex; check for roles, both Developer modes, cancellations, no finals, errors and permissions with local subprocess without LLM.

### Task 5: Confirm protocol and implement adapter OpenCode

**Files:**
- Create: `internal/adapters/opencode/adapter.go`
- Create: `internal/adapters/opencode/stream.go`
- Create: `internal/adapters/opencode/adapter_test.go`
- Create: `internal/adapters/opencode/stream_test.go`
- Create: `internal/adapters/opencode/testdata/README.md`
- Create: `internal/adapters/opencode/testdata/success.jsonl`
- Modify: `cmd/diffmill/providers.go`
- Modify: `cmd/diffmill/providers_test.go`

- [x] Verify actual `opencode run --format json`, request receipt, final format, tool events, agent selection, permission configuration and server/session behavior. `--format json` is a proof of terminal success.
- [x] Select a confirmed method for fresh isolated session and limit Planner/Reviewer rights to reading, Developer to write and commands. Do not use `--auto` if this extends rights contrary to the role; if a secure limitation is not possible, complete the corresponding call before run.
- [x] Implement all roles on an existing process runner, own parser and confirmed termination, provider errors and watchdog; do not display raw events to the user.
- [x] Register OpenCode; check for roles, fixes, incorrect and temporary events, process errors, and no local subprocess results.

### Task 6: Check the installed Oh My Pi and implement its adapter

**Files:**
- Create: `internal/adapters/omp/adapter.go`
- Create: `internal/adapters/omp/stream.go`
- Create: `internal/adapters/omp/adapter_test.go`
- Create: `internal/adapters/omp/stream_test.go`
- Create: `internal/adapters/omp/testdata/README.md`
- Create: `internal/adapters/omp/testdata/success.jsonl`
- Modify: `cmd/diffmill/providers.go`
- Modify: `cmd/diffmill/providers_test.go`

- [x] Confirm **pre-established `omp/19.9.0`**: `--help`, Local source/documentation and non-interactive protocol. Use `can1357/oh-my-pi` as a source of information; do not copy arguments and JSON Pi by similarity of name.
- [x] Set actual modes of fresh call, stdin, tool limitations by role, events and end result features. Consider confirmed flags `--mode=rpc`, `--no-session`, `--no-tools`, `--tools`; check their joint behavior before selecting argv.
- [x] Implement all roles, streaming parser, confirmed event transfer watchdog and fail-closed error handling in a separate package; register executable `omp`, do not `pi`.
- [x] Check local protocol subprocess roles, fixes, rights, staff finals, interrupted flow and error when exit 0. Do not reinstall the OMP or refer to the model in automatic checks.

### Task 7: M2 end-to-end acceptance and documentation

**Files:**
- Modify: `cmd/diffmill/production_test.go`
- Modify: `cmd/diffmill/providers_test.go`
- Modify: `internal/cli/options_test.go`
- Modify: `README.md`

- [x] Extend existing production tests with isolated executable for Codex, OpenCode and Oh My Pi; check different combinations of all five providers, fresh calls, failure when unavailable selected CLI, checks, patches and final exit code.
- [x] Check the refusal before recording in case of a conflict of mandatory tracked-result with `.gitignore`; local ignored-material is not turned into a mandatory result and not considered as confirmation of acceptance.
- [x] Update README: Five ISPs, CLI Names, Restrictions, No Universal Parser, Confirmed Compatibility Boundaries, No Automatic Commits and Future Separate M3.
- [x] Do not modify or add the root `docs/` to Git; perform checks regardless of its availability.

## Validation

Automatic check after each task (after Task 1 – also race detector, as it now reveals a defect):

```sh
make check
go test -race ./...
```

Final audit:

```sh
make check build
go test -race -count=3 ./internal/adapters/process ./internal/adapters/pi ./internal/adapters/claude ./internal/adapters/codex ./internal/adapters/omp ./internal/adapters/opencode ./cmd/diffmill
bin/diffmill --help
bin/diffmill doctor
```

`make check` includes `check-docs`, `gofmt`, `go vet` and `go test ./...`. All tests of new adapters use the existing Go test and local fixtures/subprocess: no keys, real providers, network and token costs.

**Observable automatic scenarios:** Pi race is no longer played; event overflow does not lead to false watchdog success; Pi's interim response does not become a result; declared mandatory file in ignored `docs/` causes failure to Developer; local ignored note does not get into Git diff; all five providers go through end-to-end workflow with isolated backups; lack of selected binary does not trigger other agents.

**Manual compatibility check:** After the owner’s separate permission for real calls is a small task in an isolated Git repository for each provider, including the installed OMP, checking role limits and cancellations. Such calls can spend tokens. Prior to their execution, README and the final status are distinguished by “tested on fixtures” and “verified with real CLI”; a successful `omp --help` is not passed off as a successful agency run.

## Execution Notes

- Task 1 corrects the Pi race through a buffered channel of the completed result: the stdout worker single-handedly changes the parser, the stdin callback receives only the transmitted result and closes the stdin before waiting for the process to be completed.
- Pi only accepts assistant text in `message_end` after a confirmed settled state; `turn_end`, user/tool-text and prompt response are not the result of. Terminal/retry-Events and ambiguous tool events are handled by fail-closed.
- Watchdog queue is limited to the existing bounded channel; Pi and Claude now return a technical error when overflowing instead of silently losing events. Pi Test Doubles Updated to Assistant Role and Verify Retry, Overflow and Lifecycle Order.
- Positive Checker tests use 10-second limits only in tests; production timeout policy has not changed. For repeatability of race tests, the inactivity window in the runner watchdog test is extended only in the test after the identified planner-flake; production timeout policy has not changed. The `make check` and `go test -race ./...` tests were completed.
- Task 2 adds a strict JSON Planner contract with plan text preservation, tracked/local outputs classification and secure relative path validation.
- Git Workspace receives a read of the status of declared paths through `ls-files` and `check-ignore`, including missing paths; the conflict ignored mandatory result is rejected to Developer without index changes or HEAD.
- Implement/Fix receive classification of results and prohibition to change the index, history or ignoring rules; local ignored files are not included in Git snapshot.
- Task 2: `make check` and `go test -race ./...` Tested.
- Task 2: The Task 2 plan requires you to update and commit a file in the root `docs/`, but the plan itself prohibits adding such local materials to Git and using `git add -f`; allow this ignored file to be forcibly added to the commit?
- Task 3 adds total `cli.Executor` at the dependency assembly boundary and static provider registry to composition root; Engine continues to receive separate role ports.
- In CLI validated `pi`, `claude`, `codex`, `omp` and `opencode` independent choice for Planner/Developer/Reviewer and the previous default values.
- The registry verifies executable only to selected providers; Codex, OMP and OpenCode are explicitly returning "not configured" without fallback on Pi or Claude.
- Task 3: `make check` and `go test -race ./...` Tested. The first run of the `make check` exceeded the 120-second limit, a relaunch with an increased limit passed.
- Task 4 confirms that `codex-cli 0.177.4` locally `codex exec --help`: `--json`, stdin promptly `-`, `--ephemeral` sandbox `read-only`/`workspace-write` available; cloud mode, resume and bypass flag not used. JSONL fixture is impersonal and hand-written by lifecycle/item event names; help does not contain a complete schema, so error/missing-final fixtures are synthetic and live LLM compatible.
- Task 4 adds a separate Codex adapter with fail-closed `agent_message`+`turn.completed` final, terminal errors take priority and tool lifecycle is transmitted to watchdog only for confirmed pair events. Planner/Reviewer Start in read-only, Implement/Fix - in workspace-write, each call is fresh and ephemeral.
- Task 4: Targeted Codex/provider tests and `go test -race ./...`. The first race run had a planner timeout in an existing production script; the isolated test replay and full race run were completed. `make check` blocked by an existing tracked `docs/plans/...` `check-docs` violation unrelated to Task 4.
- Task 5 confirms locality `opencode v2.6.6`: `run --help` Documents the positional message, `--format json`, `--agent`, lack of `--continue`/`--session` It's a fresh call `debug agents` pointer `plan` forbidden `edit` and `build` taped. The adapter does not use `--auto`; Planner/Reviewer runs with `plan`, Developer/Fix runs with `build`.
- Task 5 uses JSONL parser for `step_start`, `text`, `tool_use` and `step_finish`; terminal success is accepted only when unempty assistant text and `step_finish.reason=stop`. Provider error, timeout, overflow, non-zero exit and no result complete fail-closed call. Fixture Synthetic and Anonymized: Without Network and LLM, Actual Live Compatibility Not Claimed.
- Task 6 confirms installed `omp/19.9.0` via `--help` checkout `can1357/oh-my-pi` v19.9.0: RPC exploit NDJSON-commands through stdin, `prompt_result` terminal `agent_end`, a tool lifecycle — `tool_execution_start/end`. Fresh adapter uses `--mode=rpc --no-session --no-tools --tools=... --no-ui`; read-only roles get `read,grep,glob`, Developer - additional `write,edit,bash`. Fixture is synthetic and impersonal, with no network, keys or LLM calls; real model compatibility is not stated. `make check` still stops at pre-existing tracked root `docs/plans/...` confirmed by `git ls-tree HEAD`; `go test -race ./...` and targeted OMP/provider tests passed.
- Task 5: OpenCode/provider tests and `go test -race ./...` passed. `make check` did not pass only because of pre-existing tracked `docs/plans/2026-12-30-finish-m2-reliability-and-five-provider-support.md` confirmed by `git ls-tree HEAD`; Task 5 docs did not add to Git.
- Task 7 adds local protocol doubles for Codex, OpenCode and Oh My Pi in production acceptance tests, checks ISP combinations, fresh calls, unavailable CLI, checks/fixes and exit codes. Added end-to-end conflict check tracked output under ignored `docs/` to Developer and allowed ignored local material without false Git proof.
- README Describes five CLI, provider-specific permission modes, no universal event parser, synthetic fixture compatibility boundary, no automatic commits and a separate M3 for storage/recovery. Production tests use temporary Git repositories and do not depend on root `docs/`.
- Check out Task 7: Targeted production/provider test and repeat `go test -race ./...` passed; `make build`, `bin/diffmill --help` and `bin/diffmill doctor` passed. `make check` Pre-existing tracked root `docs/plans/...`, confirmed `git ls-tree HEAD`; Task 7 has not changed the content of root `docs/` except for the mandatory marking of this plan and did not add new docs files.

## Acceptance Criteria

- `make check` and `go test -race ./...` pass; root `docs/` is not tracked.
- Fixed the Pi race, unreliable delivery of instrument events and acceptance of intermediate text for finals.
- Mandatory tracked result under the ignored path is rejected until changed; local ignored files are not considered to be the result of acceptance.
- All five ISP names are selected for each role through one common abstraction and separate protocol implementations.
- Oh My Pi is recognized as a separate installed CLI `omp`; installation is not performed.
- In the absence of a selected CLI or confirmed safe start-up mode, workflow explicitly refuses without changing the provider.
- End-to-end automatic scripts do not address LLM; each provider's real compatibility status is stated honestly.
- Existing M1/M2 rules on Git snapshots, checks, fixes, cancellations and secure reporting are retained.
