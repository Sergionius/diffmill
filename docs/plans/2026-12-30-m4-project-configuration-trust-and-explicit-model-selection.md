<!-- ralphex-base: bb819abad70d10d829a8c31bc4d7c7f20420a970 -->

# M4 – Project configuration, trust and explicit model selection

<!-- plan-slug: m4-project-configuration-trust-and-explicit-model-selection -->

## Goal

Implement M4 in Diffmill: a reproducible sequential workflow `feature` configuration, an explicit choice of models for all five supported providers, secure application of project YAML and maintaining an efficient configuration to restore runs.

After the M4, the user can create `diffmill.yaml`, configure personal models, confirm trust in a specific version of the project configuration and run workflow without re-listing parameters in the project CLI.

In the absence of a model, configuration change, lack of trust or authorization error, Diffmill must complete with an understandable diagnostics without replacing the model or provider.

## Context

### Current status

M1-M3 implemented:

- Serial Engine with Plan → Implement → Checks → Review → bounded fixes.
- Independent choice of provider for each role.
- Five real-world adapters: Pi, Claude Codex, Codex CLI, Oh My Pi, and OpenCode.
- Control of processes, timeouts, cancellations and protocols.
- SQLite-storage, run history, checkpoints, `status`, `logs`, `resume` and an apparent continuation of the partially completed phase.
- Strict acceptance of changes without automatic recognition of existing errors.

The current configuration is set directly in the code and arguments CLI.

| Parameter | Current behaviour |
|---|---|
| Planner | `pi` |
| Developer | `pi` |
| Reviewer | `claude` |
| Models | Selected by established CLI providers |
| Checks | repeatable `--check` |
| Corrections | General budget 2 |
| Call timeout | 15 minutes |
| Timeout of inaction | 2 minutes |
| Time-out of active instrument | 10 minutes |
| Grace period | 3 seconds |
| Warehouse | `.diffmill/state.db`, SQLite schema v3 |
| Engine contract | `ContractVersion = 1` |

### Original requirements

Local materials:

- `docs/mvp.md` — boundary of M4.
- `docs/contracts.md` — Requirements for models, trust and errors.
- `docs/architecture.md` — Architectural division of responsibility.
- `docs/diffmill.mvp.yaml` — baseline MVP-scheme.
- `docs/diffmill.example.yaml` — Prospective format after MVP, non-binding M4 contract.
- `docs/ralphex-lessons.md` — RL-014: Priority, maintaining the configuration and no hidden model replacement.

These materials and this plan are local. Implementation, assembly and testing should not depend on the presence of root `docs/`.

### Existing integration points

- `internal/cli/options.go`: `ParseOptions` It immediately sets the default providers, so it is now impossible to distinguish explicit CLI override from default.
- `internal/cli/cli.go`: `runParsed` transmits `domain.DefaultPolicy()` and can overwrite `deps.Checks` with arguments CLI.
- `internal/cli/resume.go`: Fingerprint is calculated only by `options.Checks`.
- `cmd/diffmill/providers.go`: `productionRuntimeDependencies` Collects dependencies, loads configuration for `resume` and creates `engine.RunConfig`.
- `assembleProviderDependencies` Creates one executor per provider. This is not enough for different Planner and Developer models on the same provider.
- `internal/domain/policy.go`: The existing `domain.WithMaxFixes` supports a clearly defined zero budget.
- `internal/adapters/process/watchdog.go`: `TimeoutPolicy` It already allows you to set independent timeouts.
- `internal/engine/checkpoint.go`: `RunConfig` It saves providers, budget, fingerprint and number of checks, but not models, timeouts and identities YAML.
- `internal/engine/feature.go`: `prepare` Reloads the configuration when restoring and checks for startup compatibility.
- `internal/adapters/storage/schema.go`: Current migration adds `check_count` to older schemes.
- `internal/adapters/storage/sqlite.go` `runs.go`: Reading old schemas and checking the contract version require separate accounting when adding M4.
- `internal/cli/report.go`: Diagnostic messages pass through `safeReason`; new errors cannot simply be transmitted by random string.
- `internal/adapters/git/workspace.go`: `Workspace.Root` Determine the root of a controlled Git repository.

### Architectural constraints

- Engine does not read YAML, user files, environment variables or provider-specific settings.
- Download, merge, and configuration check occur before workflow starts.
- Composition root transmits the Engine already allowed parameters and ready-made dependencies.
- Adapters are responsible for the model selection format and specific protocol CLI.
- SQLite Responsible for maintaining an effective configuration, but not a source of trust in the project.
- The project configuration cannot independently confirm its credibility.
- The M4 does not change the acceptance criteria, snapshots model, fix order or restore warranties of the M3.

## Scope

### 1. Configuration sources

Introduce deterministic priority from lower to higher:

1. Built-in Diffmill values for providers, budget and timeout.
2. Global user configuration.
3. Trusted project `diffmill.yaml`.
4. Clear arguments for the current run.

There are no built-in models by default.

The global configuration is located in:

```text
<os.UserConfigDir()>/diffmill/config.yaml
```

On macOS, the standard path is defined by `os.UserConfigDir()` and usually corresponds to:

```text
~/Library/Application Support/diffmill/config.yaml
```

Linux uses a standard custom configuration directory with account XDG.

Project configuration:

```text
<git-root>/diffmill.yaml
```

Starting from a nested directory uses the same project file.

Maintain no global or project file if other sources allow full configuration permission.

An existing but inaccessible or corrupted file is not considered missing.

### 2. Global configuration

Global YAML includes personalized role and model settings:

```yaml
version: 1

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

Model identifiers in examples (exemplary, not embedded values and no guarantee of their availability).

Allow partial customization of roles. Absent parameters are resolved from other sources.

The global configuration does not contain:

- Checkup commands.
- Project workflow.
- Records of confidence.
- Secrets and methods of authorization.
- Arbitrary parameters of process run.

Absence of a global file does not automatically create it during normal startup.

### 3. Project MVP diagram

Support only `version: 1` and one workflow `feature`.

```yaml
version: 1

agents:
  planner:
    engine: pi

  developer:
    engine: pi

  reviewer:
    engine: claude

workflows:
  feature:
    steps:
      - agent: planner
      - agent: developer
      - run: [go, test, ./...]
      - agent: reviewer

    max_fixes: 2
    step_timeout: 15m
```

Each role can be additionally assigned `model`.

Permitted structure `steps`:

```text
planner
developer
zero or more checks
reviewer
```

Rules:

- Each mandatory role occurs exactly once.
- Role location fixed.
- Checks are only allowed between Developer and Reviewer.
- `run` It is a non-empty array of argv strings.
- The executable file name cannot be empty.
- Arguments are transmitted directly to the process without shell interpretation.
- Absence of checks with preservation of semantics is allowed `unverified`.
- `max_fixes` — non-negative whole; zero forbids correction.
- In the absence of `max_fixes`, 2 is used.
- `step_timeout` — positive duration in Go format `time.ParseDuration`.
- In the absence of `step_timeout`, 15 minutes are used.
- `step_timeout` Applies to a separate call of an agent or verification command through an existing `CallTimeout`.
- The other limitations of watchdog retain the existing values.

Do not accept the `docs/diffmill.example.yaml` Extended Scheme as an M4 Contract.

### 4. Priority of models and providers

Existing flags:

```text
--planner
--developer
--reviewer
```

New flags:

```text
--planner-model
--developer-model
--reviewer-model
```

Example:

```bash
diffmill run feature "Add authorization checks" \
  --developer codex \
  --developer-model gpt-5.2 \
  --reviewer-model claude-opus-4-6
```

Rules of authorization:

- Roles are allowed independently.
- A higher level model replaces a lower level model.
- Re-indicating the same provider without a model maintains a compatible lower level model.
- Changing provider resets the previous provider model.
- When changing the provider, you can not automatically transfer the old model identifier to a new one CLI.
- A model without an explicitly designated provider refers to a provider authorized for a role at that level.
- Once authorized, each role must have a supported provider and a non-empty model.
- Repeating the same CLI flag is a mistake.
- One-time redefinitions do not change YAML.
- In the absence of a model, the run is blocked until the first agent call.

### 5. Checks

Consistent Behavior: CLI Supplements Design Verifications.

```yaml
steps:
  - agent: planner
  - agent: developer
  - run: [go, vet, ./...]
  - run: [go, test, ./...]
  - agent: reviewer
```

```bash
diffmill run feature "Task" \
  --check 'go test -race ./...'
```

Final order:

```text
1. go vet ./...
2. go test ./...
3. go test -race ./...
```

Do not perform automatic deduplication, sorting or replacement of the project list.

After correction, checks start again with the first command of the final list.

Save the existing `engine.ChecksFingerprint` mechanism for a full, efficient list.

### 6. Initialization of the project

Add:

```bash
diffmill init
```

Command:

- Finds the root of Git Repository.
- He only creates `<git-root>/diffmill.yaml`.
- Never overwrite an existing file.
- Do not follow a symbolic link instead of the target file.
- Does not create an empty or partially recorded config with a normally processed recording error.
- Does not create runtime storage, run or story.
- Not calling providers.
- It does not automatically establish trust.
- Does not change Git index, `.gitignore` and other user files.
- It does not require pre-configured models.

The created template contains current roles, a fixed sequence of steps, `max_fixes: 2`, `step_timeout: 15m`, comments with examples of model configuration and checks.

Do not add an active `go test ./...` command to every project: Diffmill should not assume the target application language.

After creation, explain:

- Where the file is located.
- How to set up models and checks.
- YAML is a regular project file.
- That prior to run, a working copy must be brought to the state permitted by the existing M3 policy.
- The first use will require proof of trust.

### 7. Confidence in project configuration

Trust is linked to:

```text
canonical repository root + SHA-256(raw diffmill.yaml bytes)
```

Store records outside the target repository in a private user directory:

```text
<os.UserConfigDir()>/diffmill/trust/
```

Use a separate entry on the canonical root of the project with a secure derivative file name.

Trust is established only after explicit interactive consent of the user.

Before confirming, show:

- The Canonical Way of the Project and the Configuration Path.
- SHA-256 current file.
- Roles, providers and customized models.
- Corrections budget and timeout.
- Complete list of project commands in a unique, securely screened view.
- Warning that authorized commands are executed with current user rights.

The full list of commands is allowed to be displayed in an interactive trust dialogue, but not recorded in history, public reports or routine diagnostics.

Example of interaction:

```text
Project configuration is not trusted.

Project: /path/to/project
Config:  /path/to/project/diffmill.yaml
SHA-256: ...

Project checks:
  ["go", "test", "./..."]

These commands will run with your user permissions.

Trust this configuration? [y/N]
```

Rules:

- An empty answer means a refusal.
- EOF, Cancellation and error of reading do not establish trust.
- Non-interactive input is not considered consent.
- Re-start with the same root and hash does not require confirmation.
- Any change to YAML bytes, including comments, requires new consent.
- Another working copy does not inherit trust just because the contents match.
- With a new confirmation, the trusted version for this root is replaced.
- A damaged or unsafe trust record does not grant permission.
- The lack of a design YAML does not require trust.
- CLI Overrides do not allow you to bypass untrusted project YAML.
- Configuration is disassembled from the same bytes for which the hash was calculated.
- Before using after interactive waiting, you need to make sure that the file has not changed.

### 8. Non-interactive use

For Pi, Orca, CI and other non-interactive runs:

- The already trusted configuration is applied automatically.
- A new or modified configuration results in immediate failure.
- Diffmill doesn't hang around waiting for a response.
- Diffmill doesn't accept redirected `yes` as trust-building.
- Do not enter `--yes`, `--trust-all` or automatic trust over a variable environment.

Diagnostics should explain the cause and sequence of actions.

Example:

```text
state: failed
reason: project configuration is not trusted

Review diffmill.yaml and run the command in an interactive terminal.
Confirm the configuration when prompted, then retry your command.
```

Do not print verbatim original problem or potentially sensitive arguments to form a repeat command.

Similarly, for missing models, specify a specific role and available corrections.

### 9. Selection of models in adapters

Use the established parameters CLI:

| Provider | Transmission method |
|---|---|
| Pi | `--model <provider/model>` |
| Claude Code | `--model <model>` |
| Codex CLI | `exec --model <model>` |
| Oh My Pi | `--model=<provider/model>` |
| OpenCode | `run --model <provider/model>` |

Formats confirmed by local certificate of established CLI. Before implementation, specify the specifics of the exact selection and available methods for verifying the actually selected model for each protocol.

For Pi and OMP, use qualified identifiers instead of implicit fuzzy matching. For OpenCode, observe the format of the established CLI. For Codex and Claude, transfer an explicit identifier without adding fallback parameters.

Not use:

- Automatically select another model in case of an error.
- Re-start without a given model.
- Automatic replacement of the provider.
- Replacing the model with Diffmill’s built-in preferences.
- Transferring a user argument as an arbitrary command line fragment.

If a particular CLI provides reliable data about the model actually selected, check it against the confirmed semantics of its protocol. Do not consider the presence of `--model` as evidence of actual choice in the presence of a known mechanism for automatic substitution.

Unknown model and authorization errors should stop as technical errors without re-selecting the model.

Do not enter mandatory network requests to model directories and do not read the credential storage providers.

### 10. History and reconstruction

The new M4 run continues:

- Effective providers of three roles.
- Effective models of three roles.
- Budget of corrections.
- Call timeout.
- Availability and SHA-256 design YAML.
- Fingerprint effective checks.
- Number of design and additional CLI checks or equivalent data to unambiguously restore their composition.
- Version of the M4 Configuration Contract.

Do not persist:

- Full contents YAML.
- Check Commands in Open Runtime Metadata.
- Secrets and values of environment variables.
- Authorization data.
- Contents of the User Trust Storage.

For `resume`:

1. Download the saved configuration.
2. Check for a full-fledged M4 contract.
3. Check the preserved identity of the project YAML.
4. Check the current trust in the same version of the file.
5. Restore Project Verifications from Trusted Unmodified YAML.
6. Add retransmitted original CLI checks.
7. Compare the full list of fingerprints.
8. Use fixed providers, models, budget and timeout.
9. Perform existing M3 recovery safety checks.
10. Continue only the permitted stage.

Changing global settings after run does not replace saved models.

Modifying, deleting or appearing a design configuration relative to the original run blocks continuation regardless of new trust.

If you lose trust in the unchanged file, it is allowed to re-interactively confirm the saved hash.

Do not add overrides models and providers to `resume`.

Agreed compatibility policy:

- `status` `logs` for M3 runs remain available.
- `resume` M3 runs without fixed models prohibited.
- Running M3 doesn't get made-up models when migrating.
- Failure contains an explanation and a proposal to start a new run.
- M3 history is not deleted or rewritten for compatibility reasons.

## Out of Scope

- Arbitrary workflow and DAG.
- User prompt templates.
- `goto`, `on_reject`, arbitrary cycles and additional roles.
- Parallel execution of agents.
- Automatic determination of check commands.
- Built-in catalog of all existing models.
- Manage API Keys, OAuth, Login and Credential Storage.
- User paths to arbitrary executable files of providers.
- Cost settings, tokens, reasoning effort and overall time budget.
- Changing the Isolation Mechanisms of Providers.
- Automatic Recovery with Changed Configuration.
- Automatic migration of unfinished M3 runs to M4.
- Evidence-based comparison with baseline and resolution of existing check errors - M5.
- Publication, releases and automatic Git operations.

## Implementation Steps

### Task 1: Strict model of global and project configuration

**Files:**
- Modify: `go.mod`
- Modify: `go.sum`
- Create: `internal/config/types.go`
- Create: `internal/config/yaml.go`
- Create: `internal/config/validate.go`
- Create: `internal/config/yaml_test.go`
- Create: `internal/config/validate_test.go`

- [x] Add supported Go dependency for YAML with strict decoding and document structure check.
- [x] Create a separate `internal/config` package without depending on `internal/cli`, composition root or specific adapters.
- [x] Describe the types of global and project documents, roles, steps and parameters `feature`.
- [x] Maintain the distinction between a missing value, an explicitly given zero and an incorrect value.
- [x] Limit the size of the readable configuration and reject exceeding the limit instead of partial reading.
- [x] Accept exactly one YAML document version 1.
- [x] Reject unknown and recurring keys, additional documents, aliases, anchors, merge keys, arbitrary tags and ambiguous value types.
- [x] Check the structure before converting to executable parameters, avoiding implicit conversion of numbers and boolean into string argv.
- [x] Implement a strict separate global configuration scheme without workflow, checks and secrets.
- [x] Implement a strict design scheme with three mandatory roles and the only `feature`.
- [x] Check the fixed order of steps and mutually exclusive fields `agent` and `run`.
- [x] Verify argv without converting to the command line, preserving boundaries and permissible empty arguments.
- [x] Check the budget of corrections, including clear zero, and positive `step_timeout`.
- [x] Prohibit credentials, API keys, auth, environment, arbitrary CLI options and other fields not included in the extension scheme.
- [x] Do not add interpolation of environment variables or template YAML.
- [x] Form diagnostic errors with safe indication of document type, location and known field without inferring arbitrary values YAML.
- [x] Cover correct documents, lack of optional options, repeat keys, unknown fields, structural irregularities, incorrect types and unsupported future scheme features.
- [x] Check the `go test ./internal/config` and `make check`.

### Task 2: Deterministic resolution of settings and run arguments

**Files:**
- Modify: `internal/cli/options.go`
- Modify: `internal/cli/options_test.go`
- Create: `internal/config/resolve.go`
- Create: `internal/config/resolve_test.go`
- Modify: `internal/domain/policy.go` – only if you want to reuse existing constants without duplication.

- [x] Describe the effective configuration of three roles, budget, timeout and orderly checks.
- [x] Identify a single source of identifiers for the five supported providers while maintaining compatibility between existing `cli.Provider` and registry.
- [x] Add to `cli.Options` an explicit representation of the transmitted providers and models, distinguishing the absence of override from the default value.
- [x] Add the parsing `--planner-model`, `--developer-model`, `--reviewer-model`.
- [x] Reject missing, empty, repetitive and incorrect new flag values.
- [x] Save a parsing of existing `--planner`, `--developer`, `--reviewer`, `--check`, `status`, `logs` and `resume`.
- [x] Implement the pure resolution function of embedded parameters, global YAML, project YAML and CLI.
- [x] When changing the provider, reset an incompatible lower-level model.
- [x] When re-selecting the same provider, keep a compatible model unless a new one is specified.
- [x] Check the mandatory nature of all three models after full resolution, rather than reading a separate layer.
- [x] Check model identifiers for inadmissible control symbols, ambiguous arguments and format limitations of the provider.
- [x] Collect design and CLI checks in the specified order without sorting and deduplication.
- [x] Do not change the `--check` semantics and existing command line parser CLI.
- [x] Use existing budget and `CallTimeout` values as defaults without creating competing values.
- [x] Add table tests of the global → project → CLI priority matrix separately for each role.
- [x] Cover a change of provider without a new model, the same provider with different models, partial configurations, absence of YAML, zero budget and final check procedure.
- [x] Preserve the performance of an existing production track to a high-mode nuclear connection in Task 7.
- [x] Check the `go test ./internal/config ./internal/cli` and `make check`.

### Task 3: Safe configuration loading and the init command

**Files:**
- Create: `internal/config/files.go`
- Create: `internal/config/files_test.go`
- Create: `internal/config/init.go`
- Create: `internal/config/init_test.go`
- Modify: `internal/cli/options.go`
- Modify: `internal/cli/options_test.go`
- Modify: `internal/cli/cli.go`
- Modify: `internal/cli/cli_test.go`
- Modify: `cmd/diffmill/main.go`
- Modify: `cmd/diffmill/main_test.go`
- Create: `cmd/diffmill/init_test.go`

- [x] Implement computation of user paths through `os.UserConfigDir()` with root injection in tests.
- [x] Use `git.Workspace.Root` from production composition to search for design YAML, including run from nested directory.
- [x] Canonize the root of the project in accordance with the existing runtime storage.
- [x] Distinguish file absence, access denial, read error, symbolic link, directory and other unsupported type.
- [x] Read a limited snapshot of file bytes and calculate SHA-256 of the same bytes that are transmitted to the decoder.
- [x] Do not use YAML paths to search for other configurations.
- [x] Implement the MVP template directly in the delivered code without runtime dependency `docs/`.
- [x] Add `diffmill init` with a separate route that does not create dependency workflow and SQLite storage.
- [x] Create a target file with no overwriting guarantee, including a competitive attempt to create.
- [x] Ensure proper cleaning of your own temporary data in case of recording error without deleting someone else’s file.
- [x] Do not modify existing common files, symlinks, directories and Git index.
- [x] Not to establish trust in time `init`.
- [x] Output secure instructions for setting up models, checks, trust and preparing a working copy.
- [x] Check that the generated template passes its own strict decoder.
- [x] Add `init` Repeat Tests, Subdirectory Run, No Git Repository, Links Instead of File, Failed File and Competitive Creation.
- [x] Check the absence of `.diffmill/`, process providers and other side effects `init`.
- [x] Check the `go test ./internal/config ./internal/cli ./cmd/diffmill` and `make check`.

### Task 4: Trust store and interactive confirmation

**Files:**
- Modify: `go.mod`
- Modify: `go.sum`
- Create: `internal/config/trust.go`
- Create: `internal/config/trust_test.go`
- Create: `internal/cli/trust.go`
- Create: `internal/cli/trust_test.go`
- Create: `cmd/diffmill/config.go`
- Create: `cmd/diffmill/config_test.go`
- Modify: `cmd/diffmill/main.go`
- Modify: `internal/cli/report.go`
- Modify: `internal/cli/report_test.go`

- [x] Implement a private trust repository outside the work tree with a separate entry for the canonical root of the project.
- [x] Get a secure record name from root identity without using the project path as an arbitrary relative path.
- [x] Store a version of the write format, root identity and SHA-256 specific file without content YAML.
- [x] Create private directories and records with limited rights, check file types and reject insecure links.
- [x] Update the record atomically after confirmation without damaging the previous entry in case of error.
- [x] Do not consider the absence, damage, non-match or unsafe recording rights to be a valid trust.
- [x] Add a validation of this input terminal and interactive dialogue channel using a suitable supported Go library if necessary.
- [x] Transmit input, output and the possibility of interactive confirmation through explicit dependencies available to tests.
- [x] Do not use the Global `os.Stdin` inside a pure solver or engine.
- [x] Implement an interactive dialogue with the path, hash, roles, models, limits and properly screened argv of project audits.
- [x] Apply secure shielding of control characters and exclude implicit execution or interpretation of the contents of displayed lines.
- [x] Accept only explicit consent; empty response, EOF, cancellation, channel error and negative response do not create trust.
- [x] Ensure that you can cancel the input wait without continuing to start after the context is canceled.
- [x] Before maintaining trust and using the configuration, re-check the file identity after waiting for a response.
- [x] Add a non-interactive failure with instructions to view YAML, confirm it in the interactive terminal and rerun.
- [x] Do not circumvent trust via CLI flag, environment variable or redirected stdin.
- [x] Run new error categories through secure CLI diagnostics without displaying arbitrary file content.
- [x] Cover first confirmation, reuse, change of one byte, other root, file replacement during dialogue, record corruption, failure and absence TTY.
- [x] Prepare an independent production download and confirmation component for subsequent connection to `run`, and `resume`.
- [x] Check the `go test ./internal/config ./internal/cli ./cmd/diffmill` and `make check`.

### Task 5: Explicit transfer of models to all five adapters

**Files:**
- Modify: `internal/adapters/pi/adapter.go`
- Modify: `internal/adapters/pi/adapter_test.go`
- Modify: `internal/adapters/pi/stream.go`
- Modify: `internal/adapters/pi/stream_test.go`
- Modify: `internal/adapters/claude/adapter.go`
- Modify: `internal/adapters/claude/adapter_test.go`
- Modify: `internal/adapters/claude/stream.go`
- Modify: `internal/adapters/claude/stream_test.go`
- Modify: `internal/adapters/codex/adapter.go`
- Modify: `internal/adapters/codex/adapter_test.go`
- Modify: `internal/adapters/codex/stream.go`
- Modify: `internal/adapters/codex/stream_test.go`
- Modify: `internal/adapters/omp/adapter.go`
- Modify: `internal/adapters/omp/adapter_test.go`
- Modify: `internal/adapters/omp/stream.go`
- Modify: `internal/adapters/omp/stream_test.go`
- Modify: `internal/adapters/opencode/adapter.go`
- Modify: `internal/adapters/opencode/adapter_test.go`
- Modify: `internal/adapters/opencode/stream.go`
- Modify: `internal/adapters/opencode/stream_test.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/feature.go`
- Modify: `internal/cli/report.go`
- Modify: `internal/cli/report_test.go`

- [x] Verify local `--help` five CLI, existing adapter calls and available model selection machine events without performing paid requests.
- [x] For each adapter, determine the exact mode of model transmission and verifiable signs of unknown model, authorization error and actual substitution.
- [x] Add an explicit model configuration to the adapter instance by means of a typed constructor or configuration parameter.
- [x] Keep existing builders and callers compliant until new composition root is connected; do not introduce hidden fallback into a new path.
- [x] Transmit the selected model with a separate argv argument or a regular `--model=<value>` without shell.
- [x] Transfer the model in all Plan, Implement, Fix and Review calls.
- [x] For Pi and OMP, eliminate ambiguous abbreviated identifiers and verify the exact resolution of the model by means of the available protocol.
- [x] For Claude, do not use `--fallback-model`; keep current tool limitations, safe mode, disable persistence and existing stream-json.
- [x] For Codex, save `exec --json`, sandbox and send prompt via stdin.
- [x] For OpenCode, save the `plan`/`build` selection and current machine format.
- [x] Do not weaken the current tool limitations, session independence, final response protocols and stderr processing rules.
- [x] Where the protocol communicates the identity of the actually selected model, verify the confirmed mismatch and complete the call with a technical error.
- [x] Do not declare aliases or opaque identifiers equivalent to each other without confirmed semantics CLI.
- [x] If CLI allows for hidden substitution and the selected mode does not allow for accurate selection, explicitly reject the unsupported choice method instead of a guarantee statement.
- [x] Add secure, neutral model and authorization error categories to the existing Engine error handling path CLI.
- [x] Recognise errors from reliable structured data of the provider; leave undetected errors technical without output raw stderr.
- [x] Do not repeat the call with another model, other provider or without a model.
- [x] Update existing synthetic subprocess tests to verify accurate argv, immutability of tool mode and error handling.
- [x] Cover unknown model, authorization failure, exit 0 error and confirmed model mismatch where protocol allows.
- [x] Check the `go test ./internal/adapters/... ./internal/engine ./internal/cli` and `make check`.

### Task 6: Versioned storage of the effective M4 configuration

**Files:**
- Modify: `internal/engine/checkpoint.go`
- Modify: `internal/engine/checkpoint_test.go`
- Modify: `internal/engine/persistence.go`
- Modify: `internal/engine/persistence_test.go`
- Modify: `internal/adapters/storage/schema.go`
- Modify: `internal/adapters/storage/sqlite.go`
- Modify: `internal/adapters/storage/sqlite_test.go`
- Modify: `internal/adapters/storage/runs.go`
- Modify: `internal/adapters/storage/runs_test.go`
- Modify: `internal/adapters/storage/logs_test.go`
- Modify: `internal/adapters/storage/retention_test.go`
- Modify: `cmd/diffmill/history_test.go`

- [x] Expand the `engine.RunConfig` with effective models, timeouts, project YAML identity, checklists and configuration versions.
- [x] Enter a separate version of the M4 startup configuration without mixing it with SQLite and an existing checkpoint contract without needing to.
- [x] Identify an unambiguous representation of a missing project file as opposed to an empty or unreliable hash.
- [x] Add a full M4 configuration constructor or validator based on the existing `NewRunConfig`, while maintaining compatibility between internal test and historical contracts.
- [x] Save `ChecksFingerprint` as a canonical fingerprint of the complete ordered checklist.
- [x] Check the consistency of the number of project, additional and all checks.
- [x] Delete saving the original YAML, argv, auth, environment and arbitrary parameters of adapters.
- [x] Upgrade the SQLite scheme version from 3 to 4.
- [x] Add the necessary fields to a fresh scheme and implement consistent transactional migration of older supported versions.
- [x] Separate the migration of `check_count` for circuits up to v3 and the addition of fields M4, eliminating repeated `ALTER TABLE` existing column.
- [x] Do not fill historical lines with fictional models or hashes.
- [x] Update `CreateRun` and `LoadRun` to Write and Read M4.
- [x] Save the ability to read historical runs for `status` and `logs`, including opening old supported circuits in read-only mode without migration.
- [x] Consider the absence of new columns when reading old diagrams and not mix it with the absence of `check_count` in v2.
- [x] Reject damaged or unknown new configuration versions without tacitly switching to the old format.
- [x] Check for new base creation, v2 and v3 migration, re-opening, full configuration round-trip, historic runs and failure in incompatible scheme.
- [x] Check the safety of historical checkpoints, events, artifacts, private diagnostics and retention after migration.
- [x] Check the `go test ./internal/engine ./internal/adapters/storage ./cmd/diffmill` and `make check`.

### Task 7: End-to-end configuration connection to run and resume

**Files:**
- Modify: `cmd/diffmill/main.go`
- Modify: `cmd/diffmill/config.go`
- Modify: `cmd/diffmill/providers.go`
- Modify: `cmd/diffmill/storage.go`
- Modify: `cmd/diffmill/main_test.go`
- Modify: `cmd/diffmill/config_test.go`
- Modify: `cmd/diffmill/providers_test.go`
- Modify: `cmd/diffmill/production_test.go`
- Modify: `cmd/diffmill/feature_test.go`
- Modify: `cmd/diffmill/recovery_test.go`
- Modify: `cmd/diffmill/resume_test.go`
- Modify: `cmd/diffmill/workflow_resume_test.go`
- Modify: `internal/cli/cli.go`
- Modify: `internal/cli/cli_test.go`
- Modify: `internal/cli/resume.go`
- Modify: `internal/cli/resume_test.go`
- Modify: `internal/cli/report.go`
- Modify: `internal/cli/report_test.go`
- Modify: `internal/engine/ports.go`
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/resume.go`
- Modify: `internal/engine/resume_test.go`
- Modify: `internal/engine/persistence.go`
- Modify: `internal/engine/persistence_test.go`

- [x] Connect configuration download after CLI syntax check and before ISP runs, checks, and new workflow record creation.
- [x] Maintain independence `help`, `version`, `doctor`, `init`, `status` and `logs` from the validity of the project YAML, Trust, availability of models and authorization.
- [x] For `run`, allow global YAML, design YAML and CLI into a single efficient configuration.
- [x] Test trust before applying project commands and executor configuration.
- [x] In the absence of a model, specify the role, the path of adjustment and the corresponding `--<role>-model`.
- [x] Execute `selectedProviderPaths` only for the actual providers selected, without requiring installation of others.
- [x] Modify `providerSpec.new` and all five registrations to transmit an explicit model.
- [x] Create independently configured instances for roles without reusing a single executor based on the provider’s ID alone.
- [x] Save the ability to search a common executable file for the same providers.
- [x] Create `process.Runner` based on `process.DefaultTimeoutPolicy()` with only `CallTimeout` replaced `step_timeout`.
- [x] Transfer the agreed runner to agents and `process.NewChecker`.
- [x] Transmit a complete effective checklist through dependencies without re-substituting raw `options.Checks` to `runParsed`.
- [x] Use `domain.WithMaxFixes` for an efficient budget, including zero, instead of the unconditional `domain.DefaultPolicy()` in production run.
- [x] Create a full `engine.RunConfig` from the same values as Engine and adapters.
- [x] Eliminate the possibility of creating a production-run M4 through a backup configuration with fake role names in `internal/engine/persistence.go`.
- [x] Save the existing test dependency injection path without having to access custom YAML files.
- [x] For `resume`, first download the saved configuration and reject historical M3 runs without fixed models before creating executors.
- [x] For `resume`, verify the presence and exact hash of a project file prior to requesting trust or applying changes.
- [x] Don't offer to trust a modified YAML for the sake of continuing an old run.
- [x] If you match a file and lose trust, allow re-confirmation according to the rules of Task 4.
- [x] Restore design checks from unmodified trusted YAML, and additional checks from retransmitted ones `--check`.
- [x] Check the number and fingerprint of the full effective list in CLI and the existing Engine check.
- [x] Eliminate the unconditional replacement of `deps.Checks` to `options.Checks` on the route `resume`.
- [x] Use saved models, providers, timeouts and budgets regardless of subsequent changes to the global configuration.
- [x] Verify the configuration loaded into the Engine with the recovery configuration already allowed, eliminating the parameter discrepancy between composition root and repeat `LoadRun`.
- [x] Save checks branch, HEAD, index, baseline, snapshot, checkpoints, lock and `--continue-partial`.
- [x] Preserve the existing procedure for freeing up resources in case of refusals and cancellations.
- [x] Return understandable safe reasons for failures for an untrusted YAML, changed configuration, missing model and old M3 run.
- [x] Adapt existing production fixtures and subprocess helpers to explicit test models and isolated user directories.
- [x] Do not weaken existing M1-M3 checks to pass updated tests.
- [x] Check the `go test ./internal/cli ./internal/engine ./cmd/diffmill` and `make check`.

### Task 8: End-to-end configuration, trust and recovery regressions

**Files:**
- Create: `cmd/diffmill/config_integration_test.go`
- Create: `cmd/diffmill/trust_integration_test.go`
- Create: `cmd/diffmill/config_resume_test.go`
- Modify: `cmd/diffmill/production_test.go`
- Modify: `cmd/diffmill/workflow_resume_test.go`
- Modify: `cmd/diffmill/history_test.go`
- Modify: `internal/cli/report_test.go`
- Modify: `internal/adapters/storage/runs_test.go`

- [x] Use existing temporary Git repositories, production composition root and local subprocess shells without real model requests.
- [x] Isolate user configuration and trust from the developer’s real settings, given platform differences in resolution `os.UserConfigDir()`.
- [x] Check the full `init` path → setup → confirmation → successful run → restart without question.
- [x] Check the run without a project file if all models are in a global configuration or CLI.
- [x] Check the final argv for different Planner and Developer models of the same provider.
- [x] Check the global → trusted project → CLI matrix on a real dependency build.
- [x] Check the absence of automatic model transfer when changing provider.
- [x] Verify that you can’t run in the absence of at least one role model, including no calls from other agents.
- [x] Verify that an untrusted YAML does not run any agent or project command.
- [x] Check for lack of trust in negative response, EOF, redirected stdin and cancellation.
- [x] Check for re-confirmation after file change, including changing only comments.
- [x] Check for no trust transfer between two different roots with the same YAML.
- [x] Check for a non-interactive error containing the instruction to establish trust and rerun.
- [x] Check the impossibility of bypassing trust with fully specified CLI overrides.
- [x] Check the actual order of YAML checks and additional CLI checks, stop on the first error and repeat from the first command after fixing.
- [x] Check `max_fixes: 0`, non-standard positive budget and total budget exhaustion for mixed causes of fixes.
- [x] Verify application of short `step_timeout` to agent and separate validation through controlled local processes.
- [x] Check to save `unverified` and exit 3 without checks.
- [x] Check the stop without fallback with an unknown model, authorization error and unavailability of the selected CLI.
- [x] Check recovery after confirmed phase with previous model under changed global configuration.
- [x] Check for `resume` failure after modification, deletion or appearance of design YAML.
- [x] Check recovery with YAML checks without retransmitting design commands and needing to repeat only the original CLI checks.
- [x] Check for failure if you change the order, no or add CLI checks.
- [x] Check to save `--continue-partial` and fix budget with M4 configuration.
- [x] Check availability of the `status` and `logs` M3 and explicit ban of the `resume` M3.
- [x] Check the absence of YAML content, sensitive arguments, auth and raw streams in secure reports and public history.
- [x] Verify that argument syntactic errors remain CLI usage errors, and configuration and trust errors end in controlled failure before workflow.
- [x] Perform `go test -count=1 ./...` and `make check`.

### Task 9: Documentation and user contract M4

**Files:**
- Modify: `README.md`
- Modify: `internal/cli/cli.go`
- Modify: `internal/cli/cli_test.go`
- Modify: `cmd/diffmill/main_test.go`

- [x] Update README to the actual state of M4 and keep the description of the M1-M3 warranties.
- [x] Add a quick start to a new project through `diffmill init`.
- [x] Provide examples of global and project YAML.
- [x] Describe the macOS and Linux user paths and search for a project file through the Git root.
- [x] Describe the priority of configuration and rules for changing the provider.
- [x] Examples of different models of the same CLI program for different roles.
- [x] Describe the supported identifier formats of the five providers and their actual availability verification limits.
- [x] Explain that authorization remains the responsibility of the CLI and secrets cannot be placed in the YAML.
- [x] Describe the strict order of `steps`, the limitations of MVP, `max_fixes`, `step_timeout` and the lack of automatic check detection.
- [x] Show the combination of YAML checks and repeatable `--check`.
- [x] Describe interactive trust, exact byte hash, file change and trust scope.
- [x] Add an error correction script for Pi, Orca and CI: check the file, run a command in the interactive terminal, confirm configuration and repeat the original start.
- [x] Describe the mechanism for deleting a user's trust record for a project, including how to determine the appropriate record.
- [x] Explain that trust in YAML is not a sandbox or protection against arbitrary code of selected programs.
- [x] Update the description of `resume`, including retransmitting only additional CLI checks, fixing models and banning a modified design file.
- [x] Add the transition section from M3: mandatory models for new runs, preserving history and not being able to continue an old run without models.
- [x] Update the built-in `Help` for `init`, all three role providers, model flags, repeatable checks and up-to-date `resume`.
- [x] Check the consistency of README, CLI help and supported parser.
- [x] Remove outdated claims that the YAML and model configuration remain future functionality.
- [x] Maintain the distinction between M4 and M5 without a statement of evidence-free regression.
- [x] Perform `make check-docs`, `make check` and `make build`.

## Validation

### Automatic checks

Use existing Go Toolchain and Makefile.

Major commands:

```bash
go test ./internal/config
go test ./internal/cli
go test ./internal/engine
go test ./internal/adapters/...
go test ./cmd/diffmill
```

Final audit:

```bash
make check-docs
make check
go test -count=1 ./...
make build
```

`make check` include:

- Check the absence of root `docs/` in Git.
- Checking the `cmd` formatting and `internal`.
- `go vet ./...`.
- `go test ./...`.

For competitive trust, initialization and recovery scenarios, additionally use the existing Go race detector on a supported platform:

```bash
go test -race ./internal/config ./internal/cli ./cmd/diffmill
```

Automatic checks should not be required:

- User API keys.
- Network appeals to models.
- Installation of all five real providers.
- The current user configuration.
- Access to local materials `docs/`.

### Matrix of mandatory regressions

| ID | Script | Expected output |
|---|---|---|
| M4-01 | First `init` | Created a valid MVP YAML |
| M4-02 | Repeated `init` | Failure, original bytes saved |
| M4-03 | `init` subdirectory | File created at the root of Git |
| M4-04 | Unknown or repeated YAML key | Refusal to execute |
| M4-05 | Expanded workflow after MVP | Failure |
| M4-06 | Secret fields YAML | Failure without derivation of values |
| M4-07 | Global → project → CLI | Maximum priority value selected |
| M4-08 | Changing the provider without a model | Failure without transferring the old model |
| M4-09 | Different Models of a Single Provider | Each role receives its own identifier |
| M4-10 | There's no one model | No agent is launched |
| M4-11 | First interactive download | Requesting trust with commands and hash |
| M4-12 | Repeat the trusted YAML | No repeat question |
| M4-13 | Modification of comment | New confirmation required |
| M4-14 | Another directory with the same YAML | Trust is not inherited |
| M4-15 | No TTY and no trust | Refusal of instructions, without waiting |
| M4-16 | User's refusal or EOF | No trust and no execution |
| M4-17 | YAML and CLI checks | First YAML, then CLI |
| M4-18 | `max_fixes: 0` | No attempt at correction |
| M4-19 | Set-up timeout | Limited separate call |
| M4-20 | Unknown Model or Auth Error | Technical error without fallback |
| M4-21 | Changing the global YAML before `resume` | Saved models used |
| M4-22 | Modification of the YAML design before `resume` | Rejection regardless of new trust |
| M4-23 | Amendment of additional checks | Failure to fingerprint |
| M4-24 | `status` `logs` M3 | History is available |
| M4-25 | `resume` M3 | Explicit denial with an explanation |
| M4-26 | No YAML, all models are listed through CLI | Run authorized |
| M4-27 | No checks | `unverified`, exit 3 |
| M4-28 | Disabled YAML at `status` | History remains accessible |
| M4-29 | Interruption of the corrigendum and `--continue-partial` | Model and budget retained |
| M4-30 | Audit of public diagnostics | No YAML, secrets and raw argv |

### Manual check

Use a separate temporary Git repository and an isolated user configuration.

**Initialization**

```bash
diffmill init
diffmill init
```

Make sure the second call fails and doesn’t change the file you created.

**Interactive trust**

Prepare a correct YAML and working copy that meets the requirements of M3. Start a command with locally controlled executors.

Verify:

- Entering a dialogue before the first call of an agent.
- Visibility of selected roles, models and commands.
- Default waiver.
- Retention of consent after explicit confirmation.
- No repeat question before changing the file.

**Non-interactive run**

Change configuration and repeat call without terminal input:

```bash
diffmill run feature "Check configuration" </dev/null
```

Make sure to immediately refuse with instructions to confirm the configuration interactively and repeat the command.

**Compatibility of providers**

Check the local reference of available CLI and the actual format of transmitted model parameters. Synthetic verification of argv and events is not considered proof of availability of the real model or valid authorization.

Real-world paid model calls are not a prerequisite for automatic M4 checks.

## Acceptance Criteria

- `diffmill init` Creates a strict MVP template without overwriting existing files.
- Global and design configurations undergo rigorous independent validation.
- Global Priority → Trusted Project → CLI is deterministic and covered with regressions RL-014.
- Each new run role receives an explicitly specified compatible model.
- All five supported adapters transmit the model in a standard way without automatic fallback from Diffmill.
- An untrusted YAML does not trigger agents or project commands.
- Interactive consent only applies to a specific root and hash file.
- Non-interactive failure contains clear instructions for fixing and restarting.
- Design checks are performed before additional CLI checks.
- `max_fixes` And `step_timeout` actually manages the execution of workflow.
- M4 history retains an efficient configuration without the original YAML, secrets and open argv checks.
- `resume` Uses fixed models and rejects incompatible configuration changes.
- M3 history remains available; older runs without models don't continue.
- M1-M3 warranties remain, including snapshots, strict acceptance, process control and safe recovery.
- README CLI help corresponds to the behavior implemented.
- `make check-docs`, `make check` `make build` is not locally dependent `docs/`.

## Execution Notes

- Task 1 implemented: added a strict `internal/config` package based on `gopkg.in/yaml.v3` with size restriction, strict global/project scheme, feature workflow structure check and secure diagnostic errors.
- Checked out: `go test ./internal/config` and `make check` pass through.
- Task 2 implemented: added a clean solver effective configuration with priority defaults → global → project → CLI, explicit model/provider overrides and maintaining the order of checks.
- Verified: `go test ./internal/config ./internal/cli` and `make check` pass; the first run of `make check` exceeded 120 seconds without error, the repeat with a timeout of 300 seconds ended successfully.
- Task 3 implemented: added secure configuration snapshots from SHA-256, canonical paths and built-in MVP template; `diffmill init` finds Git-root, creates `diffmill.yaml` without overwriting, does not start workflow or SQLite and gives instructions.
- Verified: `go test ./internal/config ./internal/cli ./cmd/diffmill` and `make check` pass; tests cover repeated and competitive `init`, nested directory, no Git, symlink and no runtime storage.
- Task 4 is implemented: private trust storage with canonical root hashing, atomic records and security verification, interactive TTY-confirmation with file rechecking, secure diagnostics and production components of download / confirmation.
- Checked out: `go test ./internal/config ./internal/cli ./cmd/diffmill` and `make check` pass through.
- Task 5 implemented: five adapters received typed constructors with an explicit model, standard model arguments for Plan/Implement/Fix/Review, strict qualified Pi/OMP identifiers, verification of reported model identity and neutral errors of unknown model / authorization / mismatches. Existing builders saved for compatibility to Task 7; new path doesn't add fallback.
- Verified: local reference `pi`, `claude`, `codex exec`, `omp`, `opencode run` feeless request; `go test ./internal/adapters/... ./internal/engine ./internal/cli` and `make check` pass.
- Task 6 implemented: `RunConfig` received a versioned full M4 configuration with models, timeout, YAML identity and separate check counters; SQLite upgraded to schema v4 with v2/v3 transaction migrations and read-only compatibility of historical records without fake values.
- Checked out: `go test ./internal/engine ./internal/adapters/storage ./cmd/diffmill` and `make check` pass through.
- Task 7 is implemented: production composition now allows global/project/CLI- configuration prior to provider and storage, validates trust, transmits explicit models and effective verifications, applies timeout/max_fixes, and restores M4 configuration over stored identity YAML.
- Updated production fixtures: test models and custom directories are isolated; older M3 fixtures are still only used to check compatibility and reject resume.
- Checked out: `go test ./internal/cli ./internal/engine ./cmd/diffmill` and `make check` pass through.
- Task 8 implemented: added end-to-end regressions for isolated global/project/trust scripts, init and restart, order checks, missing models, secure non-interactive failure and recovery with saved configuration. Tests use temporary Git repositories, production composition root and local subprocess doubles without model requests.
- Checked out: `go test -count=1 ./...` and `make check` pass through.
- Task 9 implemented: README upgraded to M4 with quick start, strict global/project YAML examples, resolution priority, five-provider models, trust/non-interactive/resume contract and M5 border; built-in CLI help and its tests reflect init, independent provider/model flags and repeatable checks.
- Checked out: `go test ./internal/cli ./cmd/diffmill`, `make check-docs`, `make check` and `make build` pass. The first start of the composition-root tests reached a timeout of 120 seconds without error; the repeat with a timeout of 300 seconds ended successfully.
