<!-- ralphex-base: 55a8d8fedc700257b58e64b26864db028db561d8 -->

# M3 – Run Storage, Reliability and Safe Recovery for Diffmill

<!-- plan-slug: m3-persistent-runs-and-safe-workflow-recovery -->

## Goal

Make each Diffmill run stored, observed and restored after a process interruption without losing work performed, repeating confirmed operations, and automatically rolling back changes.

The user should be able to:

- Obtain a unique run ID.
- View the run status and execution history.
- Examine the secure logs of individual attempts.
- Continue the interrupted workflow from the last confirmed stage.
- Explicitly allow the agent to complete a partially executed implementation or correction.
- Securely run Diffmill from any repository directory.

M3 transfers the existing workflow M2 from a fully operational state to a sustainable local execution with SQLite, artifacts and checkpoints.

## contextuality

### Current implementation of M2

The project is written in Go 1.26 and uses Clean Lite + Hexagonal Architecture.

Principal components:

| Component | Responsibility |
|---|---|
| `cmd/diffmill/main.go` | Execution Context, Signals, Run CLI |
| `cmd/diffmill/providers.go` | Creating adapters for five providers and process runner |
| `internal/cli/cli.go` | Command routing and return codes |
| `internal/cli/options.go` | Selection of providers and review `--check` |
| `internal/cli/report.go` | Secure user report |
| `internal/domain/` | Conditions, correction policy and acceptance rules |
| `internal/engine/feature.go` | Consistent execution of workflow |
| `internal/engine/ports.go` | Ports of executors and working space |
| `internal/engine/types.go` | Typed queries and results |
| `internal/adapters/git/` | Baseline, snapshots, full diff and Git state check |
| `internal/adapters/process/` | Starting processes, timeouts and stopping process tree |
| `internal/adapters/prompts/` | Common role-playing prompts of the five providers |

Current workflow:

```text
prepare
  → plan
  → implement
  → capture snapshot
  → checks
  → review
  → fix if necessary
  → capture snapshot
  → checks
  → review
  → final acceptance
```

`runState` Stores baseline, plan, expected results, number of fixes, current snapshot, changed paths and history exclusively in memory.

The Git Adapter is already creating immutable trees through a time index `git write-tree`. However, keeping a tree ID is not enough for long-term recovery: unattainable Git objects can be removed by the garbage collector.

`Workspace.Baseline` Requires a clean working copy, so it cannot be re-called to restore the startup with changes already made. For `resume`, you need to use the stored baseline, `Workspace.Verify`, `Workspace.Snapshot` and `Workspace.Diff`.

Now the successful verification is tied to a specific snapshot. After the correction, the checks begin again. The default total correction budget is two and should not be reset during recovery.

### Roadmap requirements

M3 described in local documents:

- `docs/mvp.md`
- `docs/architecture.md`
- `docs/contracts.md`
- `docs/ralphex-lessons.md`

Basic operational lessons:

- **RL-011:** Keep partial work, separate attempts, do not repeat confirmed operations or roll back a working copy automatically.
- **RL-013:** clean diagnostics prior to serialization, limit storage space and life, protect files and directories.

The root `docs/` remains local and should not become a build, test or runtime dependency.

### Decisions taken

1. The data is stored in `.diffmill/` at the root of the current working copy.
2. For custom repositories, Diffmill automatically adds a local Git exception without changing the tracked one `.gitignore`.
3. Confirmed steps are automatically skipped when restored if the state is current.
4. Incomplete `implement` or `fix` requires explicit user permission, regardless of the presence of visible changes.
5. After permission, the agent receives the original task, plan, current diff and instruction to complete the unfinished step.
6. Continuation of unfinished correction does not consume the supplementary budget `fix`.
7. In `resume`, the user retransmits all original `--check`. SQLite commands are never used as an executable argv source.
8. Existing five providers and their protocols are maintained. Workflow Recovery Does Not Restore External Agent Sessions.

## Volume of work

### CLI

Preserve an existing run:

```bash
diffmill run feature "Add report export" \
  --planner pi \
  --developer codex \
  --reviewer claude \
  --check "go test ./..." \
  --check "go vet ./..."
```

Add commands:

```bash
diffmill status
diffmill status <run-id>

diffmill logs <run-id>
diffmill logs <run-id> --attempt 2

diffmill resume <run-id>
diffmill resume <run-id> --check "go test ./..."
diffmill resume <run-id> --continue-partial --check "go test ./..."
```

`status` without an identifier displays the latest runs of the current working copy, including active run.

`status <run-id>` Detailed status of selected run.

`logs` Reduces a safe history of events, not raw flows of external processes.

`resume` Continue with the existing run ID.

`--continue-partial` is an explicit permission to complete the unfinished writing phase. Flag does not allow bypassing baseline verification, configuration, budget or storage integrity.

### Local storage

Catalogue structure:

```text
.diffmill/
  state.db
  workspace.lock
  runs/
    <run-id>/
      plan.json
      attempts/
        0001/
          snapshot.json
          changes.patch
          events.jsonl
        0002/
          snapshot.json
          changes.patch
          events.jsonl
```

SQLite — Source of Truth About Workflow.

File artifacts contain data needed for recovery, snapshots of attempts and a limited diagnostic history. Repeated calls within a single attempt differ by execution identifiers and do not overwrite previous results.

Rights:

- Catalogues — `0700`.
- Files — `0600`.
- SQLite temporary files and service files are protected on a par with the main data.

For SQLite, use a Go 1.26 compatible version of `modernc.org/sqlite` that does not require CGO and an external executable file SQLite.

### Recovery semantics

| Stopping point | Conduct `resume` |
|---|---|
| Planning incomplete | Repeat planning with an unchanged baseline |
| Plan confirmed | Move to implementation without re-planning |
| Implementation initiated but not confirmed | Demand `--continue-partial` |
| Realization and snapshot confirmed | Go to the first unconfirmed check |
| Part of the checks confirmed | Continue with the next check of the same snapshot |
| The check ended with a non-zero code | Continue to correct or reject the budget |
| Review inconclusive | Repeat only the review with the current snapshot |
| Confirmed `request-changes` | Go to the correction without re-review |
| Correction initiated but not confirmed | Require `--continue-partial`, save the correction number |
| Confirmed `approve` | Perform the final relevance check and acceptance |
| `accepted`, `unverified`, `rejected` | Do not repeat workflow |
| Changed HEAD, branch, index or configuration | Denial of reinstatement |
| Unexpected Changes After Confirmed Stage | Refuse to restore without automatically accepting changes |
| Mandatory data damaged | Denial of recovery with safe diagnostics |

A technical error or interruption alone does not prove the possibility of recovery. The decision is made according to the last saved control point, type of unfinished stage and actual state of the working copy.

### Storage of sensitive data

Divide:

- Run metadata and safe events.
- Private data required for recovery: task, plan, planning results, context of file correction and modification.

Do not save raw stdout/stderr providers, protocol JSONL threads, environment variables, credentials and session identifiers.

Diagnostics to be cleaned and restricted before recording. Private data recovery is not output via `status` and `logs`.

Task, plan and source code changes potentially contain confidential information. M3 provides local access delimitation and data minimization, but does not promise encryption or protection from processes with the same user rights.

### Storage policy

Default: 7 days for completed runs.

Automatic cleanup is performed when a new run is opened under exclusive locking.

Active, interrupted and potentially recoverable runs are not automatically deleted.

## Outside M3 volume

- YAML-Configuration and selection of M4 models.
- Automatic fallback of providers.
- Parallel Role Performance.
- Background processes, daemon, server and remote storage.
- Web UI and TUI.
- Recovery of Native Agent Sessions.
- Automatic rollback, reset, clean or stash.
- Automatic Commitment and Posting Changes.
- Complete isolation of untrusted code.
- Encryption of local storage.
- Support for Windows.
- Evidence-based analysis of the absence of M5 regressions.

## Implementation steps

### Task 1: Persisted run and checkpoint contracts

**Files:**
- Change: `internal/engine/ports.go`
- Change: `internal/engine/types.go`
- Create: `internal/engine/checkpoint.go`
- Create: `internal/engine/checkpoint_test.go`
- Create: `internal/domain/recovery.go`
- Create: `internal/domain/recovery_test.go`

- [x] Identify typed identifiers for run, logical attempt, stage and individual executor call.
- [x] Separate the logical attempt number (`implement` – 1, first `fix` – 2) and the existing correction number (`fix` – 1). Don't change semantics `DeveloperRequest.Attempt`.
- [x] Determine the startup configuration that is saved: source task, provider identifiers by role, fix budget, contract version and fingerprint of ordered checks.
- [x] Calculate the fingerprint of checks by unambiguous representation of disassembled argv arrays while preserving the boundaries of arguments, commands and their order. Do not use the combination of arguments through a gap.
- [x] Identify a checkpoint with the original baseline, plan, `PlannedOutput`, previous and current snapshots, attempt number, budget used, validated audit results, verdict, correction context, and next acceptable action.
- [x] Distinguish between a call started, confirmed result, technical error, interruption and final workflow result.
- [x] Identify Engine consumer ports to create start-ups, record stage start and result, load checkpoints, save artifacts, and read history.
- [x] Do not include in the stored structures `io.Writer`, `context.Context`, adapter implementations and complete raw content `StageRecord`.
- [x] Implement clean rules of admissibility for recovery, including terminal outcomes, unfinished entry, lack of budget and conflicting checkpoints.
- [x] Cover the rules of transitions with tabular tests, including an incompatible version of the contract, command doubles, broken order and attempt to reset the budget.

### Task 2: `.diffmill/` secure directory and exclusive lock

**Files:**
- Change: `internal/adapters/git/workspace.go`
- Change: `internal/adapters/git/workspace_test.go`
- Create: `internal/adapters/git/exclude.go`
- Create: `internal/adapters/git/exclude_test.go`
- Create: `internal/adapters/storage/layout.go`
- Create: `internal/adapters/storage/layout_test.go`
- Create: `internal/adapters/storage/lock.go`
- Create: `internal/adapters/storage/lock_test.go`

- [x] Provide the dependency build adapter with a way to obtain the canonical root of the working copy without requiring a pure Git state by reusing an existing one `repositoryRoot`.
- [x] Determine the `.diffmill/` path solely relative to the root of the working copy, including running from a nested directory and a separate Git worktree.
- [x] Reject the Git tracked `.diffmill/` directory, conflicting common file, symbolic link, insecure owner and unknown content that cannot be safely mistaken for Diffmill storage.
- [x] Before creating service data, check if `/.diffmill/` is excluded by Git rules.
- [x] If necessary, define a local exception file through `git rev-parse --git-path info/exclude`, safely and idempotently add the root rule, save existing rules, and do not change the tracked rule `.gitignore`.
- [x] Consider general Git exceptions to associated worktree, avoid losing parallel exception file changes and check the actual rule after writing.
- [x] If the user repository rules do not allow you to reliably exclude the directory, complete the run before calling agents.
- [x] Create private directories and files with verification of rights, owner and path components; do not follow symbolic references when creating and reading service files.
- [x] Implement a non-blocking `workspace.lock` exclusive system lock for Darwin and Linux with an open descriptor on the entire `run` or `resume`.
- [x] Provide automatic release of the lock when the process is completed, do not use the existence of a lock file or PID as the only proof of activity.
- [x] Do not transfer the lock descriptor to child processes.
- [x] Verify by two independent processes mutual exclusion, release after emergency termination, independence of different worktree and the ability to determine the activity of the run without capturing its lock for a long time.

### Task 3: SQLite storage for runs, attempts and stages

**Files:**
- Change: `go.mod`
- Create: `go.sum`
- Create: `internal/adapters/storage/sqlite.go`
- Create: `internal/adapters/storage/schema.go`
- Create: `internal/adapters/storage/runs.go`
- Create: `internal/adapters/storage/stages.go`
- Create: `internal/adapters/storage/sqlite_test.go`
- Create: `internal/adapters/storage/runs_test.go`

- [x] Connect the compatible version of `modernc.org/sqlite` and fix dependencies Go-module.
- [x] Create a versioned SQLite scheme with tables of runs, logical attempts, individual executions of stages, checkpoints and references to artifacts.
- [x] Record primary and external keys, order of events within the run and limitations that exclude ambiguous confirmed results of one execution.
- [x] Generate unpredictable Run IDs with the standard library; validate them prior to use in SQL and file paths.
- [x] Implement transactional startup creation with the original configuration and baseline.
- [x] Implement a recording of the beginning of the stage before calling an external executor and a separate atomic fixation of the confirmed result together with the next control point.
- [x] Store interrupted and repeated calls separately, do not overwrite the history of previous performance.
- [x] Ensure secure competitive reading of `status` and `logs` on active run, limited waiting for SQLite, and the necessary resilience of confirmed transactions to crash completion.
- [x] Do not hold an SQLite transaction for the duration of the agent’s operation or verification.
- [x] Implement opening an existing storage to read without creating a new startup, directory, or implicit schema update.
- [x] It is safe to reject a newer incompatible circuit, damaged base, incorrect fields, and missing binding links.
- [x] Ensure connection closure, base rights verification and SQLite service files used.
- [x] Check for database reopening, interrupted transaction, sequence of steps, competitive reading and inability to obtain a partially confirmed checkpoint.

### Task 4: Durable snapshots of attempts and private artifacts

**Files:**
- Change: `internal/engine/ports.go`
- Change: `internal/engine/checkpoint.go`
- Change: `internal/adapters/git/snapshot.go`
- Change: `internal/adapters/git/snapshot_test.go`
- Create: `internal/adapters/git/recovery.go`
- Create: `internal/adapters/git/recovery_test.go`
- Create: `internal/adapters/storage/artifacts.go`
- Create: `internal/adapters/storage/artifacts_test.go`

- [x] Identify a separate recovery contract for long-lasting snapshots without forcing existing lightweight `Workspace` test implementations to support unrelated file operations.
- [x] Save the plan and results of planning in a private run artifact after their successful validation.
- [x] For each confirmed writing attempt to save the tree ID, original baseline, previous snapshot, altered paths and full reproducible Git patch.
- [x] Form a patch from the recorded tree relative to the original baseline, without repeating independent reading of the working copy.
- [x] Ensure the contents of new files, deletions, renaming as deletions and additions, file modes and special characters are saved in paths.
- [x] Maintain a valid ban on binary changes in accepted workflow.
- [x] Implement the recovery of a missing Git tree from a stored patch through a separate time index without changing the working copy and the present index.
- [x] After recovery, compare the identifier of the resulting tree with the stored one. In case of non-conformity, prohibit further implementation.
- [x] Do not depend solely on the existence of unattainable objects in the Git object database.
- [x] Record artifacts through a private temporary file, synchronization and atomic renaming, then confirm the reference and checksum in SQLite.
- [x] Separate unfinished artifacts from confirmed results; prohibit the use of missing, corrupted or altered files.
- [x] For partial sequels, save individual immutable versions of the input snapshot and result without erasing information about the previous call.
- [x] Check recovery after deleting unattainable Git objects in the temporary repository, patch damage, cancellation of operation and failure between file write and confirmation SQLite.

### Task 5: Secure Diagnostics, Logs and Cleanup of Old Data

**Files:**
- Create: `internal/adapters/storage/diagnostics.go`
- Create: `internal/adapters/storage/diagnostics_test.go`
- Create: `internal/adapters/storage/logs.go`
- Create: `internal/adapters/storage/logs_test.go`
- Create: `internal/adapters/storage/retention.go`
- Create: `internal/adapters/storage/retention_test.go`
- Change: `internal/adapters/storage/runs.go`
- Change: `internal/adapters/storage/stages.go`

- [x] Enter a limited set of structured events: start and end of the stage, try and call number, check number, completion code, verdict, safe error category, time and snapshot ID.
- [x] Separate logs by Run ID and Logical Attempts, keeping order and individual executions of steps within the attempt.
- [x] Attach the event to a stored step record so that an JSONL recording failure does not create false confirmation of the operation or duplicate the result when restoring it.
- [x] Exclude from logs and user history raw validation arguments, prompt texts, task, plan, diff, findings, environment variables, and raw agent protocol events.
- [x] For stored diagnostic tests, use volume limitation, correct UTF-8 truncation and best-effort purification of sensitive values prior to serialization.
- [x] Process common tokens, authorization headers, key-value pairs, JSON and shielded values; do not consider cleanup as a substitute for data minimization.
- [x] Limit the size of stored diagnostic messages and logs in a single attempt; explicitly denote truncation.
- [x] Keep the necessary context of a failed audit separate from the public journal, with reference to the verification number instead of trusting the stored argv.
- [x] Implement a seven-day cleanup of completed runs under the locking of a working copy.
- [x] Do not delete active, potentially recoverable, unknown and other people's data; do not follow symbolic links.
- [x] Make the cleanup repeatable after a failure between deleting files and updating SQLite.
- [x] Check the limits of the shelf life with managed time, file rights, safety of active attempts, protection against substitution of paths and lack of test secrets in diagnostic data.

### Task 6: Save Workflow at Engine Step Boundaries

**Files:**
- Change: `internal/engine/feature.go`
- Change: `internal/engine/ports.go`
- Change: `internal/engine/types.go`
- Change: `internal/engine/checkpoint.go`
- Change: `internal/engine/feature_test.go`
- Change: `internal/engine/boundaries_test.go`
- Create: `internal/engine/persistence.go`
- Create: `internal/engine/persistence_test.go`

- [x] Connect state saving via Engine ports with explicit dependency implementation and preservation of existing testing method through fake ports.
- [x] Save sequential orchestration without creating a universal workflow framework, event bus or generic repository.
- [x] Separate the preparation of a new run and the execution of the steps so that the same algorithm can continue to work from a confirmed checkpoint.
- [x] After a successful clean state check, keep the baseline and configuration unchanged until the first planner call.
- [x] Before each call, Planner, Developer, Checker and Reviewer securely record the start of the corresponding execution.
- [x] Do not start the external stage if fixing it did not succeed.
- [x] Confirm the plan only after checking the stability of the working copy, validating `PlannedOutput`, verifying Git statuses and preserving mandatory artifacts.
- [x] Prohibit the use of `.diffmill/` and its contents as a planned result, regardless of `tracked` or `local`.
- [x] Confirm `implement` and `fix` only after successful call, Git state check, snapshot fixation, diff calculation, and artifact preservation.
- [x] Consider the interval between recording and confirming a snapshot as potentially partial work, even if the agent has returned a successful response.
- [x] Save every validation after checking the relevance of the snapshot, including command index, completion code and safe context.
- [x] Save `checks: skipped` as a separate validated result without turning it into a validated result.
- [x] Confirm the review only after the successful completion of the process, checking the relevance of the snapshot and strict validation of the verdict.
- [x] Atomically fix the next action decision and actual cost of the correction budget, excluding double write-offs in case of failure.
- [x] Confirm the final result only after the existing final examination of the snapshot, domain acceptance and verification of mandatory results.
- [x] In the event of a cancellation or technical error, maintain an accessible checkpoint through a separate limited termination context without resuming external operations.
- [x] If you make a mandatory write error, stop workflow without issuing false `accepted` and without rolling back files.
- [x] Maintain existing M2 safeguards: overall budget, progress verification, cancellation priority, sequence of checks, context limitation of fixes and no automatic retry.
- [x] Check for storage failures before and after each external call, at the time of snapshot fixation and before final acceptance.

### Task 7: Production runs with a run ID and persistent storage

**Files:**
- Change: `cmd/diffmill/main.go`
- Change: `cmd/diffmill/providers.go`
- Change: `cmd/diffmill/providers_test.go`
- Change: `cmd/diffmill/production_test.go`
- Create: `cmd/diffmill/storage.go`
- Create: `cmd/diffmill/storage_test.go`
- Change: `internal/cli/cli.go`
- Change: `internal/cli/report.go`
- Change: `internal/cli/cli_test.go`
- Change: `internal/cli/report_test.go`

- [x] Expand the dependency composition for production commands with a clear life cycle of storage, locking and their release before leaving `runContext`.
- [x] Save the direct implementation of `cli.Run` for existing tests and update the caller sides of modified factories without a global state.
- [x] Save CLI parsing and validation until runtime resources are created or providers are launched.
- [x] For a new run, identify the root, prepare an exception, get locked, open SQLite and perform a secure cleanup of old data before calling executors.
- [x] Transfer Engine to selected providers, fingerprint checks, budget and specific storage port implementations.
- [x] Make saving mandatory for production `run feature`; in case of unavailable storage, do not silently proceed to execution only in memory.
- [x] Output Run ID immediately after recording, prior to lengthy agent calls, and include it in the final report.
- [x] Save early `checks: skipped` warning, valid completion codes and secure display of technical errors.
- [x] Maintain correct interruption on SIGINT and SIGTERM on target platforms while maintaining existing process stop warranties.
- [x] Make sure that `help`, `version`, `doctor` and syntactically incorrect commands don’t create `.diffmill/` or open SQLite.
- [x] Check production run in the temporary Git repository, including nested directory, no pre-`.gitignore`, re-start after completion and active lock conflict.

### Task 8: `status` and `logs` commands

**Files:**
- Change: `internal/cli/cli.go`
- Change: `internal/cli/options.go`
- Change: `internal/cli/options_test.go`
- Change: `internal/cli/cli_test.go`
- Create: `internal/cli/status.go`
- Create: `internal/cli/status_test.go`
- Create: `internal/cli/logs.go`
- Create: `internal/cli/logs_test.go`
- Change: `cmd/diffmill/storage.go`
- Create: `cmd/diffmill/history_test.go`
- Change: `internal/adapters/storage/runs.go`
- Change: `internal/adapters/storage/logs.go`

- [x] Add separate `status [run-id]` and `logs <run-id> [--attempt N]` routing to validate arguments before accessing storage.
- [x] For `status` without an ID, output up to the last 20 runs in reverse chronological order with Run ID, state, time, stage and attempt number.
- [x] For a detailed `status`, show the initial audit, role providers, number of checks, budget used, stage history, last confirmed snapshot and available recovery action.
- [x] Distinguish between an actually active run and the remaining `running` record after a crash, based on lock state and active run identity.
- [x] For the incomplete writing stage, show the need for explicit continuation without passing off a partial work as confirmed.
- [x] Output `logs` in chronological order with separation of logical attempts and repeated calls.
- [x] Implement the `--attempt N` filter with positive unit numbering.
- [x] Use safe event categories, do not display private artifacts, arbitrary SQLite messages, raw commands or agent responses.
- [x] Ensure that history is read during active run and in the absence of established providers, without creating executors and verifying their availability.
- [x] For an empty history, provide a comprehensible result without creating a repository; unknown Run ID, missing attempt and data corruption to handle as a safe error.
- [x] Return `0` on successful reading regardless of historical run outcome, `1` on read error and `2` on syntax error.
- [x] Cover active execution, interrupted process, missing catalogue, filtering attempts and lack of sensitive data in output.

### Task 9: Continuation of confirmed workflow through `resume`

**Files:**
- Change: `internal/engine/feature.go`
- Change: `internal/engine/checkpoint.go`
- Change: `internal/engine/persistence.go`
- Create: `internal/engine/resume.go`
- Create: `internal/engine/resume_test.go`
- Change: `internal/cli/cli.go`
- Change: `internal/cli/options.go`
- Change: `internal/cli/options_test.go`
- Create: `internal/cli/resume.go`
- Create: `internal/cli/resume_test.go`
- Change: `cmd/diffmill/storage.go`
- Change: `cmd/diffmill/providers.go`
- Create: `cmd/diffmill/resume_test.go`

- [x] Add the `resume <run-id> [--check ...]` command with reuse of existing shell-free argumentation verification.
- [x] Receive an exclusive lock prior to loading the checkpoint for continuation, excluding parallel `run` or `resume`.
- [x] Download the source IDs of providers and check them against a known registry without executing saved paths or arbitrary commands.
- [x] Prohibit the replacement of providers, tasks, budget and other parameters of the original workflow `resume`.
- [x] Compare the print of retransmitted `--check` with the fingerprint of the original sequence, including order, number and exact boundaries of arguments.
- [x] In the absence of initial checks, allow `resume <run-id>` without `--check` and prohibit adding new checks.
- [x] Execute only argv re-provided by the user; restore `CheckResult.Argv` and `CheckFailure.Argv` to a confirmed index from this list.
- [x] Prior to the call of executors, validate the compatibility of the scheme and contract, ownership of the working copy, mandatory artifacts, the status of the plan, limits and consistency of the sequence of stages.
- [x] Check the original HEAD, branch, real index and no unfinished Git operations through the saved baseline and `Workspace.Verify` without calling again `Workspace.Baseline`.
- [x] Verify the actual snapshot with the last confirmed state and refuse if there is an unexpected divergence outside the incomplete writing stage.
- [x] Recover essential missing Git trees only through verified artifacts and time index.
- [x] Continue from the first unconfirmed stage, saving Run ID, plan, planning results, history, attempt number and used budget.
- [x] Do not repeat confirmed planning, implementation, checks, revisions or corrections.
- [x] For a confirmed failed check, restore the transition to a correction; for `request-changes`, the initial findings; for `approve`, the final test without a new review.
- [x] For an unfinished non-writing call, create a new execution record without destroying the previous call.
- [x] Do not continue with fully completed runs and states that do not have a secure control point.
- [x] If an incomplete `implement` or `fix` is detected, then complete the command with a safe failure indicating the need for explicit continuation.
- [x] Check recovery after each confirmed stage, the exact number of fake port calls, saving the budget, failure in case of a modified configuration and no execution of commands from stored data.

### Task 10: Explicit completion of a partially executed `implement`, or `fix`

**Files:**
- Change: `internal/engine/types.go`
- Change: `internal/engine/resume.go`
- Change: `internal/engine/resume_test.go`
- Change: `internal/engine/feature.go`
- Change: `internal/engine/persistence.go`
- Change: `internal/cli/options.go`
- Change: `internal/cli/options_test.go`
- Change: `internal/cli/resume.go`
- Change: `internal/cli/resume_test.go`
- Change: `internal/adapters/prompts/prompts.go`
- Change: `internal/adapters/prompts/implement.txt`
- Change: `internal/adapters/prompts/fix.txt`
- Change: `internal/adapters/prompts/plan.txt`
- Change: `internal/adapters/prompts/review.txt`
- Change: `internal/adapters/prompts/prompts_test.go`
- Change: `cmd/diffmill/resume_test.go`

- [x] Add the `resume <run-id> --continue-partial` flag, which is only allowed for incomplete writing.
- [x] Without a flag, show a potentially partial work warning, attempt number, stage type and secure continuation instruction without calling the Developer.
- [x] Require explicit permission even if the working copy matches the snapshot before calling the agent: absence of diff does not prove the absence of performed actions.
- [x] Do not allow the flag to bypass check of initial revision, branch, index, configuration, mandatory artifacts or violations at confirmed stages.
- [x] Once confirmed, record the current partial snapshot and calculate the full diff relative to the original baseline, saving the previous confirmed snapshot separately.
- [x] Before transferring control to the agent, re-check the relevance of the partial snapshot and the admissibility of its contents.
- [x] Expand `DeveloperRequest` with a clear sign of continuing without introducing a new provider phase: use existing `Implement` and `Fix`.
- [x] To continue with `implement`, transmit the original task, plan, planning results and current diff, including an explicitly marked absence of change.
- [x] To continue with `fix`, further restore the original cause of the correction, the fix number and the current context while maintaining uniqueness `FixContext`.
- [x] Adapt the prompt validation for a case where a partial record has returned a working copy to baseline and the current diff is empty, without weakening the requirements of the normal `fix`.
- [x] In the prompt explicitly require to study existing changes, not to repeat work already done, to complete an unfinished stage and not to change `.diffmill/`.
- [x] Prohibit the use of a service directory as a result of a task in general role instructions without claiming full isolation.
- [x] Use the new process of an existing provider without restoring its native session.
- [x] Create a separate call record within the previous logical attempt without re-increasing the patch counter.
- [x] Upon successful completion, continue the usual snapshot capture, compare progress with a previous confirmed attempt, first-command checks, review and final acceptance.
- [x] When interrupted again, maintain a new partial state and require explicit permission again without creating an automatic continuation cycle.
- [x] Check partial `implement` and `fix`, no visible changes, re-cancellation, budget retention, actual contents of the Prompt, and ban flag application to unexpected diff after confirmed stage.

### Task 11: End-to-end verification of disaster recovery and M2 compatibility

**Files:**
- Create: `cmd/diffmill/recovery_test.go`
- Change: `cmd/diffmill/resume_test.go`
- Change: `cmd/diffmill/production_test.go`
- Change: `cmd/diffmill/feature_test.go`
- Change: `internal/engine/boundaries_test.go`
- Change: `internal/adapters/storage/sqlite_test.go`
- Change: `internal/adapters/storage/lock_test.go`
- Change: `internal/adapters/storage/artifacts_test.go`

- [x] Use existing project approaches with temporary Git repositories, fake CLI, child processes and controlled stop points.
- [x] Verify the emergency termination of a separate process after recording has begun, after file creation, after artifact recording and after stage confirmation.
- [x] Verify reopening SQLite with a new process and continuing the same Run ID, rather than restoring it from its remaining memory state.
- [x] Make sure that after an emergency shutdown, the system lock is released and the outdated `running` is not considered proof of a live process.
- [x] Check at the same time `run`/`run`, `run`/`resume` and `resume`/`resume` available `status` and `logs`.
- [x] Confirm with real call counters that confirmed stages are not repeated and checks from the SQLite.
- [x] Check the scenario of several consecutive recoverys with a common budget: failure check, `fix`, interruption, continuation, rejection review, second fix and limit exhaustion without a third fix.
- [x] Check the safety of user files, original HEAD and this index in case of cancellation, storage error, damage to artifacts and denial of recovery.
- [x] Check for failure when you replace a branch, change HEAD, index, unexpected file changes, transfer data between working copies and incompatible configuration.
- [x] Check that `.diffmill/` does not appear in Git status, snapshots, diff, results list and review context, and an attempt to make the directory traceable is detected.
- [x] Check to maintain `unverified` mode without checks and previous completion codes for all terminal states.
- [x] Verify the compatibility of five providers through existing fake production scenarios, without paid calls and mandatory external agents.
- [x] Check for no secrets in `status`, `logs`, secure error messages, and diagnostic artifacts based on clearly separated private recovery data.

### Task 12: User documentation and M3 guarantee limits

**Files:**
- Change: `README.md`
- Change: `internal/cli/cli.go`
- Change: `internal/cli/cli_test.go`

- [x] Update current project capabilities from M2 to M3.
- [x] Add examples of running, getting Run ID, viewing history, filtering attempts and restoring with retransmission `--check`.
- [x] Describe the difference between normal `resume` and `resume --continue-partial`.
- [x] Give examples of recovery after partial `implement`, unfinished `fix` and interruption between checks.
- [x] Describe the `.diffmill/` structure, automatic Git exclusion, working copy lock, access rights and seven-day retention policy.
- [x] Warn that the task, plan and patch may contain private source or sensitive data, and cleaning the diagnostics is best-effort.
- [x] Explain the limitations of trust in a working copy and the lack of full protection against the same user’s processes.
- [x] Record that continuing an incomplete call does not guarantee the absence of external side effects and requires informed user permission.
- [x] Describe failures in case of block conflict, baseline change, mismatches, data corruption and unexpected diff.
- [x] Save the delineation of ready-made M3 and future M4–M5 capabilities, do not claim YAML, automatic fallback or evidence-based non-regression.
- [x] Synchronize the built-in help with actual command syntax and check it with existing CLI tests.

## Validation

### Automatic checks

After each task, perform applicable checks on affected packages:

```bash
go test ./internal/domain
go test ./internal/engine
go test ./internal/cli
go test ./internal/adapters/git
go test ./internal/adapters/storage
go test ./internal/adapters/prompts
go test ./cmd/diffmill
```

For a new `storage` package, the command is applied after it has been created.

Mandatory final audits of an existing project:

```bash
make check
make build
bin/diffmill --version
bin/diffmill --help
```

`make check` includes checking for the absence of traceable root `docs/`, formatting, `go vet ./...` and `go test ./...`.

In addition to the modified infrastructure:

```bash
go test -race ./internal/engine ./internal/adapters/storage ./cmd/diffmill
CGO_ENABLED=0 go build ./cmd/diffmill
```

Check build for target platforms without needing CGO:

```bash
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o /dev/null ./cmd/diffmill
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /dev/null ./cmd/diffmill
```

Automatic scripts should use temporary directories, isolated Git repositories, and swapped processes without networking, API keys, or paid calls.

### Matrix of Observable Behavior

| Script | Expected output |
|---|---|
| First run | Created Run ID, SQLite and private directory |
| Run from a nested directory | The root of the entire working copy is used |
| Repository without repository `.gitignore` | Service data excluded locally |
| Two simultaneous runs | The second is stopped before the agent is called |
| `status` during execution | The active stage and the attempt are visible |
| `logs` during execution | Events already available |
| Emergency completion | Confirmed data available to the new process |
| Interruption after plan | Planning doesn't repeat |
| Interruption after implementation | Implementation is not repeated |
| Interruption between checks | Confirmed checks are not repeated |
| Interruption during recording | Explicit authorization required |
| `--continue-partial` | Agent completes previous attempt with current diff |
| Repeated interruption `fix` | The budget is not rewritten |
| The changed order `--check` | Recovery prohibited |
| Substitute command in SQLite | Save command is not executed |
| Change in HEAD, branch or index | Recovery prohibited |
| Unexpected diff after confirmation | Recovery prohibited |
| Missing Git object | The tree is restored from the tested patch |
| Damaged patch or SQLite | Secure Failure Without Modifying Files |
| No checks | Approval remains `unverified` |
| Repeated `resume` completed run | There are no new calls for the executors |
| Expiry of storage period | Only valid completed data is deleted |
| Symbolic reference to the vault | No reading, writing or deleting outside |

### Manual check

In a separate temporary Git repository with local substituted executors:

1. Run feature workflow with multiple checks.
2. From the second terminal, check `status`, `logs` and parallel run failure.
3. Interrupt the process during file changes.
4. Make sure the changes are saved and regular `resume` doesn't run Developer.
5. Repeat `resume` with initial checks and `--continue-partial`.
6. Make sure the agent has received an existing diff and completed the same attempt.
7. Check the final result, the history of all calls and the absence of `.diffmill/` in user diff.
8. Repeat the crash-end scenario between confirmed checks and ensure that checks already performed do not repeat.

Successful compilation does not replace verification of recovery between independent processes, file security and lock behavior.

## Acceptance criteria

- Each production run receives a unique Run ID and is saved in the `.diffmill/`.
- Workflow state undergoes process completion and re-start CLI.
- SQLite Stores the original baseline, configuration, checkpoints, attempts and unambiguous step results.
- Attempt snapshots can be checked and restored regardless of the safety of unattainable Git objects.
- `status`, `logs` `resume` is operated from any directory of the current working copy.
- At the same time, a working copy is managed by no more than one Diffmill run.
- Confirmed operations will not be repeated during recovery.
- An incomplete recording requires an explicit `--continue-partial` and continues with a saved context agent.
- Continuation of partial work does not consume an additional correction budget.
- `resume` Executes only re-transmitted by the user and verified commands `--check`.
- Unexpected changes to workspace and incompatible data block continuation.
- Cancellation, process failure and storage error do not automatically roll back user files.
- Diagnostic data is limited, cleaned and divided by attempts; private data is protected by access rights.
- Automatic cleaning does not remove active and recoverable runs.
- Service data does not contaminate Git status, diff and task results.
- M2 warranties, five-provider compatibility and existing acceptance rules are maintained.
- Automatic project checks and end-to-end disaster recovery scenarios are being carried out.

## Final Test – M3 Completed (`bb819ab`)

All comments of the initial check below are closed. Order is selected by `event_order`; current snapshots, acceptance status and budget expenditure are confirmed; plan, patch and history are checked. When `fix` is interrupted again, the same attempt is used. Recovery after an crash allows for verified WAL/SHM. The SQLite v3 scheme stores the number of configured checks, reading v2 does not require migration.

`make check`, `make build`, `bin/diffmill --version`, `bin/diffmill --help`, `go test -race ./internal/engine ./internal/adapters/storage ./cmd/diffmill`, build without CGO for host, Darwin arm64 and Linux amd64. Temporary Git repository with local executor: SIGKILL during `implement`, availability of `status`/`logs`, failure to run concurrently, file safety, explicit continuation to `accepted` and failure to rerun `resume`. Through regressions — `cmd/diffmill/workflow_resume_test.go`. Real cloud providers were not called.

### Initial check prior to corrections

Interim tests via `go test -overlay` reproduced three acceptance criteria violations:

1. `internal/adapters/storage/stages.go:107` — when the same `started_at` confirmed `plan` and `implement` with ID `z-first` and `a-second` booted `implement` instead of `check`. There is order `event_order`.
2. `internal/engine/feature.go:523–536` — `implement` is stored with an empty `CurrentSnapshot.ID`: assignment occurs after confirmation. Check `fix` and Failure to Change External Files Before First Verification.
3. `internal/engine/feature.go:704` — After `accepted`, the last point remains `final-acceptance`, `Terminal()` returns false. Check the failure of `resume` replay and cleanup of completed runs.

Additional code: After `continuePartial` for `fix`, the original `ActionFix` (rows 57, 89) remains, and the recovery branch calls `fixAttempt` without a budget check and addresses `Checks[failure.CheckIndex]` without checking boundaries. You need a real `resume` end-to-end test after an interrupted fix.

## Execution Notes

- Task 1: The plan and performance marks are stored only locally. 12 unpublished M3 commits left only changes outside of `docs/`. The historical reports below about the `make check` lock-up relate to a pre-clearance state of history.
- Task 2: The canonical root of the working copy, `.diffmill/` secure layout preparation, secure local Git exclusion and non-blocking advisory blocking with independent process checks are added.
- Task 2 validation: `go test ./internal/adapters/git ./internal/adapters/storage`, `go test -race ./internal/engine ./internal/adapters/storage ./cmd/diffmill`, `make build`, `bin/diffmill --version` and `bin/diffmill --help` passed. `make check` It is based on the existing tracked `docs/plans/2026-12-30-m3-persistent-runs-and-safe-workflow-recovery.md`, which violates the repository guard prior to changes to Task 2; code checks and build successful.
- Task 3: Added the SQLite persistence adapter, versioned schema, durable run/attempt/stage/checkpoint/artifact records, safe IDs, atomic stage completion, read-only opening, integrity/permission checks, and concurrency coverage.
- Task 3 validation: package tests, race tests, CGO-free builds for Darwin and Linux, `make build`, version, and help passed. `make check` remains blocked only by the pre-existing tracked plan file detected by the repository docs guard; no Task 3 files caused that failure.
- Task 4: Added a separate durable snapshot/recovery port, private atomic plan and attempt artifacts with SQLite confirmation and checksums, reproducible tree-to-tree patches, temporary-index recovery with tree identity verification, immutable partial-attempt versions, and coverage for special paths, modes, corruption, pruning, and missing confirmations.
- Task 4 validation: relevant package tests, race tests, CGO-free Darwin/Linux builds, `make build`, version, and help passed. `make check` remains blocked only by the pre-existing tracked plan file reported by the repository docs guard; no Task 4 files caused that failure.
- Task 5: Added structured, stage-bound diagnostic events with private JSONL attempt logs, sanitized and bounded check diagnostics, private check-failure context, and idempotent seven-day cleanup of terminal runs with symlink and ownership protection. Also changed concurrent stage-history loading to a single join query to avoid connection-pool deadlock under race testing.
- Task 5 validation: `go test ./internal/adapters/storage` and `go test -race -v ./internal/adapters/storage` passed. The first race run exposed the pre-existing nested-query pool deadlock in `History`; the join-query fix removed it and the full race package passed.
- Task 6: Added explicit Engine persistence dependency wiring, durable stage-boundary begin/complete calls, checkpoint loading for continuation, immutable plan/snapshot artifact publication, and fake-port coverage while preserving the sequential M2 orchestration.
- Task 6 validation: `go test ./internal/engine`, `go test -race ./internal/engine`, all affected package tests, and `make build` passed. `make check` remains blocked only by the pre-existing tracked plan file rejected by the repository docs guard.
- Task 7: Added production runtime composition with repository-root storage preparation, exclusive workspace locking, SQLite lifecycle and retention cleanup, mandatory persistence, immediate and final Run ID reporting, provider/check configuration wiring, and SIGTERM handling while preserving direct `cli.Run` injection.
- Task 7 validation: affected package tests, race tests, `make build`, version, and help passed. `make check` remains blocked only by the tracked plan file detected by the repository docs guard; no Task 7 code caused that failure.
- Task 7 dependency discovery: production RunConfig fingerprinting requires each parsed check to carry its executable name; `internal/cli/options.go` and its expectation test were updated accordingly. Engine RunRequest/Result and Dependencies were extended minimally for the immediate Run ID callback, final report, and production RunConfig wiring.
- Task 7 production validation: temporary-repository coverage passed for nested launch, absent `.gitignore`, durable Run ID reporting, repeatable storage lifecycle, and active-lock rejection.
- Task 8: Added validated `status` and `logs` routing, read-only history composition without provider discovery, bounded run summaries, detailed checkpoint/status output, safe chronological event logs, and positive attempt filtering.
- Task 8 validation: affected package tests, race tests, CGO-free Darwin/Linux builds, `make build`, version, and help passed. `make check` remains blocked only by the pre-existing tracked plan file rejected by the repository docs guard; `git diff --check` passed and no Task 8 change introduced that file.
- Task 9: Added shell-free `resume` parsing and production composition, immutable run/provider/check validation, checkpoint-driven continuation that skips confirmed stages and checks, safe refusal of partial writing stages, recovery-artifact verification, and new invocation records for unfinished non-writing stages.
- Task 9 validation: affected package tests, race tests, CGO-free build, `make build`, version, help, and `git diff --check` passed. `make check` remains blocked only by the pre-existing tracked plan file reported by the repository docs guard.
- Task 10: Added explicit `--continue-partial` parsing and engine handling for interrupted implement/fix invocations, including immutable partial snapshot versions, same-attempt invocation records, preserved fix context and budget, prompt continuation instructions, and safe refusal/warnings without the flag.
- Task 10 validation: engine, CLI, prompts, and cmd/diffmill tests passed; the cmd/diffmill package required its existing slow production suite and completed in 120 seconds. Race tests, `make build`, CGO-free Darwin/Linux builds, version, help, and `git diff --check` passed. `make check` remains blocked only by the pre-existing tracked plan file rejected by the repository docs guard; no Task 10 code caused that failure.
- Task 11: Added independent-process crash recovery coverage for stage starts, user files, artifacts, and confirmed stages; verified SQLite reopening, stale lock release, interrupted run classification, recovery identity, check mismatch refusal, and production fake-provider compatibility. Hardened the resumed final/checkpoint paths so synthetic in-memory history cannot panic when continuing from a durable checkpoint.
- Task 11 validation: affected package tests and race tests passed, including the slow production suite; `make build`, version/help, CGO-free Darwin/Linux builds, and `git diff --check` passed. `make check` remains blocked only by the pre-existing tracked plan file rejected by the repository docs guard.
- Task 12: Updated the README for M3 persistent runs, safe history, checkpoint recovery, explicit partial continuation, local storage, retention, privacy, trust boundaries, side-effect limitations, refusal conditions, and M4–M5 boundaries. Corrected built-in CLI help to match the implemented `status`, `logs`, and `resume` syntax and added a help consistency test.
- Task 12 validation: `go test ./internal/cli` and documentation/source syntax checks passed; `git diff --check` passed after removing a documentation-only trailing whitespace issue.
