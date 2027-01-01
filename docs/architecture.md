# Diffmill Architecture

## Architectural decision

With the M1, Diffmill uses **Clean Lite + Hexagonal Architecture (Ports & Adapters)**. This is a design solution for all subsequent stages, and not a description of the already connected providers. Source code dependencies are inward-looking: the front end interfaces and infrastructure depend on the engine and domain, but the kernel is unaware of specific CLI and storage.

```text
                  cmd/diffmill
                composition root
                        │ wires
                    internal/cli
                        │ calls
                   internal/engine
                        │ uses
                   internal/domain

                  Engine defines the ports
                         ▲
                         │ implement
                 internal/adapters
              ┌────────┬──┴───────┐
             git      pi      claude/process
             M1       M2          M2
                         │ JSONL protocols
                         └─ fresh process per stage
```

### Why Clean Lite?

- **Independence of the kernel from providers.** The engine accepts Planner, Developer, Reviewer, Checker and Workspace ports, so it does not contain conditions for Pi, Claude or any other agent (RL-015, RL-016).
- **Testability without LLM.** Ports are replaced by fake implementations in `_test.go`; scripts verify order, arguments, snapshots and actual files without networking, keys and token spending.
- **Expanding infrastructure.** A new executor or way of working with Git is added by an adapter and linked in composition root without changing domain rules and orchestration.
- **Avoiding unnecessary Clean Architecture complexity.** M1 does not introduce general-purpose factories, DI containers, Event Bus, CQRS, generic repository, empty packages, superfluous DTO or abstractions without an implementable function. The boundary of the layer appears with functionality.

## Layers and responsibilities

| Layer | Responsibility | Don't do it |
|---|---|---|
| `internal/domain` | Run states, verdicts, limits, fix policy and acceptance rules | I/O, Git, Processes, CLI, JSON Provider |
| `internal/engine` | Workflow sequence, order of individual checks, typed requests and results, outgoing ports, crossover verification | Import adapters, CLI, `os/exec`, YAML or SQLite |
| `internal/cli` | Arguments, commands, return codes, human-readable report | Take Domain Solutions and Run Infrastructure Directly |
| `internal/adapters/git` | Baseline, verification, immutable snapshots, full diff and modified paths through Git at the canonical root of the repository | Manage workflow transitions or fix limits |
| `internal/adapters/*` | Converting the format of a specific external instrument into a port contract (M2)+) | Distribute Provider Conditions by Engine |
| `cmd/diffmill` | Composition Root: Creating Specific Dependencies, Context and Launching CLI | Maintain business rules |

The division of responsibility is strict: the domain is responsible for **permissiblely**, Engine for **manner in which**, adapter **How the external format is converted into a port**, CLI — behind **how the result is shown to the user**.

## Dependency directions

Permitted domestic imports:

| Package | Allowed dependencies |
|---|---|
| `domain` | no |
| `engine` | `domain` |
| `cli` | `engine`, `domain` |
| `adapters/git` | `engine`, `domain` necessaryly |
| `cmd/diffmill` | `cli`, `engine`, specific adapters and `domain` necessaryly |

Domain does not import infrastructure or perform file or process operations. Engine does not import specific adapters, CLI, Git commands or `os/exec`. Interfaces are defined on the consumer side – in Engine, next to the code that uses the port. Specific implementations are transmitted by explicit inclusion of dependencies from composition root; DI container is not used.

## Actual ports of M1

Interfaces are defined in `internal/engine/ports.go` on the consumer side and confirmed by actual signatures:

- **Planner, Developer, Reviewer** — Typed queries and results; Developer receives a single `FixContext` (limited context of failed validation or current findings review, but never both at once), and his brief summary remains an informational conclusion for the person.
- **Checker** — `Check(ctx, CheckRequest{Workdir, Check}) (CheckResult, error)`: One call executes exactly one command from a given list. A nonzero exit from a command that actually ran is a qualitative verdict; a command that failed to start is a technical error. Specified checks – an ordered list of `CheckSpec{Name, Argv}` in `Dependencies.Checks` known before workflow; Checker is required only if there are checks, specifications validated to the first executor.
- **Workspace** — `Baseline` (immutable fixation of HEAD, branch and index), `Verify` (conciliation of HEAD, branch and this index), `Snapshot` (single fixation of the contents and modes of the working copy in the identifier of an immutable tree) and `Diff(ctx, dir, baseline, snapshot)` - full diff and modified paths strictly from the recorded snapshot tree relative to the original baseline, without rereading the modifiable working copy. Typed result: `Comparison{Diff, ChangedPaths}`; the path is never read from diff text. No “no change” detection method at the port: the difference is proved by comparing tree IDs.

The order of checks, stopping after the first unsuccessful command, repeating from the first command after correction and linking the results to the snapshot is the responsibility of the Engine, not the adapter or the user CLI.

## The boundaries of the M1 scenario

M1 implements sequential `run feature <task>` via ports: plan → implement → check → fix → check → review and further authorized transitions. Initial baseline run is unchanged until the end of the start; after each writing attempt, one expected snapshot is recorded, and all checks, revisions, and acceptance attempts refer to it. Correction progress is measured by comparing it to the last confirmed snapshot of a previous attempt, not the original baseline. Partial changes are not automatically rolled back. Relevance checks are carried out at the boundaries of the steps and are not complete isolation from parallel recording in a working copy; there is no blocking of the working copy in M1. Strict rules and terminal states are described in [contract](contracts.md).

The usual production composition root M1 does not substitute fake executors: without real adapters, the run ends with an understandable failure before changing files. Fake Planner, Developer, Reviewer and Checker exist only in the `_test.go`.

## Local protocols M2

Pi integrates through its full-time `--mode rpc`: JSONL commands go on stdin, events and answers go on stdout. The run uses `--no-session` and disables extensions, MCP, skills, prompt templates and context files; allowlist `--tools` restricts Planner/Reviewer to read, and Developer receives only regular read/write/command tools.

Claude Code is integrated through `--print --input-format text --output-format stream-json --verbose`. Each invocation uses `--no-session-persistence` and `--safe-mode`; Project hooks, plugins, skills, MCP and CLAUDE.md It does not affect the autonomous run. `assistant`/`user` stream events describe the text and tool_use/tool_result, (a) the only final accepted is the terminal `result` without `is_error`. `--tools Read` is used for Planner/Reviewer; Developer Gets a Receiver `Read,Edit,Write,Bash` without bypass permission checks.

Adapters observe the life cycle of tools only from confirmed events of their provider and do not match Pi events with Claude events by name. The common process runner is responsible for stdin, JSONL framing, exit status, timeout and tree stop; the adapter is responsible for the provider envelope and mandatory final response. Error messages, session IDs, stdout/stderr and credentials are not included in the user contract.

## Addition of executor

1. Check the actual CLI signature, response format, errors and limitations of a specific tool (RL-016).
2. Create an adapter in `internal/adapters` that converts this format to an existing port and saves the technical error separate from the payload.
3. Place role-playing and provider-specific parsing next to the adapter, not in Engine.
4. Connect the adapter to the port in `cmd/diffmill`.
5. Add adapter tests and regression scenarios; do not add provider branching to Engine.

## Testing and regression

Domain Tested as Pure Logic Without Git, File System and Processes. Engine is tested by dummy ports on the order of stages, typed context, limits, terminal outcomes and no unnecessary calls. CLI Tested for syntax, codes and secure report. Git adapter is tested in temporary repositories on baseline, snapshot and diff.

`docs/ralphex-lessons.md` — Catalogue of confirmed operational lessons and source of regression scenarios. M1 is especially required RL-001, RL-002, RL-003, RL-007, RL-009, RL-010, RL-011, RL-012, RL-015, RL-016, RL-017 and RL-018. M2–M5 lessons document future constraints, but don’t transfer them to M1.

## Reliability and boundaries of future stages

M2 adds real Pi/Claude/process- adapters after checking their actual protocols; no response format is guessed before that. M2 requires independent shared deadline, inactivity watchdog and active tool (RL-004) deadline, process tree and detached descendants stop, EPIPE correct handling, flow errors, terminal events, and no final response (RL-005–RL-009). Role prompts are tested for the task, constraints, context and format of the result.

M2-M3 minimizes sensitive data: clear diagnostics before serialization, restrict file permissions, keep attempt data separate and limit retention (RL-013). M3 retains the original baseline, snapshots of attempts and unambiguous results of each step for safe resume; resume does not repeat confirmed operations (RL-011).

The M4 sets explicit model choices and configuration priorities, doesn’t keep secrets in the YAML, and doesn’t allow hidden fallbacks (RL-014). The M5 can compare the design to existing errors with the baseline and evaluate the need for proof of no regression (RL-003), but does not introduce such a mechanism in advance in the M1.

Preserve existing solutions: local Go CLI, darwin/arm64 as a first platform and linux/amd64 in CI, no mandatory server or offline inference, prohibition of automatic push/merge/release borders MVP without YAML, SQLite, background processes and paid calls.
