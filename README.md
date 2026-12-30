# Diffmill

A local-first software factory for coding agents.

## Current state: M2

Diffmill runs a sequential `feature` workflow with independent provider selection for planning, implementation, and review. It supports five CLI providers: Pi (`pi`), Claude Code (`claude`), Codex (`codex`), Oh My Pi (`omp`), and OpenCode (`opencode`). Each stage is a fresh invocation: plan, implement, run the explicitly configured checks, review, and perform bounded fixes when checks or review findings require them. The engine owns workflow policy, immutable attempt snapshots, freshness checks, review validation, and the shared budget of two fixes; agents do not control the workflow.

The default roles are Pi Planner, Pi Developer, and Claude Reviewer. Roles can use different providers, and a selected provider is never silently replaced by another one. Each stage is a fresh, independent agent session with its complete context supplied explicitly. The production command runs agents and trusted checks directly, without pretending that they are test doubles:

```sh
diffmill run feature "Добавить валидацию email"
```

A non-empty diff that passes all configured checks and receives approval is `accepted`. Approval without configured checks is `unverified` (exit 3), because acceptance was not independently verified. An empty diff, failed checks after the fix budget, invalid review, protocol failure, timeout, or other technical failure is not accepted. Partial file changes are preserved when an agent or check is interrupted or fails; Diffmill does not automatically roll them back.

## Requirements and provider setup

Git (`git`) and only the selected provider CLIs must be on `PATH`. Authorize each selected CLI before running a real workflow. The default combination needs `pi` and `claude`; other choices are `codex`, `omp` and `opencode`.

The locally verified CLI surfaces are Pi `1.12.0`, Claude Code `2.1.346`, Codex CLI `0.177.4`, OpenCode `2.6.6`, and the installed Oh My Pi `19.9.0`. The adapters use provider-specific protocols: Pi RPC JSONL, Claude stream-json, Codex `exec --json`, OpenCode `run --format json`, and Oh My Pi RPC NDJSON. There is deliberately no universal event parser. The protocol fixtures for all five providers are local and synthetic; they confirm parser and composition behavior, not live model compatibility. CLI releases may change; run `diffmill doctor` and confirm the installed provider's own help if upgrading.

No credentials are read or configured by Diffmill. Provider authorization happens in the provider CLI itself. Real runs can consume tokens and send the task, plan, diff, diagnostics, and review context to the selected provider.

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

## Roles and safety boundaries

Planner and Reviewer receive read-only provider modes or tool allowlists. Developer receives the provider-specific tools needed to read and edit files and run commands. Codex uses `read-only` for planning/review and `workspace-write` for development; OpenCode uses its `plan` and `build` agents; Oh My Pi uses explicit read-only or write tool lists. These controls are enforced by the provider invocations where supported and described in role prompts; they are not a full operating-system sandbox. Diffmill does not provide complete filesystem, network, credential, or resource isolation. Do not run agents in an untrusted repository or with credentials you would not expose to the selected provider.

Every Plan, Implement, Fix, and Review call starts a new session. Diffmill passes the task and current workflow context explicitly, including the approved plan, current full diff, bounded check diagnostics, or current review findings as appropriate. Agents are instructed not to change Git history or publish changes. Diffmill checks HEAD, branch and index at stage boundaries, not continuously. It decides acceptance independently and preserves partial working-copy changes.

## Timeouts and interruption

Each provider invocation has independent production limits:

- **Call deadline:** 15 minutes for the whole invocation, regardless of progress.
- **Inactivity timeout:** 2 minutes without confirmed provider progress while no tool is active.
- **Active-tool timeout:** 10 minutes per active tool; output from a tool does not extend this deadline.
- The process-tree termination grace period is 3 seconds after cancellation or timeout.

Provider progress and tool lifecycle events drive the watchdog. A quiet active tool is allowed until its active-tool deadline; a continuously progressing invocation still stops at the call deadline. Ctrl-C is propagated through the workflow, stops the managed process tree on macOS and Linux, preserves partial changes, and reports `interrupted` (exit 130). Timeouts and technical failures report `failed`. Detached descendants discovered as part of the managed process tree are terminated with SIGTERM followed by bounded SIGKILL escalation where necessary.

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

## M2 boundary and future work

M2 provides local adapters for all five providers, provider-specific process supervision, trusted shell-free checks, provider selection, bounded fixes, and in-memory workflow execution described above. It does not provide YAML configuration, a database, run history or artifacts, `status`/`logs`/`resume`, automatic provider fallback, model or credential configuration, parallel roles, automatic check discovery, a full sandbox, Windows support, or automatic rollback. Run storage and recovery (`status`, `logs`, and `resume`) remain a separate future M3; the other items remain future M4–M5 directions rather than current guarantees.

The repository rule is that the root `docs/` tree is local planning documentation only. Build and test commands do not depend on its presence, and it is not part of the required production runtime result. A planner must declare outputs as tracked results or local materials. Before development, Diffmill rejects ignored, untracked paths declared as required Git results, and rejects local materials that are tracked or not ignored. Each required file must appear in the final diff. A local note or an unrelated change cannot substitute for a required file. Diffmill does not force-add files, commit changes, or override ignore rules to satisfy a plan.
