---
name: diffmill
description: Use when the user asks to implement a change with Diffmill, delegate a task to the software factory, set up a project, or inspect, stop, or resume a Diffmill run. Never invoke recursively from a Diffmill role.
---

# Diffmill

Use the installed `diffmill`, or a trusted `./bin/diffmill` in its own repository. Resolve an absolute binary path before changing directories. Work from the intended Git root. Check `--help` for supported flags. Never expose raw logs, credentials or private model output.

## Prepare

- Translate the conversation into a concise task: goal, agreed decisions, scope, exclusions, acceptance criteria and checks. Do not make the user repeat known details. Ask only for missing decisions that materially affect the result.
- Inspect `git status --short`, `diffmill doctor --json`, `diffmill config show --json`, and the project's steps in `diffmill.yaml`. Verify intended roles, checks and executable processors. Do not run unexpected destructive or publishing commands. The doctor only checks executable availability, not authentication.
- For a setup request, if no project file exists use `diffmill init --detect --json`. Review the generated checks. Prefer personal models in the global config and project checks in YAML. Preserve existing settings, ask about unknown model choices, and never write secrets. `effort` is Pi-only. Validate with `diffmill config validate --json`. An untracked `diffmill.yaml` makes the worktree dirty. Ask whether to commit it or exclude `/diffmill.yaml` locally via `.git/info/exclude`; never choose on the user's behalf.
- Before a normal run use `diffmill preflight --json`. Project configuration applies without confirmation. Only run in trusted repositories; a worktree is not a sandbox. Never silently switch providers. Review `auto_commit` and effective `auto_push` (requires global `allow_auto_push: true`) before starting a run. Do not stage, commit, push, clean, reset or stash user files without permission, including through automatic Git actions.
- If dirty, offer `--isolated` only if a fresh worktree at **committed HEAD** is appropriate. Local edits will not be included. If used, keep the exact returned `worktree_path` even on failure. Continue there for all commands.

## Execute and observe

Use stdin (literal data, not a shell-expanded command) or a private task file outside the repository. Do not start a duplicate run if startup is ambiguous: check `history --json` first.

```sh
diffmill run feature --task-file - --detach --json <<'TASK'
<replace with the agreed task>
TASK
diffmill status RUN_ID --wait --timeout 5m --json
```

`status --wait` reports state changes only. For stage-level progress use:

```sh
diffmill watch RUN_ID --json [--after CURSOR] [--timeout 30s]
```

`watch` is the agent loop: it returns after one batch of new events, a timeout heartbeat, or a final state. Pass the previous `data.cursor` as `--after` and repeat while `data.active` is true. Each response has the same safe fields as `status --json` plus `data.events`.

Keep the returned `run_id`. Tell the user once which task is running and where. A successful launch or status query does **not** mean acceptance. Inspect `state`. On `error_code: timeout` inspect `status RUN_ID --json` and wait again if active; do not start over. Avoid narrating every poll. For a requested cancellation use `stop RUN_ID --json`, then verify the resulting status. Never signal a PID directly.

## Finish or recover

- Inspect the final diff and `watch RUN_ID --json` (or `logs RUN_ID --tail 20 --json`). When `next_action` is `inspect_findings`, read them with `findings RUN_ID`. Report run ID, outcome, checks, review, changed paths, and any required next action concisely. `accepted_with_baseline` means known failures remain. `unverified` is not acceptance. Report commits and pushes only when confirmed by `data.git` in the run or status response. An accepted run can still have a failed push.
- On interruption inspect `recover RUN_ID --json`, status and Git changes. Recovery advice is conservative, not authorization. If requested and safe, use `resume RUN_ID --detach --json` with the original extra `--check` arguments in order. Never automatically retry a failed write or pass `--continue-partial` without explicit review and approval. Do not change project config to force recovery.
- For an older build without structured output use `doctor`, foreground `run feature` with a single task argument, and `status RUN_ID`. Never invent unsupported flags.
