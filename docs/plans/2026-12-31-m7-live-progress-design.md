# M7 — live progress (local plan)

- [x] Emit events after persisting stages. Show Pi messages and tools without reasoning, stdout or command arguments.
- [x] Text run/resume: timing, models, attempts, checks and reasons for Fix. TTY-only timer; --quiet, --verbose, NO_COLOR. Preserve JSON.
- [x] logs --follow for persisted events without restarting the run.
- [x] Verify with local doubles, build and run the full suite. Preserve duration changes from 65270fda0b8db30909c1023efa12aa73.

The original run was accepted after checks and review. Verified the new CLI in a PTY with a local Pi double, request-changes → Fix → approve, NO_COLOR, timer and tool events. An integration test reads stderr before the check finishes. make check, make build, git diff --check and selected -race tests passed. History with --follow shows only persisted stage events.
