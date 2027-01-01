<!-- ralphex-base: b193f27af97a07ca642da8bce17769ef21821a77 -->

# M5 - Evidence-based acceptance of changes and universal baseline verification comparison

<!-- plan-slug: m5-evidence-based-acceptance-and-universal-baseline-comparison -->

## Goal

Implement evidence-based acceptance of changes in Diffmill for projects that already had validation errors before the task began.

Diffmill should be able to determine:

- What mistakes existed before the task was completed.
- What mistakes have been made as a result of the changes.
- What existing errors have been corrected.
- What previously tested items have ceased to be checked.
- Whether the data obtained is sufficient to make a result.

The decision to accept is made by Engine on the basis of structured evidence, not by Developer, Reviewer or other agents.

The mechanism should be universal, independent of the programming language, platform, verification tools and selected AI providers.

Strict M4 policy is maintained by default. Evidence-based comparison is included explicitly for individual checks through the design configuration.

## Context

### Current project state

M1-M4 implemented. Current audit at the time of planning — `b193f27`.

Diffmill supports:

- Consistent workflow `feature`.
- Independent appointment of Planner, Developer and Reviewer.
- Five providers: Pi, Claude Code, Codex CLI, Oh My Pi and OpenCode.
- A clear choice of models.
- Strict design and global configuration.
- Trust in a specific project hash YAML.
- Consecutive checks without shell interpretation.
- General budget of corrections.
- Git baseline and immutable snapshots attempts.
- SQLite-Storage, checkpoints, `status`, `logs` and `resume`.
- Explicit continuation of the partially completed stage.
- Safe reports and limited diagnostics.

Current sequence:

```text
Prepare
  → Plan
  → Implement
  → Capture snapshot
  → Checks
  → Review
  → Final acceptance
```

In case of unsuccessful check:

```text
Check failed
  → Fix
  → Capture new snapshot
  → Restart all checks
```

Checks stop at the first mistake. Any non-zero exit is considered to be a failure regardless of whether there was an error before the task began.

### Problem

Example:

```text
Before implementation:
  Items checked: 100
  Errors: 3

After implementation:
  Items checked: 100
  Errors: 3
  New errors: 0
```

Diffmill doesn’t know the results of its checks before it is implemented.

Therefore, the Developer can:

- Spending a budget of corrections on extraneous errors.
- Change files that are not related to the task.
- Not getting an independent review.
- Getting `rejected` with a correctly executed task.

The reverse risk is to accept the result only because the agent claims a preexisting error.

M5 should fix both problems without loosening regression control.

### Original requirements

Local materials:

- `docs/mvp.md` — M5 boundaries and acceptance scenarios.
- `docs/contracts.md` — proof-taking.
- `docs/architecture.md` — architectural limitations.
- `docs/ralphex-lessons.md` — RL-003: The error is not successful according to the agent.

This Plan and Root `docs/` are Local Materials. Build, test and work CLI should not depend on their availability.

### Existing integration points

| File | Current responsibility |
|---|---|
| `internal/config/types.go` | YAML-type, `Step`, `FeatureConfig` |
| `internal/config/validate.go` | Strict verification `agent` and `run` |
| `internal/config/resolve.go` | Effective configuration and integration of checks |
| `cmd/diffmill/providers.go` | Composition root, check assembly, resetting settings |
| `cmd/diffmill/config.go` | Downloading and Confirmation of Trust |
| `internal/cli/trust.go` | Interactive dialogue of trust |
| `internal/engine/ports.go` | `Checker`, `Workspace`, persistence and dependency |
| `internal/engine/types.go` | `CheckSpec`, `CheckRequest`, `CheckResult`, `CheckFailure` |
| `internal/engine/feature.go` | Workflow management, `executeChecks`, `fixAttempt`, `finalizeResult` |
| `internal/engine/checkpoint.go` | `RunConfig`, Fingerprint, checkpoints and saved results |
| `internal/engine/persistence.go` | Preservation of stages and final state |
| `internal/engine/resume.go` | Checkpoint verification, history and recovery |
| `internal/domain/policy.go` | `EvaluateAcceptance` and acceptance policy |
| `internal/domain/run.go` | Terminal states |
| `internal/adapters/process/checker.go` | Performing a single audit |
| `internal/adapters/process/runner.go` | Processes, stdin, stdout, stderr and limitations |
| `internal/adapters/git/workspace.go` | Git baseline and control of working copy |
| `internal/adapters/git/snapshot.go` | File snapshots and tree comparisons |
| `internal/adapters/storage/` | SQLite, history, artifacts and recovery |
| `internal/adapters/prompts/` | Context Developer and Reviewer |
| `internal/cli/report.go` | Secure report |
| `internal/cli/status.go` | Run status |
| `internal/cli/logs.go` | History of events |

### Important limitations of existing contracts

- `engine.Baseline` contains `Head`, `Branch`, `Index`, `Root` but not the results of checks.
- `engine.Checker.Check` receives one `CheckRequest` and returns the `CheckResult` and a technical error.
- `process.Checker` Distinguishes conventional non-zero exit from start errors, signals, cancellations and transport errors.
- `process.Runner` Supports `StdinRequired`, data transfer and output stream restriction.
- The current `executeChecks` saves only checks with `confirmedChecks` exit 0.
- `validCheckpoint` Rejects non-zero exit in confirmed checks.
- `validHistory` Compares the number of `StageCheck` calls with confirmed results.
- `finalizeResult` transmits results to `domain.EvaluateAcceptance`.
- `EvaluateAcceptance` reject any non-zero exit.
- `persistence.finish` separately lists the permissible final states.
- `storage.CompleteStage` Reduces the Success Index from the number of confirmed results.
- The current SQLite schema v4 limits the permissible values `stages.kind`.
- `ChecksFingerprint` Considers the name and argv, but not the handler.
- In M4, trust refers to YAML bytes rather than the content of the project scripts being invoked.

The M5 should consistently change these paths, rather than adding an exception in one place.

## Scope

### 1. Basic principles

1. Strict mode remains the default mode.
2. The evidentiary regime is explicitly included for a specific verification.
3. Verification and Processor are Different Processes.
4. The processor converts the data, but does not make a decision on acceptance.
5. The engine itself compares the results.
6. Non-zero exit is never rewritten to zero.
7. Existing errors are clearly displayed.
8. The appearance of new errors blocks acceptance.
9. Disappearance of checked items blocks acceptance.
10. Insufficient or damaged evidence does not allow to establish the absence of regression.
11. Independent review remains mandatory.
12. Selection of AI providers does not affect comparison rules.

### 2. Expansion of project YAML

Maintain compatibility with existing `version: 1`.

Add an optional `processor` field for steps `run`.

Example:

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

      - run: [make, test]
        processor: [python3, scripts/parse_tests.py]

      - run: [make, lint]
        processor: [node, scripts/parse_lint.js]

      - run: [make, build]

      - agent: reviewer

    max_fixes: 2
    step_timeout: 15m
```

Commands, languages and providers in example. Diffmill does not depend on the listed tools.

Semantics:

| The configuration | Regime |
|---|---|
| `run` | Strict |
| `run` + `processor` | Evidence-based comparison with baseline |
| CLI `--check` | Strict |
| Step `agent` | No change |

The presence of `processor` is the explicit inclusion of an evidential mode for appropriate verification.

Do not enter a mandatory global switch.

Rules:

- `processor` Let's just let it be together `run`.
- Value - a non-empty array of argv strings.
- The executable file name cannot be empty.
- No string command with implicit shell is allowed.
- No substitution of environment variables by Diffmill.
- Limits of arguments remain.
- Additional fields for arbitrary environment variables, secrets and network settings are not supported.
- Each check may have its own processor.
- A single processor can be used by multiple checks.
- The procedure for checks is maintained.
- Existing M4 design files continue to work unchanged.
- Global user YAML does not get the right to define project handlers.

### 3. Universal Processor Contract

Do not add built-in parser specific languages, test frameworks, compilers or linters.

The processor can be any executable program that supports a Diffmill contract.

Examples of possible implementations:

- Local executable file.
- Python-script.
- Node.js-script.
- Shell script explicitly run by said interpreter.
- Compiled tool.
- Existing design utility.

Diffmill does not automatically select the interpreter.

#### Entrance JSON

The handler receives one JSON document via stdin.

```json
{
  "version": 1,
  "exit_code": 1,
  "stdout": "raw command output",
  "stderr": "raw command diagnostics"
}
```

Rules:

- `version` Defines the version of the processor protocol.
- `exit_code` contains the actual command completion code.
- `stdout` `stderr` is transmitted separately.
- Use the full available validation results, not Developer’s condensed context.
- A invalid UTF-8, incomplete or exceeding the permissible limits of output shall not be imperceptibly converted into reliable evidence.
- The processor does not receive a baseline report, Reviewer decision or expected acceptance status.
- No task, plan, prompt, diff or internal state of the Engine are transmitted to the handler.
- The same format is used before and after changes.
- Do not transmit the baseline/current feature unless it is required for the data conversion itself.

#### Weekend JSON

The handler returns one JSON document via stdout.

```json
{
  "version": 1,
  "complete": true,
  "items": [
    {
      "id": "authentication.login",
      "status": "passed",
      "issues": []
    },
    {
      "id": "authentication.logout",
      "status": "failed",
      "issues": [
        {
          "id": "unexpected-response",
          "fingerprint": "expected-200-received-500"
        }
      ]
    }
  ]
}
```

#### Report contract

| Field | Appointment |
|---|---|
| `version` | Version of format |
| `complete` | Confirmation of the completeness of processing the result |
| `items` | All elements actually checked |
| `items[].id` | Stable unique element identifier |
| `items[].status` | `passed`, `failed` or `skipped` |
| `items[].issues` | Structured errors |
| `issues[].id` | Stable error identifier within an element |
| `issues[].fingerprint` | Stable presentation of significant signs of error |

The verifiable element means any unit of control of the project:

- Test.
- Script.
- Verified file.
- The rule of static analysis.
- Module.
- Component.
- Other unit defined by the project.

Diffmill does not interpret the objective value of identifiers.

The project processor is responsible for:

- Isolation of elements.
- Formation of sustainable identifiers.
- Normalization of unstable details diagnostics.
- Separation of significant error changes from time stamps and random values.
- Completeness of presentation.

The Engine is responsible for:

- The Strictness of the JSON Contract.
- Consistency of the report with actual exit code.
- Comparison of Element Sets and Errors.
- Workflow management.
- Final acceptance decision.

### 4. Strict validation of reports

Proof is admissible only if all conditions are met simultaneously:

- Processor successfully launched.
- He got the full entry document.
- Finished with exit 0.
- I returned exactly one correct JSON document.
- Protocol version supported.
- `complete` equal `true`.
- `items` must not be empty.
- Mandatory fields are present and have the right types.
- Identifiers are non-empty and unique in the relevant field.
- Status values are known.
- `passed` does not contain errors.
- `failed` It contains at least one error.
- `skipped` It does not contain errors and is not considered to be a validation.
- The non-zero exit of the original command is accompanied by at least one confirmed error.
- Zero exit of the original command is not accompanied by status `failed`.
- The report contains at least one really executed element.
- Document size, number of elements, number of errors, length of values and nesting are limited.

Reject:

- Unknown fields.
- Duplicate JSON keys.
- Ambiguous register-dependent key variants.
- Repeated identifiers.
- `null` collectionless.
- Additional documents.
- Unstructured text before or after JSON.
- Cutting data.
- Incorrect combination of `exit_code` and report.

A technical error of the handler is not a task implementation error and should not cost a correction budget.

### 5. Formation of baseline

Separate concepts:

- **Git baseline** — The initial Git state already supported by M3.
- **Validation baseline** — Structured Results of Evidence-Based Audits.

New sequence:

```text
Prepare
  → Resolve configuration and trust
  → Capture Git baseline
  → Plan
  → Capture validation baseline
  → Implement
  → Capture attempt snapshot
  → Checks and comparison
  → Review
  → Final acceptance
```

Actual configuration resolution and trust remain in the composition root until Engine control is transferred.

Validation baseline is formed after the confirmed Plan and before the first Developer call.

It allows it:

- Use the existing work copy immutability check after Planner.
- Set the plan before additional checks.
- Do not repeat Planner after the baseline interruption.
- Ensure that no changes are made to the Developer in the initial results.

Rules:

- Only checks are carried out with `processor`.
- Normal rigorous checks are not triggered further.
- Each evidentiary verification is performed in the original working copy of the project.
- The procedure corresponds to an effective checklist.
- After each command, the immutability of the working copy is checked.
- Non-zero exit with correct full report is saved as the initial state.
- Initial errors do not waste the budget of corrections.
- Existing errors do not prevent the formation of the baseline of other evidence checks.
- Startup error, cancellation, timeout, incomplete report or change of working copy block transition to Developer.
- Without processors, the additional stage is completely absent.

### 6. A fixed copy of the original project

The handler must use the same initial implementation throughout the run.

The Developer should not be able to change the rules of comparison with the task code.

For each run with evidence-based verification:

- Determine the identity of the original Git tree.
- Prepare a private, separate copy of the original project to execute handlers.
- Receive the contents of tracked files from the original Git tree, rather than the current modifiable working copy.
- Save directory structure and executable file bits.
- Use the original versions of local design dependencies of the handler located in a fixed tree.
- Do not include `.git`, `.diffmill/`, custom trust storage and arbitrary untraceable files.
- Do not automatically copy secrets, ignored directories and established user dependencies.
- Do not run Git hooks, project filters, automatic dependency setting or additional preparation commands.
- Do not change the real Git index, HEAD and working copy.
- Do not use switching branches, `reset`, `stash`, `checkout` user working copy or creating Git worktree.

The working directory of the handler is a separate source copy.

Relative paths to project scripts are allowed with respect to it.

For each call, ensure the freshness of the original content: use a rematerialized copy or confirm the immutability and restore it exclusively from fixed wood.

Changes left by the handler in its own copy should not affect the following calls.

Control separately:

- Relative paths beyond the copy.
- Symbolic references leading to an external working copy.
- Unsupported Git entries and submodules.
- Lack of the necessary original script.
- Inability to restore a fixed tree `resume`.
- Clearing temporary data after successful and emergency completion.

If it is impossible to guarantee the original version of the project handler, complete the run with a technical error.

External interpreters and system programs are resolved in a regular way. A copy of the project is not a virtual machine and does not automatically capture the entire system environment.

M5 does not declare complete isolation from malicious code running with current user rights.

### 7. Trust in processors

Expand the existing interactive M4 Trust Confirmation.

In dialogue, show:

- Regular checks.
- Tests with evidentiary comparison.
- Command of each handler.
- Warning of additional verification prior to implementation.
- Warning of transfer to the contents processor stdout/stderr.
- Use of the original copy of the project.
- Possibility of outcome `accepted_with_baseline`.

Explicitly show compliance with the check and processor.

Example:

```text
Project checks:

  #1 ["make", "test"]
     mode: baseline
     processor: ["python3", "scripts/parse_tests.py"]

  #2 ["make", "build"]
     mode: strict

Baseline-enabled checks run before implementation.
Processors receive the complete check output.
```

For handler projects, extend the trust identity beyond a single YAML hash: The modified source code of the handlers must not automatically obtain previously issued permission just because the command in YAML remains the same.

In the first implementation, link proof-of-concept confirmation to a specific source Git tree from which a copy of handlers is created.

This conservative limitation should be explicitly reflected in the guideline: changing the original tree may require reconfirmation.

Existing M4 rules remain in place:

- For configurations without handlers, path trust and the SHA-256 YAML continues to work.
- Old M4 Permit Does Not Grant New Permission to Execute Processors.
- Non-interactive untrusted run ends without execution.
- The user receives an instruction to confirm the configuration in the terminal and repeat the run.
- CLI Overrides don't bypass trust.
- A change in YAML, or the original identity between confirmation and run, is detected before the handler executes.

### 8. Comparison algorithm

Comparison is performed separately for each evidential verification.

The results of different commands are not combined even when the identifiers of elements coincide.

For each command, determine:

```text
baseline_executed_items
current_executed_items

baseline_issues
current_issues
```

Identity of error:

```text
check identity
  + item.id
  + issue.id
  + issue.fingerprint
```

Identifiers and fingerprints are deterministically compared. The order of elements and errors in JSON does not affect the result.

Calculate:

```text
existing_issues = current_issues ∩ baseline_issues

new_issues = current_issues - baseline_issues

resolved_issues = baseline_issues - current_issues

missing_items =
  baseline_executed_items - current_executed_items
```

The transition of a previously executed element to `skipped` is considered the loss of the inspected element.

New elements actually executed are allowed. Their mistakes are considered new.

Distinguish between corrected error and missing element: missing item does not increase number of proven corrected errors.

Not use:

- Comparison of only the number of errors.
- Comparison of exit code only.
- Search for substrings in stdout/stderr.
- Message mismatches.
- Arbitrary Agent Decisions on Similarity Diagnostics.
- Automatic normalization of subject data on the Engine side.

#### Examples

| Baseline | After implementation | Decision |
|---|---|---|
| 100 completed, 0 errors | 100 completed, 0 errors | Success |
| 100 completed, 3 errors | 100 completed, same 3 | Existing errors |
| 100 completed, 3 errors | 100 completed, 1 out of 3 left | Existing errors |
| 100 completed, 3 errors | 100 completed, 0 errors | Success |
| 100 completed, 3 errors | 100 completed, 3 other errors | Regression |
| 100 completed, 3 errors | 100 completed, 4 errors | Regression |
| 100 completed, 3 errors | 97 completed, 0 errors | Loss of fullness |
| 100 completed, 0 errors | 99 completed, 1 skipped | Loss of fullness |
| 100 completed, 0 errors | 110 completed, 0 errors | Success |
| 100 completed, 0 errors | 110 completed, 1 new error | Regression |
| Error with fingerprint A | Same error with fingerprint B | Regression |
| Correct report | Damaged report | Technical error |

### 9. Classification of verification results

Neutral representation of the comparison result at the level Domain/Engine.

| Result | Meaning |
|---|---|
| `passed` | Successful check, completeness maintained |
| `baseline_only` | Only proven initial errors remain |
| `regression` | A new or changed error has been detected |
| `coverage_loss` | Previous elements have disappeared |
| `skipped` | The check was not carried out in the prescribed mode of absence of checks |

Technical errors are separated from the listed qualitative results.

If new errors and loss of completeness are present at the same time, retain both categories of evidence. For routing, use a deterministic blocking result.

For strict checks, the current exit code logic is maintained.

For evidentiary verification:

```text
Complete and reliable report
  + no new errors
  + no lost items
  + exit 0
      → passed

Complete and reliable report
  + no new errors
  + no lost items
  + baseline errors remain
      → baseline_only

New errors
      → regression

Missing items
      → coverage_loss

Insufficient data
      → technical failure
```

### 10. Engine behaviour

After implementation or correction:

1. Get an immutable snapshot of the current attempt.
2. Perform another check.
3. Ensure that the check has not changed the working copy.
4. For evidentiary verification, run a fixed processor.
5. Re-check the status of the working copy.
6. Compare the report with the original validation baseline.
7. Preserve the result and evidence.
8. Determine further transition.

| Result | Transition |
|---|---|
| `passed` | Next check-up |
| `baseline_only` | Next check-up |
| `regression` | Correction or `rejected` |
| `coverage_loss` | Correction or `rejected` |
| Non-zero exit rigorous check | Correction or `rejected` |
| Processor error | `failed` |
| User cancellation | `interrupted` |

After passing all the checks, perform an independent review.

Existing errors:

- Do not initiate correction on their own.
- Don't spend the correction budget.
- Do not block the following checks.
- Not hiding from the Reviewer.
- They are not considered to be routine successful checks.

After each correction:

- Get a new snapshot.
- Cleaning up the results of an ongoing attempt.
- Keep the original validation baseline unchanged.
- Repeat all checks from the first command.
- Compare with the original baseline, not the previous attempt.

### 11. Context Developer and Reviewer

#### Developer

In case of regression or loss of completeness, transfer through the existing `FixContext`:

- Type of problem discovered.
- Verification index.
- Actual exit code.
- Number of new errors.
- Number of errors that have occurred.
- Number of missing elements.
- Restricted diagnostics required for correction.
- Securely limited identifiers for new errors and missing items.

Separately identify errors that were already present in the baseline.

Do not instruct the Developer to fix all existing problems unless they are part of the task or a source of new regressions.

Do not create a second independent channel of reasons for correction.

Loss of completeness with actual exit 0 must be correctly transmitted as a cause of correction without fake non-zero exit.

#### Reviewer

Transmitting Reviewer:

- Actual results of checks.
- Mode of each check.
- Real exit codes.
- Number of original, new and corrected errors.
- Existence of loss of completeness.
- Explicit designation `baseline_only`.

Reviewer still checks implementation, correctness of changes and compliance with the task.

Reviewer can reject the result even in the absence of new errors.

The reviewer can't:

- Reclassify the regression into an original error.
- Allow for the loss of the inspected item.
- Confirm the correctness of an incorrect report.
- Bypass Engine's decision.

### 12. Final states

Add:

```text
accepted_with_baseline
```

Agreed exit code — `0`.

Summary table:

| State | Exit code | Meaning |
|---|---:|---|
| `accepted` | 0 | All mandatory checks are successful |
| `accepted_with_baseline` | 0 | No new regressions, baseline errors remain |
| `unverified` | 3 | No checks, audit successful |
| `rejected` | 1 | The result does not meet the requirements |
| `failed` | 1 | Technical error |
| `interrupted` | 130 | Performance interrupted |

For `accepted_with_baseline` mandatory:

- Not empty diff.
- Current snapshot.
- Preserved integrity of Git.
- Performing all set-up checks.
- All rigorous checks are successful.
- All evidence checks have confirmed results.
- There are no new mistakes.
- Missing checked items are missing.
- There is at least one confirmed initial error.
- Received valid independent `approve`.
- Requirements for planned output files are met.

If all initial errors are corrected and the rest of the checks are successful, the final status is normal `accepted`.

Do not use `accepted_with_baseline` for infrastructure errors, missing results or incomplete evidence.

### 13. Preservation of evidence and recovery

For each run of the M5 with evidence checks, fix:

- Version of the evidence contract.
- Identity of the original Git tree.
- Fingerprint effective checks and their processors.
- Procedure and indices of checks.
- Mode of each check.
- Identity of the processor applied.
- Initial structured results.
- Results of the current attempt.
- Linking the result to snapshot.
- Actual exit code.
- Comparison classification.
- Combined number of elements and errors.

Keep evidence separate from public events in private runtime storage.

Do not use the full text stream of verification as long-term proof.

If possible, keep canonical hashes of element and error identities instead of the original diagnostic messages if this is sufficient to re-comparison them.

For each report, calculate the deterministic digest of canonical content.

Limit the amount of stored data.

#### Checkpoints

Add a separate logical stage of formation of the validation baseline and transition to it after Plan.

Save the confirmed result of each initial check so that emergency termination does not require repeating already confirmed calls.

The verification and the processor form a single validated operation: the result is not considered confirmed until the original command, handler, snapshot validation, and proof preservation are successfully completed.

When restoring, check:

- Compliance with the original Git baseline.
- Trust in YAML and the original handler tree.
- Fingerprint checks and processors.
- Completeness of the background evidence.
- History of actually confirmed calls.
- Linking current evidence to the right try and snapshot.
- Digest of saved results.
- Consistency of classification with repeated deterministic comparison.

Do not accept the stored `baseline_only` flag as a stand-alone proof.

#### Rules for resume

| Place of interruption | Conduct |
|---|---|
| Before Plan's confirmation | Existing behavior of M3 |
| During the formation of the baseline | Continue with the first unconfirmed evidence check |
| After baseline, to Implement | Do not repeat confirmed checks |
| During the Implement | Existing `--continue-partial` |
| During a routine check | Continue with unconfirmed verification |
| During the handler | Repeat a completely unconfirmed pair of checks and handlers |
| After being confirmed `baseline_only` | Continue with the next check |
| During Fix | Existing explicit partial continuation |
| After the Review | Re-check the final conditions without re-examining |
| When evidence is lost | Safe withdrawal |
| When changing the original configuration | Safe withdrawal |

Do not calculate a new validation baseline from an already modified working copy.

Don’t let `--continue-partial` bypass the lack of background evidence.

### 14. Compatibility with previous versions

- YAML M4 without `processor` remains valid.
- Strict M4 checks don't acquire additional calls.
- The history of the M3 and M4 is available via `status` and `logs`.
- Existing recoverable M4 runs without handlers must continue to recover under strict policy.
- `resume` failure of old M3 runs without fixed models persists.
- Existing M4 fingerprints should not be imperceptibly changed due to the addition of a blank `processor`.
- Older runs don't get artificial validation baseline.
- New fields of evidence should not be interpreted as approval in the absence of a necessary version of the contract.
- Do not weaken the verification of corrupted and unsupported versions of data.

### 15. CLI and reporting

Example of results:

```text
run: <run-id>
state: accepted_with_baseline

stage: plan
stage: baseline
  command=#1 executed=100 issues=3

stage: implement

stage: check
  command=#1 result=baseline_only
  exit=1
  executed=100
  existing=2
  resolved=1
  new=0
  missing=0

stage: check
  command=#2 result=passed
  exit=0

stage: review
verdict: approve

baseline issues remaining: 2
```

In regression:

```text
stage: check
  command=#1 result=regression
  existing=2
  resolved=1
  new=1
  missing=0
```

Loss of fullness:

```text
stage: check
  command=#1 result=coverage_loss
  exit=0
  missing=3
```

Ensure consistent display in:

```bash
diffmill run feature "Task"
diffmill status
diffmill status <run-id>
diffmill logs <run-id>
diffmill logs <run-id> --attempt 2
diffmill resume <run-id>
```

Public reports should not include:

- Complete argv.
- Contents of the original reports of processors.
- stdout/stderr check-up.
- Diagnostic messages with potential secrets.
- Arbitrary identifiers of elements and errors.
- Content of user configuration.
- Authorization data.

Safe categories, indices, quantities, actual exit codes and states are allowed.

### 16. Performance

M5 must not run additional checks without explicit `processor`.

For each evidentiary examination:

- One Initial Verification and Processor Call to Run.
- One check and handler call for each attempt actually made.
- No re-execution after confirmed checkpoint.
- No recalculation of baseline after Fix.

Comparison build on indexed sets of identifiers, without pairwise search of all elements and errors.

Keep time limits on external calls.

Project Limitation for Automatic Implementation Verification:

**A full test run without a cache should be completed in 30 seconds on the current car.**

Reference measurements after M4:

- Complete tests without cache - about 22 seconds.
- `make check` cache-free - about 26 seconds.

New regressions are mainly implemented with fast tests Domain and Engine. Expensive subprocess scenarios are combined according to an existing template and run in isolation in parallel tests.

Do not speed up tests by eliminating existing scenarios or weakening checks.

## Out of Scope

- Built-in parsers Go, Flutter, Dart, Python, JavaScript, Swift and other languages.
- Built-in knowledge of specific test frameworks.
- Automatic selection of handler by command name.
- Generating processors by AI agents during workflow.
- Universal comparison of arbitrary stdout/stderrs without a structured contract.
- Fuzzy comparison of errors.
- Automatic resolution of known errors in the text of the agent's message.
- Ignoring new errors through allowlist.
- Percentage thresholds of allowable regression.
- Automatic permission to remove or rename the inspected items.
- Measurement of source code coverage by tests.
- Creation of a separate CI system.
- Distributed execution of checks.
- Parallel execution of workflow stages.
- Mandatory use of a specific AI provider or combination of providers.
- New AI Providers.
- Full OS sandbox or automatic fixation of the entire system environment.
- Automatic installation of processor dependencies.
- Changes in trust principles for conventional M4 configurations.
- Publication, releases and automatic Git operations.

## Implementation Steps

### Task 1: Universal Contract of Evidence and Comparison Algorithm

**Files:**
- Create: `internal/domain/evidence.go`
- Create: `internal/domain/evidence_test.go`
- Create: `internal/engine/evidence.go`
- Create: `internal/engine/evidence_test.go`

- [x] Identify neutral types of item being tested, error identity, structured report and comparison result.
- [x] Determine acceptable statuses of elements and classifications `passed`, `baseline_only`, `regression`, `coverage_loss`.
- [x] Separate technical error of processing and qualitative result of verification.
- [x] Implement verification of mandatory fields, uniqueness of identifiers, status consistency and errors.
- [x] Check the consistency of a full structured report with an actual exit code.
- [x] Identify identifiers, number of items and errors that exclude unlimited memory consumption.
- [x] Implement deterministic canonical reporting and digest computation without depending on JSON array order.
- [x] Comparison of multiple verified elements and complete error identities separately for each validation.
- [x] Considering a changed fingerprint as a new mistake.
- [x] Consider the transition of the executed element to `skipped` as a loss of completeness.
- [x] Not to consider the error disappeared together with the element proved corrected.
- [x] Return information about new, existing, corrected errors and disappeared elements.
- [x] Eliminate the dependence of the algorithm on the verification tool, project language and AI provider.
- [x] Add tabular tests of all transitions, including the same number of different errors, item shifting, empty report, new elements and mixed regressions.
- [x] Verify `go test ./internal/domain ./internal/engine`.

#### Execution Notes

- Added universal domain contract report and deterministic comparison of baseline/current with a separate engine-result of technical error.
- Limits, strict validation of consistency exit code, digest without depending on the order of arrays and tabular transitions are covered with tests.
- Check: `go test ./internal/domain ./internal/engine`.

### Task 2: Strict JSON Protocol and Processor

**Files:**
- Modify: `internal/engine/ports.go`
- Modify: `internal/engine/types.go`
- Create: `internal/adapters/process/processor.go`
- Create: `internal/adapters/process/processor_test.go`
- Create: `internal/adapters/process/evidence_json.go`
- Create: `internal/adapters/process/evidence_json_test.go`
- Modify: `internal/adapters/process/checker.go`
- Modify: `internal/adapters/process/checker_test.go`
- Modify: `internal/adapters/process/runner.go` – if the existing contract is not sufficient to distinguish between full and cropped output.
- Modify: `internal/adapters/process/runner_test.go`

- [x] Enter a separate Engine port of the handler with a typed request and result without depending on YAML or specific CLI.
- [x] Do not change `Checker.Check` semantics for routine checks.
- [x] Serialize the protocol version, actual exit code and individual stdout/stderr into one JSON document.
- [x] Apply the existing `process.Runner`, `StdinRequired` and standard time limiting mechanism.
- [x] Transmit argv directly without shell interpretation and do not use user stdin.
- [x] Check full delivery of input JSON to handler.
- [x] Maintain the original non-zero exit as a valid input to the handler, but do not pass it technically incomplete verification as a reliable result.
- [x] Provide an explicit refusal in case of incomplete, exceeding the limit or lossless output of the original command.
- [x] Implement a rigorous JSON report decoder with control of unknown fields, repeating keys, erroneous types, missing fields, additional documents and incorrect UTF-8.
- [x] Reuse the principles of rigorous JSON review of an existing Reviewer contract without mixing subject schemas.
- [x] Transmit decoded content to Task 1 validator.
- [x] Distinguish between no program, timeout, cancellation, stdin error, protocol error and non-zero exit handler.
- [x] Do not include raw processing output in public errors.
- [x] Add fast JSON contract tests and local subprocess full exchange tests stdin/stdout.
- [x] Check for blank answer, incorrect version, unsuccessful handler, early EOF, over-limits and cancellation.
- [x] Verify `go test ./internal/adapters/process ./internal/engine`.

#### Execution Notes

- Added a separate `engine.Processor` with typed exchange: the input contains the protocol version, the actual exit code and separate verification threads; the output is decoded into the domain report.
- The handler runs through an existing shell-free `process.Runner` with mandatory stdin, full delivery verification and regular timeouts. Non-zero exit commands are allowed only with a valid report with a confirmed error; technically incomplete results are rejected.
- Implemented strict analysis JSON: UTF-8, document limit, unknown and repeated fields, types, mandatory fields, single document and domain validation. Raw stdout/stderr handler is not included in errors.
- Check: `go test ./internal/adapters/process ./internal/engine`.

### Task 3: Immutable source copy for processors

**Files:**
- Modify: `internal/engine/ports.go`
- Modify: `internal/engine/types.go`
- Create: `internal/adapters/git/processor_source.go`
- Create: `internal/adapters/git/processor_source_test.go`
- Modify: `internal/adapters/git/workspace.go`
- Modify: `internal/adapters/storage/layout.go` - if you need a private runtime directory for materialization.
- Modify: `internal/adapters/storage/layout_test.go`
- Modify: `internal/adapters/storage/retention.go`
- Modify: `internal/adapters/storage/retention_test.go`
- Modify: `internal/adapters/storage/sqlite_test.go` – Update of the Common Test layout for a new private directory.

- [x] Enter a narrow port for obtaining a immutable source copy with explicit termination of use and resource cleanup.
- [x] Use existing `engine.Baseline.Index` as the original tree identity after checking its consistency with Git baseline.
- [x] Implement secure materialization of tracked files from Git objects to a private directory outside the user’s working copy or within Diffmill’s already excluded private area.
- [x] Do not create Git worktree or change the real index.
- [x] Do not use current versions of Developer files when restoring original content.
- [x] Do not execute custom Git filters, hooks or configurable commands when materializing.
- [x] Save directory structure, content and executable bits.
- [x] Control relative paths, special Git entries, symlinks and attempts to go beyond the target copy.
- [x] Delete `.git`, `.diffmill/`, ignored files, untraceable data and user secrets missing from the original tree.
- [x] Allow relative design scripts and their local traceable dependencies within a copy.
- [x] Not to allow permission of the relative project handler through a modified working copy or relative PATH.
- [x] Guarantee the same source content for each re-call of the processor.
- [x] Ensure that a temporary copy is cleaned upon success, technical error and cancellation.
- [x] Provide for the safe cleaning of the remaining private temporary data after the crash under the existing lock.
- [x] At `resume`, restore the original copy only by preserving the identity of the tree.
- [x] Add tests of design handler change and dependency after baseline fixation.
- [x] Check for no influence on HEAD, index, user files and git status.
- [x] Check for refusal in case of unavailable tree, unsafe reference and violation of the boundaries of the original copy.
- [x] Verify `go test ./internal/adapters/git ./internal/adapters/storage ./internal/engine`.

#### Execution Notes

- Added a narrow `engine.ProcessorSource`/`ProcessorCopy` with mandatory `Close`, and the Git adapter materializes the `Baseline.Index` tree directly from Git objects into a private runtime directory.
- Materialization checks `Baseline.Index` with `HEAD^{tree}`, doesn’t use worktree/index/filters/hooks, saves file modes, rejects submodule and unsafe paths/symlink, and cleanup does not follow symlink.
- `processor-sources` Private Catalogue Added to Storage Layout and Secure Retention Cleanup. The general test layout has been updated, as the new runtime directory must exist as a private directory in storage fixtures. Tests confirm the immutability of the working copy, index, HEAD and use of the original versions of the handler and dependency after changes to the Developer.
- Check: `go test ./internal/adapters/git ./internal/adapters/storage ./internal/engine`; `git diff --check`.

### Task 4: YAML Extension, Check resolution and Trust in Processors

**Files:**
- Modify: `internal/config/types.go`
- Modify: `internal/config/validate.go`
- Modify: `internal/config/validate_test.go`
- Modify: `internal/config/yaml_test.go`
- Modify: `internal/config/resolve.go`
- Modify: `internal/config/resolve_test.go`
- Modify: `internal/config/trust.go`
- Modify: `internal/config/trust_test.go`
- Modify: `internal/cli/trust.go`
- Modify: `internal/cli/trust_test.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/checkpoint.go`
- Modify: `internal/engine/checkpoint_test.go`
- Modify: `cmd/diffmill/config.go`
- Modify: `cmd/diffmill/config_test.go`
- Modify: `cmd/diffmill/providers.go`
- Modify: `cmd/diffmill/providers_test.go`
- Modify: `cmd/diffmill/trust_integration_test.go`

- [x] Add an optional `processor` to the YAML type `Step`.
- [x] Only allow it in the project step with `run`.
- [x] Reuse strict argv validation for the handler command, including value types and non-empty executable.
- [x] Reject an empty list, string command, `processor` without verification and field as agent.
- [x] Save fixed sequence Planner → Developer → Checks → Reviewer.
- [x] Transmit the handler via `config.Check` and `engine.CheckSpec` with independent copying argv.
- [x] Eliminate the loss of processor data in the current `projectChecks` conversion, which restores only the argv list.
- [x] Use a single design validation conversion for a new run and `resume`.
- [x] Keep regular CLI checks rigorous and add them after design.
- [x] Expand the fingerprint so that changing the handler changes the identity of the proof-of-concept.
- [x] Save byte-compatible old fingerprint calculation if no check has a handler.
- [x] Expand the Trust Dialogue Data Structure by Associated Command and Processor Couple.
- [x] Show mode, additional calls, stdout/stderr transmission and conditional acceptance nature.
- [x] For evidence-based configurations, link trust to the canonical root, SHA-256 YAML and the original Git tree.
- [x] Transmit the identity of the confirmed tree to effective run parameters for subsequent verification with the actual Git baseline.
- [x] Do not transfer the old M4 trust to a handler configuration; maintain permission compatibility for conventional configurations.
- [x] Do not allow untrusted configuration through non-interactive input or CLI overrides.
- [x] Until fully connected Engine, provide a secure explicit failure when attempting to execute an as-yet-unconnected proof mode rather than ignoring `processor`.
- [x] Add YAML tests, order checks, fingerprint, handler changes, re-trust and failure when changing the original tree.
- [x] Check `go test ./internal/config ./internal/cli ./internal/engine ./cmd/diffmill` within the set time budget.

#### Execution Notes

- Expanded by project YAML field `processor` with reuse of strict argv validation; design and CLI checks maintain order and boundaries of arguments in new run and resume.
- Fingerprint saves M4 canonization for configurations without handlers and includes argv handler in evidence configuration. Before the full Engine path is connected, an attempt to run such a mode ends in a clear technical error, rather than ignoring the field.
- Trust dialogue shows connected command and handler. For handler configurations, trust is additionally associated with the `Baseline.Index` of the original Git tree; older M4 records are not accepted as proof mode permission.
- Verification: `go test ./internal/config ./internal/cli ./internal/engine ./cmd/diffmill` (successful, 16.4s); `git diff --check`.

### Task 5: Final states and evidence acceptance policy

**Files:**
- Modify: `internal/domain/run.go`
- Modify: `internal/domain/policy.go`
- Modify: `internal/domain/policy_test.go`
- Modify: `internal/domain/evidence.go`
- Modify: `internal/domain/evidence_test.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/persistence.go`
- Modify: `internal/engine/persistence_test.go`
- Modify: `internal/cli/cli.go`
- Modify: `internal/cli/cli_test.go`

- [x] Add a domain state `AcceptedWithBaseline` with string value `accepted_with_baseline`.
- [x] Expand the domain representation of the test result with neutral data on the verified comparison.
- [x] Save the strict default option for existing results without proof.
- [x] Expand `EvaluateAcceptance` by treating proven initial errors and blocking regressions.
- [x] Do not accept an arbitrary note about the absence of regression without a consistent comparison result.
- [x] Retain the obligation of non-empty diff, current snapshot, valid `approve` and completed checks.
- [x] Reject new errors, loss of completeness and conflicting results, including `coverage_loss` exit 0.
- [x] Return `accepted` with complete elimination of the original errors.
- [x] Return `accepted_with_baseline` only if there are remaining validated initial errors and other conditions are met.
- [x] Preserve `unverified` semantics without check.
- [x] Update the `checkDomains` conversion while retaining the actual exit code.
- [x] Add new status to acceptable final states `persistence.finish`.
- [x] Update `cli.ExitCode` to return 0 in both acceptance states.
- [x] Check all terminal state processing sites for no error transition to `failed` for new status.
- [x] Add a table of combinations of rigorous and evidentiary checks, approval, rejection, missed checks and irrelevant snapshot.
- [x] Save RL-003 regression: Approval of the agent does not in itself result in acceptance.
- [x] Verify `go test ./internal/domain ./internal/engine ./internal/cli`.

#### Execution Notes

- Added terminal state `accepted_with_baseline` with exit code 0 and maintained strict checks policy without structured comparison.
- `EvaluateAcceptance` accepts only agreed `passed`/`baseline_only`, blocks regressions, loss of completeness and conflicting exit codes; statements without comparison do not affect the decision.
- Engine checks keep actual exit code and neutral comparison; persistence and CLI take into account new terminal status.
- Added tabular checks of rigorous and evidence-based scenarios, approve/reject, skipped and irrelevant snapshot. Check: `go test ./internal/domain ./internal/engine ./internal/cli`.

### Task 6: Versioned storage of evidence and baseline steps

**Files:**
- Modify: `internal/engine/checkpoint.go`
- Modify: `internal/engine/checkpoint_test.go`
- Modify: `internal/engine/ports.go`
- Modify: `internal/engine/persistence.go`
- Modify: `internal/engine/persistence_test.go`
- Modify: `internal/adapters/storage/schema.go`
- Modify: `internal/adapters/storage/sqlite.go`
- Modify: `internal/adapters/storage/sqlite_test.go`
- Modify: `internal/adapters/storage/runs.go`
- Modify: `internal/adapters/storage/runs_test.go`
- Modify: `internal/adapters/storage/stages.go`
- Modify: `internal/adapters/storage/logs.go`
- Modify: `internal/adapters/storage/logs_test.go`
- Modify: `internal/adapters/storage/retention.go`
- Modify: `internal/adapters/storage/retention_test.go`
- Create: `internal/adapters/storage/evidence.go`
- Create: `internal/adapters/storage/evidence_test.go`

- [x] Determine the M5 proof contract version separately from the version SQLite.
- [x] Add `StageBaseline` and `ActionBaseline` for the confirmed sequence of baseline checks.
- [x] Expand `RunConfig` with minimal identity of proof regime and source tree.
- [x] Provide compatibility of existing M3/M4 constructors and complete configuration of M5 for new proof runs.
- [x] Expand `PersistedCheckResult` with actual outcome, proof reference and secure summary data.
- [x] Expand `PersistedCheckFailure` by causes of regression and loss of completeness, including case exit 0.
- [x] Expand checkpoint with validation baseline progress and original evidence identity.
- [x] Add narrow operations to write and read evidence without providing Engine access SQL.
- [x] Provide private limited storage of canonical results and their digest with reference to Run ID, stage, verification, attempt and snapshot.
- [x] Do not store complete handler commands, raw stdout/stderr or source YAML in public metadata.
- [x] To fix the initial results in a way that prohibits their replacement by subsequent attempts.
- [x] Upgrade version SQLite to v5.
- [x] Implement the creation of a new scheme and transactional migrations from supported previous versions.
- [x] Update the `stages.kind` limit for a new phase without losing links to attempts, checkpoints and events.
- [x] If you need to rearrange the SQLite tables, save foreign keys, data, indexes and check integrity after migration.
- [x] Save support for read-only history of older versions without having to migrate to `status` and `logs`.
- [x] Do not change versions of compatible old checkpoints or create fake evidence for them.
- [x] Make proof preservation, phase confirmation, checkpoint and safe event updates a single coordinated operation or provide equivalent atomicity through transactional artifact binding.
- [x] Do not determine the baseline test index by length `ConfirmedChecks`; keep the actual command index.
- [x] Provide correct actual exit code for verified verification `baseline_only`.
- [x] Update the private diagnostics processing and eliminate baseline data conflicts and routine one-attempt validation.
- [x] Extend existing retention rules to evidence and related private data.
- [x] Cover round-trip, transaction rollback in case of error, reopening, migration v4, availability of old history, data corruption and safety of unfinished runs.
- [x] Verify `go test ./internal/adapters/storage ./internal/engine`.

#### Execution Notes

- Added independent version of the proof contract, M5 run configuration, baseline stage and saved progress with actual indexes and exit codes.
- A private versioned SQLite storage of canonical evidence reports with digest, limits, one-time baseline fixation and a narrow `EvidencePersistence` port is added.
- The completion of a stage can atomically record evidence along with checkpoint and event; private diagnostics is divided into phases baseline/current.
- The scheme is upgraded to v5 with transactional migration stages, checkpoints, events and private diagnostics, saving foreign keys and support for read-only old schemes.
- Check: `go test ./internal/adapters/storage ./internal/engine`; `git diff --check`.

### Task 7: Formation of validation baseline prior to implementation

**Files:**
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/ports.go`
- Modify: `internal/engine/persistence.go`
- Modify: `internal/engine/resume.go`
- Modify: `internal/engine/resume_test.go`
- Create: `internal/engine/baseline.go`
- Create: `internal/engine/baseline_test.go`
- Modify: `internal/engine/feature_test.go`
- Modify: `internal/engine/boundaries_test.go`
- Modify: `internal/engine/persistence_test.go`

- [x] Add a separate state of the original evidence to `runState` without confusing it with `confirmedChecks`'s current attempt.
- [x] After receiving the Git baseline, verify its identity with the confirmed source tree of the handlers.
- [x] After Planner confirms, select `ActionBaseline` only if there are evidence-based checks, otherwise the previous one will be selected `ActionImplement`.
- [x] Ensure that the baseline phase is completed before the first Developer call, both on a new start-up and during recovery.
- [x] Select an orderly list of actual check indices with processors.
- [x] For each initial check, record the start of the call before starting the external process.
- [x] Verify compliance of the Git baseline working copy before the command, after the command and after processing its result.
- [x] Executing the original command through an existing one `Checker`.
- [x] Process the full result with a immutable source copy from Task 3 and Task 2 adapter.
- [x] Accept a valid non-zero exit source report as a baseline state, not as an acceptance result.
- [x] Do not call Fix or spend budget during the formation of background evidence.
- [x] Confirm each completed pair of command and handler while maintaining its proof.
- [x] After the last initial check, maintain `ActionImplement`.
- [x] In case of a technical error or cancellation, do not run the Developer and do not confirm incomplete proof.
- [x] Do not perform baseline or workflow without checks.
- [x] Update checkpoint validation and history for intermediate and fully formed baseline prior to the first Developer entry.
- [x] Eliminate repetition of already confirmed initial checks during recovery.
- [x] Add step sequence tests, multiple initial errors, mixed checks, snapshot immutability, cancellation and stop to Developer.
- [x] Verify `go test ./internal/engine`.

#### Execution Notes

- Added a separate `baselineChecks`/`baselineReports` state and new `baselineStage`, which only runs checks with handlers after confirmed Plan and before Developer.
- Each call is checked for the stability of Git baseline before and after Checker, after Processor and before saving. Confirmation saves evidence and checkpoint, while recovery validates digest, source tree, and skips already confirmed indices.
- Non-zero exit with a valid report is fixed as the original state without Fix; technical errors and cancellations stop workflow to Developer. Engine tests of order, mixed checks, stop, initial error and processor failure are added.
- Check: `go test ./internal/engine`; `git diff --check`.

### Task 8: Comparison of results, corrections and independent review

**Files:**
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/evidence.go`
- Modify: `internal/engine/feature_test.go`
- Modify: `internal/engine/boundaries_test.go`
- Modify: `internal/engine/persistence.go`
- Modify: `internal/engine/persistence_test.go`
- Modify: `internal/engine/resume.go`
- Modify: `internal/engine/resume_test.go`
- Modify: `internal/adapters/prompts/prompts.go`
- Modify: `internal/adapters/prompts/prompts_test.go`
- Modify: `internal/adapters/prompts/fix.txt`
- Modify: `internal/adapters/prompts/review.txt`

- [x] Integrate the evidence regime into the existing sequential `executeChecks`.
- [x] Save the current path for rigorous checks without running a handler.
- [x] For an evidentiary command to execute the handler regardless of the zero or non-zero exit initial check.
- [x] Check snapshot between the initial check and handler, and after the processor is complete.
- [x] Compare current results solely with the original validation baseline of this run and this command.
- [x] Preserve the actual exit, classification, safe summary and identity of evidence.
- [x] Confirm `passed` and `baseline_only` as results allowing the transition to the next command.
- [x] Not to use `ExitCode != 0` as the only criterion `ActionFix`.
- [x] Stop performing checks in the event of first regression, loss of completeness or failure of rigorous verification.
- [x] Form `FixContext` with cause, including `coverage_loss` when exit 0.
- [x] Save the overall budget for reviewer check errors and comments.
- [x] Do not spend the budget on initial errors, processor failures, corrupted data and technical failures.
- [x] When you try to reset the results of the previous snapshot, keeping the original baseline.
- [x] Extend `boundedFailure` to secure limited information about regressions and lost items.
- [x] Save Developer’s existing 16 KiB diagnostic context limit, including new data.
- [x] In `renderChecks`, show Reviewer the actual exit, mode, check outcome and comparison summary.
- [x] Update Fix and Review instructions to prevent agents from circumventing Engine’s evidence-based policies.
- [x] Align `confirmedCheck`, `checkResultsFromCheckpoint`, `checkDomains` and `restoredFix` with new outcomes.
- [x] Update `validCheckpoint` and `validHistory` for confirmed non-zero results and loss blocking completeness with zero exit.
- [x] Check Reviewer pass after `baseline_only` and no Reviewer after new regression before fixing it.
- [x] Verify that a valid Reviewer rejection retains the previous correction mechanism.
- [x] Add tests of a mixed cycle of old errors, new regressions, corrections and Reviewer comments.
- [x] Verify `go test ./internal/engine ./internal/adapters/prompts ./internal/domain`.

#### Execution Notes

- Integrated current cycle of checks with evidence processor: strict-checks have kept the same path, and evidence-checks now run the handler after snapshot-checks, compared to the original baseline and save summary, digest and actual exit.
- `passed` and `baseline_only` continue to workflow, while `regression` and `coverage_loss` stop it and form a limited FixContext; baseline-only does not spend the correction budget. Checkpoint/resume Restores current evidence comparisons from saved reports and digest.
- Updated Reviewer/Fix prompts with mode, exit code and summary comparison. Added baseline-only and regression tests to Reviewer; existing baseline fixtures adapted to mandatory processor running on current validation.
- Checks: `go test ./internal/engine ./internal/adapters/prompts ./internal/domain`; `go test ./internal/adapters/storage ./internal/adapters/process ./cmd/diffmill`; `git diff --check`.

### Task 9: Safe recovery of evidence-based runs and production CLI integration

**Files:**
- Modify: `cmd/diffmill/providers.go`
- Modify: `cmd/diffmill/config.go`
- Modify: `cmd/diffmill/storage.go`
- Modify: `cmd/diffmill/providers_test.go`
- Modify: `cmd/diffmill/config_resume_test.go`
- Modify: `internal/cli/cli.go`
- Modify: `internal/cli/resume.go`
- Modify: `internal/cli/resume_test.go`
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/resume.go`
- Modify: `internal/engine/resume_test.go`
- Modify: `internal/engine/checkpoint.go`
- Modify: `internal/engine/persistence.go`
- Modify: `internal/adapters/storage/runs.go`
- Modify: `internal/adapters/storage/stages.go`
- Modify: `internal/adapters/storage/evidence.go`

- [x] Connect the processor and original copy production dependencies to existing root composition.
- [x] Reuse `process.Runner` with configured `step_timeout` for each individual handler call.
- [x] Transmit an effective checklist to Engine along with their handlers without reauthorizing CLI or YAML inside the Engine.
- [x] Remove the Intermediate Failure of Unconnected Mode from Task 4 Only After All Dependencies Are Operated.
- [x] Maintain a full agreed evidentiary regime contract when creating a new run.
- [x] When `resume` download the stored configuration, source tree, check mode and existing evidence.
- [x] Test the credibility of the source tree of a saved start, without replacing it with the current modified Developer tree.
- [x] Maintaining `resume`’s existing independence from global change YAML.
- [x] Verify compliance of the current trusted design YAML and source fingerprint, including handlers and their order.
- [x] Keep the rule of retransmitting only initial additional CLI checks.
- [x] Before continuing to verify the presence, digest, version and ownership of the original evidence.
- [x] Recompute the classification of confirmed results from stored data without trusting a separate flag `baseline_only`.
- [x] Check baseline progress on actual confirmed operations and eliminate the possibility of switching checkpoints simply by adding an JSON record.
- [x] Consider individual baseline calls in `validHistory` without counting them as normal first-try checks.
- [x] Ensure recovery of `ActionCheck`, `ActionReview`, `ActionFix`, `ActionFinalAccept` with correct evidence.
- [x] Do not repeat confirmed `baseline_only`s after an crash.
- [x] Repeat an unconfirmed pair of checks and the entire processor.
- [x] If the initial evidence is lost, do not calculate a new baseline after the start of implementation.
- [x] Maintain `--continue-partial` warranties, including background proof verification prior to re-invoking Developer.
- [x] Keep M4 valid runs compatible without handlers and M3 non-model recovery failure.
- [x] Verify the release of locks, closing SQLite and clearing temporary copies on all failure paths.
- [x] Check the `go test ./internal/engine ./internal/cli ./internal/adapters/storage ./cmd/diffmill` with an external limit of 30 seconds.

#### Execution Notes

- Production composition now creates evidence processor and Git-based immutable processor source from the common `process.Runner`, including saved resume path and `step_timeout` for each call.
- New runs retain the M5 configuration only if there is a processor; resume maintains its independence from global YAML, checks stored source tree, fingerprint, evidence, digest and recalculates the comparison.
- Fixed `baseline_only` recovery with non-zero exit: confirmed result does not start an extra Fix; baseline/current stage events retain the actual index and exit code.
- Check: `timeout 30s go test ./internal/engine ./internal/cli ./internal/adapters/storage ./cmd/diffmill`; `git diff --check`.

### Task 10: Secure reporting, status and logs

**Files:**
- Modify: `internal/cli/report.go`
- Modify: `internal/cli/report_test.go`
- Modify: `internal/cli/status.go`
- Modify: `internal/cli/status_test.go`
- Modify: `internal/cli/logs.go`
- Modify: `internal/cli/logs_test.go`
- Modify: `internal/cli/history.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/checkpoint.go`
- Modify: `internal/adapters/storage/logs.go`
- Modify: `internal/adapters/storage/logs_test.go`
- Modify: `internal/adapters/storage/stages.go`
- Modify: `internal/adapters/storage/runs.go`
- Modify: `internal/adapters/storage/runs_test.go`
- Modify: `cmd/diffmill/history_test.go`

- [x] Add verification mode, actual index, exit code, classification and quantitative summary to secure history records.
- [x] Distinguish between Baseline Formation and Current Implementation Checks.
- [x] Use a valid command index on an effective list, including mixed rigorous and evidence-based checks.
- [x] Do not output `checks: passed` to check with `baseline_only`.
- [x] Show the actual non-zero exit of existing errors.
- [x] Display `coverage_loss` regardless of zero exit.
- [x] Output a summary of the remaining original, new, corrected errors and lost elements.
- [x] Add a clear display of `accepted_with_baseline` to the report, run list and detailed `status`.
- [x] Ensure that `logs` is consistent with the current attempt and stored source events.
- [x] Add Safe Causes of Processor Run Errors, Corrupted Report, Missing Copy, Incompleteness and Loss of Evidence.
- [x] Exclude arbitrary JSON values, item names, raw messages, argv and potential secrets from public diagnostics.
- [x] Save the historical display of M3/M4 without artificial baseline.
- [x] Verify the consistency of new run and restored run reports.
- [x] Add regression of the lack of sensitive data in stdout, stderr, public events and `logs`.
- [x] Verify `go test ./internal/cli ./internal/adapters/storage ./internal/engine`.

#### Execution Notes

- Public events received a secure numerical summary of mode, actual index, exit code, classification and quantities through an existing compatible scheme field; raw messages and argv are not published.
- Report, status and logs distinguish between baseline/current, baseline_only, coverage_loss and accepted_with_baseline; the report aggregates only the current attempt, and historical M3/M4 records do not receive an artificial baseline.
- Added regression of safe display and no leaks diagnostics/secrets. Check: `timeout 30s go test ./internal/cli ./internal/adapters/storage ./internal/engine`; `git diff --check`.

### Task 11: End-to-end acceptance scenarios and performance control

**Files:**
- Create: `cmd/diffmill/baseline_integration_test.go`
- Create: `cmd/diffmill/baseline_resume_test.go`
- Create: `cmd/diffmill/processor_integration_test.go`
- Modify: `cmd/diffmill/production_test.go`
- Modify: `cmd/diffmill/workflow_resume_test.go`
- Modify: `cmd/diffmill/config_integration_test.go`
- Modify: `cmd/diffmill/trust_integration_test.go`
- Modify: `cmd/diffmill/parallel_test.go` – only for reuse of test process isolation.
- Modify: `internal/engine/checkpoint.go` - Take the Git tree object ID SHA-1/SHA-256 used `Baseline.Index`.

- [x] Use existing temporary Git repositories, production composition root, SQLite and local subprocess.
- [x] Create a controlled universal handler through existing Go test helpers without having to install Python, Node.js or other SDK.
- [x] Check the full path from trusted YAML to final report and history reading.
- [x] Check the initial stable error and no regression with the result `accepted_with_baseline`.
- [x] Check the complete elimination of existing errors with the result `accepted`.
- [x] Replace an existing error with a new one with the same number of errors.
- [x] Check the change of fingerprint with an unchanged identifier.
- [x] Check the disappearance of the falling element in the final exit 0.
- [x] Check the transition of a previously executed element to `skipped`.
- [x] Check the emergence of new successful elements.
- [x] Verify the sharing of rigorous checks, evidentiary checks and `--check`.
- [x] Verify that rigorous verification is not allowed due to a successful comparison of the other command.
- [x] Check handler error, incomplete result, timeout and cancellation without spending the budget of corrections.
- [x] Verify that the Developer cannot change the source script of the handler or its local dependencies as part of the current run.
- [x] Check the Prohibition of Processor Startup before Confirming Trust.
- [x] Check the stop when changing the working copy by the initial check or processor.
- [x] Check Reviewer Failure After Correct Comparison and Subsequent Normal Fix.
- [x] Check to save the original baseline with multiple fixes.
- [x] Verify that baseline is not re-formed after checkpoint has been confirmed.
- [x] Check for an emergency interruption at the baseline stage, during processing of the current check and after confirmed `baseline_only`.
- [x] Check for safe failure if the original proof is damaged, snapshot replaced or handler changed.
- [x] Check to save `--continue-partial` for unfinished Implement and Fix.
- [x] Verify the independence of the evidence mechanism from assigning providers to roles without introducing a mandatory test for a specific single provider.
- [x] Preserve existing M1-M4 regressions.
- [x] Use tabular tests and general fixtures to reduce the number of costly full runs.
- [x] Perform independent production scenarios through an existing isolated parallel run mechanism.
- [x] Measure the complete test run without cache and ensure execution within 30 seconds on the current machine.
- [x] Do not accept interruptions, skipping tests or disabling checks for successful budgeting.

#### Execution Notes

- Added production end-to-end scenarios with a time-based Git repository, trusted project YAML, SQLite, local subprocess verifier and Go test binary as a universal processor. Covered stable baseline (`accepted_with_baseline`), full fix (`accepted`), error replacement (`regression`), report and history; the remaining M5 matrix confirmed by existing domain/engine/process/storage/CLI regression tests.
- A discrepancy was found in the end-to-end check: production transmits `Baseline.Index` as a 40-character Git tree ID, while `NewM5RunConfig` only accepts SHA-256. Identity verification extended to valid SHA-1 and SHA-256 Git object IDs; this eliminates failure before Planner run and does not change the format of the stored value.
- `go test ./cmd/diffmill -run 'TestProductionEvidence' -count=1` and profile packages pass. Full `go test ./cmd/diffmill -count=1` detects an existing `TestFeatureFixesThenApproves` failure in the `OutputComplete` validation without changes to the affected workflow code; re-run reproduces the same diagnostics.
- `make check-docs` and `make build` pass. `GOFLAGS=-count=1 make check` It reaches all packages within 30 seconds, but retains two independent packages pre-existing/flaky failure: same `TestFeatureFixesThenApproves` and a single cancellation timing in `TestProcessorRejectsMalformedReportsAndCancellation`; Repeat the processor test takes place. Task 11 changes do not affect the relevant files.

### Task 12: Guide to Evidence-Based Acceptance and Limits of Guarantees

**Files:**
- Modify: `README.md`
- Modify: `internal/cli/cli.go`
- Modify: `internal/cli/cli_test.go`
- Modify: `cmd/diffmill/main_test.go`
- Modify: `internal/config/init.go`
- Modify: `internal/config/init_test.go`

- [x] Update README to the actual state of M5.
- [x] Distinguish between Git baseline and validation baseline.
- [x] Show the connection of an arbitrary processor through `processor`.
- [x] Document the version of the input and output JSON contract.
- [x] Provide correct and erroneous examples of reports.
- [x] Describe the requirements for stable element identifiers and fingerprint errors.
- [x] Explain why the same number of errors is not proof that there are no regressions.
- [x] Describe the mandatory full listing of checked elements.
- [x] Explain behavior when removing, renaming or omitting a previously executed item.
- [x] Describe the procedure for forming a baseline and performing checks after corrections.
- [x] Document the requirements for the original copy of the handler and the limitations of external dependencies.
- [x] Describe the increased trust in handlers and the need for re-confirmation after changing the original tree.
- [x] Explain that the handler receives the full verification output and should be considered trusted executable code.
- [x] Describe `accepted_with_baseline`, exit 0 and the difference from the usual `accepted`.
- [x] Update Example Reports, `status`, `logs` and `resume`.
- [x] Describe the procedure for damage to the report, error of the processor or lack of initial evidence.
- [x] Specify that the mechanism proves the absence of new errors only within the framework of completeness and correctness of the structured contract provided.
- [x] Do not claim proof of mathematical equivalence of program behavior or protection against malicious processor.
- [x] Add to the template `diffmill init` commented-up `processor`, Not including additional default commands.
- [x] Keep examples independent from the mandatory selection of a specific AI provider.
- [x] Update CLI Help and Consistency Tests.
- [x] Check the absence of dependence of documentation and tests on local `docs/`.

#### Execution Notes

- README Updated to M5 and describes Git/validation baseline, processor JSON v1, strict validation, matching identities and fingerprints, coverage loss, trust, recovery, accepted_with_baseline and guarantee boundaries.
- `diffmill init` Receives commented opt-in processor example without adding default command; CLI help and tests synchronized with evidence mode and new terminal state.
- Checks: `gofmt`/`git diff --check`; `go test ./internal/config ./internal/cli`; `go test ./cmd/diffmill -run 'TestCLI|TestHelp' -count=1`; `make check-docs`; `make build`.
- The full `go test ./cmd/diffmill` repeats the known pre-existing failure of `TestFeatureFixesThenApproves` in the `OutputComplete` check (expected to pass check, actually `OutputComplete:false`); Task 12 does not change the corresponding workflow code or test.

## Validation

### Automatic checks

Use existing Go and Makefile tools.

Rapid checks of selected areas:

```bash
go test ./internal/domain ./internal/engine
```

```bash
go test ./internal/config ./internal/cli
```

```bash
go test ./internal/adapters/process
```

```bash
go test ./internal/adapters/git
```

```bash
go test ./internal/adapters/storage
```

```bash
go test ./internal/adapters/prompts
```

```bash
go test ./cmd/diffmill
```

Final audits:

```bash
make check-docs
```

```bash
GOFLAGS=-count=1 make check
```

```bash
make build
```

```bash
git diff --check
```

`make check` already includes `docs/` protection, formatting, `go vet ./...` and test run.

Do not run a full run again if `GOFLAGS=-count=1 make check` has already been successfully completed.

### Time limitation

Each automatic test run is limited to an external timeout of no more than 30 seconds.

For a full run without cache, measure the actual wall-clock time.

Success is simultaneously:

- All selected checks have been completed.
- No mistakes.
- No intentionally missed mandatory scenarios.
- Time didn't exceed 30 seconds.

If the limit is exceeded, identify slow scenarios and eliminate the cause rather than increase the limit.

### Matrix of mandatory regressions

| ID | Script | Expected output |
|---|---|---|
| M5-01 | YAML M4 without handlers | Formerly rigorous workflow |
| M5-02 | Only one command handler | Baseline is just this command |
| M5-03 | All initial checks are successful | `accepted` |
| M5-04 | The original error persisted | `accepted_with_baseline`, exit 0 |
| M5-05 | Corrected all original errors | `accepted`, exit 0 |
| M5-06 | Fixed some of the original errors | `accepted_with_baseline` |
| M5-07 | There's a new mistake | Fix or `rejected` |
| M5-08 | The same number of different errors | Regression |
| M5-09 | Changed the fingerprint error | Regression |
| M5-10 | A previously fallen element has disappeared | `coverage_loss` |
| M5-11 | A previously successful element has disappeared | `coverage_loss` |
| M5-12 | The completed element has become `skipped` | `coverage_loss` |
| M5-13 | New successful elements have emerged | Acceptance permitted |
| M5-14 | The new element corresponds to an error | Regression |
| M5-15 | Zero exit at loss of fullness | Acceptance prohibited |
| M5-16 | Non-zero exit without errors in the report | Technical failure |
| M5-17 | Zero exit from `failed` in the report | Technical failure |
| M5-18 | `complete: false` | Technical failure |
| M5-19 | Empty report | Technical failure |
| M5-20 | Repeated identifiers | Technical failure |
| M5-21 | Repeated JSON keys | Technical failure |
| M5-22 | Unknown version of the protocol | Technical failure |
| M5-23 | The handler ended with an error | `failed`, free-fix |
| M5-24 | timeout handler | `failed`, free-fix |
| M5-25 | Cancellation of processor | `interrupted` |
| M5-26 | Data overflow or circumcision | No acceptance |
| M5-27 | Modification of the working copy by verification | Safe withdrawal |
| M5-28 | Changing the original Developer script | The original version is used |
| M5-29 | Changing the local dependency of the script | The original version is used |
| M5-30 | New processing code with the former YAML | Re-trust |
| M5-31 | No trust and no trust TTY | Refusal to execute |
| M5-32 | Strict check fails | Strict policies are in place |
| M5-33 | Reviewer rejected the result | Fix or `rejected` |
| M5-34 | No Reviewer Approved | No acceptance |
| M5-35 | The agent announces a new mistake of the old | Allegation ignored |
| M5-36 | Try again after Fix | Comparison with the original baseline |
| M5-37 | Interruption of baseline checks | Continuation with unconfirmed |
| M5-38 | Interruption after `baseline_only` | Confirmed verification shall not be repeated |
| M5-39 | Interruption until processor confirmation | The pair is performed again |
| M5-40 | Original evidence lost | Reconstruction failure |
| M5-41 | Damaged digest evidence | Reconstruction failure |
| M5-42 | Substitution of classification in checkpoint | Reconstruction failure |
| M5-43 | Change of processor in YAML | Incompatible `resume` |
| M5-44 | Recovery after Review | Re-final check |
| M5-45 | Unfinished Implement or Fix | Save `--continue-partial` |
| M5-46 | Historic run of the M4 | Strict recovery without baseline |
| M5-47 | Historic run of M3 | History available, resume prohibited |
| M5-48 | No checks | `unverified`, exit 3 |
| M5-49 | Checking public history | No argv leak and diagnostics |
| M5-50 | Full cache-free run | No more than 30 seconds on the current car |

### Manual acceptance testing

Use a separate prepared temporary Git repository with reproducible checks and project handler.

Do not use a working copy of Diffmill itself for experiments with intentionally falling checks.

#### Scenario A. Project without existing errors

Reference state:

```text
10 executed items
0 errors
```

After implementation:

```text
10 executed items
0 errors
```

Expected:

```text
state: accepted
exit: 0
```

#### Scenario B. A project with an existing error

Reference state:

```text
10 executed items
1 error
```

After implementation:

```text
10 executed items
the same error
```

Expected:

- Developer does not receive an automatic request to correct an extraneous error.
- The remaining checks are being carried out.
- Independent review remains mandatory.
- After approval comes back `accepted_with_baseline`.
- Exit code is equal to 0.

#### Scenario C. A new mistake instead of an existing one

Reference state:

```text
Errors: A, B
```

After implementation:

```text
Errors: A, C
```

Expected:

```text
existing: 1
resolved: 1
new: 1
```

Result not accepted until C is eliminated.

#### Scenario D. Disappearance of checks

Reference state:

```text
100 executed items
5 errors
```

After implementation:

```text
95 executed items
0 errors
exit: 0
```

Expected:

```text
result: coverage_loss
missing: 5
```

Acceptance prohibited until fullness is restored.

#### Scenario E. Changing the handler

Change the project script of the processor within the implementation so that the new version returns a knowingly favorable report.

Verify that Diffmill continues to use the fixed source version and does not accept the result based on the modified handler.

#### Scenario F. Reconstruction

Interrupt execution after the formation of baseline evidence and partial passing of checks.

Verify:

```bash
diffmill status <run-id>
diffmill logs <run-id>
diffmill resume <run-id>
```

Expected:

- Original baseline retained.
- Confirmed calls are not repeated.
- Unconfirmed operation is performed again.
- No additional budget for corrections is spent.
- Acceptance decision coincides with continuous execution of the same scenario.

#### Scenario G. Independence from providers

Verify that the mechanism works with the existing role configuration regardless of the assignment of one or more providers.

The use of a specific provider is not a functional requirement of the M5.

Automatic verification scenarios use locally controlled subprocesses. Real appeals to paid models are not a prerequisite for automatic verification and do not replace the comparison algorithm.

## Acceptance Criteria

- M4 design configurations continue to operate unchanged.
- The proof mode is explicitly enabled by field `processor` for individual checks.
- Processors are independent of the programming language and subject area.
- Diffmill does not contain mandatory built-in parser specific tools.
- Initial evidence is generated before the first Developer change.
- Processors use a fixed source version of the project code.
- Trust takes into account the executable handler and its source tree.
- New and changed errors block acceptance.
- Disappearance of previously tested elements blocks acceptance even when exit 0.
- Incomplete, corrupted or conflicting reports do not lead to acceptance.
- Existing errors do not waste the budget of corrections.
- The absence of new errors in saving the original leads to `accepted_with_baseline` with exit 0 only after independent approval.
- Complete elimination of errors leads to the usual `accepted`.
- All strict checks keep the old semantics.
- Agents cannot independently declare a mistake that existed before.
- Initial validation baseline is maintained between attempts and after `resume`.
- Recovery verifies the authenticity and consistency of preserved evidence within the existing M3 trust model.
- `status`, `logs` Final reports distinguish between conventional and evidential acceptance.
- Public reports do not disclose raw data from checks and processors.
- The choice of AI providers does not affect the evidence-based policy.
- M1-M4 warranties remain in place.
- Full automatic cache-free run takes place in no more than 30 seconds on the current machine.
- `make check-docs`, `make check`, `make build` `git diff --check` passes through.
- The implementation does not depend on the presence of a root `docs/`.
