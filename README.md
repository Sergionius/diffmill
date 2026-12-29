# Diffmill

A local-first software factory for coding agents.

## Current state: M1

Diffmill has a sequential `feature` workflow: plan, implement, check, review, and apply bounded fixes. The workflow is implemented in the engine and verified by integration tests with injected fake Planner, Developer, Checker, Reviewer, and Workspace dependencies. No external AI service is required for those tests.

Real agent adapters are not connected yet. Consequently, the ordinary `diffmill run feature <task>` command stops with a clear failure before changing files; it does not pretend to execute a task.

## Architecture

The code uses Clean Lite with Hexagonal boundaries:

- `internal/domain` contains pure states, verdicts, and acceptance policies.
- `internal/engine` owns workflow orchestration and defines the ports it consumes.
- `internal/cli` parses commands and renders reports; it does not implement acceptance rules.
- `internal/adapters/git` provides Git workspace, baseline, snapshot, and diff operations.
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
