# Changelog

## 0.4.0 — 2027-01-01

- Large plans can now run as 2–32 ordered tasks. Each task gets its own developer, checks, review and fix budget. A separate integration review is required before publication. Single-task plans keep their existing workflow.
- Missing required tracked changes go back to the developer before checks and review. Progress shows the task number and missing output count.
- Resume at confirmed task boundaries without repeating approved work. `status --json` exposes `tasks_approved` and `task_count` for staged plans.
- A staged run can use more agent calls than a single plan: `max_fixes` applies separately to each task and to integration.

## 0.3.0 — 2027-01-01

- **Breaking:** Diffmill applies `diffmill.yaml` without confirmation, including in detached and isolated runs. Review repositories before running them. Checks, processors and agents run with your permissions; a worktree is not a sandbox.
- Removed `diffmill trust`, the `trusted` response field and the `trust_required` and `trust_requires_interactive` errors. Existing records are ignored. Remove approval steps from automation and update installed skills.
- **Push migration:** built-in automatic pushes now require top-level `allow_auto_push: true` in the global config in addition to project `auto_commit: true` and `auto_push: true`. Otherwise commits stay local. Resume still checks the exact project configuration and processor baseline.

## 0.2.0 — 2027-01-01

- Install the bundled agent skill for your user with `diffmill skill install`, inspect its source with `diffmill skill status`, and remove the link with `diffmill skill uninstall`.
- Homebrew upgrades now update a linked skill automatically. For GitHub Releases, keep `skills/` beside the executable.
- Existing files, directories and links to other sources are left untouched.

## 0.1.0 — 2026-12-31

First public release for macOS and Linux.

- Run a feature through planning, implementation, checks and independent review, with a bounded fix loop.
- Configure Pi, Claude Code, Codex CLI, Oh My Pi and OpenCode per role. Validate project commands and approve their configuration before execution.
- Compare checks against the original baseline using optional structured evidence. Distinguish accepted, accepted with baseline issues, unverified and rejected changes.
- Watch progress, follow logs, run detached or in an isolated worktree, and resume from confirmed checkpoints.
- Automate workflows with versioned JSON, task files, stdin and the Diffmill skill.
- Optionally export local plans, commit strictly accepted changes and push to the configured upstream.

Limitations: no Windows support, no sandbox, no automatic merge or rollback. The CLI delegates inference and authentication to external tools. Provider behavior and costs depend on those tools and the chosen models.
