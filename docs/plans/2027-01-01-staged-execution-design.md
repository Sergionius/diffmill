# Staged execution (local only)

Approved approach: one run, one immutable baseline, optional ordered tasks with acceptance criteria and required paths. Each depends on its predecessor. Prefer this over independent runs (publication between tasks) or a monolithic writer (no intermediate verification). Preserve legacy small plans. Validate ownership and cumulative required outputs before review; route incomplete work to continuation. Give each task a fresh fix budget and monotonic artifact IDs. Persist the cursor with approval, reusing verified checks for final integration review only on the identical tree. Publish only after full acceptance. Test invalid plans, incomplete work, task sequencing, fix limits, recovery and final review.

- [x] Ordered tasks, private export, cumulative coverage and typed incomplete fixes.
- [x] Task-local budgets, progress, snapshot-bound final integration and recovery.
- [x] `make check`, `git diff --check`, engine/CLI race tests, local build. Production SQLite crash test with fake providers and real Git; no live provider run. Decomposition selection remains planner-driven.
