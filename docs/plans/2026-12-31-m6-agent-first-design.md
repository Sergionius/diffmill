# M6 — agent-first CLI (local plan)

Use a single engine and the existing SQLite history. A human confirms trust. The CLI emits versioned JSON without secrets, and the skill turns a conversation into a task. Implement and verify in separate local copies without committing in the source repository.

- [x] Basic skill
- [x] Pi effort, persistence and resume
- [x] Configuration, schema, init --detect, preflight, trust
- [x] JSON, stdin/task-file, history, recover, logs
- [x] detach, wait, stop, resume
- [x] Working tree isolation
- [x] Documentation, end-to-end verification and make check

## Verification

Used temporary copies without remotes. The initial runs produced partial changes but were not accepted (invalid review / inactivity timeout); the results were completed manually. Fixed the mismatch between request_changes in the prompt and request-changes in the engine. Real Pi: 28cdb364c5d246bbdd0b7df199fac1ff — two Fix rounds, approve. Final background run ef92a572a16167a7a783ec0edc8ecd38 via stdin with Astra high, Luna medium, GLM high — accepted, 2 checks, 0 fixes. Tested stop, wait timeout and resume with the original ID using the compiled CLI and local doubles. Verified trust failures in isolated worktrees. Testing without docs exposed a race in the test processor: it now reads stdin until EOF. All 25 repetitions passed; the full uncached check without docs took 29.232 s. The skill is available via ~/.agents/skills/diffmill. Trust was not confirmed in the main repository. Changes in the source repository were left uncommitted.
