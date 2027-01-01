# Diffmill

Run coding agents against a Git repository and get a checked, independently reviewed diff. Diffmill runs locally, uses the provider CLIs you already have, and leaves changes in your working tree by default.

```text
Planner → Developer → Checks → Reviewer → Accepted
              ↑          │         │
              └── Fix ←──┴─────────┘
```

Each role starts a fresh session. The engine verifies that checks and approval refer to the same snapshot. A failed check or review can trigger a bounded fix loop. Approval without checks is `unverified`, not `accepted`. [Evidence mode](#evidence-based-acceptance) can distinguish known baseline issues from regressions.

**Platforms:** macOS and Linux, arm64 and amd64. **Adapters:** Pi, Claude Code, Codex CLI, Oh My Pi and OpenCode. Choose a provider and model for each role; there is no silent fallback. The provider may send code to an external service and charge for usage. Read [Security and privacy](SECURITY.md) before running against private code.

## Install

With Homebrew on macOS or Linux:

```sh
brew install sergionius/tap/diffmill
```

With Go 1.26+:

```sh
go install github.com/Sergionius/diffmill/cmd/diffmill@latest
```

Or from a local checkout:

```sh
go install ./cmd/diffmill
diffmill --version
```

Ensure `$(go env GOBIN)` (or `$(go env GOPATH)/bin` when unset) is on your `PATH`. Alternatively, run `make build` and use `./bin/diffmill`. For a published version, see [GitHub Releases](https://github.com/Sergionius/diffmill/releases). Verify the archive against `checksums.txt`, extract it and put the `diffmill` executable on your `PATH`. No Go toolchain is needed for prebuilt binaries.

## Quick start

**Only run Diffmill in repositories you trust.** Diffmill applies `diffmill.yaml` without prompting. Review the current branch, commands and provider settings first. Agents, checks, processors and Git hooks run with your permissions. `--isolated` separates Git edits, not processes, network access or credentials. Use a sandbox for untrusted code.

1. Install Git and authenticate your chosen provider CLIs. Run `diffmill doctor` to check executable discovery. Start in a clean Git repository with at least one commit.
2. Run `diffmill init --detect`. Set all three models in [global configuration](#global-configuration) or copy the `agents` block into `diffmill.yaml`. Review the detected checks or add your own. Run `diffmill config validate`.
3. Choose how to store the new file. An untracked `diffmill.yaml` makes the worktree dirty. Commit it for the team, or keep it local by running the following from the repository root:

   ```sh
   printf '\n/diffmill.yaml\n' >> "$(git rev-parse --git-path info/exclude)"
   ```

4. Confirm `git status --short` is empty. Check readiness and run a small task:

   ```sh
   diffmill preflight --json
   diffmill run feature "Validate email addresses"
   ```

Example terminal output (abbreviated):

```text
14:18:42  ▶ Planner · example/model
14:18:42  ✓ Planner · completed · 0.5s
14:18:42  ▶ Developer · example/model
14:18:42  │ Editing validate.go
14:18:43  ✓ Developer · completed · 0.8s
14:18:44  ✓ Check 1/1 · passed · 0.2s
14:18:45  ✓ Reviewer · approved · 0.7s
state: accepted
verdict: approve
changed: validate.go
duration: 0m 3s
```

Inspect `git diff` and `git status` before committing. Use `diffmill status` to find previous runs and `diffmill logs RUN_ID --follow` to watch a background run.

### Isolated worktrees

For a dirty source tree, opt in to a retained worktree created from committed
`HEAD`:

```sh
diffmill run feature "..." --isolated
# or: diffmill run feature "..." --isolated --detach
cd "$WORKTREE_PATH"  # use the exact worktree_path returned by Diffmill
diffmill status RUN_ID
```

The new worktree is retained in a private temporary directory. Save the changes you want before the OS removes temporary files. Diffmill does not merge them. Only an untracked `diffmill.yaml` ignored in both roots is copied; other local edits and untracked files stay behind. The worktree configuration applies automatically.

`diffmill init` finds the Git root and creates only `<git-root>/diffmill.yaml`; `diffmill init --detect` may add one conservative `make check` or `go test ./...` step. It never overwrites an existing file, creates runtime storage, invokes a provider, or changes the Git index. Configure all three models and add only checks appropriate for the project.

## Configuration

### Global configuration

The optional global file is:

- macOS: `~/Library/Application Support/diffmill/config.yaml` (the exact location is `os.UserConfigDir()/diffmill/config.yaml`);
- Linux: `$XDG_CONFIG_HOME/diffmill/config.yaml`, or the standard user configuration directory chosen by `os.UserConfigDir()` when `XDG_CONFIG_HOME` is unset.

It may contain partial role settings, for example:

```yaml
version: 1
allow_auto_push: false
agents:
  planner:
    engine: pi
    model: openai-codex/gpt-5.2
  developer:
    engine: pi
    model: openai-codex/gpt-5.2
  reviewer:
    engine: claude
    model: claude-opus-4-6
```

The global file contains role engines, models, optional Pi thinking effort and the optional `allow_auto_push` permission. It cannot contain workflows, checks, secrets, credentials, environment variables, or arbitrary process options. It is not created automatically.

Pi roles accept `effort: off|minimal|low|medium|high|xhigh|max` via `--thinking`. Omission leaves the Pi default unchanged. Use `--planner-effort`, `--developer-effort` or `--reviewer-effort` on `run feature` to override a level. The effective levels are saved for resume. Other providers reject effort.

### Project configuration

The project file is always `<git-root>/diffmill.yaml`, even when the command starts in a nested directory. Use version 1 and one `feature` workflow. The entire `agents` block is optional when personal settings are already configured globally. `init --detect` leaves those settings inherited; plain `init` includes a role template:

```yaml
version: 1

agents:
  planner:
    engine: pi
    model: openai-codex/gpt-5.2
  developer:
    engine: pi
    model: openai-codex/gpt-5.2-mini
    effort: high
  reviewer:
    engine: claude
    model: claude-opus-4-6

workflows:
  feature:
    steps:
      - agent: planner
      - agent: developer
      - run: [go, vet, ./...]
      - run: [go, test, ./...]
      - agent: reviewer
    max_fixes: 2
    step_timeout: 15m
    auto_save_plan: false
    auto_commit: false
    auto_push: false
```

Set `workflows.feature.auto_save_plan: true` to also save a private Markdown copy under `docs/plans/YYYY-MM-DD-<run-id>.md` before implementation. This defaults to off. Ignore `/docs/plans/` in Git first. Preflight and private auto-save reject symlinked directories and non-ignored destinations. Plans can contain sensitive project details. The Markdown file is for reading only; editing it does not change the workflow or resume data.

### Automatic commits and pushes

Both Git options default to `false`. The built-in push also needs top-level `allow_auto_push: true` in the **global** file. This permission applies to all projects that request it. Without it, automatic commits stay local. `config show` and `preflight` report effective settings. Resume rechecks this permission. It does not restrict commands run by agents or scripts.

- `auto_commit: true` commits only after a durable `accepted` decision. `accepted_with_baseline`, `unverified`, rejected and interrupted workflows do not qualify. Diffmill rechecks the workspace and commits the reviewed snapshot with normal Git hooks. The message uses changed filenames and the run ID, not the private task text. Configure your Git author first.
- `auto_push: true` also requires `auto_commit: true`, a checked-out branch, and one configured upstream push URL. This excludes detached HEAD worktrees (`--isolated`). The target is checked again before pushing the verified commit ID, without force or automatic tag pushes. As with ordinary Git pushes, earlier unpushed ancestors will also be published. Configure noninteractive authentication separately.
- The acceptance state describes the code, not delivery. A Git failure exits `1` even if `state: accepted`. Inspect `git:` and `commit:` in the report or `status RUN_ID` (`data.git` in JSON). A rejected push leaves the commit local. Inspect `git status`, `git log` and the remote before retrying manually; `resume` never replays publication. A hook that changes the committed tree prevents automatic push and may require local cleanup.

For large changes the planner can return 2–32 ordered tasks with goals, observable acceptance criteria and required tracked paths. Each task depends on the preceding ones. Diffmill runs the developer, configured checks and scoped review for each task, then a separate integration review of the entire request using the checks on the same final snapshot. Only full acceptance can trigger publication. Single plans without tasks keep the one-pass workflow.

Missing required changes (including earlier tasks' paths) go back to the developer before checks or review. A changed path is not proof of working behavior: review still checks integration. Each task and the integration review have separate `max_fixes` budgets; each write gets a new run-wide attempt number. Resume uses the last confirmed task boundary. `status --json` includes `tasks_approved` and `task_count` for staged plans. Task approval is not run acceptance.

The only valid step order is planner, developer, zero or more `run` steps, then reviewer. Each `run` is a non-empty argv array; it is executed directly without a shell. `max_fixes` is a non-negative integer, including `0`, and defaults to `2`. `step_timeout` is a positive Go duration and defaults to `15m`; it applies to each agent or check call. Runs never discover extra checks automatically. Diffmill does not support arbitrary workflows, extra roles, DAGs, loops, secrets, auth settings, or process options.

### Priority and provider changes

Effective settings are resolved in this order, from lowest to highest priority:

1. Diffmill defaults for providers, budget, and timeout (never models);
2. the optional global file;
3. the project file;
4. explicit arguments for this invocation.

Roles resolve independently. A higher-priority model replaces the lower-priority model. Selecting the same provider without a new model preserves its compatible lower-priority model; selecting a different provider clears the old model and requires a new compatible model. A model flag belongs to the provider resolved for that role at that level. All three roles must have a non-empty model before the first agent is called. CLI overrides do not change YAML.

For example, the same CLI can use different models for planner and developer:

```sh
diffmill run feature "Add authorization checks" \
  --planner pi --planner-model openai-codex/gpt-5.2 \
  --developer pi --developer-model openai-codex/gpt-5.2-mini \
  --reviewer claude --reviewer-model claude-sonnet-4-5
```

## Provider model identifiers and authorization

Diffmill passes explicit identifiers using the installed CLI's normal option:

| Provider | Required identifier form | Invocation option |
|---|---|---|
| Pi | qualified `provider/model` | `--model <provider/model>` |
| Claude Code | provider model identifier accepted by Claude | `--model <model>` |
| Codex CLI | Codex model identifier | `exec --model <model>` |
| Oh My Pi | qualified `provider/model` | `--model=<provider/model>` |
| OpenCode | qualified `provider/model` | `run --model <provider/model>` |

Pi, Oh My Pi, and OpenCode require the qualified form validated by Diffmill. Exact availability, account access, aliases, and provider-side model behavior belong to the installed CLI. `doctor` checks executable presence only; it does not prove that a model exists or that authorization works. Unknown models and authorization failures stop the run without fallback, retry with another model, or provider substitution. Authenticate each selected provider through that provider's own CLI. Diffmill never reads credential storage. Never put API keys, tokens, passwords, or other secrets in YAML.

## Checks

Project checks run first, in their declared order. Repeated `--check` flags append commands without sorting or deduplication:

```sh
diffmill run feature "Add a smoke test" \
  --check 'go test -race ./...'
```

With the project example above, the effective order is `go vet ./...`, `go test ./...`, then `go test -race ./...`. After a fix, the complete effective list starts again at its first command. Check argv is preserved and executed from the Git root without shell expansion, pipes, redirection, globbing, or command substitution. Checks run with the current user's permissions.

## Run history and recovery

For a failed stage, inspect `diffmill status RUN_ID` and `diffmill logs RUN_ID --tail 10`. `status --json` reports the latest failed invocation's optional `data.error_category`; `logs --json` keeps `error_category` on the corresponding event even after a successful resume. Older records may have no category. A successful status query does not mean the run succeeded.

- `call_timeout` means the step deadline expired; `inactivity_timeout` means the watchdog saw no qualifying activity; `active_tool_timeout` means a tool ran too long.
- Pi distinguishes `provider_exit`, `provider_transport`, `provider_protocol`, `provider_missing_final`, `provider_output_limit`, `provider_assistant_error`, `provider_rate_limit` and `provider_retries_exhausted`. `provider_failed` is a fallback when no more specific cause is available. The category never includes provider messages or raw output.
- For interrupted writes, inspect the diff and `diffmill recover RUN_ID --json` before deciding whether to continue. A category does not authorize a retry.

Every production run gets a Run ID and is stored under `.diffmill/`. After planning, inspect the saved plan with `diffmill plan export RUN_ID`. By default Diffmill leaves changes in the working tree for review. Automatic commits and pushes require explicit project settings. Runs record the effective providers, models, fix budget, timeout, configuration version, project file hash and check fingerprints. Treat task text, diffs and diagnostic artifacts as private.

### Watch a run

```sh
diffmill watch RUN_ID             # live progress in a terminal; Ctrl-C stops only the viewer
diffmill watch RUN_ID --json      # one bounded batch for an agent
```

For agents, pass the previous `data.cursor` as `--after CURSOR` and repeat while `data.active` is true. Each call returns one JSON object with the same safe summary as `status --json`, plus `data.events` (each with its own `id`), `data.cursor` and `data.heartbeat` (`true` when nothing new arrived within `--timeout`, default 30s). `next_action` is `wait`, `recover`, `inspect_findings`, `inspect_git` or `none`. Events are never lost: the cursor is the last delivered event ID.

### Export a plan for review

`diffmill plan export RUN_ID` prints Markdown to stdout from the current repository's saved run. It includes ordered tasks, acceptance criteria, required paths and all planned outputs with their kinds. The command is text-only (`--json` is rejected). It starts no agents and writes no files.

**Inspect the plan for sensitive information before sharing or tracking it.** To keep reviewed documentation in version control, leave private `auto_save_plan` off and use a Git-visible directory. Explicit export works regardless of that setting or ignore rules. From the repository root, with `docs/plans/` already present, choose a new filename:

```sh
diffmill plan export RUN_ID > docs/plans/reviewed-plan.md
```

The shell handles `>` and can truncate an existing file **before Diffmill starts**, even if export fails. Check the result before tracking it. Markdown is documentation only: it cannot be imported, trigger replanning or change resume state.

When a run ends `rejected` with review findings, they are private and not part of any JSON response. `diffmill findings RUN_ID` prints them (text only, one quoted line each); `status` and `watch` report `findings_count` and `next_action: inspect_findings`. Review them and the diff before deciding whether a new run is justified.

### Resume a run

To resume an unfinished run, repeat only the original additional CLI checks, in their original order:

```sh
diffmill resume <run-id> --check 'go test ./...'
```

Project checks are restored from the unchanged project file. The saved models, providers, timeout, and budget are used even if global settings changed later. A changed, removed, or newly appearing project file refuses recovery. A changed, reordered, or additional CLI check list is refused. `--continue-partial` remains an explicit acknowledgement for an unfinished writing stage and does not bypass recovery checks.

Legacy runs without saved model settings remain readable in `status` and `logs`, but they have no saved models and cannot be resumed. Start a new run with explicit models. History is not migrated by inventing model names.

## Live progress

Foreground `run feature` and `resume` show timestamped progress on stderr as each stage starts and finishes. A terminal also shows an elapsed-time spinner, tool activity, available file names, Pi's visible intermediate messages and reviewer feedback. Known checks such as `make check` have friendly labels; custom checks are numbered, not echoed. The final report stays on stdout. Set `NO_COLOR=1` to disable color.

- `--quiet`: suppress live updates and print a compact result. Warnings are still shown.
- `--verbose`: include tool counters and all findings on a terminal. Redirected progress includes tool categories, not free-form messages or file arguments.
- `--json`: one unchanged machine response, without live updates. Choose one display mode.
- `diffmill logs RUN_ID --follow --tail 10`: follow persisted stage events, including for a detached run. Ctrl-C stops the viewer, not the run. `--tail` applies only to the initial snapshot. Tool details and comments are transient, not saved in history.

Previews are bounded, strip terminal controls and filter common credential markers. Free-form comments may still contain private project information. Use `--quiet` when sharing a screen. The live terminal can show tool names, search patterns and simple development commands (for example `go test ./...`). Complex shell payloads are abbreviated and common credential markers are redacted. These previews are not included in redirected output, JSON or history. Reasoning blocks and process stdout/stderr are not streamed.

## Agent CLI

For clients that read `~/.agents/skills`, install the bundled skill once per user:

```sh
diffmill skill install
diffmill skill status
```

Homebrew upgrades update the skill through a stable `opt` link. For GitHub Releases, keep `skills/` beside the executable and unpack upgrades into the same location. `diffmill skill uninstall` removes only the link pointing to this installation. Neither command replaces or deletes a different link, file, or directory. With `go install`, a standalone binary, or a different client directory, link or copy [skills/diffmill](skills/diffmill/SKILL.md) manually.

Ask the agent to “implement this through Diffmill”. The agent should read the configuration and run `preflight --json` first. Use an installed binary or `./bin/diffmill` after `make build`.

These are alternative invocations, not a script to run multiple times:

```sh
diffmill run feature --task-file task.txt --json
diffmill run feature --task-file - --json < task.txt
diffmill run feature --task-file - --detach --json < task.txt
diffmill status RUN_ID --wait --timeout 30s
diffmill stop RUN_ID
diffmill resume RUN_ID --detach
diffmill status --json
diffmill logs RUN_ID --tail 20 --json
diffmill history --json
diffmill recover RUN_ID --json
```

Each JSON command writes one `schema_version: 1` object to stdout. For detached execution on macOS/Linux, capture `run_id`, then use `status RUN_ID --wait --timeout 5m --json`. A successful status query means the record was read, **not** that the work was accepted. Inspect `state`, `next_action`, `data.stage`, `data.attempt` and `data.fixes_used`. A wait timeout (`error_code: timeout`) does not stop the worker. Use `stop` only for detached runs and verify the final status afterwards. It
contains stable error codes and safe state/stage metadata only; tasks, argv,
provider output, diagnostics, and secrets are never serialized. Task input is
valid UTF-8, non-empty, and limited to 1 MiB. Foreground exit codes are 0 for
accepted, 1 for failure/rejection, 2 for invalid CLI/input, 3 for unverified,
and 130 for interruption. `recover` is advisory: its `next_action` is
conservative and never claims acceptance or automatically continues partial
work. A detached command returns only after durable registration and its local control socket are ready; `status --wait` can be used immediately. `--timeout` reports a structured timeout, and `stop RUN_ID` requests cancellation. Detached stdin is read once and bounded to 1 MiB; repository subdirectories use the Git root.

## Commands and help

```text
diffmill skill install|status|uninstall
diffmill init
diffmill run feature <task> [--planner PROVIDER] [--developer PROVIDER] [--reviewer PROVIDER]
    [--planner-model MODEL] [--developer-model MODEL] [--reviewer-model MODEL]
    [--planner-effort EFFORT] [--developer-effort EFFORT] [--reviewer-effort EFFORT]
    [--check 'command [args...]']...
diffmill status [run-id]
diffmill logs <run-id> [--attempt N]
diffmill watch RUN_ID --json [--after CURSOR]
diffmill findings RUN_ID
diffmill plan export RUN_ID
diffmill resume <run-id> [--continue-partial] [--check 'command [args...]']...
```

Run `diffmill --help` for the same supported syntax. Setup inspection is read-only and never creates `.diffmill/`, runs project commands, or prompts: `diffmill config show`, `diffmill config validate`, and `diffmill preflight` support `--json` (schema version 1). `diffmill schema` prints the standalone project JSON Schema. `diffmill init --detect` writes one conservative `make check` or `go test ./...` step when a reliable match exists; it never executes the suggestion. `doctor` reports the version and executable availability, not provider authentication. Exit codes are `0` for accepted, `1` for rejected or failed, `2` for CLI usage errors, `3` for unverified, and `130` for interruption.

## Evidence-based acceptance

### Git baseline and validation baseline

The **Git baseline** is the original repository identity (HEAD, branch, index/tree and root) captured before the workflow changes the working copy. It protects the repository boundary and snapshots. The **validation baseline** is separate: for every check configured with a `processor`, Diffmill runs that check before Developer, sends its complete output to the processor, validates the structured report, and stores the result immutably. Strict checks are not run merely to create a validation baseline.

After each implementation or fix attempt, the same evidence-enabled check is run again and compared with its original validation baseline. Baseline capture happens after Plan and before the first Developer call. Confirmed baseline calls are not repeated by `resume`; a missing or damaged baseline is a safe failure, not an invitation to recalculate it on changed files.

### Evidence checks and the processor contract

Evidence mode is opt-in per project check:

```yaml
workflows:
  feature:
    steps:
      - agent: planner
      - agent: developer
      - run: [go, test, ./...]
        processor: [./scripts/diffmill-process]
      - run: [go, vet, ./...]
      - agent: reviewer
```

`run` without `processor` remains strict. `processor` is an argv array, not a shell command; it is executed directly with preserved argument boundaries. The processor runs from a private copy materialized from the original tracked Git tree. Its relative project files therefore cannot be replaced by Developer changes during this run. External interpreters and system dependencies are not copied or installed automatically, and the processor must not rely on ignored files, secrets, network setup, or mutable user dependencies.

The processor receives exactly one versioned JSON document on stdin and returns exactly one versioned JSON document on stdout. Processor examples are independent of the planner, developer, and reviewer provider assignments; evidence comparison is an Engine rule, not an AI-provider feature. Version 1 input is:

```json
{"version":1,"exit_code":1,"stdout":"raw command output","stderr":"raw command diagnostics"}
```

The version 1 output is:

```json
{"version":1,"complete":true,"items":[{"id":"authentication.logout","status":"failed","issues":[{"id":"unexpected-response","fingerprint":"expected-200-received-500"}]}]}
```

`items` must be complete, non-empty, and contain unique non-empty IDs. Status is `passed`, `failed`, or `skipped`; passed and skipped items have no issues, and failed items have at least one issue. Issue IDs and fingerprints must be non-empty. The report must be valid JSON with no duplicate or unknown fields, no extra document or text, supported version, `complete: true`, and a consistent relationship with the command exit code. A non-zero command exit requires an issue; a zero exit cannot contain a failed item. Size and nesting limits also apply. Processor failures, malformed or incomplete reports, truncation, cancellation, and timeouts are technical failures and never become acceptance evidence. For example, these are invalid:

```json
{"version":1,"complete":true,"items":[]}
```

```json
{"version":1,"complete":true,"items":[{"id":"login","status":"passed","issues":[{"id":"x","fingerprint":"y"}]}]}
```

The first is empty; the second puts an issue on a passed item. Duplicate keys, `complete: false`, an unknown version, a failed item with no issue, skipped items with issues, or trailing text are likewise rejected.

Choose IDs that remain stable when output order or incidental diagnostics change. An item ID identifies the project-defined unit being checked; an issue ID identifies the issue within it; the fingerprint must normalize unstable details while retaining every material distinction. Diffmill compares `check identity + item ID + issue ID + fingerprint` deterministically, independently for each check. Equal error counts are not evidence: `A, B` becoming `A, C` is a regression even though the count is unchanged.

Every actually checked item must be listed. New executed items are allowed, but an item that disappears or changes to `skipped` is `coverage_loss`, even with exit 0. A missing item is not treated as an automatically resolved issue, and deleting or renaming a previously executed item requires restoring the coverage or accepting that the result cannot be accepted.

### Results and workflow order

`passed` means no new issue and no lost coverage. `baseline_only` means only confirmed baseline issues remain; those issues do not spend the fix budget and are shown to Reviewer. `regression` means a new or changed issue. `coverage_loss` means a previously executed item disappeared or became skipped. Strict checks continue to use their ordinary exit-code policy. After a blocking result, Developer may fix it; every retry compares with the original baseline, not the preceding attempt. Reviewer remains independent and mandatory.

If all required checks pass and review approves, no remaining baseline issues yields `accepted`. If at least one confirmed baseline issue remains, the result is `accepted_with_baseline` with exit code 0. This is not ordinary `accepted`: it explicitly records that the run was accepted without introducing new errors, while known baseline failures remain. It requires a non-empty diff, current snapshot, complete evidence, intact Git state, successful strict checks, no new issues or lost items, and independent approval.

### Processor security and recovery

Processors receive the complete check stdout and stderr, so treat them as trusted executable code; Diffmill does not sandbox malicious code or prove mathematical equivalence of program behavior. The mechanism proves no new structured errors only within the completeness and correctness of the supplied contract. It does not validate that a project processor is honest.

`status` and `logs` expose only safe categories, indices, exit codes, classifications, and counts—not raw reports, argv, stdout/stderr, item names, or secrets. `resume` verifies the saved configuration, source tree, evidence version, digests, snapshot links, and confirmed operation history. If a report is damaged, a processor fails, or source evidence is missing, the run fails safely and does not spend fix budget or silently form a new baseline. The same rules apply after `resume`.

Example safe output:

```text
stage: baseline
  command=#1 executed=100 issues=3
stage: check
  command=#1 result=baseline_only exit=1 executed=100 existing=2 resolved=1 new=0 missing=0
state: accepted_with_baseline
```

The `accepted_with_baseline` state is also preserved by `status` and `logs`; `resume` continues only the unconfirmed operation and keeps the original baseline.

## Architecture and limits

The Engine does not read YAML, user files, environment variables, or provider settings. The composition root loads and validates configuration, resolves settings, and supplies ready dependencies. Adapters translate the selected model into their provider protocol. SQLite stores effective run configuration for recovery.

Worktrees isolate edits, not permissions. Agents and checks still run with your user permissions. Diffmill does not merge, roll back files or manage credentials. Commit and push are opt-in.

## Project information

[Project docs](docs/README.md) · [Changelog](CHANGELOG.md) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) · [MIT license](LICENSE)

Release archives include license notices for the Go runtime and linked third-party modules.

## Build and check

Requires Go 1.26+, Make, and Git. Automated tests use local fixtures and subprocesses; they do not call AI services, require provider credentials, or spend tokens.

```sh
make check
go test -count=1 ./...
make build
```
