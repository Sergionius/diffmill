# Diffmill

A local-first software factory for coding agents.

## Current state: M3

Diffmill runs a sequential, persistent `feature` workflow with independent provider selection for planning, implementation, and review. It supports five CLI providers: Pi (`pi`), Claude Code (`claude`), Codex (`codex`), Oh My Pi (`omp`), and OpenCode (`opencode`). Each stage is a fresh invocation: plan, implement, run the explicitly configured checks, review, and perform bounded fixes when checks or review findings require them. The engine owns workflow policy, immutable attempt snapshots, freshness checks, review validation, and the shared budget of two fixes; agents do not control the workflow.

Every production run receives a Run ID and is persisted locally in `.diffmill/`. `status`, `logs`, and `resume` expose safe history and let a new process continue from the last confirmed checkpoint without repeating confirmed stages. Partial user changes are never automatically rolled back.

The default roles are Pi Planner, Pi Developer, and Claude Reviewer. Roles can use different providers, and a selected provider is never silently replaced by another one. Each stage is a fresh, independent agent session with its complete context supplied explicitly. The production command runs agents and trusted checks directly, without pretending that they are test doubles:

```sh
diffmill run feature "Добавить валидацию email"
```

A non-empty diff that passes all configured checks and receives approval is `accepted`. Approval without configured checks is `unverified` (exit 3), because acceptance was not independently verified. An empty diff, failed checks after the fix budget, invalid review, protocol failure, timeout, or other technical failure is not accepted. Partial file changes are preserved when an agent or check is interrupted or fails; Diffmill does not automatically roll them back.

## Requirements and provider setup

Git (`git`) and only the selected provider CLIs must be on `PATH`. Authorize each selected CLI before running a real workflow. The default combination needs `pi` and `claude`; other choices are `codex`, `omp` and `opencode`.

The locally verified CLI surfaces are Pi `1.12.0`, Claude Code `2.1.346`, Codex CLI `0.177.4`, OpenCode `2.6.6`, and the installed Oh My Pi `19.9.0`. The adapters use provider-specific protocols: Pi RPC JSONL, Claude stream-json, Codex `exec --json`, OpenCode `run --format json`, and Oh My Pi RPC NDJSON. There is deliberately no universal event parser. The protocol fixtures for all five providers are local and synthetic; they confirm parser and composition behavior, not live model compatibility. CLI releases may change; run `diffmill doctor` and confirm the installed provider's own help if upgrading.

No credentials are read or configured by Diffmill. Provider authorization happens in the provider CLI itself. Real runs can consume tokens and send the task, plan, diff, diagnostics, and review context to the selected provider.

Run metadata and safe event logs omit raw provider streams, prompts, credentials, environment variables, check argv, task text, plans, and diffs. Private recovery artifacts necessarily contain the task, plan, and patch, which may include proprietary source or other sensitive data. Diagnostics are bounded and sanitized on a best-effort basis, not a guarantee of secret removal. Treat `.diffmill/` as sensitive local data.

## Running a feature

The ordinary run uses Pi / Pi / Claude:

```sh
diffmill run feature "Добавить валидацию email"
```

Roles can be selected independently:

```sh
diffmill run feature "Добавить валидацию email" \
  --planner claude --developer claude --reviewer pi
```

The same provider can perform every role:

```sh
diffmill run feature "Добавить валидацию email" \
  --planner pi --developer pi --reviewer pi
```

Checks are repeatable and remain in the order supplied. They run from the canonical Git repository root, and the complete ordered list starts again after every fix:

```sh
diffmill run feature "Добавить валидацию email" \
  --check 'go vet ./...' \
  --check 'go test ./...'
```

`--check` accepts one command line value. Diffmill parses it into argv with spaces, single or double quotes, and escaping. It does not invoke a shell: there is no environment expansion, globbing, command substitution, pipe, or redirection. Empty commands, malformed quoting/escaping, and shell operators are rejected before agents start. Checks are trusted commands: they can execute arbitrary programs with the current user's permissions, so only pass commands you intend to run.

### Run history and recovery

A successful start prints the Run ID immediately, before agents are called:

```text
run: 01J...
```

Use that ID from any directory inside the same worktree:

```sh
diffmill status
diffmill status <run-id>
diffmill logs <run-id>
diffmill logs <run-id> --attempt 2
```

To continue a non-terminal run, repeat the original checks in their original order. Diffmill executes only the commands supplied to this invocation:

```sh
diffmill resume <run-id> \
  --check 'go test ./...' \
  --check 'go vet ./...'
```

If the original run had no checks, omit `--check`. A changed, reordered, or additional check list is refused. Recovery also stops safely when another run holds the workspace lock, HEAD/branch/index or baseline changed, required SQLite or artifacts are missing or corrupted, or the worktree has an unexpected diff. Diffmill does not reset, stash, clean, or roll back user files in these cases.

## Roles and safety boundaries

Planner and Reviewer receive read-only provider modes or tool allowlists. Developer receives the provider-specific tools needed to read and edit files and run commands. Codex uses `read-only` for planning/review and `workspace-write` for development; OpenCode uses its `plan` and `build` agents; Oh My Pi uses explicit read-only or write tool lists. These controls are enforced by the provider invocations where supported and described in role prompts; they are not a full operating-system sandbox. Diffmill does not provide complete filesystem, network, credential, or resource isolation. Do not run agents in an untrusted repository or with credentials you would not expose to the selected provider.

Every Plan, Implement, Fix, and Review call starts a new session. Diffmill passes the task and current workflow context explicitly, including the approved plan, current full diff, bounded check diagnostics, or current review findings as appropriate. Agents are instructed not to change Git history or publish changes. Diffmill checks HEAD, branch and index at stage boundaries, not continuously. It decides acceptance independently and preserves partial working-copy changes.

A normal `resume` continues from a confirmed checkpoint and skips confirmed work. If an `implement` or `fix` invocation was interrupted before its snapshot was confirmed, Diffmill refuses to call the Developer unless you explicitly acknowledge the risk:

```sh
diffmill resume <run-id> --continue-partial \
  --check 'go test ./...'
```

This flag is only for that unfinished writing stage. It does not bypass baseline, branch, index, storage, budget, or unexpected-diff checks. The Developer receives the original task and plan plus the current diff, including an explicit indication when the diff is empty. The continuation uses a new provider process, not a restored provider session, and does not consume another fix budget entry.

M3 trusts the local Git worktree and the operating system's file permissions. It is not a sandbox, encryption layer, or protection against another process running with the same user's permissions. Do not use it as isolation for untrusted code or repositories.

Examples:

`--continue-partial` is an explicit user acknowledgement. An interrupted provider may already have made external changes—such as network requests, generated files, or other tool effects—that Diffmill cannot undo or prove absent. Review the worktree and provider context before allowing continuation; the flag does not guarantee that repeating the unfinished request is side-effect-free.

- After a partial `implement`, first run `diffmill resume <run-id>` to inspect the refusal, then repeat the original checks with `--continue-partial`.
- After an interrupted `fix`, use `diffmill resume <run-id> --continue-partial` with the original checks. The same fix number and findings are restored; the fix budget is not charged twice.
- If the process stopped between checks, use ordinary `resume` with the original ordered checks. Confirmed checks are skipped and recovery starts at the next check.

## Timeouts and interruption

Each provider invocation has independent production limits:

- **Call deadline:** 15 minutes for the whole invocation, regardless of progress.
- **Inactivity timeout:** 2 minutes without confirmed provider progress while no tool is active.
- **Active-tool timeout:** 10 minutes per active tool; output from a tool does not extend this deadline.
- The process-tree termination grace period is 3 seconds after cancellation or timeout.

Provider progress and tool lifecycle events drive the watchdog. A quiet active tool is allowed until its active-tool deadline; a continuously progressing invocation still stops at the call deadline. Ctrl-C is propagated through the workflow, stops the managed process tree on macOS and Linux, preserves partial changes, and reports `interrupted` (exit 130). Timeouts and technical failures report `failed`. Detached descendants discovered as part of the managed process tree are terminated with SIGTERM followed by bounded SIGKILL escalation where necessary.

## Local storage and retention

M3 stores recovery data at the worktree root, even when Diffmill is launched from a nested directory:

```text
.diffmill/
  state.db
  workspace.lock
  runs/<run-id>/
    plan.json
    attempts/<attempt>/
      snapshot.json
      changes.patch
      events.jsonl
```

Diffmill adds `/.diffmill/` to the repository's local Git exclude file when needed; it does not modify a tracked `.gitignore`. Storage directories are `0700` and files are `0600`. A non-blocking exclusive lock prevents concurrent `run` and `resume` operations for one worktree, while read-only `status` and `logs` remain available. Completed runs are retained for seven days by default and cleaned under the workspace lock. Active, interrupted, and potentially recoverable runs are not automatically deleted.

## Architecture

The code uses Clean Lite with Hexagonal boundaries:

- `internal/domain` contains pure states, verdicts, and acceptance policies.
- `internal/engine` owns workflow orchestration, snapshot checks, bounded fixes, and the ports it consumes.
- `internal/cli` parses providers and shell-free checks and renders safe reports.
- `internal/adapters/git` provides Git baseline, verification, immutable snapshots, diff, and changed-path operations at the canonical repository root.
- `internal/adapters/process` provides shell-free process execution, stdin/stdout/stderr handling, process-tree supervision, watchdogs, and the real Checker.
- `internal/adapters/prompts` provides shared role prompts.
- `internal/adapters/{pi,claude,codex,omp,opencode}` translate provider-specific protocols into the same three Engine role ports.
- `cmd/diffmill` is the composition root that selects providers and wires production dependencies.

Dependencies point inward: domain has no internal dependencies; engine depends on domain; CLI depends on engine/domain; adapters implement engine ports; the composition root assembles them. Engine does not import CLI or concrete adapters.

## Build and check

Requires Go 1.26+, Make, and Git. Automated tests use local fixtures and subprocesses; they do not call AI services, require provider credentials, or spend tokens. The checked scenarios include mixed provider role combinations, fresh sessions, ordered checks and fixes, unverified runs, protocol and terminal errors, recovery events, timeout/cancellation and process-tree cleanup, nested repository directories, Unicode and spaced arguments, snapshot protection, and safe user-facing reports.

```sh
make check build
go test -race ./...
go test ./cmd/diffmill -run TestFeatureFixesThenApproves -v
bin/diffmill --help
bin/diffmill --version
bin/diffmill doctor
```

`doctor` only checks executable availability on `PATH`; it never starts agents, checks authorization, or consumes tokens. Missing provider tools are reported without launching a workflow.

## M3 boundary and future work

M3 provides local SQLite-backed run history, private plan and snapshot artifacts, safe `status`/`logs`/`resume`, checkpoint recovery, explicit partial-stage continuation, bounded fixes, and the M2 provider and workflow guarantees. It does not provide YAML configuration, model or credential configuration, automatic provider fallback, parallel roles, automatic check discovery, a full sandbox, encryption, Windows support, background services, remote storage, native agent-session restoration, automatic rollback, automatic commits, or publication. M3 also does not claim a proof of non-regression; that evidence remains a future M5 concern. YAML and related configuration work remains future M4.

The repository rule is that the root `docs/` tree is local planning documentation only. Build and test commands do not depend on its presence, and it is not part of the required production runtime result. A planner must declare outputs as tracked results or local materials. Before development, Diffmill rejects ignored, untracked paths declared as required Git results, and rejects local materials that are tracked or not ignored. Each required file must appear in the final diff. A local note or an unrelated change cannot substitute for a required file. Diffmill does not force-add files, commit changes, or override ignore rules to satisfy a plan.
