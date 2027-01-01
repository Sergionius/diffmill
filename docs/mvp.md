# Diffmill: MVP implementation plan and acceptance criteria

**Status: M1 ready for acceptance, M1.1 stabilisation complete** (plan `docs/plans/2026-12-29-harden-m1-workflow-and-regression-coverage.md`). Execution Notes reflect the initial run. When rechecking, additionally corrected snapshot boundaries, CLI output, cancellation classification, failure history and document control in Git. The next stage (M2) begins only with an explicit individual decision of the owner after acceptance of M1. Read this file, [architecture](architecture.md) and [contracts](contracts.md). `research.md` — reference, `diffmill.example.yaml` — a long-term example, not a specification.

## What we're building

Diffmill is a standalone local CLI written in Go for development with different AI agents. The developer sets the task and receives changes, results of checks and independent review. Engine controls step order and acceptance; agents do not coordinate the run. MVP ends with a verified diff and report, not a merge or release.

M1: Clean Lite + Hexagonal Architecture. `domain` contains pure rules, `engine` orchestrates through ports, `cli` provides the interface, and the infrastructure is in adapters. Detailed dependencies and limitations - in [architecture.md](architecture.md).

Context: [local notebook](README.md) · [architecture](architecture.md) · [contracts](contracts.md) · [Ralphex lessons](ralphex-lessons.md) · [research](research.md).

## 0. Foundation

- [x] github.com/Sergionius/diffmill, private, main `/docs/` only locally.
- [x] Go module, help/version/doctor, Makefile, local tests and CI configuration.
- [ ] Before publication, separately check the rights, license, dependencies, name, history of secrets and get the owner's decision. Do not post automatically.

## M1 - one working scenario without LLM (implemented, confirmed by M1.1 stabilization)

M1 implements one consecutive `diffmill run feature <task>` scenario through embedded dependencies and dummy executors in tests. The production composition root does not substitute fake mode: without real adapters, the startup refuses to change files. Acceptance scenarios test the engine with test dependencies, not real CLI providers.

Target structure of M1:

```text
cmd/diffmill/
  main.go, main_test.go, feature_test.go
internal/
  domain/
    run.go, review.go, policy.go, *_test.go
  engine/
    feature.go, ports.go, types.go, review.go, *_test.go
  cli/
    cli.go, report.go, *_test.go
  adapters/git/
    workspace.go, snapshot.go, *_test.go
```

Layers are not extended by empty packages: each file appears along with functionality. `internal/adapters/git` replaces the former common name `internal/workspace` and is responsible only for Git baseline, snapshots and diff. The domain lives in `internal/domain`, orchestration `internal/engine`, user interface - in `internal/cli`.

Verification scenario:

1. `TestFeatureFixesThenApproves` creates through `t.TempDir()` an isolated Git repository with a local identity and a committed `greeting.txt` with a string `hello`.
2. Planner returns `Add a name and a greeting`; Developer writes first `Ada`.
3. Checker returns `missing greeting`; first fix writes `hello Ada`.
4. Successful verification leads to `request-changes` review and finding `Add an exclamation mark`.
5. Second fix writes `hello Ada!`; repeat check and review ends `approve`.
6. The test checks `plan → implement → check → fix → check → review → fix → check → review` order, exact contexts, full diff from the original `hello`, state `accepted`, exit 0 and immutability of HEAD and index.

M1 also records: strict JSON review response, total default fix limit 2, safety of partial changes, failure in the absence of HEAD/dirty Git, secure CLI report, terminal states and no review after a failed check. Non-zero exit is not successful on the agent's claim of a pre-existing error; there is no automatic non-regression pass.

## M2–M5: Order after M1

- **M2: Real-life adapters.** Pi and Claude via separate process adapters, actual CLI/JSON reconciliation prior to protocol selection, stdin/argv, timeout, Ctrl-C, and tree stop. Distinguish between overall deadline, inactivity watchdog and active-tool deadline; handle detached descendants, EPIPE, terminal errors and no final result. Role prompts are stored next to adapters.
- **M3 - reliability.** Run ID, SQLite, artifacts, exclusive lock, individual snapshots and attempt data, status/logs/resume, rights and retention. Don’t promise a safe recovery until then.
- **M4 - Configuration.** `init` No overwriting, strict MVP only scheme, trust in a specific configuration hash, explicit choice of models and priority without secrets and hidden fallback.
- **M5 - acceptance.** Real-world scenarios, including a project with an existing validation error; assess the need for evidence-based comparison with baseline without changing M1's strict policy in advance.

Future regression scenarios are distributed in [ralphex-lessons.md](ralphex-lessons.md): M1 uses the RL-001, RL-002, RL-003, RL-007, RL-009, RL-010, RL-011, RL-012, RL-015, RL-016, RL-017 and RL-018; M2 — RL-004–RL-010 and RL-015; M3 — RL-011 and RL-013; M4 — RL-014; M5 — RL-003. Documenting M2-M5 does not mean implementing them in M1.

## Acceptance of M1

Follow-up verification in M1.1 added `TestRunRejectsEditsAtHandoffs`, `TestCancellationPrecedesInvalidPayload` and `TestInvalidReviewRecordsFailureAndKnownPaths` in `internal/engine/boundaries_test.go`. `TestFeatureBinaryFailureEscapesPaths` tests the CLI on a real Git repository. `make check-docs` Checks not only the index, but also the available history HEAD (RL-019). Snapshot checks at stage boundaries do not isolate the working tree.

- [x] From a clean clone, run `make check build`, `bin/diffmill doctor` without secrets, Pi, Orca and external API.
- [x] The main integration test takes place on a temporary Git repository with no network access or installed agents.
- [x] When the reviewer requests changes, the executor receives the findings and checks repeat. Exhausting the shared budget ends the cycle in failure.
- [x] A failed verdict, an absence of an agent and a failure to verify never becomes green status.
- [x] Verify terminal states, exit codes and preservation of changes.
- [x] `make check build`, `go test -race ./...` and the integration test pass.
- [x] Implementation stopped before M2; no YAML, SQLite, background processes, paid calls and publication.

## Maintained boundaries

Decisions remain on local CLI written in Go, the first darwin/arm64 and CI linux/amd64 platform, no mandatory server and offline inference, manual control of push/merge/release, security of secrets and exclusion of `docs/` from Git. Pi Toolkit doesn't change. Detailed safety and security limitations are found in contracts.md and architecture.md.
