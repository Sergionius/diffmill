# Diffmill feature — MVP working contract

These are the chosen M1 defaults, not a claim that every adapter is already connected. For M1, this file and [mvp.md](mvp.md) take precedence over overview documents. See [architecture.md](architecture.md) for architectural boundaries and [ralphex-lessons.md](ralphex-lessons.md) for operational regressions.

## 1. Executor boundary

Go manages state and assembles requests. Each call starts a fresh session; hidden history is not part of the contract. Pass `context.Context` and the working directory explicitly. The Engine, as the consumer, defines minimal interfaces: Planner, Developer, Reviewer, Checker and Workspace. Fake implementations exist only in `_test.go`.

| Step | Receives | Returns |
|---|---|---|
| `plan` | Original task and read access to the project | Nonempty plan text; an empty plan means `failed` |
| `implement` | Task, plan and working tree | Process result; the diff captured by the engine is authoritative |
| `fix` | Task, plan, current diff, attempt number and only the current reason | Modified working tree; no change from the previous snapshot means `rejected` |
| `check` | Trusted `argv` and `cwd` | Exit status, stdout and stderr for each sequential call |
| `review` | Task, plan, full diff from baseline and current check results or `skipped` | One strictly validated JSON review object |

## 2. Three independent conditions for a result

Keep these concepts separate:

1. **Process success** — the external call finished without a transport or adapter error. Exit 0 alone does not establish acceptance.
2. **Response validity** — the payload is present, in the expected format and accepted by a strict parser. A text marker, intermediate event or exit 0 cannot compensate for a missing or invalid final result (RL-007, RL-009).
3. **Acceptance** — all domain conditions hold: a nonempty diff from the original baseline, passing configured checks and a valid review verdict for the same current snapshot. Only this yields `accepted`.

Valid JSON cannot turn a terminal technical error into success. An agent's message cannot replace verification of the actual result.

## 3. M1 transitions, baseline and attempts

Validate arguments, dependencies and the workspace first. Plan once. After `implement` and each `fix`, capture one expected snapshot for the attempt, derive the full diff from it and rerun checks from the first command. Do not review after a failed check.

**Run baseline** — the original `HEAD`, branch ref, real index and tree recorded before the first executor runs. It remains immutable throughout the run. **Expected attempt snapshot** — one immutable tree captured immediately after `implement` or `fix`. Derive the full diff against the original baseline and the changed paths (`Comparison{Diff, ChangedPaths}`) from this tree, not by rereading the mutable working tree. All checks, the review verdict and the acceptance decision for the attempt refer to this snapshot. **Fix progress** is measured by comparing the snapshot after `fix` with the last confirmed snapshot of the previous attempt. Do not take a replacement snapshot just before calling the executor. A fix that restores the prior state is `rejected` for making no change. Compare tree IDs, not the length of the diff text, to establish that something changed. A snapshot never replaces the baseline (RL-001).

A technical failure or cancellation after a partial write preserves local changes. The Engine never automatically rolls back, resets, cleans, stashes or repeats implementation. Safe recovery belongs to M3. Do not disguise an infrastructure retry as a domain fix (RL-011).

Nonzero check exits and `request-changes` share a budget of **2 fixes** beyond the initial implementation. Each fix receives the current reason. Infrastructure retries do not consume this budget and are not automatic in M1.

## 4. Fix context and diagnostics

The Engine controls checks. Each Checker call runs one command from an ordered list known in full before the run. There is no YAML or automatic command discovery. Validate specifications before calling any executor. Require Checker only when checks are configured. Verify that the working tree matches the expected snapshot before and after each command. Stop immediately at the first failure or unavailable command. A nonzero exit from a command that ran is a quality decision. Failure to start is a technical error that neither consumes the fix budget nor triggers review. A configured command cannot report `skipped`. Restart checks from the first command after each fix. Record each executed command's result separately in run history.

No configured checks does not mean a passing empty suite. Do not run or simulate commands. Give the reviewer one explicit `skipped` result and display `checks: skipped` before the first Planner call. Approval yields `unverified`.

For a failed check, pass the actual `argv`, exit status and up to 16 KiB from the end of the current diagnostics, not a generic failure marker. Never split a multibyte UTF-8 character. If the diagnostic field is empty, the engine uses available stdout and stderr. For `request-changes`, pass only the current findings. Do not mix in stale check failures. The full check result, including raw stdout and stderr, stays in the current run's history, outside the fix context. Creating or updating the next attempt's context must not alter earlier history (RL-002, RL-010, RL-015).

A nonzero check exit always remains a failure, even if an agent claims the error predates the task. M1 cannot automatically pass a non-regression check or count an unrelated failure as success (RL-003).

Executors must not fix issues outside the task. The diff and check results constrain the change; agent claims do not expand its scope.

## 5. Strict reviewer response

Format v1 requires exactly one JSON object:

```json
{"verdict":"approve","findings":[]}
```

or:

```json
{"verdict":"request-changes","findings":["Add an exclamation mark"]}
```

Both fields are mandatory. Requesting changes requires at least one nonempty finding; approval requires an empty array. Reject `null`, incorrect types, unknown fields or verdicts, Markdown wrappers, extra JSON objects, unrelated text, empty responses and truncated JSON.

Reject ambiguity before decoding into a struct. Reject duplicate keys even if their values agree. Require exact case-sensitive field names: `Verdict` and `FINDINGS` are unknown even though the struct decoder matches names case-insensitively. Compare names after unescaping. Reject conflicting duplicate verdicts in either order. Reject invalid UTF-8 rather than silently replacing characters. Adapter errors take precedence over well-formed responses: a valid approval accompanied by a transport error yields `failed`, without a fix or retry.

Check for process errors before parsing the payload. Intermediate events and phrases such as `approve` are not verdicts.

## 6. Acceptance and terminal outcomes

- An empty final diff yields `rejected`.
- Without checks, review can proceed with explicit `skipped` evidence, but approval yields `unverified`, not `accepted`.
- A nonempty diff, all configured checks passing and valid approval on an unchanged snapshot yield `accepted`.
- Another failure after the last allowed fix yields `rejected`. There is no third fix.
- An empty plan, agent error, check startup failure, timeout, workspace error, incomplete diff or invalid response yields `failed` without speculative retries.
- Context cancellation yields `interrupted` and stops all further calls.

Classify cancellation and timeout consistently across Baseline, Verify, Snapshot, diff, planning, implementation, fixes, checks and review. Inspect the context after every external call, even on apparent success. Cancellation concurrent with approval or snapshot capture must not result in `accepted` or `unverified`. A `context.Canceled` error, including wrapped errors and a Git child killed on cancellation (`signal: killed` rather than a direct `context.Canceled`), yields `interrupted` (exit 130). `context.DeadlineExceeded` yields `failed` with reason `timeout` (exit 1). After a terminal technical failure, do not call subsequent executors, retry, fix, advance the workflow or roll back partial changes. Report only allowlisted reasons such as missing HEAD, dirty repository, unsupported binary change, snapshot failure or workspace integrity violation. Never expose raw infrastructure errors.

CLI exit codes: `accepted` — 0; `rejected`/`failed` — 1; invalid invocation — 2; `unverified` — 3; `interrupted` — 130. Show stages, attempts, command ordinal within the attempt, check status, verdict, known paths and a safe stop reason. Do not print argv, check names, raw prompts, environment, stdout/stderr or sensitive diagnostics. Escape control characters in filenames only for display. On failure retain paths from the latest comparison of the current attempt. Once a new write starts, previous paths are stale. Mark invalid verdicts and invalidated approvals as review errors.

## 7. Git and preserving changes

M1 requires a regular Git repository with an existing HEAD. Start with a clean index and tree, including untracked files except ignored ones, and no unfinished operations. The diff covers file contents and modes for additions, deletions and modifications. Include new non-ignored files but exclude ignored untracked files. Do not introduce project-specific exceptions (RL-012, RL-018).

The Workspace adapter captures snapshots with a temporary index, leaving the real index and global Git environment unchanged. Derive the full diff and changed paths exclusively from the recorded baseline and snapshot trees (`--binary`, no external diff, textconv or configuration-dependent rename detection). Represent renames as deletion plus addition. Detect binary changes through structured Git output, not substring searches in diff text. Unsupported binary changes yield `failed` with a specific reason and paths. Text containing similar markers remains ordinary text. NUL-delimited output preserves Cyrillic characters, spaces, tabs and newlines in filenames.

A run started in any subdirectory covers the entire repository. Resolve the canonical root with Git and run operations there without changing the global directory. Isolate inherited variables such as `GIT_DIR`, `GIT_WORK_TREE` and `GIT_INDEX_FILE` so a foreign index cannot replace snapshots or the baseline.

Verify HEAD, branch, real index and file state after each stage. Check snapshot freshness before and after each check command and review, before passing context to the next writing attempt, and again before returning the final result. Unexpected divergence yields `failed` without automatic recovery, deletion or reuse of the approval.

**Guarantee boundary:** stage-boundary checks do not fully isolate the working tree from concurrent writers. A change between adjacent checks can go unnoticed. M1 does not lock the working tree.

## 8. Future milestones

### M2 — verified Pi and Claude protocols

Local versions verified: Pi `1.12.0` and Claude Code `2.1.346`. Verification used installed executables, `--version`, `--help` and Pi's local implementation. No exploratory LLM calls were made.

#### Pi

Noninteractive Pi requires a message after `-p`. Pass the message as an argument; stdin is not a documented prompt channel for print mode. The event adapter uses `--mode rpc`, a JSONL protocol over stdin/stdout with requests such as `{"id":"...","type":"prompt","message":"..."}` and responses such as `{"id":"...","type":"response","command":"prompt","success":true,"data":{"disposition":"..."}}`. Process events are separate JSONL records without the response `id`.

Each call starts a fresh process with `--no-session`, `--no-extensions`, `--no-mcp`, `--no-skills`, `--no-prompt-templates` and `--no-context-files`. Pi does not resume a previous session. RPC finishes after `agent_settled`; `agent_end` marks the end of the agent loop and `turn_end` the end of a turn. Required result content must come from a completed assistant message, not `tool_execution_update`.

Confirmed lifecycle events: `agent_start`, `turn_start`, `message_start`, `message_update`, `message_end`, `tool_execution_start`, `tool_execution_update`, `tool_execution_end`, `turn_end`, `agent_end`, `agent_settled`, `auto_retry_start`, `auto_retry_end`, `error`. Pair `tool_execution_start`/`tool_execution_end` by `toolCallId`. Progress comes from `message_update` or `tool_execution_update`. Neither `message_end` with an assistant message nor `agent_end` replaces checking for technical `error` and the required final result. Internal retries emit `auto_retry_start`/`auto_retry_end`; a recovered retry is not a terminal error.

Enforce tool restrictions through `--tools`, not prompts alone. Planner and Reviewer get `read,grep,find,ls`; Developer gets `read,bash,edit,write,grep,find,ls`. Explicitly disable extensions, MCP and automatically discovered context files. This is an allowlist, not a permission bypass.

#### Claude Code

Run Claude with `--print` and a prompt on stdin in `--input-format text` mode (or as an argument). Use `--output-format stream-json --verbose` for machine output. Each call uses `--no-session-persistence`, `--safe-mode`, `--strict-mcp-config`, `--permission-prompts none`. Do not use `--continue`, `--resume` or `--session-id`. `--safe-mode` disables project CLAUDE.md, hooks, plugins, skills, MCP and other custom settings. `--tools` selects built-in tools.

A minimal stream-json envelope includes `system` with `subtype:init`, zero or more `assistant` messages, `user` messages with `tool_result` when tools run, and one terminal `result`. A tool starts with `assistant.message.content[type=tool_use]` and ends with the matching `user.message.content[type=tool_result]`. Assistant text blocks indicate progress, not completion. Accept only a terminal `result` with `is_error:false`, valid `subtype:success` and a nonempty `result` or a confirmed structured response.

Planner and Reviewer use `--tools Read` with `--permission-mode plan` and `--permission-prompts none`. Developer uses `--tools Read,Edit,Write,Bash` with normal permissions. Never use `--dangerously-skip-permissions` or `--allow-dangerously-skip-permissions`. Permission denial, `result.is_error:true`, missing terminal `result`, a truncated JSONL line or a nonzero exit is a technical failure regardless of the text.

Fixtures in `internal/adapters/pi/testdata/` and `internal/adapters/claude/testdata/` contain only anonymized protocol envelopes. The `synthetic-invalid/` directories hold deliberately corrupted streams for negative tests, not CLI observations. Exact error strings and session IDs are not contractual. Use event types, terminal flags and exit status.

Before choosing a text or event protocol, verify actual `--help`, exit semantics, JSON envelopes and Pi/Claude diagnostics against fixtures. Never guess the interface (RL-016). Store role prompts alongside the adapter and verify task, scope, mandatory restrictions, tools and result format.

Distinguish the overall deadline, inactivity watchdog and active tool duration. Silence during an active tool does not prove that the agent is stuck (RL-004). Terminate the entire process tree, including detached descendants, with controlled escalation. Handle EPIPE, incomplete stdin writes, stream errors, terminal events and missing confirmed final responses separately (RL-005–RL-009).

### M2–M3 — diagnostics and recovery

Minimize sensitive data, sanitize diagnostics before serialization, restrict permissions, separate attempts and limit retention (RL-013). M3 preserves the baseline, attempt snapshots and an unambiguous result for each step to support safe resume. Changed configuration or an unexpected diff requires manual intervention.

### M4 — models and YAML

Select models explicitly with agreed configuration precedence. Never store secrets in YAML. Project configuration applies without confirmation. Review executable code before use. Built-in push requires global allow_auto_push and project auto_push. Missing models and authentication failures are explicit errors. Do not silently substitute models or fall back (RL-014).

### M5 — evidence-based acceptance

Use a project with an existing check failure to evaluate the need for evidence-based baseline comparison. M5 may introduce this mechanism only after a separate decision. M1 never counts a pre-existing failure as success or weakens strict acceptance policy (RL-003).
