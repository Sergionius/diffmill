# M5.1 — dogfooding Diffmill, 2026-12-31

Local protocol. Base binary `bin/dogfood-23eeb69`. Three separate clean copies of HEAD without remotes or commits. Each role uses Pi openai-codex/gpt-6.3-astra in a fresh process, max_fixes=1. Strict make check-docs, git diff --check and targeted go test via --check. Manually review the diff before transferring changes. For subsequent runs, the local template `docs/diffmill.dogfood.yaml` now requires make check; use it as diffmill.yaml in a clean test clone. Verify the combined build separately after transfer.

- [x] 55b29feb3d4cd84a751ac1b7444ed892 — TestFeatureFixesThenApproves explicitly expects strict. Accepted, 1 attempt.
- [x] 9beae52177cf8b50f6f5fb051a183583 — resume before Review and after Fix, SQLite crash test, reject changed snapshots, never repeat confirmed checks. Accepted, 1 attempt. Fixed Git verification instead of requiring a clean tree, the processor argument delimiter and original baseline handling on the second attempt.
- [x] d786870f39b0c778950d67fbae950b43 — a missing previously successful item blocks Review even on exit 0. Accepted, 1 attempt.
- [x] After integration: make check-docs, git diff --check, go test -count=1 ./... (27.761 s), make check, make build.

Scope: real roles used Pi only. Fix and resume were verified with local provider doubles. Older unfinished runs with the incorrect delimiter were not migrated. This did not repeat the entire M5 manual test matrix.
