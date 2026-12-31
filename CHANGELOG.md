# Changelog

## 0.1.0 — Unreleased

First public release candidate for macOS and Linux.

- Run a feature through planning, implementation, checks and independent review, with a bounded fix loop.
- Configure Pi, Claude Code, Codex CLI, Oh My Pi and OpenCode per role. Validate project commands and approve their configuration before execution.
- Compare checks against the original baseline using optional structured evidence. Distinguish accepted, accepted with baseline issues, unverified and rejected changes.
- Watch progress, follow logs, run detached or in an isolated worktree, and resume from confirmed checkpoints.
- Automate workflows with versioned JSON, task files, stdin and the Diffmill skill.
- Optionally export local plans, commit strictly accepted changes and push to the configured upstream.

Limitations: no Windows support, no sandbox, no automatic merge or rollback. The CLI delegates inference and authentication to external tools. Provider behavior and costs depend on those tools and the chosen models.
