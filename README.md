# Diffmill

A local-first software factory for coding agents.

**Pre-MVP.** The CLI currently reports its version and discovers local tools. Workflow execution is not implemented yet.

## Build and check

Requires Go 1.26+ and Make. No API keys, agent sessions, or external services are needed for tests.

```sh
make check build
./bin/diffmill --help
./bin/diffmill doctor
```

`doctor` only checks executables on `PATH`. It never starts an agent, checks credentials, or consumes tokens. Missing optional tools do not fail the check.

## Direction

Run a task from a terminal, track its plan and changes, verify the result independently, and resume interrupted work. The CLI will own execution; Pi and Orca will be optional interfaces to the same runs. Project-specific policies will live in `diffmill.yaml`.
