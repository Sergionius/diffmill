# Diffmill repository rules

Root `docs/` is local-only, including `docs/plans/`, execution notes and completed plans. This is a standing decision, not a question for the user.

- When writing plans, classify the plan itself as local material. Never require a Git change under root `docs/`.
- When executing or reviewing plans (including Ralphex), update checkboxes and notes on disk. Interpret “commit the updated plan” as “save the plan locally and commit only the task's non-ignored deliverables”. This also applies when moving a completed plan. Do not create an empty commit for a plan-only update.
- Never force-add `docs/`, bypass hooks, or weaken `.gitignore` or `make check-docs`. Run `make check-docs` before committing: it checks both the index and reachable history. Builds and tests must work without `docs/`.
