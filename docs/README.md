# Diffmill — project documentation

**Suggested reading order for implementation:**

1. [M1 and acceptance criteria](mvp.md) — immediate goals and milestone boundaries.
2. [Architecture](architecture.md) — Clean Lite + Hexagonal, layers and dependency direction.
3. [Contracts](contracts.md) — ports, transitions, acceptance, Git and safe reports.
4. [Lessons from Ralphex](ralphex-lessons.md) — verified constraints and regression scenarios.
5. [Research](research.md) — market, alternatives and rationale.
6. [Future YAML example](diffmill.example.yaml) — M4 draft, not executable yet.
7. [Implementation plans and design notes](plans/) — active and completed work.

These documents and plans are versioned with the source code. Historical notes describe the rules and behavior at the time, including the former local-only documentation policy. See the [root README](../README.md) for current behavior and [CONTRIBUTING.md](../CONTRIBUTING.md) for contribution guidelines.

## Product

Diffmill is a local-first software factory for coding agents. It takes a developer's task and returns a verified diff with a report explaining the acceptance decision. A zero exit code from an agent does not guarantee correctness. The engine controls the workflow, not the internal strategy of Claude, Codex or Grok.

Since M1, the architecture has combined Clean Lite and Hexagonal Architecture: `domain` contains pure rules, `engine` orchestrates through ports, `cli` provides the interface, and the composition root wires concrete dependencies. Real providers and process adapters arrive in M2. After M1.1 stabilization, the expected attempt snapshot is the single source of the full diff and changed paths. The Engine runs checks one command per call, fix diagnostics are limited to 16 KiB, review verdicts are strictly validated, and cancellation and timeouts are classified consistently. See [contracts.md](contracts.md) and [architecture.md](architecture.md).

The first user is a developer working with Pi, Orca and CDT. The intended command is `diffmill run feature "Add Sign in with Apple"`. Without real adapters, an ordinary production run in M1 fails with a clear message and leaves the working tree unchanged. In M4 the target project's version-controlled `diffmill.yaml` will describe the team's standard workflow.

## Why not replace Ralphex immediately?

Ralphex is a working reference for operational constraints, not code that must be replaced immediately. [ralphex-lessons.md](ralphex-lessons.md) documents baseline handling, diagnostics, partial changes, strict validation, security and future process/config/resume scenarios under IDs RL-001…RL-018.

Consider a Ralphex preset on top of the engine only after demonstrating parity. Keep automation separate from release approval. Compare solutions on identical tasks by elapsed time, interventions, cost where available, defects and recovery after failure.

## Milestone boundaries

- **M1:** domain, Engine, CLI, Git adapter, sequential feature workflow and tests with fake ports. No real agents, YAML, SQLite, background processes or paid calls.
- **M2:** real Pi, Claude and process adapters, protocols, timeouts, watchdog and process tree termination.
- **M3:** snapshots, attempts, SQLite, locking and resume.
- **M4:** strict YAML and explicit model selection without secrets or hidden fallback.
- **M5:** guidance and evidence-based scenario evaluation, including pre-existing failures.
