# Ralphex lessons for Diffmill

## Status and boundaries of the study

The document is based on the local `~/Developer/pi-toolkit/` repository, revision of `2a8206de64419e54db4c1a67bb0edb5e1b9bc9fd` (verified through `git rev-parse`). Researched:

- `docs/ralphex.md` — User contract planning, execution, diagnostics and review;
- `extensions/ralphex/index.ts`, `process.ts`, `diagnostics.ts`, `worker-logs.ts`, `model-config.ts`, `plan.ts`;
- `extensions/ralphex/prompts.ts`, `extensions/plan/index.ts`;
- `extensions/lib/process-tree.ts`;
- `tests/ralphex.test.ts`, `tests/ralphex-process.test.ts`, `tests/ralphex-worker.test.ts`, `tests/ralphex-claude.test.sh`;
- historical versions and corrections through `git log` and `git show`.

Prior to migrating to TypeScript, the relevant tests were in `tests/ralphex.test.mjs`, `tests/ralphex-process.test.mjs`, `tests/ralphex-worker.test.mjs`, `tests/process-tree.test.mjs` and `tests/diagnostics-retention.test.mjs`. Migration recorded by the `2d94d26` Committ and does not change the meaning of regression scenarios.

Ralphex is a source of proven operational limitations, not a Diffmill architecture template or feature set. Below are clearly divided: **confirmed problem**, **Ralphex protection mechanism** and **risk-taking**, which should not be impersonated as an incident. `pi-toolkit` has not changed.

## Lesson format

Each lesson has a stable `RL-NNN` ID and fields: problem and root cause, source, Ralphex solution, relevance to Diffmill, prevention method, implementation stage and regression scenario. Code references indicate the exact path and function or name of the test.

## Confirmed lessons

### RL-001 — Baseline between attempts

- **The problem and the root cause:** baseline commit captured inside a cycle of attempts. After a successful change, the first attempt could leave an unclosed checkbox, and the second - only close it in an ignored plan; comparison with the new `HEAD` was mistakenly reported `no new commit`.
- **Source:** `4d1fdad`; `extensions/ralphex/index.ts`, `executePlan`; `ralphex retry passes without a new commit when a previous attempt already committed` and `ralphex task fails after retry when no attempt creates a commit` tests (historically `tests/ralphex.test.mjs`, now) `tests/ralphex.test.ts`).
- **Ralphex decision:** Save `before = head(root)` once on the Task until the cycle of attempts; additionally save the diagnostic logs of each attempt.
- **Relevance for Diffmill:** The original run baseline and the snapshot before a separate writing attempt are different values; mixing results in loss of change or false lack of progress.
- **Prevention:** In Engine, the immutable baseline is stored separately from `previous attempt snapshot` and compare each result to the correct value.
- **Stage:** M1.
- **Regression scenario:** two attempts to change different files - the final diff contains both changes from the original baseline; fix without new change with a blank shared diff receives `rejected`.

### RL-002 — Diagnostics for a failed command

- **The problem and the root cause:** Only the final failure marker was transmitted to repeat, so the actual verification command and compiler error disappeared.
- **Source:** commit `f6a8b61`; `extensions/ralphex/process.ts`, `lastFailedToolOutput` and `workerDiagnostic`; test `retry diagnostic includes the failed validation command and output, not just the final marker`.
- **Ralphex decision:** extract the last erroneous tool record, combine the output command and tail with `taskFailures` causes, limit the diagnostic fragment.
- **Relevance for Diffmill:** fix should get `argv`, exit and limited current stdout/stderr, rather than the general text "checked failed"».
- **Prevention:** The typed correction context stores only the current verification error; the history of attempts remains a separate structure.
- **Stage:** M1 for context transfer; M2 for real-world process adapters.
- **Regression scenario:** Check returns `flutter analyze`, non-zero exit and `const_with_non_const`; next Developer gets all three parts.

### RL-003 — Pre-existing errors are not a successful outcome

- **The problem and the root cause:** The prompt could allow the executor to declare a non-zero exit an old mistake, although objective verification has not changed.
- **Source:** `3d61df1`; `extensions/ralphex/prompts.ts`; `ralphex tolerates pre-existing validation failures` test in `tests/ralphex.test.ts`.
- **Ralphex decision:** to maintain the observed error and allow it to continue only in an explicitly agreed process, without substituting the word agent for the result of the verification.
- **Relevance for Diffmill:** strict M1 policy: non-zero exit of a given test is not a success; proof of no regression is a separate future possibility.
- **Prevention:** Engine accepts only actual successful exit and does not implement automatic non-regression pass.
- **Stage:** M1; evidential comparison - M5.
- **Regression scenario:** check steadily drops, agent says "error existed before"; condition does not `accepted`.

### RL-004 — A silent worker and two watchdogs

- **The problem and the root cause:** The absence of stdout/stderr could mean a hovering worker, but an active long instrument also does not give a conclusion. One common timer gives a false positive or misses the hovering instrument.
- **Source:** commits `b4f6c19` and `7361f0f`; `extensions/ralphex/process.ts`, `runEventWorker`; tests `watchdog kills silent worker` and `silent active tool is not idle, but separate tool deadline is enforced`.
- **Ralphex decision:** Inactivity watchdog only works outside of active tool calls; separate `RALPHEX_WORKER_TOOL_TIMEOUT_MS` limits tool duration; `processTree.stop()` is called when triggered.
- **Relevance for Diffmill:** The silence of the instrument is not considered to be an agent’s hanging; a overall deadline, inactivity watchdog and tool deadline are needed.
- **Prevention:** - fix three independent policies and observed status of active instrument up to M2.
- **Stage:** M2.
- **Regression scenario:** Silent worker terminates by inactivity timeout; active tool survives the inactivity window but ends with a separate tool timeout.

### RL-005 — Stopping the whole process tree

- **The problem and the root cause:** Parent-only completion left detached descendants, inherited pipes and processes ignoring SIGTERM.
- **Source:** committ `7361f0f`; `extensions/lib/process-tree.ts`, `processTree`; tests `watchdog kills detached tool descendants too`, `timeout kills detached descendants after early leader exit and inherited pipes`.
- **Ralphex decision:** detached leader, listing descendants through `ps`, SIGTERM to the entire group and address PID, then SIGKILL after grace period; Windows uses `taskkill /T /F`.
- **Relevance for Diffmill:** The future process adapter must complete the tree, not just `cmd.Process`; the domain engine does not need to know the OS commands.
- **Prevention:** Separate process port and controlled escalation TERM → KILL with enumeration error diagnostics.
- **Stage:** M2.
- **Regression scenario:** The detached child ignores SIGTERM; after the grace period, he is not alive, and the outcome ends in a technical error / timeout.

### RL-006 — Early closing of stdin and EPIPE

- **The problem and the root cause:** a short command could close the stdin before completing the recording of a large query; EPIPE mistakenly looked like failure, although the command ended successfully. Conversely, the mandatory request could not have been submitted in full.
- **Source:** commit `c831df4`; `extensions/ralphex/process.ts`, `runCommand`; `tests/ralphex-process.test.ts`, test `runCommand handles commands that close stdin immediately`.
- **Ralphex decision:** listen to the stdin error and do not turn the expected EPIPE into a new exit after successful completion of the short process.
- **Relevance for Diffmill:** Distinguish between the expected early closure of stdin in a short command and the incomplete transmission of a mandatory request to an agent.
- **Prevention:** Adapter captures the fact of full transmission/flow error and does not mask an incomplete request.
- **Stage:** M2.
- **Regression scenario:** The process immediately comes out with code 0 at large stdin is not a failure; the process that has not received a mandatory request remains a technical error.

### RL-007 — Exit 0 does not guarantee worker success

- **The problem and the root cause:** The provider could return `stopReason=error` or `aborted`, stream error, automatic retry exhaustion, or provider error exit 0.
- **Source:** `extensions/ralphex/process.ts`, `runPiWorker`, handlers `message_end`, `message_update`, `auto_retry_end`; tests `${reason} JSON with exit zero is a worker failure`, `retry exhaustion and aborted without a message retain their cause`, `opencode error JSON with exit zero is a worker failure`.
- **Ralphex decision:** Expose `workerError` from terminal events and check it in `taskFailures` before the result is accepted.
- **Relevance for Diffmill:** Process success, payload validity and acceptance of the result – different conditions.
- **Prevention:** Typed adapter result includes exit and terminal error; Engine handles the error to JSON/domain-.
- **Stage:** M1 contract; M2 real service providers.
- **Regression scenario:** Correct JSON, along with terminal error, does not cause fix/review and terminates as `failed`.

### RL-008 — Temporary Recovery Does Not Equal Terminal Failure

- **The problem and the root cause:** An intermediate error event could be recorded as final, although a subsequent attempt by the provider successfully gave an answer; conversely, `auto_retry_end success=false` or aborted without a final message cannot be considered a recovery.
- **Source:** `runPiWorker` and `runOpenCodeWorker` in `extensions/ralphex/process.ts`; tests `intermediate error followed by successful response is recovered` and `opencode text and tool events feed progress, activity, and recover transient errors`.
- **Ralphex decision:** Late successful response clears temporary error; final error/retry exhaustion is retained.
- **Relevance for Diffmill:** The adapter must return a confirmed flow state, not the last random recording.
- **Prevention:** Distinguish between transient diagnostics and terminal results in a port.
- **Stage:** M2.
- **Regression scenario:** a temporary error, then a valid final answer is success; aborted without a final answer — `failed`.

### RL-009 — Invalid final event stream

- **The problem and the root cause:** A damaged record, an empty response, a truncated JSON or no final result could have passed as a successful exit 0; an incomplete diagnostic event should not disrupt the processing of the full result.
- **Source:** `extensions/ralphex/process.ts`, `consume`, `runPiWorker`, `runOpenCodeWorker`; tests `malformed worker records do not discard valid text or clear a failure`, `empty response reports all unmet completion conditions`, `opencode run without assistant text is not a success`.
- **Ralphex decision:** Malformed event stays in stdout for diagnostics; empty/non-text final answer gets an error; lack of mandatory final response is not masked.
- **Relevance for Diffmill:** Structured results must be validated rigorously and diagnostic events tolerated.
- **Prevention:** divide parser diagnostics and parser final result; reject empty or ragged total prior to domain acceptance.
- **Stage:** M1 strict contract; M2 protocol providers.
- **Regression scenario:** A damaged intermediate record does not delete the subsequent valid text; an empty result is `failed` without panic.

### RL-010 — Preserve the reason for a retry

- **The problem and the root cause:** When repeated, the final `TASK_FAILED` marker displaced the command, stdout, stderr and cause of the error.
- **Source:** committ `f6a8b61`; `workerDiagnostic`, `lastFailedToolOutput`; test `retry diagnostic includes the failed validation command and output, not just the final marker`.
- **Ralphex decision:** Combine the causes of task failure, worker error, exit, log path, failed tool output, assistant tail and stderr tail.
- **Relevance for Diffmill:** The actual context of the fix should be reproducible and limited, without replacing the history of attempts.
- **Prevention:** Separate `AttemptResult` and `FixContext`; diagnostic limit and safe serialization.
- **Stage:** M1.
- **Regression scenario:** The next attempt sees the command and a specific compiler error, but does not get outdated reasons for past passes.

### RL-011 — Partial work and retry

- **The problem and the root cause:** A worker could change files and end in an error; automatic continuation without saving a state risked repeating an already completed action or destroying useful work.
- **Source:** `executePlan` `extensions/ralphex/index.ts`, `taskFailures`, `workerDiagnostic`; tests `ralphex retry passes without a new commit when a previous attempt already committed` and `both attempts retain private redacted logs`.
- **Ralphex decision:** Save changes, separate logs of attempts and run only a limited fresh retry with diagnostics; do not roll back the working copy automatically.
- **Relevance for Diffmill:** A technical error should not automatically repeat the implementation; partial changes must remain available to the person.
- **Prevention:** terminal `failed`/`interrupted` stops workflow, baseline does not change, recovery is explicitly contracted.
- **Stage:** M1 safety; safe resume - M3.
- **Regression scenario:** implement changes the file and returns an error; the file is saved, the second implement does not automatically start.

### RL-012 — Generated files and too narrow exceptions

- **The problem and the root cause:** Specific generated SwiftPM lockfiles created noise; a hard name exception hides real changes to other projects.
- **Source:** committ `21c5005`; `extensions/ralphex/index.ts`, `dirtyPaths`; test `ralphex ignores only untracked Xcode SwiftPM lockfiles`.
- **Ralphex decision:** Temporarily ignore only two known untracked positions, but not tracked changes or other paths.
- **Relevance for Diffmill:** product should not receive design-specific exceptions until proven necessary; general Git rules are better than explicit lists.
- **Prevention:** apply the Git rules, consider ignored/untracked under a Workspace contract and not hide a new unignored file.
- **Stage:** M1.
- **Regression scenario:** new unignored generated file is included in diff; ignored file is not included; no exceptions by technology or name.

### RL-013 — Secrets and log retention

- **The problem and the root cause:** Secrets fell into JSON-shielded strings, nested diagnostic records, env and uncontrollably stored logs.
- **Source:** committee `7361f0f`; `extensions/ralphex/diagnostics.ts`, `redactValue`/`redactDiagnostic`, `worker-logs.ts`, `createWorkerLog`/`pruneWorkerLogs`; tests `redaction preserves JSON...` and `retention removes only old completed attempts...` (historically `.mjs`).
- **Ralphex decision:** Recursive best-effort redaction before serialization, private directories `0700`, files `0600`, default retention 7 days, protection from symlink/foreign logs.
- **Relevance for Diffmill:** A standard CLI report should not print raw diagnostics; attempts require limited storage and minimization of sensitive data.
- **Prevention:** Clear data to JSON, limit tails, separate logs by attempt, close rights and document best-effort limitation.
- **Stage:** M2–M3; secure reporting contract begins at M1.
- **Regression scenario:** Synthetic secret in stderr/JSON/env is missing from standard report and redacted log; old active/foreign/symlink log is not deleted.

### RL-014 — Priority and trust of model configuration

- **The problem and the root cause:** Model settings could be lost, project config applied without trust or replaced by hidden fallback.
- **Source:** commits `72285cc` and `21c5005`; `extensions/ralphex/model-config.ts`, `resolveModelConfig`; test `ralphex model config resolves global, project, and one-run precedence`.
- **Ralphex decision:** clear priority global → trusted project → one-run override; lack of model or auth stops workflow; fallback is not hiding.
- **Relevance for Diffmill:** The M4 should have a deterministic model choice, no secrets in the YAML and no quiet replacement.
- **Prevention:** select the composition root/adapter configuration, validate absence and trust prior to run.
- **Stage:** M4.
- **Regression scenario:** explicit override defeats config; untrusted project does not override global; missing model is a clear mistake.

### RL-015 — Fresh session and full context

- **The problem and the root cause:** Reusing a session or passing only a short token made the result dependent on the hidden history and lost the task, plan, diff, and topical remarks.
- **Source:** `docs/ralphex.md`, `executePlan`, `runPiWorker`, `runOpenCodeWorker`; `ralphex opencode engine executes a task through one synthetic retry...` and retry diagnostics tests.
- **Ralphex decision:** Every worker runs `--no-session`/without `--continue`; retry gets new prompt with diagnostic context.
- **Relevance for Diffmill:** Each port call must receive a task, plan, full diff and current check/review result explicitly.
- **Prevention:** not dependent on session state; typed requests contain full mandatory context.
- **Stage:** M1 contract; M2 adapters.
- **Regression scenario:** Fresh session gets the original task and plan; fix gets only the current reason and actual full diff.

### RL-016 — Prompts need to check real interfaces

- **The problem and the root cause:** assumptions about signatures, call paths and available tools led to plans that could not be implemented.
- **Source:** commits `a150bcb` and `6ba2f9f`; `extensions/plan/index.ts`, `RALPHEX_PLAN_INSTRUCTIONS`; tests `interactive Ralphex planning checks call paths, prerequisites and behavioral evidence`, `planning prompts request a task-specific slug...`.
- **Ralphex decision:** Planner must read real files, trace interfaces, fix dependencies and not ask about what is visible from the repository.
- **Relevance for Diffmill:** Architectural documents and Task should refer to the actual API, not the desired calls.
- **Prevention:** before implementation, check the signatures and the calling code; in a conflict - fix the adjustment of the plan, do not guess.
- **Stage:** M1.
- **Regression scenario:** A plan with a missing interface is identified before the code; Files/actions is updated with cause or questioned about material ambiguity.

### RL-017 — Copying of Demonstration Values

- **The problem and the root cause:** The slug/value sample in prompt could be copied instead of output from a specific task.
- **Source:** committ `b700cb1`; `extensions/ralphex/naming.ts`, `planSlug`; test `planning prompts request a task-specific slug without anchoring on a sample`.
- **Ralphex decision:** prompt requires semantic slug of the current problem and the test prohibits anchoring on sample `publish-android-app-bundle`.
- **Relevance for Diffmill:** templates and fake data should not become production behavior or test expectations without reference to the task.
- **Prevention:** Formulate mandatory limits separately from demonstration values; check prompt for lack of sample anchoring.
- **Stage:** M1 for plans and tests; M2 for role prompts.
- **Regression scenario:** A plan for another task gets its own names and meanings, not a demo slug.

### RL-018 — Baseline in a repository without HEAD

- **The problem and the root cause:** Execution required a commit baseline, but the new Git repository could have been unborn.
- **Source:** commit `1abcca2`; `extensions/ralphex/index.ts`, `ensureExecPreflight`; tests `ralphex preflight creates a baseline commit for an unborn repository` and `...when all files are ignored`.
- **Ralphex decision:** Automatically create an initial commit of non-ignored files or empty commit.
- **Relevance for Diffmill:** This is a well-known Ralphex solution, but Diffmill in the M1 deliberately doesn't create HEAD automatically: run without HEAD is deflected.
- **Prevention:** check `HEAD` to planner and return understandable `failed` without changing the repository.
- **Stage:** M1.
- **Regression scenario:** repository without HEAD deflects to first executor; no automatic initial commit.

### RL-019 — Local documents entered Git despite an ignore rule

- **Confirmed fact:** root `docs/` It should have been local, but six files — `docs/README.md`, `docs/architecture.md`, `docs/contracts.md`, `docs/mvp.md`, `docs/ralphex-lessons.md` and `docs/plans/2026-12-29-implement-m1-clean-engine-with-ralphex-lessons.md` — were tracked during the implementation of M1. In the previous local history, a plan and lessons were added to `8832816`, the remaining four documents, in `6722bc8`. Removal from index in `cd002f3` left documents available through ancestors. After local cleaning of unpublished revisions, the documents are saved to disk and `git rev-list --count --all -- docs/` returns 0. Old identifiers are used to identify the incident, they are no longer in the history of the main.
- **Addition mechanism (not confirmed):** The specific operation that entered the files in the index is not installed. The `/docs/` rule has been present in `.gitignore` since the beginning of the project, so a mass-produced `git add -A` for untraceable paths would respect it. Possible candidates are `git add -f` of individual files, addition before the rule appears, explicit `git add docs/...`; none is confirmed by a source, and an unconfirmed reason is not declared established.
- **Source:** rule `/docs/` in `.gitignore` Diffmill and history `git log -- docs/`; For comparison, the Ralphex source in the revision `2a8206de64419e54db4c1a67bb0edb5e1b9bc9fd`: `extensions/ralphex/index.ts`, `commitCompletedPlanMove` purposefully `git add -f` The plans directory may be ignored even when the active plan is already tracked `ensureExecPreflight` apply `git add -A` Only in an unborn repository with respect to the rule of ignoring.
- **Ralphex decision:** Under the Ralphex contract, plans are stored in a repository and forcibly added when finalizing the “move completed plan”; it does not have protection in the spirit of “plans strictly local”. For Diffmill, this is a conscious discrepancy: completed plans remain local files, and forced additions are prohibited even for the sake of external automation.
- **Relevance for Diffmill:** Ignorance rule is not protection; `docs/` locally only contract must be backed by an observable index state check, not just a security check `.gitignore`.
- **Prevention:** a separate `check-docs` target in `Makefile` connected to `make check`: `git ls-files -- docs/` and `git log -1 --full-history --format=%h HEAD -- docs/` must return an empty output; the error of the Git request itself is interpreted as a failure of verification, not as a lack of files; verification does not require local documents and takes place on a clean clone. Automatic addition of ignored plans is prohibited, including external automation finalization operations; `.gitignore`, local files and Git history are not changed by verification.
- **Stage:** M1.1 (stabilization of M1).
- **Regression scenario:** on an isolated Git test fixture, `make check-docs` passes in the absence of traceable documents and ends with an error with clear diagnostics when the tracked file is in the root `docs/`; failure of the Git request itself outside the repository also ends in an error, not silence.

## What we deliberately leave behind

The following Ralphex solutions are not Diffmill contracts: mandatory task commits and requirements `feat: ...` for each worker; plan management via checkbox; automatic creation HEAD; specific `<<<RALPHEX:...>>>` marker TypeScript-Workshops; a separate set of additional retry/review Partial selection and move completed plan; project-specific SwiftPM exclusions; dependency on Claude wrapper and specific Pi/OpenCode JSON envelope. Diffmill uses its own domain states, ports and acceptance rules. Real Pi/Claude adapters, watchdog, process-tree and provider-specific parsing remain M2.

## Stage distribution

| Stage | Lessons and limitations applied |
|---|---|
| M1 | RL-001, RL-002, RL-003, RL-006 contract-bound, RL-007, RL-009, RL-010, RL-011, RL-012, RL-016, RL-017, RL-018; Clean ports, strict validation, baseline/snapshot and a safe report. |
| M1.1 | RL-019: Control local status of documentation through `check-docs` and prohibit the forced addition of ignored plans. |
| M2 | RL-004, RL-005, RL-006 for process adapter, RL-007–RL-010 for real streams, RL-015, prompt/CLI protocols and fresh sessions. |
| M3 | RL-011 RL-013: individual attempts, save/restore, file rights and retention. |
| M4 | RL-014: Explicit model selection and configuration trust. |
| M5 | RL-003: Evidence-based comparison with baseline for pre-existing errors; do not consider this implemented in M1. |

## Matrix of regression scenarios

For M1, the matrix indicates the actual Go-coating. The M2–M5 scripts remain architectural limitations or future requirements and are not considered implemented fake port tests.

| lesson ID | Diffmill milestone | Preventable problem | Actual M1 coverage or limitation | Planned scenario for the next phase |
|---|---|---|---|---|
| RL-001 | M1 | Loss of baseline or false lack of progress | `cmd/diffmill/feature_test.go:TestFeatureKeepsBaselineAcrossAttempts`, `TestFeatureRejectsFixWithoutProgressAgainstPreviousSnapshot` | — |
| RL-002 | M1/M2 | Loss of command and compiler diagnostics | `internal/engine/feature_test.go:TestRunMixedChainPassesExactReasonForEachFix` checks the actual argv, exit and tail of limited diagnostics for each fix in the chain check → fix → review → fix; `TestRunAssemblesFixDiagnosticsFromStreamsWhenAuxiliaryFieldEmpty`, `TestRunKeepsRawHistoryAndBoundedExecutorContext` (tail exactly 16 KiB, history does not change), `TestRunUtf8TailStaysValidAtLimitBoundary` (border without incision UTF-8)) | Real process adapter in M2 |
| RL-003 | M1/M5 | The agent replaces the failed check with a statement of an old mistake | `internal/engine/feature_test.go:TestRunExecutorClaimOfPreexistingErrorDoesNotPassCheck` — A pre-existing error statement does not make a non-zero exit successful; `internal/domain/policy_test.go:TestEvaluateAcceptance`; non-regression pass is not implemented | Comparison of baseline in M5 |
| RL-004 | M2 | False watchdog on an active instrument | Architectural limitation: watchdog is not included in M1 and is not modeled by fake ports | Process adapter tests in M2 |
| RL-005 | M2 | Survivors of detached descendants | Architectural limitation: Engine does not know OS commands and process tree | Process adapter tests in M2 |
| RL-006 | M2 | EPIPE or incomplete transmission of stdin | Architectural Limitation: Stdin belongs to the future process adapter | Process adapter tests in M2 |
| RL-007 | M1/M2 | Exit 0 with terminal error | `internal/engine/feature_test.go:TestRunRejectsTerminalDeveloperErrorBeforeAnyPayload` | Real-world provider terminal errors in M2 |
| RL-008 | M2 | Temporary error accepted as final | Architectural Limitation: Stream Recovery Provider Not Implemented in M1 | Provider stream tests in M2 |
| RL-009 | M1/M2 | Empty/broken/damaged result | `internal/engine/review_test.go:TestParseReviewStrict` (including incorrect UTF-8 and shielded field names), `TestParseReviewRejectsAmbiguousKeys`, `TestParseReviewRejectsTruncatedData`, `TestParseReviewRejectsUnknownVerdictValues`; `internal/engine/feature_test.go:TestRunStopsOnInvalidReviewWithoutFix` (failed without fix and retry)), `TestRunPrefersTechnicalErrorOverValidApprove` | Provider stream tests in M2 |
| RL-010 | M1 | Repeat receives only a common marker | `internal/engine/feature_test.go:TestRunMixedChainPassesExactReasonForEachFix` — fix after check gets only the context of a failed command without findings review, fix after review - only current findings without old diagnostics; `TestRunKeepsRawHistoryAndBoundedExecutorContext` - the history of previous attempts does not change when forming the context | — |
| RL-011 | M1/M3 | Loss of part-time work and repetition | `internal/engine/feature_test.go:TestRunTechnicalCheckErrorDoesNotConsumeFix`, `TestRunPartialImplementErrorKeepsWrittenStateAndStops`; integration of `cmd/diffmill/feature_test.go:TestFeaturePartialImplementErrorPreservesPartialWrite` and `TestFeatureCancellationPreservesPartialWrite` (real file, HEAD and index saved); automatic repetition and rollback not implemented | Resume and attempt persistence in M3 |
| RL-012 | M1 | Hidden generated file or project exception | `internal/adapters/git/workspace_test.go:TestSnapshotTracksFilesModesAndIgnoresIgnoredFiles` | — |
| RL-013 | M1/M3 | Secret Leaks and Infinite Logic | `internal/cli/report_test.go:TestReportDoesNotLeakDiagnostics` covers the M1 report boundary; log retention is not implemented | Secure attempt logs in M3 |
| RL-014 | M4 | Loss of Config or Hidden Fallback Model | Model configuration is explicitly out of M1 | Model precedence tests in M4 |
| RL-015 | M1/M2 | The Hidden History of the Session and the Outdated Context | `internal/engine/feature_test.go:TestRunTrimsPlanAndPassesTaskAndPlanToEveryDevelopment`, `TestRunMixedChainPassesExactReasonForEachFix`; Integration `cmd/diffmill/feature_test.go:TestFeatureFixesThenApproves` verifies the actual incoming `ReviewRequest`: the original task, the exact plan, the full diff from the original baseline and the results of the current pass checks | Fresh provider sessions in M2 |
| RL-016 | M1 | Realization of a non-existent API | Checked by actual ports and call paths; executable boundary assertions are in `internal/cli/cli_test.go:TestRunRejectsInvalidSyntaxBeforeDependencies` | — |
| RL-017 | M1/M2 | Copying demo values | M1 has no provider prompts or demo-value production behavior | Prompt tests in M2 |
| RL-018 | M1 | Changing the repository without HEAD | `internal/adapters/git/workspace_test.go:TestBaselineRejectsInvalidAndDirtyRepositories` | — |
| RL-019 | M1.1 | Local documentation gets into Git contrary to the ignoring rule | `Makefile:check-docs` `make check`; the index and history of HEAD are checked, including the case of deletion of previously tracked documents | — |

## Limitations of evidence

Current audit confirms Ralphex's behavior with its code, tests and historical diff. It does not prove that every potential risk occurred in production: such places are labeled as contract risk or future scenario. M1 does not implement real agent processes, watchdog/process-tree, provider streams, resume, model configuration and evidence-based non-regression pass; having a dummy port test in subsequent tasks will not be considered an implementation of these steps.
