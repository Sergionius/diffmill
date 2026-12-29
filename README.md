# Diffmill

A local-first software factory for coding agents.

## Current state: M1

Diffmill has a sequential `feature` workflow: plan, implement, engine-ordered checks, review, and bounded fixes. The engine captures one immutable snapshot per attempt; the full diff, changed paths, check results, review verdict, and acceptance are all bound to that snapshot, so an unexpected working-copy change fails the run instead of being accepted. Checks are configured as an explicit ordered command list and executed one command per call: the run stops after the first failing command and restarts from the first command after each fix. Diagnostics passed to the executor are bounded to a 16 KiB UTF-8-safe tail; raw command output stays in the run history. Review verdicts are strict JSON with exact field names and no ambiguous duplicates. Context cancellation is reported as `interrupted`, a deadline expiry as `failed`; safe reasons are shown instead of raw infrastructure errors. The workflow can be launched from any subdirectory: the Git adapter operates at the canonical repository root without touching the real index. Snapshot and freshness checks happen at stage boundaries; they are not full isolation from concurrent writes to the working copy.

The engine is verified by integration tests with injected fake Planner, Developer, Checker, Reviewer, and Workspace dependencies. No external AI service is required for those tests.

Real agent adapters are not connected yet. Consequently, the ordinary `diffmill run feature <task>` command stops with a clear failure before changing files; it does not pretend to execute a task.

## Architecture

The code uses Clean Lite with Hexagonal boundaries:

- `internal/domain` contains pure states, verdicts, and acceptance policies.
- `internal/engine` owns workflow orchestration and defines the ports it consumes.
- `internal/cli` parses commands and renders reports; it does not implement acceptance rules.
- `internal/adapters/git` provides Git baseline, verification, immutable snapshots, diff, and changed-path operations at the canonical repository root.
- `cmd/diffmill` is the composition root that wires concrete dependencies.

Dependencies point inward: domain has no internal dependencies; engine depends on domain; CLI depends on engine/domain; adapters implement engine ports; the composition root assembles them. Engine does not import CLI or concrete adapters.

The default workflow allows two domain fixes shared by failed checks and review findings. `accepted` means a non-empty diff passed all configured checks and received valid approval for the current snapshot. `unverified` means review approved but no checks were configured, so acceptance was not proven.

## Build and check

Requires Go 1.26+, Make, and Git. No API keys, agent sessions, or external services are needed for tests. Integration tests create isolated temporary Git repositories.

```sh
make check build
go test -race ./...
go test ./cmd/diffmill -run TestFeatureFixesThenApproves -v
bin/diffmill --help
bin/diffmill --version
bin/diffmill doctor
```

`doctor` only checks executables on `PATH`. It never starts an agent, checks credentials, or consumes tokens. Missing optional tools do not fail the check.

## Direction

Run a task from a terminal, track its plan and changes, verify the result independently, and review the diff. Real Pi and other agent adapters, persistence, resume, and project configuration remain future work; M1 stops before those features.
