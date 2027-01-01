<!-- ralphex-base: 2c2cf34c55daccf8c6e8cb0296fdd7cd1b860d10 -->

# Diffmill M1.1 - Defect correction and engine readiness confirmation

<!-- plan-slug: harden-m1-workflow-and-regression-coverage -->

## Goal

Remediate defects detected after implementation of M1, align engine behavior with approved contracts and confirm the readiness of the first stage with behavioral regression tests.

Ensure that Diffmill accepts the verified and approved working copy status, correctly transmits diagnostics, manages the sequence of checks and does not lose user changes.

Keep Accepted Clean Lite + Hexagonal Architecture without Extension MVP.

## Context

### Reference state

M1 is implemented by nine local commits. At the time of detection of defects, the last audit — `2c2cf34`.

Existing checks are under way:

- `make check build`
- `go test -count=1 -race ./...`
- `go test -count=1 ./cmd/diffmill -run TestFeatureFixesThenApproves -v`

However, passing existing tests does not confirm the fulfillment of all contracts. Some regression tests only check auxiliary operations instead of engine behavior.

The project uses Go 1.26.0, standard library, standard `testing` package and system Git. No external dependencies.

### Mandatory precondition

Prior to the start of execution of M1.1, the owner separately eliminates the entry of the root `docs/` into the local Git history with saving documents on disk.

M1.1 does not change Git history or delete documentation.

At the time of preparation of the plan, traced files were found:

```text
docs/README.md
docs/architecture.md
docs/contracts.md
docs/mvp.md
docs/ralphex-lessons.md
docs/plans/2026-12-29-implement-m1-clean-engine-with-ralphex-lessons.md
```

Enforcement is allowed only after elimination of this problem. If the precondition is not met, stop until the source changes.

The `docs/` directory, including the current plan, must remain local. It is forbidden to add its contents to Git even for the sake of external automation.

### Mandatory sources of claims

- `docs/architecture.md` — architectural boundaries.
- `docs/contracts.md` — Conduct of executors, checks and Git.
- `docs/mvp.md` — criteria for M1.
- `docs/ralphex-lessons.md` — accumulated regression experience.

### Existing architecture

```text
cmd/diffmill
    ├── internal/cli
    ├── internal/engine
    └── internal/adapters/git

internal/cli          → engine, domain
internal/engine       → domain
internal/adapters/git → engine
internal/domain       → standard library
```

The following rules are maintained::

- Domain contains pure product rules.
- Engine manages execution sequence through ports.
- CLI Responsible for user interface.
- Git adapter is responsible for the features of Git and its formats.
- Specific dependencies are associated in composition root.
- Fake executors exist exclusively in `_test.go`.

### Defects found

| ID | Priority | Problem |
|---|---|---|
| M11-01 | P1 | Local Documentation Gets into Git Despite Restriction |
| M11-02 | P1 | Diff and snapshot are obtained independently and can describe different versions of the code |
| M11-03 | P1 | Starting from the subdirectory does not cover the entire repository |
| M11-04 | P1 | Restriction of diagnostics 16 KiB bypasses uncircumcised stdout and stderr |
| M11-05 | P2 | The `checks: skipped` warning is displayed after execution |
| M11-06 | P2 | Cancellation during Git operations can become a common mistake |
| M11-07 | P2 | Engine does not control the sequence of individual checks |
| M11-08 | P2 | Altered paths are extracted from text diff inside the Engine |
| M11-09 | P2 | Binary changes are determined by the search for substring |
| M11-10 | P2 | JSON-The verdict allows for ambiguous keys |
| M11-11 | P2 | Some regression tests do not test for reported behavior |
| M11-12 | P3 | Duplication of structures, unused contracts and global status |
| M11-13 | P3 | Documentation Contains Controversial M1 Status |

### Existing interfaces that require consistent change

`internal/engine/ports.go`:

```go
type Checker interface {
    Check(context.Context, CheckRequest) ([]CheckResult, error)
}
```

The current Checker returns the results of an entire instruction packet, so Engine cannot guarantee a stop before the next command is launched.

```go
type Workspace interface {
    Baseline(context.Context, string) (Baseline, error)
    Verify(context.Context, string, Baseline) error
    Snapshot(context.Context, string, Baseline) (Snapshot, error)
    Diff(context.Context, string, Baseline) (string, error)
    Unchanged(context.Context, string, Baseline) (bool, error)
}
```

The current `Snapshot` and `Diff` independently form a temporary index. Method `Unchanged` is not used by the engine.

`internal/engine/types.go` contains:

- duplicative structures `FixContext` and `FixReason`;
- `RunRequest.Context` with a separate transfer of context in `engine.Run`;
- unprocessed stdout and stderr within the context of correction;
- empty-structure `DeveloperResult`.

`internal/engine/feature.go` contains orchestration, assisted diagnostic processing, disassembly of Git diff and part of the acceptance rules.

`internal/adapters/git/snapshot.go` contains only the announcement of the package, while the implementation of snapshots is in `workspace.go`.

### Architectural solution for M1.1

Use an immutable snapshot ID as the basis for verification and review.

```text
Initial baseline
        ↓
Implement / Fix
        ↓
Snapshot S
        ├── full diff from baseline → S
        ├── changed paths from baseline → S
        └── binary change detection
        ↓
Check 1 → compare with S
        ↓
Check 2 → compare with S
        ↓
Review the diff for snapshot S
        ↓
Compare with S
        ↓
Final check
        ↓
Accepted / Unverified
```

The full diff and altered paths are formed from an already obtained unchangeable tree, rather than by re-reading the modified working copy.

The expected snapshot remains the same for all checks and revisions of a particular attempt.

The next writing attempt creates a new snapshot without changing the original run baseline.

## Scope

- Protection of local documentation from re-entry into Git.
- Fixing the Git Adapter and Work from Subdirectories.
- Single source of diff, altered paths and snapshot ID.
- Structured definition of binary changes.
- Conformity of the verified and approved snapshot.
- Consistent performance of individual checks under the control of Engine.
- Limited diagnostics of corrections.
- Correct handling of cancellations and timeouts.
- Strict validation of JSON verdicts.
- Elimination of confirmed architectural duplication.
- Strengthening Behavioral and Integration Tests.
- Updating local documentation and regression matrix.
- Reconfirmation of M1 readiness criteria.

## Out of Scope

- Rewriting Git history and removing local documentation.
- Change of change `~/Developer/pi-toolkit/`.
- Modification of the Ralphex execution mechanism.
- Changes to the accepted Clean Lite architecture.
- Real-world Pi, Claude Code, Codex and other agents adapters.
- Real execution of project commands.
- Process Tree Management and Inactivity Watchdog M2.
- Paid Calls, Network Requests and Authorization Verification.
- YAML, SQLite, Permanent storage of the state and resume.
- Automatic non-regression pass for existing errors.
- DAG, parallel performance, fallback and technical retry.
- New externalities.
- Functionality of M2–M5.

## Implementation Steps

### Task 1: Control of the local status of documentation

**Files:**
- Modify: `Makefile`
- Modify: `docs/README.md`
- Modify: `docs/mvp.md`
- Modify: `docs/ralphex-lessons.md`

- [x] Before changing files, run `git ls-files -- docs/` and make sure the output is empty.
- [x] Check that the current plan and other local documents are actually ignored by the existing rule `/docs/`.
- [x] If traceable documentation is detected, stop execution before source changes and report an unfulfilled precondition.
- [x] Do not modify `.gitignore`, delete local documents or take automatic action to correct Git history.
- [x] Add a separate check to `Makefile` for the absence of traceable root `docs/` files with an understandable diagnostics of the violation.
- [x] Connect the verification to an existing `make check` goal, keeping gofmt, govet and go test running.
- [x] Ensure correct opt-out when the Git request itself is wrong, without taking command error for missing files.
- [x] Do not require local documents to assemble or test a pure clone.
- [x] Fix in `docs/README.md` that `.gitignore` does not protect against forced addition and does not exclude files already tracked.
- [x] To prohibit the automatic addition of ignored plans, including the finalization of external automation operations.
- [x] Add a new lesson to `docs/ralphex-lessons.md` about the actual hit of local documents in Git during the implementation of M1.
- [x] Separate the confirmed hit of files in Git and assumptions about a specific mechanism for adding them; do not declare an unconfirmed reason established.
- [x] References to relevant Ralphex sources, detected behavior and Diffmill regression verification.
- [x] Remove the contradiction between the indication to start M1 and the statement of its complete completion in `docs/mvp.md`; designate the current status as an implementation undergoing stabilization of M1.1.
- [x] Check the validity of the restriction on isolated test Git fixture: no traceable documents are allowed, the presence of a tracked file in the root `docs/` is defined as a violation.
- [x] Perform `make check build`.

### Task 2: Repository root and isolated execution of Git commands

**Files:**
- Modify: `internal/adapters/git/workspace.go`
- Modify: `internal/adapters/git/workspace_test.go`
- Modify: `internal/adapters/git/snapshot_test.go`
- Modify: `cmd/diffmill/feature_test.go`

- [x] Determine the Canonical Root of a Working Copy through Git at Initial Repository Verification.
- [x] Use the root of the repository to check the status, obtain a baseline, form a temporary index and fix the full state of the working copy.
- [x] Eliminate the dependence of `git add -A -- .` area on the original run subdirectory.
- [x] Do not use the global `os.Chdir`.
- [x] Separate stdout and stderr Git commands so that Git alerts don’t become part of a snapshot ID, file list or diff.
- [x] Ensure predictable operation of the Git adapter with inherited environment variables capable of redirecting a repository, work tree or index.
- [x] Do not direct snapshot operations to this index.
- [x] Save checks on existing HEAD, working copy, branch, index and unfinished Git operations.
- [x] Check for errors in obtaining the current HEAD symbolic link, distinguishing the permissible detached state from the Git technical failure.
- [x] Do not hide the error of access to Git service files under the guise of no unfinished operations.
- [x] Isolate the Git environment of the integration tests themselves, including commands executed by the production Git adapter, not just the auxiliary fixture functions.
- [x] Add a run test from the nested directory with changes to several neighboring directories.
- [x] Check for change detection outside the original subdirectory.
- [x] Check for failure in case of a pre-run change in the neighboring directory.
- [x] Cover the `GIT_INDEX_FILE` scenario, confirming no change to the present and third-party indices.
- [x] Run `go test -count=1 ./internal/adapters/git ./cmd/diffmill` and `make check build`.

### Task 3: Immutable snapshot as a single source of diff and altered paths

**Files:**
- Modify: `internal/engine/ports.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/feature_test.go`
- Modify: `internal/adapters/git/workspace.go`
- Modify: `internal/adapters/git/snapshot.go`
- Modify: `internal/adapters/git/workspace_test.go`
- Modify: `internal/adapters/git/snapshot_test.go`
- Modify: `cmd/diffmill/feature_test.go`

- [x] Separate in the Workspace port obtaining the ID of the current snapshot and obtaining details of the already recorded snapshot.
- [x] Present the baseline and a particular snapshot comparison result with a typed value with full diff and altered paths.
- [x] Modify the diff contract so that a clear target snapshot identifier is transmitted, and the adapter does not reread the modifiable working copy when forming diff.
- [x] Remove unused `Workspace.Unchanged` method and update all implementations and test substitutions in a consistent manner.
- [x] Do not include information about Git commands, indices and Git formats in Domain.
- [x] Transfer the implementation of the temporary index, snapshots and comparison of trees in `internal/adapters/git/snapshot.go`.
- [x] Create a snapshot of content and file modes once to get the expected state of each attempt after implementing or fixing.
- [x] Form a full diff comparison of the baseline and immutable target tree without external diff and textconv.
- [x] Form a list of modified paths through machine Git format with NUL separators.
- [x] Remove `diffPaths` and all Git patch parsing from `internal/engine/feature.go`.
- [x] Correctly consider the creation, deletion, change of content, mode change and new unignored files.
- [x] Provide unambiguous renaming processing, including the original and new paths, without depending on the user’s `diff.renames`.
- [x] Replace the search for `GIT binary patch` and `Binary files` substrings with a structured definition of binary changes through the Git machine comparison format.
- [x] Reject unsupported binary changes for a safe and specific reason.
- [x] Do not reject a text file just because its content includes the words `GIT binary patch` or `Binary files`.
- [x] Ensure that the temporary index and associated temporary lock files are deleted upon success, error and cancellation.
- [x] Consistently update Engine, Git Adapter, Integration Tests and Workspace Implementation `_test.go`.
- [x] Add a snapshot immutability test: create state A, get snapshot A, change the file to state B, request diff snapshot A and confirm that it describes only A.
- [x] Add path tests with Cyrillic, spaces, tabulation, line translation and sequence ` b/`.
- [x] Add a test of the real binary file and a separate test of a plain text file with similar diagnostic text.
- [x] Verify that there are no changes to this index after all transactions.
- [x] Run `go test -count=1 ./internal/adapters/git ./internal/engine ./cmd/diffmill` and `make check build`.

### Task 4: Linking checks, reviews and acceptances to one snapshot

**Files:**
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/feature_test.go`
- Modify: `internal/domain/policy.go`
- Modify: `internal/domain/policy_test.go`
- Modify: `cmd/diffmill/feature_test.go`

- [x] Save one unchangeable baseline throughout the run.
- [x] After each writing attempt to obtain the expected snapshot and the associated full diff relative to the original baseline.
- [x] Use the source tree identifier and snapshot identifier to determine if there is a change, without taking diff text as the only proof of change.
- [x] Compare the fix result with the last confirmed snapshot of a previous attempt.
- [x] Do not receive an arbitrary new snapshot immediately before fix as a replacement for the expected state without match checking.
- [x] Verify the relevance of the expected snapshot before starting each non-writing stage and after it is completed.
- [x] Verify the immutability of a working copy immediately before transferring context to the next writing attempt.
- [x] Link the results of checks and verdict to a specific expected snapshot of an ongoing attempt.
- [x] Before the final result, re-check HEAD, branch, this index and the contents of the working copy.
- [x] In case of any unexpected discrepancy, return `failed`, do not use the received approval and do not perform subsequent steps.
- [x] Do not transfer to Domain unconditional confirmation of the relevance of the snapshot bypassing the actual verification.
- [x] Agree on the domain policy with the difference between a result refusal and a technical violation of the integrity of the working copy.
- [x] Do not allow `unverified` in the absence of valid approval or in the case of an invalid snapshot.
- [x] Eliminate duplication of Domain and Engine validation calculation while retaining Engine responsibility for execution.
- [x] Add a regression of the replacement working copy between fixing the snapshot and checking.
- [x] Add file change regression during verification.
- [x] Add an integration test in which the auditor changes the real file and returns the validation.
- [x] Add a test to change the snapshot immediately before issuing the final result.
- [x] Verify that in all cases the result does not become `accepted` or `unverified`, and the modified files are saved.
- [x] Run `go test -count=1 ./internal/domain ./internal/engine ./cmd/diffmill` and `make check build`.

### Task 5: Consistent performance of checks under the control of Engine

**Files:**
- Modify: `internal/engine/ports.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/feature_test.go`
- Modify: `internal/cli/cli.go`
- Modify: `internal/cli/cli_test.go`
- Modify: `internal/cli/report.go`
- Modify: `internal/cli/report_test.go`
- Modify: `cmd/diffmill/main.go`
- Modify: `cmd/diffmill/feature_test.go`

- [x] Replace the Checker batch contract with one clearly defined check in a single call.
- [x] Present predefined checks as an orderly list of typed specifications with argv, available before workflow begins.
- [x] Transmit the checklist through explicitly collected dependencies or run parameters without implementing YAML and automatically detecting commands.
- [x] Update Checker and CheckRequest so that a specific call uniquely matches the same command.
- [x] Update production composition root, CLI and all dummy port implementations in one compatible task.
- [x] Check the correctness of the specifications of the commands to the first executor.
- [x] Require Checker only if there are specified checks.
- [x] Execute commands in order of announcement under the control of Engine.
- [x] Before and after each command, check the compliance of the working copy with the expected snapshot.
- [x] Stop executing remaining commands immediately after the first unsuccessful check.
- [x] After each correction, start checking again with the first command.
- [x] Distinguish between non-zero exit of actually running check and technical error of its run.
- [x] Keeping a separate result of each command actually executed.
- [x] Do not confuse the absence of specified checks with the successful execution of an empty package or the lack of a mandatory result.
- [x] In the absence of checks, transfer the express skipped status to the auditor and return `unverified` only after approval.
- [x] Output the `checks: skipped` warning before the first planner call for other dependencies that are correctly configured.
- [x] Do not run a dummy check to simulate the absence of commands.
- [x] Add a three-command test, where the second drops, the third does not start, after correction, the repeat begins with the first.
- [x] Add a test where the first check changes the working copy and the second does not run.
- [x] Check the absence of a review after a failed or technically unavailable audit.
- [x] Verify that a technical error does not consume the budget of corrections.
- [x] Add a warning order test through the observable writer and a bogus Planner, not just a row comparison of the final report.
- [x] Run `go test -count=1 ./internal/engine ./internal/cli ./cmd/diffmill` and `make check build`.

### Task 6: Restricted diagnostics and retention of correction context

**Files:**
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/feature_test.go`
- Modify: `cmd/diffmill/feature_test.go`
- Modify: `internal/cli/report_test.go`

- [x] Separate the full verification result stored in the run history and the minimum context given to the executor for correction.
- [x] Combine duplicate `FixContext` and `FixReason` into one unambiguous correction context type.
- [x] Eliminate duplication of textual and structured causes where independent storage can lead to mismatch.
- [x] For a failed check, transmit the actual argv, exit and tail of current diagnostics.
- [x] Form diagnostics from available stdout and stderr while saving a useful error message without requiring the adapter to pre-fill in a separate backup field.
- [x] Limit the total amount of diagnostic text available to the executor through the context of the correction to 16 KiB.
- [x] Do not transfer uncut stdout and stderr through nested `CheckResult`.
- [x] Do not cut a multi-byte UTF-8 character while limiting the length of text diagnostics.
- [x] Save the original results of executed commands separately in the current run history.
- [x] To correct after the review, transfer only current findings without previous diagnostic checks.
- [x] For correction after verification do not transfer outdated findings of the previous review.
- [x] Save the original task, plan, fix number and full current diff with each new attempt.
- [x] Check that the history of previous attempts does not change when the context of the next attempt is formed.
- [x] Add the test with diagnostics only in stderr and unfilled Diagnostics auxiliary field.
- [x] Add a test with a large stdout and stderr totaling more than 16 KiB, and a unique compiler message at the end.
- [x] Check for no circumvention of the restriction through any textual error context fields.
- [x] Add the correct UTF-8 test at the limit boundary.
- [x] Add the `check → fix → review → fix → check` mixed-chain test to check for each transmitted cause.
- [x] Verify that raw diagnostic data does not appear in the standard report CLI.
- [x] Run `go test -count=1 ./internal/engine ./internal/cli ./cmd/diffmill` and `make check build`.

### Task 7: Unified handling of cancellations, timeouts and technical errors

**Files:**
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/feature_test.go`
- Modify: `internal/adapters/git/workspace.go`
- Modify: `internal/adapters/git/snapshot.go`
- Modify: `internal/cli/report.go`
- Modify: `internal/cli/report_test.go`
- Modify: `cmd/diffmill/feature_test.go`

- [x] Unify Dependency Error Classification with `ctx.Err()` and Wrapped Context Errors.
- [x] Apply the same classification for Baseline, Verify, Snapshot, Diff Receiving, Planning, Implementation, Correction, Verification and Review.
- [x] Return `interrupted` when context is cancelled and `failed` with timeout cause when deadline expires.
- [x] Note that the Git-command may return a process error instead of an immediate cancellation `context.Canceled`.
- [x] Check the state of context after an external call is completed, even if the addiction has returned a formally successful result.
- [x] Delete `accepted` issue after cancellation.
- [x] Save a single source of context in the `engine.Run` argument by deleting the `RunRequest.Context` duplicate field and updating the caller code.
- [x] Do not perform automatic retry, correction or the next step after a terminal technical error.
- [x] Do not roll back partial changes if you make an error or cancel.
- [x] Store information about the actual and error-related stage in the run history.
- [x] Separate Safe Causes of Stoppage and Raw Infrastructure Errors.
- [x] Provide understandable, safe causes for missing HEAD, dirty repository, unsupported binary change, snapshot error and breach of integrity of working copy.
- [x] Do not transfer arbitrary text of an infrastructure error directly to a user report.
- [x] Add tabular cancellation tests directly within dependency calls, not just before Engine run.
- [x] Add a cancellation test while taking a snapshot and checking for workspace immutability.
- [x] Add a test where the reviewer cancels the context and returns approval at the same time.
- [x] Add a partial file recording integration test followed by cancellation and preservation check of the file, HEAD and index.
- [x] Check for no follow-up calls after each terminal outcome and correct exit 130 and exit 1.
- [x] Run `go test -count=1 ./internal/engine ./internal/adapters/git ./internal/cli ./cmd/diffmill` and `make check build`.

### Task 8: Strict validation of a structured verdict

**Files:**
- Modify: `internal/engine/review.go`
- Modify: `internal/engine/review_test.go`
- Modify: `internal/engine/feature_test.go`
- Modify: `internal/domain/review.go`
- Modify: `internal/domain/review_test.go`

- [x] Save the contract of one JSON object with mandatory `verdict` fields and `findings`.
- [x] Accept only the exact names of fields with a prescribed register.
- [x] Reject repeating keys, including those with the same values.
- [x] Reject conflicting repeated verdicts, regardless of the order in which they are to be delivered.
- [x] Consider the screened JSON key representation when searching for duplicates.
- [x] Save the waiver in absent fields, nulls, wrong types, unknown fields and verdicts.
- [x] Reject blank answers, truncated JSON, Markdown wrappers, additional objects and extraneous text.
- [x] Reject an incorrect UTF-8 of the original structured response instead of silently substituting characters.
- [x] Save the semantic consistency check of verdict and findings in Domain.
- [x] Do not transfer knowledge about JSON format or a specific provider to Domain.
- [x] Maintain the priority of adapter technical error over any formally acceptable response.
- [x] Add tabular tests of duplicate keys with different fields register, shielded duplicates, broken data and unknown values.
- [x] Add a test in which the Reviewer returns both valid approval and technical error.
- [x] Confirm that a failed response completes the run as `failed`, without fixing, technical retry and subsequent acceptance.
- [x] Run `go test -count=1 ./internal/domain ./internal/engine` and `make check build`.

### Task 9: Simplifying architecture without changing behavior

**Files:**
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/ports.go`
- Modify: `internal/engine/feature_test.go`
- Modify: `internal/cli/cli.go`
- Modify: `internal/cli/cli_test.go`
- Modify: `internal/cli/report.go`
- Modify: `internal/cli/report_test.go`
- Modify: `cmd/diffmill/main.go`
- Modify: `cmd/diffmill/main_test.go`
- Modify: `cmd/diffmill/feature_test.go`

- [x] Divide the overloaded `engine.Run` function into small internal operations with clear responsibilities: run preparation, writing stage execution, check, review and result generation.
- [x] Save sequential algorithm and explicit transitions without creating a universal workflow framework.
- [x] Eliminate repetitive workspace status checks where they are performed in a row without an interim change or external call.
- [x] Do not remove integrity checks that protect the boundaries of different stages.
- [x] Replace the search for a history review with a direct recording of the result at the appropriate stage.
- [x] Eliminate remaining unused fields and duplicate structures confirmed after contract changes.
- [x] Bringing `DeveloperResult` into compliance with the contract of a short executive summary, without using the resume as proof of correctness of changes.
- [x] Delete the variable global variable `cli.Version`; transfer version explicitly from composition root.
- [x] Save support for the existing way of specifying a version through a variable `main.version`.
- [x] Save the behavior of help, version and doctor, including not running detected tools.
- [x] Ensure that CLI does not contain rules for deciding on the quality of the result.
- [x] Ensure that the Engine does not contain Git-specific parsing, process running and knowledge about specific AI providers.
- [x] Do not add abstractions just to split files or reduce function length.
- [x] Run `go test -count=1 ./...`, `go test -count=1 -race ./...` and `make check build`.

### Task 10: Full-fledged behavioral regression M1

**Files:**
- Modify: `cmd/diffmill/feature_test.go`
- Modify: `internal/engine/feature_test.go`
- Modify: `internal/domain/policy_test.go`
- Modify: `internal/adapters/git/workspace_test.go`
- Modify: `internal/adapters/git/snapshot_test.go`
- Modify: `internal/cli/cli_test.go`
- Modify: `internal/cli/report_test.go`

- [x] Enhance `TestFeatureFixesThenApproves` while retaining the original nine-step scenario.
- [x] Save actual incoming `ReviewRequest`, not just the responses generated by a test reviewer.
- [x] Verify the transmission of the original task, precise plan, full diff relative to the initial `hello` and the results of the current check pass to each auditor.
- [x] Pre-run to save the exact HEAD, branch link and index tree; after run, check their equality with the original values.
- [x] Check the actual file contents, changed paths, `accepted` state and exit 0.
- [x] Remove `TestFeatureKeepsBaselineAcrossAttempts` to a real Engine run through embedded dependencies where different attempts change different files.
- [x] Verify that both changes are present in the subsequent review request and the final diff.
- [x] Remove `TestFeatureRejectsFixWithoutProgressAgainstPreviousSnapshot` to a present Engine run with previous successful recording and subsequent fix without changing files.
- [x] Check out `rejected`, no new review and no further attempts.
- [x] Save useful low-level checks of the Git adapter in appropriate adapter tests without duplicating them under the guise of end-to-end scenarios.
- [x] Replace Test Workspace, which changes the snapshot solely from the number of Snapshot calls, with managed fixtures that reflect real state changes.
- [x] Do not link the expected behavior to the internal number of technical readings of the working tree.
- [x] Verify successful completion without corrections.
- [x] Check the exhaustion of the budget only by auditor failures.
- [x] Check the exhaustion of the budget by exceptionally failed checks.
- [x] Check the mixed cycle with a total budget of two fixes.
- [x] Verify the absence of a third correction after exhaustion of the general budget.
- [x] Add a clear regression of an old verification error: the executor reports that the error existed before, but non-zero exit does not become a successful verification.
- [x] Check the impossibility of accepting a result with an empty diff, no confirmed review and changing the approved snapshot.
- [x] Add a partially executed implement script that writes the real file and returns a technical error.
- [x] Check file safety, no automatic re-implementation and no calls to subsequent executors.
- [x] Verify the mapping of altered pathways in available failure outcomes after changes already made, without disclosing raw diagnostic data.
- [x] Check the correctness and security of displaying file names with special and control characters.
- [x] Perform all cache-free tests, including race detector.

### Task 11: Updating documentation and confirming readiness M1.1

**Files:**
- Modify: `README.md`
- Modify: `docs/README.md`
- Modify: `docs/architecture.md`
- Modify: `docs/contracts.md`
- Modify: `docs/mvp.md`
- Modify: `docs/ralphex-lessons.md`

- [x] Update the description of architectural boundaries according to the actual Workspace and Checker ports.
- [x] Record an immutable snapshot as a single source of complete diff and altered paths.
- [x] Describe the difference between the original baseline, an expected attempt snapshot and repeated validation checks of the snapshot.
- [x] To record the management of individual checks by Engine.
- [x] Describe the limited diagnostics of corrections and the difference between the history of results and the context of a new attempt.
- [x] Secure strict JSON validation and ban ambiguous verdicts.
- [x] Fix the rules for classification of cancellation and timeout.
- [x] Clarify the limits of guarantees: checking snapshots at the boundaries of the stages is not complete isolation from parallel recording in a working copy.
- [x] Compare regressions from `docs/ralphex-lessons.md` with actual statements in Go tests.
- [x] Remove or correct references to tests that do not support the claimed scenario.
- [x] Separate confirmed M1 behavior, architectural constraints and future stage scenarios.
- [x] Update the root README only in terms of realized capabilities and limitations.
- [x] Do not add mandatory references to local documentation in root README.
- [x] Perform `make check build`.
- [x] Perform `go test -count=1 ./...`.
- [x] Perform `go test -count=1 -race ./...`.
- [x] Perform `go test -count=1 ./cmd/diffmill -run TestFeatureFixesThenApproves -v`.
- [x] Check the actual dependencies of packages through `go list`.
- [x] Verify `git diff --check`.
- [x] Check the absence of tracked files in the root `docs/`.
- [x] Make sure local documentation and plans are saved on disk.
- [x] Ensure that `pi-toolkit` has not changed during execution.
- [x] Update M1 and M1.1 readiness status only if the acceptance criteria have been confirmed.
- [x] In the final report, list corrected defects by identifiers, confirming tests, command results and remaining limitations.
- [x] Stop in front of the M2.

## Validation

### Automatic checks

Major commands:

```bash
make check build
go test -count=1 ./...
go test -count=1 -race ./...
go test -count=1 ./cmd/diffmill -run TestFeatureFixesThenApproves -v
git diff --check
```

Testing of individual layers:

```bash
go test -count=1 ./internal/domain
go test -count=1 ./internal/engine
go test -count=1 ./internal/adapters/git
go test -count=1 ./internal/cli
go test -count=1 ./cmd/diffmill
```

Verification of architectural dependencies:

```bash
go list -f '{{.ImportPath}}: {{join .Imports " "}}' ./...
```

Checking the local status of documentation:

```bash
git ls-files -- docs/
git check-ignore -v docs/README.md
git check-ignore -v docs/ralphex-lessons.md
```

The first command must return the blank list. The rest must confirm the current rule of ignoring the root `docs/`.

Checking the absence of tracked files is not a substitute for prior separate elimination of their entry into Git history.

All tests are performed without AI agents, network requests, API keys and local dependency `pi-toolkit`.

### Main cross-cutting scenario

| № | Stage | Expected output |
|---|---|---|
| 1 | plan | `Add a name and a greeting` |
| 2 | implement | `Ada` |
| 3 | check | `missing greeting` |
| 4 | fix | `hello Ada` |
| 5 | check | Success |
| 6 | review | `Add an exclamation mark` |
| 7 | fix | `hello Ada!` |
| 8 | check | Success |
| 9 | review | `approve` |

Need to be confirmed:

- One-time planning.
- One initial implementation.
- Two corrections.
- Three checks.
- Two reviews.
- Exact HEAD source and index tree.
- Full diff of the original contents at each review.
- Conformity of final approval to the verified snapshot.
- Outcome `accepted`, exit 0.

### Regression of the integrity of a working copy

| Script | Expected output |
|---|---|
| Run from the subdirectory | The entire repository is controlled |
| Changing the neighboring catalogue | It's coming out |
| Snapshot A received, working copy becomes B | Diff Snapshot A remains unchanged |
| Change after fixing the expected snapshot | `failed` |
| Change during check | `failed`, The following commands are not launched |
| Change during a review | Approval revoked |
| Change before issuing the result | `failed` |
| Change in HEAD, branch or index | `failed`, kickbackless |
| Different attempts to change different files | The final diff contains all the changes |
| Fix does not change the previous snapshot | `rejected` |
| Cyrillic name or special symbols | The path is saved without loss of data |
| The text `GIT binary patch` | Treated as text |
| The real binary change | `failed` understandably |

### Regression of checks and diagnostics

| Script | Expected output |
|---|---|
| The second of the three checks falls | The third one doesn't start |
| After the error was made, fix | Checks begin with the first |
| The check didn't start | `failed`, rectification is not called |
| Only the stderr contains an error | Reason given to the perpetrator |
| Diagnostics exceeds 16 KiB | Transmitted text is limited to the correct tail |
| The boundary runs inside the UTF-8 symbol | The context remains valid UTF-8 |
| Review failure after verification error | Old diagnostics is not being passed on |
| No set checks | Warning prior to planning |
| No checks, review approved | `unverified`, exit 3 |
| The agent declares an error that existed before | Failure to test does not become a success |

### Regression of Structured Responses

| Answer | Result |
|---|---|
| `{"verdict":"approve","findings":[]}` | Allow |
| `{"verdict":"request-changes","findings":["Fix this issue"]}` | Allow |
| repetitive `verdict` | `failed` |
| repetitive `findings` | `failed` |
| Fields `Verdict` or `FINDINGS` | `failed` |
| Unknown fields | `failed` |
| truncated JSON | `failed` |
| Empty answer | `failed` |
| Several JSON objects | `failed` |
| Approve with a technical adapter error | `failed` |

### Cancellation and preservation regressions

| Script | Expected output |
|---|---|
| Cancellation prior to planning | `interrupted`, exit 130 |
| Cancellation during the Git operation | `interrupted`, exit 130 |
| Cancellation after partial file recording | File saved |
| Cancellation at the same time as approval | No approval accepted |
| Expiration of the deadline | `failed`, exit 1 |
| Error after partial implementation | No automatic re-execution |
| Terminal error | No subsequent executors are called up |

### Architectural invariants

- Domain doesn't do that I/O.
- The engine does not import specific adapters `os/exec`.
- Engine does not understand Git text formats.
- Git-adapter does not accept domain solutions.
- The engine manages the sequence of individual checks.
- The CLI does not implement acceptance rules.
- Modified global version is not used CLI.
- There are no unused Workspace methods and duplicate patch structures.
- There are no production fake executors.
- No new external dependencies.

### Manual check CLI

```bash
bin/diffmill --help
bin/diffmill --version
bin/diffmill doctor
```

In a separate temporary pure Git repository, check the normal run of the assembled binary:

```text
diffmill run feature "Test task"
```

Expected clear message about the absence of real adapters, return code 1 and an immutable working copy.

## Acceptance Criteria

- Root `docs/` remains local and does not contain traceable Git files.
- `make check` Identifies re-entry of local documentation under the control of Git.
- All confirmed defects of the M11-02-M11-13 have been corrected.
- Diff, modified paths, checks and revisions all refer to one immutable snapshot.
- Starting from the subdirectory controls the entire repository.
- Unexpected change to working copy revokes approval.
- The engine independently manages the sequence of individual checks.
- After the first failed command, subsequent checks are not started.
- Up-to-date diagnostics of no more than 16 KiB are transferred to the executor without circumventing the restriction.
- Ambiguous JSON verdicts rejected.
- Cancellation at any stage will return correctly `interrupted`.
- Partial changes are retained when errors and cancellations occur.
- Warning about the absence of checks is displayed before the first executor.
- Behavioral regression tests test real-world outcomes and arguments, not just supporting functions.
- The main nine-stage integration scenario takes place without a cache.
- The Ralphex Lesson Matrix matches the actual coverage.
- Architectural boundaries of Clean Lite are preserved.
- All automatic checks and race detector are completed.
- No real AI agents were run.
- `pi-toolkit` repository unchanged.
- M1 ready to receive, execution stopped before M2.

## Execution Notes

- Task 1: Task 1's mandatory precondition is unmet: `git ls-files -- docs/` is non-empty — 6 files (docs/README.md, docs/architecture.md, docs/contracts.md, docs/mvp.md, docs/ralphex-lessons.md, docs/plans/2026-12-29-implement-m1-clean-engine-with-ralphex-lessons.md) are tracked and were committed across the nine M1 commits ending at 2c2cf34, so per the plan I stopped before changing sources. Proposed correction: the owner resolves the precondition externally as the plan assigns (untrack root docs/ while keeping files on disk, e.g. commit a `git rm -r --cached docs/` or rewrite local history as the owner prefers), after which Task 1 restarts from a clean state; alternatively, please explicitly authorize this worker to perform the untracking commit itself despite the plan currently reserving that action for the owner
- Task 1 (retry, authorized): the owner answered "at your discretion", so this worker resolved the precondition itself with the minimal reversible action: commit `cd002f3` "chore: keep local docs directory out of version control" runs `git rm -r --cached docs/` - no history rewrite, no file deletion, no `.gitignore` change; all documents remain on disk. Facts established for RL-019 via `git log --diff-filter=A -- docs/`: initial additions in `8832816` (five docs) and `6722bc8` (the M1 plan), modified through the nine M1 commits up to `2c2cf34`; the concrete mechanism of the forced add is not established and is explicitly labelled unconfirmed in the lesson. The lesson cites Ralphex sources at the pinned revision `2a8206de64419e54db4c1a67bb0edb5e1b9bc9fd`: `commitCompletedPlanMove` force-adds completed plans (`git add -f`) even when the plans directory is ignored — the finalization behaviour Diffmill deliberately does not adopt; `ensureExecPreflight`'s `git add -A` respects ignore rules.
- Task 1 validation evidence: `git ls-files -- docs/` is empty; `git check-ignore -v` confirms `.gitignore:1:/docs/` matches every document including the current plan. The `check-docs` guard was verified on an isolated temp Git fixture: a clean repo without `docs/` passes (clean-clone requirement), untracked local `docs/README.md` passes, tracked `docs/README.md` fails with the diagnostic listing the file, and a Git-query failure outside a repository fails with «git ls-files failed» instead of passing silently. `make check build` passes (gofmt, go vet, go test all packages, build).
- Task 1 commit scope: only `Makefile` is committed. The updated plan and the edited local documents (`docs/README.md`, `docs/mvp.md`, `docs/ralphex-lessons.md`) deliberately stay uncommitted: after the authorized untracking they are ignored by `/docs/`, and this plan forbids force-adding their contents to Git even for external automation requirements. This fulfils the acceptance criterion that root `docs/` stays local with no tracked Git files.
- Task 2: `internal/adapters/git/workspace.go` now resolves the canonical root via `git rev-parse --show-toplevel` during the initial repository check and runs every subsequent command (status, write-tree, symbolic-ref, temp index, `add -A -- .`, diff) at that root, so the staging scope no longer depends on the launch subdirectory; no global `os.Chdir` is used. `command` captures stdout and stderr separately so Git warnings cannot pollute identifiers, file lists, or diffs, and always strips inherited `GIT_DIR`, `GIT_WORK_TREE`, `GIT_INDEX_FILE`, `GIT_COMMON_DIR`, `GIT_OBJECT_DIRECTORY`, and `GIT_ALTERNATE_OBJECT_DIRECTORIES` before appending explicit overrides. `currentBranch` treats symbolic-ref exit code 1 as a valid detached HEAD (covered by `TestBaselineAllowsDetachedHead`) and reports other failures as technical errors; `operationInProgress` distinguishes `os.IsNotExist` from other stat failures instead of hiding them as "no operation in progress". HEAD, cleanliness, branch, index, and unfinished-operation checks are preserved; snapshot operations keep using a temporary index and never touch the real one.
- Task 2 tests: fixture helpers keep fully explicit environments, and production adapter commands are proven isolated by `TestAdapterIgnoresPlantedIndexEnvironment` and `TestFeatureRunFromNestedDirectoryControlsWholeRepository` (a planted `GIT_INDEX_FILE` seeded with marker bytes stays unchanged while the real index tree is byte-identical before/after). `TestGitWarningsOnStderrDoNotPolluteAdapterOutput` uses `GIT_TRACE=1` to prove stderr separation. Nested-launch coverage: adapter-level `TestAdapterControlsWholeRepositoryFromNestedDirectory` (changes across sibling `svc/`, `app/`, `web/` directories; out-of-subdirectory change detection subtest), adapter-level `TestBaselineRejectsPreexistingChangeOutsideLaunchDirectory` (modified tracked and untracked neighbors), and integration-level `TestFeatureRunFromNestedDirectoryControlsWholeRepository` (engine run from `svc/nested` accepted with both sibling changes in the review diff, HEAD and real index unchanged) and `TestFeatureRejectsPreexistingChangeInNeighboringDirectory` (exit 1, `reason: workspace unavailable`, no actors invoked, pre-existing changes preserved).
- Task 2 validation evidence: `go test -count=1 ./internal/adapters/git ./cmd/diffmill` passes; `make check build` passes (check-docs guard, gofmt, go vet, go test across all packages, build). No unrelated files were touched; `git status` shows only the three modified Go files before commit.
- Task 2 commit scope: only the modified Go sources and tests are committed. The updated plan stays uncommitted for the same reason recorded for Task 1: `docs/` is local-only and force-adding its contents is forbidden by this plan.
- Task 3: the Workspace port now separates `Snapshot` (captures the current working copy content and modes once, returning the immutable tree identifier) from `Diff` (receives the explicit target snapshot identifier and returns the typed `engine.Comparison{Diff, ChangedPaths}` built solely from recorded trees). `Diff` no longer creates a temporary index and never re-reads the mutable working copy; `Unchanged` was removed from the port, the adapter, and every `_test.go` fake. The adapter's snapshot, temporary-index and tree-comparison implementation moved to `internal/adapters/git/snapshot.go`; `workspace.go` keeps only baseline/verification helpers and the `command` plumbing. The full diff compares the original baseline tree (`Baseline.Index`) with the immutable snapshot tree via `git diff --binary --no-ext-diff --no-textconv --no-color --no-renames <tree> <tree>`; changed paths come from `git diff --numstat -z --no-renames --no-textconv --no-color` (NUL-separated machine format), and binary changes are detected structurally through the `-` line counts and rejected with the reason listing the offending paths. `--no-renames` makes renames unambiguous as an explicit deletion plus addition independent of the user's `diff.renames`; creation, deletion, content change, mode change and new non-ignored files are each covered by tests. The temporary-index cleanup now also removes a possibly leftover `<index>.lock` after a killed Git child and runs on success, error and cancellation. The engine captures one snapshot per attempt immediately after `Verify`, derives the diff from that captured snapshot, and takes `Result.ChangedPaths` from the typed comparison value; `diffPaths` and all Git patch parsing are deleted from `internal/engine/feature.go`. Domain was not modified.
- Task 3 tests: adapter-level `TestSnapshotDiffDescribesOnlyCapturedState` (state A captured, working copy moves to B, diff of A describes only A), `TestChangedPathsSurviveSpecialCharacters` (cyrillic, space, tab, newline, ` b/` sequence; rename reported as deletion plus addition), `TestDiffRejectsRealBinaryChanges` (real NUL-byte file rejected with the path named; real index untouched) and `TestDiffTreatsBinaryMarkersInTextAsText` (text containing `GIT binary patch`/`Binary files` passes through as text); `TestSnapshotDoesNotModifyRealIndex` extended to assert no `diffmill-index-*` leftovers after snapshot plus diff; `TestSnapshotTracksFilesModesAndIgnoresIgnoredFiles` and the nested-directory adapter test now assert exact `ChangedPaths`. Engine-level regressions: `TestRunCapturesSnapshotOnceAndDerivesDiffFromIt` (snapshot captured before diff, diff requested for exactly the captured snapshot, decoy ` b/` markers in diff text do not leak into `ChangedPaths`) and `TestRunRejectsAttemptWithoutChanges`. Integration-level `TestFeatureKeepsBaselineAcrossAttempts` was reworked to the new immutable-snapshot contract (its old assertion encoded the M11-02 defect: a diff that silently included later working-copy changes) and `TestFeatureRejectsFixWithoutProgressAgainstPreviousSnapshot` now passes the explicit snapshot identifier; `TestFeatureFixesThenApproves` and the nested-directory integration test pass unchanged in their observable scenarios.
- Task 3 validation evidence: `go test -count=1 ./internal/adapters/git ./internal/engine ./cmd/diffmill` passes; `make check build` passes (check-docs guard, gofmt, go vet, go test across all packages, build). Two failures during development were both in the newly added test code (missing parent directory for the ` b/` fixture; a fake Diff returning non-empty text for identical trees) and were fixed; no pre-existing failures appeared. The updated plan stays uncommitted for the same reason recorded for Task 1: `docs/` is local-only and force-adding its contents is forbidden by this plan.
- Task 4: checks, review and acceptance are now bound to the one immutable expected snapshot of the current attempt. The run keeps a single baseline (item 1); after every writing attempt the engine captures one expected snapshot and derives the linked full diff and changed paths from it against the original baseline (item 2). Whether an attempt changed anything is decided by comparing the baseline tree identifier with the snapshot identifier, never by the diff text alone (item 3). `fix` no longer captures a replacement snapshot before the executor: progress is measured by comparing the post-fix snapshot with the last confirmed snapshot of the previous attempt (items 4–5), so a fix that reverts to the approved state is rejected as made-no-changes. Expected-snapshot freshness is verified via `Verify` + snapshot-ID match before the check stage, after it before review, and after review (item 6), and directly before the context is handed to the next writing attempt in both fix paths (item 7). `StageRecord` gained `Snapshot`, and check/review history records carry the expected snapshot identifier so results and the verdict are linked to the concrete snapshot (item 8). The approve path runs a final gate that re-checks HEAD, branch, the real index (Verify) and the working-copy content (snapshot ID) before the result (item 9); any unexpected divergence returns `failed`, discards the approval (Result.Review stays nil) and stops further stages (item 10). Domain now receives `CurrentSnapshot` computed from the actual final comparison instead of an unconditional true (item 11). `domain.EvaluateAcceptance` was realigned: a stale snapshot is a technical integrity violation that yields `Failed` rather than a result `Rejected` (item 12); `unverified` requires a valid approval over a current snapshot, so request-changes or an invalid review with no executed checks can no longer produce `unverified` (item 13); the duplicated check-success computation in the engine (`allPassed`/`HasChecks`) was removed — `domain.Check` gained `Skipped`, the engine passes raw observed results and Domain solely decides accepted/rejected/unverified while the engine keeps execution order (item 14). New regressions: `TestRunDetectsWorkspaceSubstitutionBetweenSnapshotAndCheck` (item 15), `TestRunDetectsChangeDuringCheck` (item 16), integration `TestFeatureReviewerEditInvalidatesApprovalButIsPreserved` with a real Git repository where the reviewer edits a real file and returns approve (item 17), and `TestRunRefusesApprovalWhenSnapshotChangedBeforeResult` (item 18). Across all mismatch scenarios the result is pinned to `failed` with the approval discarded and never accepted/unverified, and the integration test proves the reviewer's edit and the work content are preserved without rollback (item 19). Engine test fakes were converted from call-count-based snapshots to content-driven states so they do not depend on internal workspace-call counts. Items 1–7, 9–10 were already partially provided by the Task 3 snapshot work; this task made them explicit and verified rather than reintroducing them.
- Task 4 validation evidence: `go test -count=1 ./internal/domain ./internal/engine ./cmd/diffmill` passes; `make check build` passes (check-docs guard, gofmt clean, go vet ./..., go test ./..., build). One vet failure during development (duplicate struct field in a new test after an edit collision) and one mis-anchored test fake were caught by go vet/tests and fixed before the final run; no pre-existing failures appeared. The updated plan stays uncommitted for the reason recorded for Tasks 1–3: `docs/` is local-only and force-adding its contents is forbidden by this plan.
- Task 5: the Checker port now executes exactly one explicitly configured command per call: `Check(context.Context, CheckRequest) (CheckResult, error)` where `CheckRequest{Workdir, Check CheckSpec}` names the single command; a launched command's non-zero exit is a returned result, while a command that cannot start at all is a returned error. Configured checks are an ordered `[]engine.CheckSpec{Name, Argv}` list on `Dependencies.Checks`, assembled explicitly by the caller with no YAML and no command autodiscovery. A Checker is required only when checks are configured; specification defects (missing argv, blank program name, empty arguments) and checks-without-checker are rejected by `validate` before the first executor runs, with safe report reasons (`invalid check command …`, `check commands are configured without a checker`). The engine runs commands in declaration order, verifying `Verify` + snapshot-ID match immediately before and after every command; it stops after the first failing one, stamps each result with the spec argv, keeps one separate history record per executed command bound to the attempt snapshot, and restarts from the first command after every fix. A checker returning `Skipped` for a configured command is treated as a technical `check failed` — the skipped status is reserved for runs without configured checks, which never launch or simulate a check command: the engine emits `checks: skipped` to the new `RunRequest.Warnings` sink before the first planner call, the reviewer receives one explicit skipped `CheckResult` without fabricated argv, and Domain policy yields `unverified` only after approve. The production composition root needed no change: it configures no checks (and no real adapters), so `engine.Dependencies{Workspace: git.Workspace{}}` still fails validation with `feature adapters are not configured` before any executor; the CLI now wires stderr as the warning sink and labels every executed check command in the report (`command="go test ./..."`, %q-quoted, no diagnostics leaked).
- Task 5 tests: engine-level `TestRunStopsAfterFirstFailingCheckAndRestartsFromFirstAfterFix` (three commands, second fails, third never runs in pass one, fix context names the failed argv, pass two executes one,two,three, reviewer sees the three passed results, five snapshot-linked check records), `TestRunStopsRemainingCommandsWhenCheckMutatesWorkspace` (first command mutates the working copy, `failed`, second command never launched, no review), `TestRunWarnsNoChecksBeforePlanning` (writer observable at planner-call time, exactly one warning, checker stub would fail the run if invoked, skipped status to reviewer, history record without argv, `unverified`), `TestRunValidatesCheckSpecsBeforeExecutors` plus `TestRunToleratesCheckerWithoutConfiguredChecks` (planner spy proves no executor runs), strengthened `TestRunTechnicalCheckErrorDoesNotConsumeFix` (technical launch error: `failed`, reason `check failed`, one develop call, no review), and per-command rewrites of `TestRunChecksAllCommandsAndStopsReviewAfterFailure` (separate results with own stdout/stderr, argv and snapshot linkage, no review after failure) and `TestRunDetectsChangeDuringCheck`; the report-level skipped test stays, and CLI-level `TestRunWarnsAboutSkippedChecksBeforePlanning` proves the stderr wiring end to end (exit 3, `state: unverified`), with `TestReportLabelsEachExecutedCheck` covering the new labels. `cmd` feature tests now configure real check specs and assert the fix context carries the failed command's argv.
- Task 5 validation evidence: `go test -count=1 ./internal/engine ./internal/cli ./cmd/diffmill` passes; `make check build` passes (check-docs guard, gofmt clean after formatting the two edited engine files, go vet, go test ./..., build); additionally `go test -count=1 ./...`, `go test -count=1 ./cmd/diffmill -run TestFeatureFixesThenApproves -v` (nine-stage scenario), `go test -count=1 -race ./internal/engine ./internal/cli ./cmd/diffmill`, `git diff --check`, and `go list` (engine still imports only stdlib plus `internal/domain`, no `os/exec`, no git adapter) all pass. Only the planned Go files changed; `cmd/diffmill/main.go` required no modification as explained above. The updated plan stays uncommitted for the reason recorded for Tasks 1–4: `docs/` is local-only and force-adding its contents is forbidden by this plan.
- Task 6: the full result of an executed check command now stays only in the run history, while the executor receives a bounded minimal context. `FixReason` was merged into the single `FixContext` type, which now carries a new `CheckFailure` value (`Argv`, `ExitCode`, `Diagnostics`) instead of a nested full `CheckResult`, so raw stdout and stderr can no longer reach the fix context at the type level. `DeveloperRequest.Reason` was removed — the structured fix context is the single reason channel and cannot drift from a textual duplicate. Diagnostics are assembled by the engine from the available stdout and stderr (`streamDiagnostics`, stdout first, stderr last) whenever the auxiliary `Diagnostics` field is left unfilled, so the adapter is never required to prefill it; a prefilled useful message is preserved. The executor-facing text is bounded by `utf8Tail` to the existing `maxDiagnosticsBytes` (16 KiB), which advances the cut to the next rune start so a multibyte UTF-8 character is never split. The engine no longer normalizes results stored in history (`normalizeCheck` deleted): history records keep the original streams and diagnostics, and `boundedFailure` builds a fresh value with a copied argv, so forming or mutating a fix context cannot alter earlier history. The fix-after-review context carries only current findings and the fix-after-check context carries no findings; task, plan, fix number and the full current diff are repeated on every fix attempt.
- Task 6 tests: engine-level `TestRunMixedChainPassesExactReasonForEachFix` (check → fix → check → review → fix → check → review; each fix verified against its exact reason via a recursive string walk, attempt context repeated, raw failed result kept in history), `TestRunAssemblesFixDiagnosticsFromStreamsWhenAuxiliaryFieldEmpty` (stderr-only message, unfilled `Diagnostics`, exact assembled text), `TestRunKeepsRawHistoryAndBoundedExecutorContext` (20 KiB stdout plus 20 KiB stderr with the compiler message at the end: context tail is exactly 16 KiB ending with the message, no context string exceeds the limit or contains a full stream, history keeps the raw streams, and mutating the delivered context leaves history unchanged), `TestRunUtf8TailStaysValidAtLimitBoundary` (three-byte runes across the boundary: valid UTF-8, ≤ 16 KiB, suffix of the original); `TestRunStopsAfterFirstFailingCheckAndRestartsFromFirstAfterFix` now also implicitly covers the new context shape. CLI `TestReportDoesNotLeakDiagnostics` extended to the raw stdout/stderr tokens now preserved in history; `TestFeatureFixesThenApproves` asserts the check-fix context (argv, exit 1, `missing greeting`, no findings) and the review-fix context (only `Add an exclamation mark`, no check diagnostics).
- Task 6 validation evidence: `go test -count=1 ./internal/engine ./internal/cli ./cmd/diffmill` passes; `make check build` passes (check-docs guard, gofmt clean, go vet, go test ./..., build). Failures during development were all in the new test code (an assertion loop that included the initial implement call, a bulk-substring check that misread the legitimate bounded stderr tail, and two test-lookup mistakes) and were fixed; no pre-existing failures appeared. The updated plan stays uncommitted for the reason recorded for Tasks 1–5: `docs/` is local-only and force-adding its contents is forbidden by this plan.
- Task 7: error classification is unified in one `terminalError(ctx, err, fallback)`: the context is inspected first (a canceled context wins over any dependency error, which is what makes a killed child Git process — `signal: killed`, not a wrapped `context.Canceled` — classify as cancellation), wrapped context errors are recognized through `errors.Is`, and the fallback is always a safe reason; `workspaceError` and `failedWorkspace` were removed. The same classification now applies to Baseline, Verify, Snapshot, Diff, planning, implementation, fix, check and review — the previously unclassified `snapshot failed`/`diff failed` and post-check stability paths included. `RunRequest.Context` is deleted; `engine.Run(ctx, …)` is the single context source. Context state is checked after every external call even on success (Plan, implement Develop, each Check, Review, fix Develop, and the Snapshot/Diff pair in both Run and fix), and the final acceptance gate ends with a context check, so no cancellation can end in `accepted`. Terminal technical errors return immediately everywhere: no retry, no fix, no next stage; nothing is ever rolled back. `StageRecord.Failed` marks every stage that started and finished with an error or mid-call cancellation, and the report prints a ` failed` marker. Safe reasons are separated from raw infrastructure text: engine sentinels `ErrNoHead`, `ErrDirtyWorkspace`, `ErrBinaryChange` (types.go) are wrapped by the Git adapter (Baseline HEAD failure, dirty status, structured binary detection; the binary reason keeps the offending paths, which are reportable data like `ChangedPaths`), `safeFailure` maps them to specific safe phrases, everything unknown collapses to the caller's fallback, and `safeReason` in the report whitelists the new phrases (`snapshot failed`, `diff failed`, `fix failed`, `repository has no HEAD`, `working tree and index must be clean`, `binary changes are not supported …`) while collapsing anything unrecognized to `operation failed`. The adapter's `command` translates a dead-context wait error into the context error, and Baseline/Verify now distinguish command errors from genuine state mismatches so cancellation is never reported as «HEAD/index changed during run». The engine never embeds `err.Error()` into a reason.
- Task 7 tests: engine `TestRunCancellationInsideDependencyCalls` (table over plan/develop/check/review × mid-call cancel-with-success and wrapped-cancellation error, plus a wrapped-deadline row; each row asserts the exact call sequence so no later stage runs after the terminal outcome, and the review rows assert the approval is discarded, `Result.Review` nil, with a failed review history record), `TestRunDeadlineExpiryInsideSuccessfulDependencyCall` (expired deadline + formally successful planner → `failed`/`timeout`), `TestRunCancellationDuringWorkspaceCalls` (cancel inside the expected-snapshot capture, inside the after-implement stability Verify, and inside the final-gate capture after an approve — the approval and all passed verifications still end `interrupted` with no result review; wrapped `context.Canceled` from Snapshot/Diff → `interrupted`, wrapped `DeadlineExceeded` from Verify → `timeout`), `TestRunSafeReasonsForDependencyFailures` (table: missing HEAD, dirty repository, snapshot error, unsupported binary change with paths, and plan/implement/check/review/fix failures — every reason safe, raw text (`fatal`, `socket`, `crashed`, `spawn`, `reset`) never surfaces, baseline failure calls no planner, fix failure leaves a failed fix record), `TestRunRecordsFailedStagesInHistory` (plan error, empty plan, implement, check, review and fix errors each leave the started stage in history marked failed with the safe reason). CLI `TestReportSafeReasonsForTerminalFailures` (whitelist plus raw-text collapse) and `TestReportMarksFailedStages`. Integration `TestFeatureCancellationPreservesPartialWrite` on a real repository: partial file write, then cancellation mid-develop → exit 130, `state: interrupted`, `reason: context canceled`, the file content is preserved (no rollback), HEAD and the real index tree are byte-identical, and no review runs. The dirty-neighbors integration test now asserts the new specific safe reason for a dirty repository (`working tree and index must be clean`) instead of the old coarse `workspace unavailable` — same `failed` state and exit 1.
- Task 7 validation evidence: `go test -count=1 ./internal/engine ./internal/adapters/git ./internal/cli ./cmd/diffmill` passes; `make check build` passes (check-docs guard, gofmt clean, go vet ./..., go test ./..., build); additionally `go test -count=1 ./...`, `go test -count=1 -race ./internal/engine ./internal/cli ./cmd/diffmill`, `go test -count=1 ./cmd/diffmill -run TestFeatureFixesThenApproves -v` (nine-stage scenario), `git diff --check` clean, and `go list` (engine still imports only stdlib plus `internal/domain`; no `os/exec`, no Git adapter). Changed files match the Task 7 Files list exactly. Four development failures were all in the new test fixtures (missing writes in fake developers, error injected into the pre-plan stability probe instead of the attempt capture, cancel-on-snapshot index off by the stability calls, review counter owned by the wrong fixture) and were fixed; no pre-existing failures appeared. The updated plan stays uncommitted for the reason recorded for Tasks 1–6: `docs/` is local-only and force-adding its contents is forbidden by this plan.
- Task 8: the structured verdict is now validated before any struct decoding. `parseReview` rejects a raw response that is not valid UTF-8 (encoding/json would otherwise silently replace invalid bytes with U+FFFD), and the new `validateObjectFields` walks the top-level object with the token decoder: keys are compared on their unescaped JSON text, only the exact prescribed names `verdict`/`findings` pass (case variants such as `Verdict` are unknown fields even though the struct decoder matches names case-insensitively), and any repeated key is rejected from the collected counts even when both occurrences carry the same value. Conflicting duplicate verdicts cannot survive in any order because the duplicate decision is made from key counts before any field value is decoded. An escaped spelling of a prescribed name (`"\u0076erdict"`) remains a valid single key, since it is the same JSON string. Everything preserved unchanged: the single-object contract with required non-null fields, wrong-type and unknown-field rejection (`DisallowUnknownFields`), second-value and trailing-data rejection, empty/Markdown/non-object rejection, `domain.Review.Validate()` as the only place with semantic verdict/findings rules (`internal/domain` still imports only `errors` and `strings`), and the technical adapter error taking precedence over any formally valid response (`feature.go` returns the terminal review error before parsing; behavior unchanged).
- Task 8 tests: engine-level `TestParseReviewRejectsAmbiguousKeys` (duplicate verdict and findings with same and different values, conflicting verdicts in both orders, escaped duplicates, capitalized/uppercase fields, case variant before the exact name), `TestParseReviewRejectsTruncatedData` (no closing brace, unterminated verdict value, unterminated findings array), `TestParseReviewRejectsUnknownVerdictValues` (unknown verb, capitalized approve, underscore variant, empty verdict), and new `TestParseReviewStrict` rows for invalid UTF-8 in the verdict, a finding and an unknown field, plus the escaped-field-name and escaped-U+FFFD-in-finding acceptance rows. Run-level `TestRunPrefersTechnicalErrorOverValidApprove` (valid approve delivered together with an adapter error → `failed`/`review failed`, raw infrastructure text not leaked, approval discarded, exactly one develop/check/review call, failed review record last in history) and `TestRunInvalidVerdictEndsRunWithoutFixOrRetry` (eight invalid responses — duplicate keys, case-variant field, truncated JSON, Markdown wrapper, unknown verdict, approve with findings, invalid UTF-8 — each ends `failed`/`invalid review` with exactly one pass of every stage, zero fix records despite an unused fix budget of 2, no verdict stored in the result). Domain `TestReviewValidation` gained exact-case and variant verdict rows, and `domain/review.go` documents that verdict names compare exactly with no wire-format knowledge in the layer.
- Task 8 validation evidence: `go test -count=1 ./internal/domain ./internal/engine` passes; `make check build` passes (check-docs guard, gofmt clean, go vet ./..., go test ./..., build). One failure during development was in the new test table (an escaped U+FFFD placed in the verdict value instead of a finding made the verdict semantically unknown) and was fixed; no pre-existing failures appeared. `git diff --check` clean. The updated plan stays uncommitted for the reason recorded for Tasks 1–7: `docs/` is local-only and force-adding its contents is forbidden by this plan.
- Task 9: `engine.Run` was split into small internal stage operations with clear responsibilities — `prepare` (validation, immutable baseline capture, pre-run stability, the skipped-checks warning before the first planner call), `planStage` (single planning pass with a post-call stability probe), `implementStage` (initial writing attempt with a post-write `Verify`), `captureAttempt` (one immutable expected snapshot plus the derived comparison and the change decision by snapshot identifiers), `executeChecks` (ordered commands under engine control), `reviewStage` (review call, freshness probe, strict verdict parsing), `finalizeResult` (final gate plus domain acceptance) and `fixAttempt` (the writing fix hand-off) — all methods on one plain `runState` value struct. The sequential algorithm and its transitions stay explicit in `Run`; no workflow framework, interfaces or file splits were added. The only redundant workspace check removed was the attempt-loop-start `Verify`, which directly repeated either the post-implement `Verify` (first iteration) or `fixAttempt`'s final `Verify` (later iterations) with no intermediate mutation or external call; every stage-boundary check is preserved (pre-run, post-plan, post-implement, before/after each check command, after review, final gate, post-fix). The review verdict is now written directly into its own reserved history record (`record := len(s.history)` before the reviewer call; `s.history[record].Review`/`.Failed` afterwards) instead of scanning the whole history. After the Tasks 3–8 contract changes the only remaining dead structure was the empty `DeveloperResult`, which now carries the executor's brief `Summary` as informational output — the engine never reads it, and `TestRunRejectsAttemptWithoutChanges` was extended so an executor claiming a full implementation in the summary is still `rejected` when the snapshot comparison shows no changes; with that, no unused fields or duplicate structures remain (verified by a production-code field-reference sweep). `cli.Version` (mutable global) was deleted; `cli.Run` takes `version` as an explicit parameter, and the composition root passes its existing `main.version` variable (still `-ldflags`-overridable) — `TestCLI` proves help, version and doctor behavior unchanged, with doctor only running `exec.LookPath` (locating, never executing). CLI quality rules and engine layering were re-verified via `go list` imports: CLI contains only report formatting and the state→exit-code mapping; the engine imports only stdlib plus `internal/domain` (no `os/exec`, no Git adapter, no provider knowledge). `internal/engine/ports.go`, `internal/cli/report.go`, `internal/cli/report_test.go` and `cmd/diffmill/main_test.go` from the Files list needed no modification because no port, report format or CLI test contract changed.
- Task 9 validation evidence: `go test -count=1 ./...` passes (all five packages), `go test -count=1 -race ./...` passes, `make check build` passes (check-docs guard, gofmt clean, go vet ./..., go test ./..., build), `git diff --check` clean, and `go list` confirms the architectural invariants. Changed files are exactly the seven that needed edits from the Task 9 Files list. One editing mistake during development (a bad anchored replacement that briefly removed the `doctor` function header in `internal/cli/cli.go`) was caught immediately by build/vet and repaired; no behavioral failures appeared. The updated plan stays uncommitted for the reason recorded for Tasks 1–8: `docs/` is local-only and force-adding its contents is forbidden by this plan.
- Task 10: the behavioral regressions now assert real outcomes instead of helper calls or internal read counts. `TestFeatureFixesThenApproves` keeps its nine-stage scenario and additionally records the actual incoming `ReviewRequest`s, proving for each reviewer call the original task, the exact plan, a full diff relative to the original `hello` baseline (`-hello` plus the attempt-specific addition, the first review never leaking the later attempt) and exactly the passed check results of the current pass, together with before/after equality of HEAD, the branch reference and the real index tree, the final file content, `changed: greeting.txt`, `accepted` and exit 0. `TestFeatureKeepsBaselineAcrossAttempts` and `TestFeatureRejectsFixWithoutProgressAgainstPreviousSnapshot` were rebuilt as real engine runs through `cli.Run` with the production Git adapter: different attempts now change different files (the first review and the fix context are limited to the first attempt, the approving review and the changed-path line carry both changes against the original baseline), and a fix without progress is rejected ("fix made no changes") with exactly implement+one fix, no new review, no further attempt and the previous changes still reported. The useful low-level adapter property behind the old fix-without-progress check (two captures of an unchanged working copy yield the same snapshot identifier and an empty comparison) moved to the adapter suite as `TestSnapshotIDsEqualWhileWorkingCopyUnchanged`, so no adapter-level check is duplicated as an end-to-end scenario. Count-based test workspaces were eliminated: `gatedWorkspace` now fires its one-shot cancellation triggers by observable workflow state (first snapshot/verification after the attempt was written, first verification after the reviewer approved) instead of `cancelOn` ordinals, `failingWorkspace` arms its snapshot failure by the written state instead of `snapshotFrom`, and `TestRunCapturesSnapshotOnceAndDerivesDiffFromIt` was renamed to `TestRunDerivesDiffFromCapturedSnapshot` with order-based assertions (diff requested only after, and exactly for, the captured snapshot; every check/review record bound to the one expected snapshot ID), so no expected behavior is tied to internal working-tree read counts anymore. Budget regressions: `TestRunSucceedsWithoutFixes`, `TestRunBudgetExhaustedByReviewerRejections`, `TestRunBudgetExhaustedByFailedChecks` and `TestRunMixedCycleExhaustsCommonBudgetWithoutThirdFix` pin implement+Fix+Fix phase sequences, per-attempt check passes and the absence of any third fix for the shared budget of two. The old pre-existing-error claim is regressed explicitly by `TestRunExecutorClaimOfPreexistingErrorDoesNotPassCheck` (executor summary claims the failure pre-existed; the non-zero exit stays failed, no review runs, rejected). Acceptance impossibility is pinned at both layers: domain rows for a stale snapshot with skipped checks (failed, never unverified) and for empty diff + missing review + stale snapshot together, plus engine-level `TestRunApprovalOverChangedSnapshotIsNeverUnverified`. Partial-implement preservation: engine-level `TestRunPartialImplementErrorKeepsWrittenStateAndStops` and integration-level `TestFeaturePartialImplementErrorPreservesPartialWrite` (real file kept, HEAD/index untouched, no check/review call, safe reason without raw error text). Display safety: `TestReportShowsChangedPathsOnFailureWithoutRawDiagnostics`, `TestReportDisplaysSpecialAndControlCharacterPathsVerbatim` (paths printed verbatim, including tabs, newlines and ANSI escapes, with the report structure intact) and the end-to-end `TestFeatureReportDisplaysSpecialCharacterPaths`. `memoryWorkspace.Diff` now returns typed changed paths so rejection results can be asserted to keep the attempt comparison. No production code changed.
- Task 10 validation evidence: `make check build` passes (check-docs guard, gofmt clean, go vet ./..., go test ./..., build); `go test -count=1 ./...` passes (all five packages); `go test -count=1 -race ./...` passes; `go test -count=1 ./cmd/diffmill -run TestFeatureFixesThenApproves -v` passes (nine-stage scenario); `git diff --check` is clean. One development failure (a nil one-shot map in the reworked `gatedWorkspace`, caught by a panic in the cancellation subtests) and one unused import were fixed before the final runs; no pre-existing failures appeared. Changed files are a subset of the Task 10 Files list (`internal/cli/cli_test.go` needed no modification). The updated plan stays uncommitted for the reason recorded for Tasks 1–9: `docs/` is local-only and force-adding its contents is forbidden by this plan.
- Task 11 (documentation actualization): `docs/architecture.md` gained the actual M1 ports section (Checker: one call executes exactly one configured command, ordered `CheckSpec` list, checker required only when checks are configured; Workspace: Baseline/Verify/Snapshot/Diff with typed `Comparison{Diff, ChangedPaths}` derived from the recorded snapshot tree without re-reading the working copy, no `Unchanged` method — change proven by comparing tree identifiers) and the layer table now names check-order control and the adapter's root-level snapshot/diff responsibility. `docs/contracts.md` §3/§7 replaced the stale mutable pre-attempt snapshot model with the immutable expected snapshot per attempt, progress measured against the last confirmed snapshot of the previous attempt, freshness re-verification points (before/after each check command, after review, before fix hand-off, final gate), structured binary detection, NUL-separated paths, nested-launch repository-wide control with Git env isolation, and the explicit guarantee boundary (stage-boundary checks are not full isolation from concurrent writes; no workspace locking). §4 records engine-controlled sequential checks (stop after the first failing or technically unavailable command, restart from the first after fix, no `skipped` for a configured command, technical launch error does not consume the fix budget), the no-checks path with the pre-planning warning, and the bounded 16 KiB UTF-8-safe fix diagnostics with raw streams kept in history. §5 records the strict verdict validation (duplicate keys rejected even with equal values, exact-case field names, escaped representations, invalid UTF-8 rejected, adapter error precedence). §6 records the unified cancellation/timeout classification (context checked after every external call even on success, killed child Git process classified as cancellation, `interrupted`/exit 130 vs `timeout`/`failed`/exit 1, no accepted/unverified after cancellation, safe-reason whitelist). `docs/ralphex-lessons.md` matrix was remapped to actual Go assertions: the three stale references to `TestRunPassesBoundedCheckContextWithoutStaleReviewFindings` (RL-002/010/015) were replaced with `TestRunMixedChainPassesExactReasonForEachFix`, `TestRunAssemblesFixDiagnosticsFromStreamsWhenAuxiliaryFieldEmpty`, `TestRunKeepsRawHistoryAndBoundedExecutorContext`, `TestRunUtf8TailStaysValidAtLimitBoundary`; RL-003 gained `TestRunExecutorClaimOfPreexistingErrorDoesNotPassCheck`; RL-009 gained `TestParseReviewRejectsAmbiguousKeys`/`RejectsTruncatedData`/`RejectsUnknownVerdictValues` and `TestRunPrefersTechnicalErrorOverValidApprove`; RL-011 gained `TestRunPartialImplementErrorKeepsWrittenStateAndStops`, `TestFeaturePartialImplementErrorPreservesPartialWrite`, `TestFeatureCancellationPreservesPartialWrite`; RL-015 gained the `TestFeatureFixesThenApproves` incoming-`ReviewRequest` assertions. A sweep of every `Test…` reference across the live docs against actual `func Test…` declarations confirmed no other stale names remain (the only remaining hits are historical Execution Notes records, which describe their own time accurately). Confirmed behavior, architectural limitations and future-stage scenarios stay separated (matrix header, contracts §8, architecture future-stages section, mvp M2–M5). Root `README.md` describes only implemented capabilities (snapshot-bound acceptance, engine-ordered checks, bounded diagnostics, strict verdicts, cancellation classification, whole-repository control from any subdirectory) and limitations (no real adapters, stage-boundary checks not full isolation), with no mandatory links to local docs. `docs/README.md` and `docs/mvp.md` reflect the completed M1.1 stabilization; the readiness status was updated only after the acceptance criteria were confirmed by the passing validations below.
- Task 11 validation evidence: `make check build` passes (check-docs guard, gofmt clean, go vet ./..., go test ./..., build); `go test -count=1 ./...` passes (all five packages); `go test -count=1 -race ./...` passes; `go test -count=1 ./cmd/diffmill -run TestFeatureFixesThenApproves -v` passes (nine-stage scenario); `go list` confirms the invariants (domain imports only `errors`/`strings`; engine imports stdlib plus `internal/domain`, no `os/exec`, no adapters; CLI imports engine/domain; adapter imports engine; no external dependencies); `git diff --check` clean; `git ls-files -- docs/` empty with `check-ignore` confirming the `/docs/` rule; all local documents and both plans preserved on disk; `~/Developer/pi-toolkit` clean at `2a8206de64419e54db4c1a67bb0edb5e1b9bc9fd` (never modified); no real AI agents, network or API keys were used — all tests run on fake ports and temporary Git repositories. Tracked-file delta of this task: root `README.md` only; all `docs/` edits stay local for the reason recorded for Tasks 1–10 (force-adding ignored docs is forbidden by this plan).
- Task 11 final M1.1 report — fixed defects by identifier with supporting tests: **M11-01** docs tracked in Git → untracked by owner-authorized `cd002f3`, regression `Makefile:check-docs` verified on an isolated fixture (RL-019); **M11-02** independent diff/snapshot → one immutable snapshot source, regressions `TestSnapshotDiffDescribesOnlyCapturedState`, `TestRunDerivesDiffFromCapturedSnapshot`, `TestFeatureKeepsBaselineAcrossAttempts`; **M11-03** nested launch → whole-repository control, `TestAdapterControlsWholeRepositoryFromNestedDirectory`, `TestFeatureRunFromNestedDirectoryControlsWholeRepository`, `TestFeatureRejectsPreexistingChangeInNeighboringDirectory`, `TestAdapterIgnoresPlantedIndexEnvironment`; **M11-04** 16 KiB bypass via raw streams → bounded `CheckFailure` context, `TestRunKeepsRawHistoryAndBoundedExecutorContext`, `TestRunAssemblesFixDiagnosticsFromStreamsWhenAuxiliaryFieldEmpty`, `TestRunUtf8TailStaysValidAtLimitBoundary`, `TestReportDoesNotLeakDiagnostics`; **M11-05** late `checks: skipped` warning → pre-planning emission, `TestRunWarnsNoChecksBeforePlanning`, `TestRunWarnsAboutSkippedChecksBeforePlanning`; **M11-06** cancellation as plain error → unified classification, `TestRunCancellationInsideDependencyCalls`, `TestRunCancellationDuringWorkspaceCalls`, `TestRunDeadlineExpiryInsideSuccessfulDependencyCall`, `TestFeatureCancellationPreservesPartialWrite`; **M11-07** batch checker → engine-ordered single-command checks, `TestRunStopsAfterFirstFailingCheckAndRestartsFromFirstAfterFix`, `TestRunStopsRemainingCommandsWhenCheckMutatesWorkspace`, `TestRunChecksAllCommandsAndStopsReviewAfterFailure`; **M11-08** diff-text path parsing → typed `ChangedPaths` from machine format, `TestChangedPathsSurviveSpecialCharacters`, `TestRunDerivesDiffFromCapturedSnapshot`; **M11-09** substring binary detection → structural detection, `TestDiffRejectsRealBinaryChanges`, `TestDiffTreatsBinaryMarkersInTextAsText`; **M11-10** ambiguous JSON verdicts → strict validation, `TestParseReviewRejectsAmbiguousKeys`, `TestParseReviewRejectsTruncatedData`, `TestParseReviewRejectsUnknownVerdictValues`, `TestRunInvalidVerdictEndsRunWithoutFixOrRetry`, `TestRunPrefersTechnicalErrorOverValidApprove`; **M11-11** weak behavioral tests → real outcome assertions, `TestFeatureFixesThenApproves` (nine stages, incoming requests, HEAD/index equality), `TestFeatureRejectsFixWithoutProgressAgainstPreviousSnapshot`, budget regressions `TestRunSucceedsWithoutFixes`/`TestRunBudgetExhaustedByReviewerRejections`/`TestRunBudgetExhaustedByFailedChecks`/`TestRunMixedCycleExhaustsCommonBudgetWithoutThirdFix`, `TestRunExecutorClaimOfPreexistingErrorDoesNotPassCheck`; **M11-12** duplicates/unused contracts/global state → `Run` stage operations, single `FixContext`, explicit version parameter, verified by `go list` and `TestCLI`; **M11-13** contradictory M1 status → mvp.md now records M1.1-complete readiness. Remaining limitations: snapshot/freshness checks at stage boundaries are not full isolation from concurrent working-copy writes and there is no workspace locking; real agent adapters, persistence/resume (M3), YAML/model configuration (M4), evidentiary non-regression pass (M5) are future stages and are documented as such; `docs/` and this plan stay local-only and are not committed by design. M1 is ready for acceptance; execution stops before M2.
