<!-- ralphex-base: 841284a9262d93328394537504807f85ac08e79c -->

# Diffmill M1 - Clean Lite architecture and engine with Ralphex experience

<!-- plan-slug: implement-m1-clean-engine-with-ralphex-lessons -->

## Goal

To lay the architectural foundation of Diffmill on the principles of lightweight Clean Architecture and Hexagonal Architecture (Ports & Adapters).

Use Ralphex’s proven operational expertise as a source of architectural constraints, reliability requirements and regression scenarios.

Implement the first end-to-end scenario from task statement through planning, implementation, verification and independent review to accepted change in Git working copy.

Confirm the engine’s operability with automatic tests with fake executors without external AI services, authorization and token consumption.

Capture architecture and lessons learned in local documentation for further implementation of M2–M5.

## Context

### Current state of Diffmill

- `go.mod` — Module `github.com/Sergionius/diffmill`, Go 1.26.0, no external dependencies.
- `cmd/diffmill/main.go` — The entry point and `run(args []string, out, errOut io.Writer) int` feature that supports help, version and doctor.
- `cmd/diffmill/main_test.go` — CLI tabular tests using a standard package `testing`.
- `Makefile` — command `check`, `test`, `build`, `clean`. Formatting is checked only for `cmd`.
- `.github/workflows/ci.yml` — Existing CI executes `make check build` and checks the binary version.
- There are no internal packages.
- The `docs/` Root Catalogue Is Deliberately Excluded from Git.

### Existing documentation

- `docs/mvp.md` — stage M1 and readiness criteria.
- `docs/contracts.md` — Contracts of executors, transitions, acceptance rules and Git.
- `docs/architecture.md` — architectural sketch, requiring updating according to the decision.
- `docs/README.md` — navigation by local documentation.
- `docs/diffmill.mvp.yaml` — future configuration of the M4.
- `docs/research.md` — market-examination.

### Source of operational experience

Local repository:

```text
~/Developer/pi-toolkit/
```

Audit study:

```text
2a8206de64419e54db4c1a67bb0edb5e1b9bc9fd
```

Main sources:

- `docs/ralphex.md`
- `extensions/ralphex/index.ts`
- `extensions/ralphex/process.ts`
- `extensions/ralphex/prompts.ts`
- `extensions/ralphex/diagnostics.ts`
- `extensions/ralphex/worker-logs.ts`
- `extensions/ralphex/model-config.ts`
- `extensions/ralphex/plan.ts`
- `extensions/ralphex/ask-claude.sh`
- `extensions/plan/index.ts`
- `extensions/lib/process-tree.ts`
- `tests/ralphex.test.ts`
- `tests/ralphex-process.test.ts`
- `tests/ralphex-worker.test.ts`
- `tests/ralphex-claude.test.sh`

Historical corrections to be documented:

| Committ | Confirmed experience | Stage |
|---|---|---|
| `4d1fdad` | Stable baseline between attempts | M1 |
| `f6a8b61` | Diagnosing a failed command and preserving partial changes | M1, M2 |
| `3d61df1` | Preexisting error checks | M1, M5 |
| `b4f6c19` | Watchdog and Diagnostics of Hidden Executor Errors | M1, M2 |
| `7361f0f` | Protecting secrets, limiting log storage, stopping the process tree | M2, M3 |
| `c831df4` | Early closing of stdin and EPIPE | M2 |
| `21c5005` | Model Priority and Side Generated Files | M1, M4 |
| `72285cc` | Preservation of model configuration | M4 |
| `6ba2f9f` | Validation of structured data of executors | M1, M2 |
| `a150bcb` | Verification of real interfaces, dependencies and structural blockers | M2 |
| `1abcca2` | Absence of HEAD in the new repository | M1 |
| `b700cb1` | Unwanted copying of examples from prompts | M2 |

Ralphex is a source of validated issues, not an architectural template or Diffmill feature set.

### Architectural solution adopted

Use Clean Lite + Hexagonal Architecture with a separate M1 domain layer.

```text
                   cmd/diffmill
                  Composition root
                         │
                   internal/cli
                         │
                  internal/engine
                         │
                  internal/domain

             Engine defines the ports
                         ▲
                         │
                 internal/adapters
            ┌────────┬───┴────┬────────┐
           git       pi     claude   process
           M1        M2       M2       M2
```

The diagram shows the roles of components. Source code dependencies are directed inward: adapters implement engine-defined interfaces, the engine does not import adapters.

### Responsibility of layers

| Layer | Responsibility |
|---|---|
| `internal/domain` | Conditions, verdicts, correction policies and acceptance rules |
| `internal/engine` | Workflow Orchestra, Ports, query contracts, execution sequence |
| `internal/cli` | Arguments, commands, withdrawals, reports and return codes |
| `internal/adapters/git` | Work with Git, baseline, snapshot, diff |
| `cmd/diffmill` | Creating and Linking Specific Dependencies |

### Dependency rules

| Package | Permitted internal dependencies |
|---|---|
| `domain` | No |
| `engine` | `domain` |
| `cli` | `engine`, `domain` |
| `adapters/git` | `engine`, `domain` necessaryly |
| `cmd/diffmill` | `cli`, `engine`, specific adapters and `domain` necessaryly |

Mandatory restrictions:

- Domain doesn’t run I/O and doesn’t depend on infrastructure.
- Engine does not import specific adapters.
- Engine is independent of CLI, Git commands, YAML, SQLite and `os/exec`.
- The CLI does not implement business rules.
- Adapters do not control workflow transitions.
- Interfaces are defined on the consumer side.
- Specific dependencies are associated in composition root.
- Uses explicit dependency implementation without DI container.
- Business rules are not duplicated between layers.
- Fake executors exist exclusively in `_test.go`.

### Target structure of M1

```text
cmd/
└── diffmill/
    ├── main.go
    ├── main_test.go
    └── feature_test.go

internal/
├── domain/
│   ├── run.go
│   ├── review.go
│   ├── policy.go
│   └── domain rule tests
│
├── engine/
│   ├── feature.go
│   ├── ports.go
│   ├── types.go
│   ├── review.go
│   └── orchestration tests
│
├── cli/
│   ├── cli.go
│   ├── report.go
│   └── interface tests
│
└── adapters/
    └── git/
        ├── workspace.go
        ├── snapshot.go
        └── integration tests
```

Do not create additional files or packages without implemented functionality.

## Scope

- Documentation of confirmed lessons from Ralphex.
- Creating a local catalog of regression scenarios.
- Clean Lite + Hexagonal Architecture Fixed.
- Updating contracts and phases M1–M5.
- Separation of the domain layer.
- Distribution of the engine and its outgoing ports.
- Selection of CLI from the entry point.
- Implementation of the Git Adapter.
- Command `diffmill run feature <task>`.
- Typed Contracts of Executors and Auditors.
- Consistent Workflow with Corrections.
- Stable run baseline and individual snapshots of attempts.
- Controlling the immutability of HEAD, the branch and this index.
- Strict validation of the JSON verdict.
- Keeping up-to-date diagnostics and partial changes.
- Managing errors, cancellations and terminal states.
- CLI human-readable report and agreed return codes.
- Regression tests applicable to M1 Ralphex problems.
- Verification of architectural boundaries.
- Updating Makefile and Root README.

## Out of Scope

- Any changes in the `~/Developer/pi-toolkit/`.
- Mechanical Transfer of Ralphex TypeScript Code.
- Compatibility with Ralphex commands.
- Real-world Pi, Claude Code, Codex and other agents adapters.
- Real run of project check commands.
- Implementing Inactivity Watchdog and Tree Control Processes Up to M2.
- Paid Calls, Network Requests and Authorization Verification.
- YAML-configuration and `diffmill init`.
- SQLite, Permanent state storage, resume, status and logs.
- Background processes, run locks and isolated working copies.
- DAG, parallel performance, fallback and technical retry.
- Automatic recognition of failed checks as successful based on the conclusion of an agent.
- Automatic correction of extraneous project problems.
- Automatic creation of Git baseline in a repository without HEAD.
- Automatic rollback of user changes.
- Design-specific exceptions for SwiftPM, Flutter and other ecosystems.
- Generic Repository, CQRS, Event Bus and DI container.
- Universal SDK Agents and Workflow Designer.
- Empty packages for future stages.
- Changes to the rules for removing `docs/` from Git.
- Implementation of the functionality of M2-M5.

## Implementation Steps

### Task 1: Catalogue of operational lessons and regression scenarios Ralphex

**Files:**
- Create: `docs/ralphex-lessons.md`

- [x] Use the results of the local `~/Developer/pi-toolkit/` study and record the audit, analysis area and source limitations.
- [x] Verify significant findings with relevant functions, tests and historical changes through `git log` and `git show`.
- [x] For historical tests, consider previous `.mjs` expansions before migrating to TypeScript.
- [x] Explore additional related implementations and regressions in `extensions/lib/process-tree.ts`, process control tests and diagnostic data storage.
- [x] Separate confirmed operational problems, ongoing implementation safeguards and potential risks without making assumptions about incidents.
- [x] Create stable lesson identifiers such as `RL-001`, `RL-002` for subsequent references from technical documentation and test scenarios.
- [x] For each individual problem, fix the problem and root cause, source reference, Ralphex solution, relevance to Diffmill, prevention method, implementation step and regression test.
- [x] Use links to specific commits and exact file paths, test names or functions, not just behavior descriptions.
- [x] Describe the hanging of a silent executor, the false triggering of watchdog during an active instrument and the individual time limit of the instrument.
- [x] Describe the problem of completing only the parenting process, surviving detached offspring, ignoring SIGTERM and needing controlled escalation.
- [x] Describe the early closure of stdin and EPIPE by separating the expected completion of a short command from incomplete transmission of a mandatory request to an agent.
- [x] Describe exit 0 cases at `stopReason=error`, `aborted`, flow error, automatic repeat exhaustion and provider error.
- [x] Describe the difference between a confirmed recovery time error and a terminal error that should not be concealed by a random subsequent record.
- [x] Describe a failed JSON, damaged records, blank answers, no final result and unfinished threads.
- [x] To fix the difference between the admissibility of an incomplete diagnostic event and the inadmissibility of an incomplete final result.
- [x] Describe the loss of command, stdout, stderr and causes of error in a repeat attempt where only the final failure marker was passed to the executor.
- [x] Describe the need for a stable baseline with multiple attempts and compare the current result with the previous attempt on a separate snapshot.
- [x] Describe the preservation of partially completed work, recovery from interruption and the risk of re-performing already completed activities.
- [x] Describe check errors that existed before the task, the inability to prove no regression and the unavailability of the test environment.
- [x] Describe the problem of generated files and the reason for rejecting hard-line exceptions to specific projects in Diffmill.
- [x] Describe secret leaks through JSON-shielding, nested diagnostic strings, environment variables and uncontrolled log accumulation.
- [x] Describe the priority of model configurations, overt redefinitions, trust in design configuration, lack of model and prohibition of hidden fallback.
- [x] Describe the use of fresh sessions with an explicit assignment of task, plan, full diff, results of checks and relevant comments.
- [x] Describe the accumulated experience of prompts: checking real signatures and calling code, limiting the scope of the problem, preserving existing changes, different compilation and verification behavior, confirming comments before correcting.
- [x] Describe the problem of copying demonstration values from prompts and the dependence of the quality of the result on specific formulations.
- [x] Capture Ralphex solutions that are intentionally not portable: mandatory commits, plan management through checkboxes, automatic HEAD creation, specific TypeScript workbook markers, individual additional attempts and design-specific exceptions.
- [x] Complete the document with a matrix `Lesson ID → Diffmill milestone → problem prevented → planned regression scenario`.
- [x] Verify that the document contains all seven mandatory fields for each problem and does not change `pi-toolkit`.

### Task 2: Document the architecture and update the technical specification

**Files:**
- Modify: `docs/architecture.md`
- Modify: `docs/mvp.md`
- Modify: `docs/contracts.md`
- Modify: `docs/README.md`

- [x] Update the `docs/architecture.md` by fixing Clean Lite + Hexagonal Architecture as an adopted design solution operating with the M1.
- [x] Describe the reasons for choosing: kernel independence from providers, testability without LLM, extensibility of infrastructure and no excessive complexity of complete Clean Architecture.
- [x] Fix responsibility for `domain`, `engine`, `cli`, `adapters` and composition root.
- [x] Add a component diagram and table of permitted dependency directions.
- [x] Ban infrastructure dependencies in Domain and specific adapters in Engine.
- [x] To fix the principle of definition of interfaces on the consumer side and explicit introduction of dependencies.
- [x] Describe the differentiation of domain rules, orchestration, external format conversion and user output.
- [x] Describe the order of adding artists through existing ports and composition root without provider conditions in the engine.
- [x] Describe layer testing and the use of `docs/ralphex-lessons.md` as a source for regression scenarios.
- [x] Fix the limitations against premature complication: no universal factories, DI containers, Event Bus, superfluous DTO, empty interfaces and packages.
- [x] `docs/contracts.md` explicitly separates process success, executor response validity and acceptance criteria.
- [x] Clarify the difference between an immutable baseline start and a changeable snapshot of a previous attempt.
- [x] Record the preservation of partial changes in case of a technical error or cancellation without automatic rollback and restart.
- [x] Record the transmission of actual command, exit and limited current diagnostics instead of a common failure marker.
- [x] Notice that a non-valid final response cannot be received by text marker, intermediate event or exit 0.
- [x] Separate domain patch after check or review and technical retry after infrastructure failure.
- [x] Maintain a strict M1 policy: A non-zero exit of a given validation is not considered successful, even if the agent claims that an error has existed before.
- [x] Fix the prohibition of non-regression pass correction and the absence of an automatic non-regression pass mechanism in M1.
- [x] For M2, describe the need to distinguish between total deadline, inactivity watchdog and active instrument duration; do not equate tool silence with agent hovering without state confirmation.
- [x] For M2, describe the process tree stoppage, detached descendants, EPIPE processing, flow errors, terminal events and no confirmed final response.
- [x] For M2, fix the need to reconcile the real CLI Pi and Claude formats with diagnostic requirements before final choice of text or event protocol.
- [x] For M2, record the storage of role-playing prompts next to adapters and check them for mandatory constraints, context, task area, and output formats.
- [x] For M2–M3, describe the minimization of sensitive data, cleaning diagnostics prior to serialization, closed file rights, individual attempt data and limited retention period.
- [x] For M3, describe saving the original baseline, snapshots of attempts, and a unique result of each step for safe recovery.
- [x] For the M4, record an explicit model selection, agreed configuration priority, no secrets in the YAML and a ban on hidden model replacement.
- [x] For the M5, fix a project scenario with an existing validation error and assess whether there is a need for evidence-based comparisons to baseline without introducing a new acceptance mechanism in advance.
- [x] Add links to Ralphex lesson identifiers in relevant sections.
- [x] Update the structure of M1 to `docs/mvp.md`, replacing `internal/workspace` with `internal/adapters/git` and adding `internal/domain` and `internal/cli`.
- [x] Distribute confirmed future regression scenarios to M2–M5 without transferring their implementation to M1.
- [x] Update the `docs/README.md` document study routine by incorporating Ralphex’s architectural rules and lesson catalogue.
- [x] Preserve existing security, platform and border solutions MVP.
- [x] Check the absence of contradictions between documents and keep their local status unchanged `.gitignore`.

### Task 3: First end-to-end scenario and minimal architectural framework

**Files:**
- Modify: `cmd/diffmill/main.go`
- Modify: `cmd/diffmill/main_test.go`
- Create: `cmd/diffmill/feature_test.go`
- Create: `internal/domain/run.go`
- Create: `internal/domain/review.go`
- Create: `internal/domain/policy.go`
- Create: `internal/engine/feature.go`
- Create: `internal/engine/ports.go`
- Create: `internal/engine/types.go`
- Create: `internal/engine/review.go`
- Create: `internal/cli/cli.go`
- Create: `internal/cli/report.go`
- Create: `internal/adapters/git/workspace.go`
- Create: `internal/adapters/git/snapshot.go`
- Modify: `Makefile`

- [x] Start implementing code by writing the `TestFeatureFixesThenApproves` integration test in `cmd/diffmill/feature_test.go`.
- [x] Create an auxiliary function for preparing a temporary Git repository through `t.TempDir()` with a local test identity disabled by the signature of test commits and the original coded `greeting.txt` with a string `hello`.
- [x] Isolate the test repository from the current project, the global Git config, and legacy environment variables that can reroute Git operations.
- [x] Implement fake executors and verification in `_test.go`, recording the order of calls, arguments, and actual file contents.
- [x] Call CLI via Go function with embedded dependencies and arguments `run`, `feature`, `Greet the user by name`.
- [x] Set the planner's result `Add a name and a greeting`.
- [x] Set an initial implementation that records `Ada` in `greeting.txt`.
- [x] Set a test that requires `hello` and returns in the absence of non-zero exit with diagnostics `missing greeting`.
- [x] Make the first edit, which according to the obtained diagnostics records `hello Ada`.
- [x] Ask the auditor's first response `{"verdict":"request-changes","findings":["Add an exclamation mark"]}`.
- [x] Ask the second edit recording `hello Ada!` and the subsequent reviewer's response `{"verdict":"approve","findings":[]}`.
- [x] Describe the expected order of calls `plan → implement → check → fix → check → review → fix → check → review`.
- [x] Verify the accurate transmission of both causes of correction, the original task, the plan full diff from the original `hello` and the current results of the checks.
- [x] Check the final contents of the file, the immutability of HEAD and index, the state of `accepted` and the return code 0.
- [x] Implement the minimum typed domain states, verdicts and correction policies required for a script.
- [x] Determine the minimum ports of Planner, Developer, Reviewer, Checker and Workspace in `internal/engine/ports.go`.
- [x] Identify typed queries and port interaction results in `internal/engine/types.go` without duplicate domain types.
- [x] Transfer `context.Context` and the working directory explicitly without changing the global work directory of the process.
- [x] Implement the minimum functionality of the Git adapter to obtain baseline, snapshot and full diff.
- [x] Implement the Main Scenario Sequence Using Ports and Domain Policy.
- [x] Add primary decoding of a structured auditor response with conversion to a domain verdict.
- [x] Transfer the analysis of arguments and existing service commands to `internal/cli`.
- [x] Leave `cmd/diffmill/main.go` the dependency assembly and run point CLI.
- [x] Save the existing `run` function as a production wrapper or update its caller code and tests in a consistent manner.
- [x] Add CLI run with embedded dependencies for integration tests.
- [x] Provide a clear failure of normal start-up without adapters before any file changes.
- [x] Update the existing test of an unknown `run` command as it is now a known command with incomplete arguments.
- [x] Expand both `gofmt` checks in Makefile from `cmd` to `cmd internal`.
- [x] Pass the basic integration test, existing CLI tests and `make check build`.

### Task 4: Domain Acceptance Rules and Limits

**Files:**
- Modify: `internal/domain/run.go`
- Modify: `internal/domain/review.go`
- Modify: `internal/domain/policy.go`
- Create: `internal/domain/policy_test.go`
- Create: `internal/domain/review_test.go`
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/types.go`

- [x] Lock typed terminal states `accepted`, `rejected`, `failed`, `unverified` and `interrupted`.
- [x] Determine `approve` Domain Verdicts and `request-changes`.
- [x] Verify the consistency of the verdict and the list of comments, regardless of the format of the original JSON.
- [x] Implement a domain policy with a shared budget of two default fixes.
- [x] Distinguish between the absence of an explicitly defined limit and a clear 0 in policymaking.
- [x] Ensure the use of a single budget for failed audits and auditor failures.
- [x] Determine the rules for accepting a result: non-empty change, successful specified checks, valid approval and compliance of the verified snapshot with the current one.
- [x] To state that the successful result of the executor is not in itself a basis for acceptance.
- [x] Notice that the absence of validation when approved means `unverified`, not `accepted`.
- [x] Note that an empty final diff and no new change after fix mean `rejected`.
- [x] Distinguish domain waiver from technical execution error.
- [x] Transfer appropriate solutions from Engine procedural code to domain functions or methods without duplicating them in other layers.
- [x] Add tabular tests of acceptance rules, admissible verdicts, limits, no changes and invalid approval.
- [x] Add a regression scenario confirming that the executor's successful performance message does not override the failed verification.
- [x] Provide domain tests without Git, file system, external processes and fake infrastructure adapters.
- [x] Run `go test ./internal/domain ./cmd/diffmill` and `make check build`.

### Task 5: Git-adapter, stable baseline and safety of changes

**Files:**
- Modify: `internal/adapters/git/workspace.go`
- Modify: `internal/adapters/git/snapshot.go`
- Create: `internal/adapters/git/workspace_test.go`
- Create: `internal/adapters/git/snapshot_test.go`
- Modify: `internal/engine/ports.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/feature.go`
- Modify: `cmd/diffmill/feature_test.go`

- [x] Check before calling the planner that the working directory belongs to a regular Git repository with an existing one HEAD.
- [x] Refuse to start in the absence of HEAD without automatically creating the original commit.
- [x] Require clean real index and work tree, including untracked files.
- [x] Reject run for unfinished Git operations, including merge, rebase, cherry-pick, revert and active sequences.
- [x] Save the original HEAD, branch link and tree of this index as an immutable baseline of the entire run.
- [x] Separately store the snapshot immediately before each writing attempt to detect a lack of progress.
- [x] Do not replace the original baseline with an intermediate attempt after a reviewer error or failure.
- [x] Represent baseline and snapshot in a Workspace contract with values that Engine can compare without knowing the Git commands and the internal structure of the index.
- [x] Implement snapshots through a separate temporary `GIT_INDEX_FILE` outside the work tree: initializing from the original HEAD, enabling changes and obtaining a tree ID.
- [x] Limit the `GIT_INDEX_FILE` variable to specific Git sub-commands without altering the global environment and present index.
- [x] Ensure that the temporary index and associated temporary files are deleted upon successful termination, error and cancellation.
- [x] Consider the creation, deletion, modification of content and file modes; exclude ignored untracked files.
- [x] Do not introduce exceptions for specific file names or technologies beyond the Git rules.
- [x] Form a full diff between the source tree and the current snapshot without external diff and textconv.
- [x] Receive a list of modified paths without unsafely separating filenames by space or line translation.
- [x] Reject unsupported binary changes and incomplete diff with understandable technical error.
- [x] After each step, through Workspace, check HEAD, branch and the real index with baseline.
- [x] Control the immutability of files during scheduling, each check and review; allow changes only during implementation and fix.
- [x] Re-check the snapshot immediately before issuing the final result and revoke the approval in case of mismatch.
- [x] When an unexpected change is detected, terminate as `failed` without automatically restoring, deleting or overwriting files.
- [x] Cover with tests no Git repository, no HEAD, dirty wood, staged changes, untracked files and unfinished operations.
- [x] Check the correctness of snapshots for a new file, deletion, mode change and ignored file.
- [x] Check the stop when HEAD is replaced, branch changes, this index change and recording during a review.
- [x] Add an `4d1fdad` regression test: the first attempt changes one file, the next one changes another; the final diff must contain both changes relative to the original baseline.
- [x] Add a regression test where fix does not change anything from the previous snapshot, although the total diff from baseline remains empty.
- [x] Check the safety of partial changes in case of executor error and cancellation without automatic continuation of work.
- [x] Check the immutability of this index in normal execution.
- [x] Ensure that the Git Adapter does not make decisions about limits, patches and domain outcomes.
- [x] Run `go test ./internal/adapters/git ./cmd/diffmill` and `make check build`.

### Task 6: Executor contracts and strict response validation

**Files:**
- Modify: `internal/engine/ports.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/review.go`
- Create: `internal/engine/review_test.go`
- Create: `internal/engine/feature_test.go`
- Modify: `cmd/diffmill/feature_test.go`

- [x] Check for a non-empty scheduling result after removing surrounding space symbols; empty plan completes run as `failed`.
- [x] Transfer the original task and plan to each implementation call, regardless of the previous session.
- [x] Use the diff removed by the engine instead of a text summary of the artist when making decisions.
- [x] Use one Developer port for implement and fix, distinguishing calls through a typed query context.
- [x] Transmit the current full diff, correction number and only the actual reason.
- [x] For a failed test, transmit it argv, exit and tail diagnostics no larger than 16 KiB.
- [x] To refuse the auditor to transfer the list of findings without outdated diagnostics of previous checks.
- [x] Keep the history of individual attempts in memory without confusing it with the actual context of correction.
- [x] Transfer to the auditor a task, plan, full diff from baseline and results of current check pass or a clear sign of skipped.
- [x] Implement a rigorous parsing of one JSON review object with mandatory `verdict` fields and `findings`.
- [x] Separate JSON format validation in Engine and semantics verification in Domain.
- [x] Reject missing fields, nulls, inappropriate types, unknown fields and verdicts, Markdown wrappers, additional JSON objects, and extraneous text.
- [x] Reject a truncated JSON and an empty response regardless of the artist's perceived success.
- [x] Not to include in the Engine knowledge of the external JSON envelope of a particular provider; its conversion remains the responsibility of the future M2 adapter.
- [x] Handle executor error prior to payload parsing: A correct JSON must not override process error or a terminal error reported by the adapter.
- [x] Add tabular tests of valid and inadmissible auditor responses.
- [x] Add context transfer tests, diagnostic limitations, blank plan and no outdated reasons for correction.
- [x] Add regression based on `f6a8b61`: the first check returns a specific command and compiler error; the next try gets both parts of the diagnostics, not the general failure text.
- [x] Add regression based on `b4f6c19`: the fake adapter returns an externally correct result along with a terminal error; the Engine does not accept the result.
- [x] Verify that a failed response completes the run without attempting to correct it by calling the agent again.
- [x] Use fake port implementations without real Git and external processes for Engine modular tests.
- [x] Run `go test ./internal/domain ./internal/engine ./cmd/diffmill` and `make check build`.

### Task 7: Workflow Orchestration and Terminal Outcome Processing

**Files:**
- Modify: `internal/engine/feature.go`
- Modify: `internal/engine/types.go`
- Modify: `internal/engine/feature_test.go`
- Modify: `cmd/diffmill/feature_test.go`

- [x] Validate mandatory dependencies and parameters before calling the first executor.
- [x] Perform planning exactly once, regardless of the number of corrections.
- [x] After the initial implementation and each edit, receive a new snapshot before starting checks.
- [x] Use domain rules to determine the admissibility of the next edit and final state.
- [x] Perform checks sequentially to the first unsuccessful command, saving argv, exit, stdout and stderr of each completed call.
- [x] After any correction, start performing all checks with the first command.
- [x] Distinguish between non-zero exit run check and technical error of its run.
- [x] With non-zero exit, direct the task to correction without calling a reviewer.
- [x] Do not accept the assertion of a pre-existing error as a substitute for successful verification.
- [x] Use a single correction counter for failed checks and `request-changes`.
- [x] After the last permitted edit, complete a full pass of checks and upon their success, review; the next failure completes the run as `rejected`.
- [x] At limit 0, complete the first failure without a fix call.
- [x] In the absence of checks, allow a review and transmit a clear state skipped.
- [x] Agent error, inability to run the check, timeout, working copy error and invalid data to terminate as `failed` without spending corrections on technical repeats.
- [x] Handle context cancellation as `interrupted`, checking between stages and before subsequent calls; distinguish cancellation from timeout error.
- [x] Ensure that no follow-up calls and checks are made after the terminal outcome.
- [x] Form a structured history of steps and attempts without formatting the terminal output inside Engine.
- [x] Add tests of successful execution without edits, zero limit, limit exhaustion by checks, limit exhaustion by the auditor and mixed cycle.
- [x] Add tests of multiple checks, re-start with first command and no premature review.
- [x] Add empty diff tests, edits without changes, no checks, technical errors and cancellation at different stages.
- [x] Add a regression to the old error problem that goes back to Ralphex: check steadily drops, executor calls the cause existing before, but the run does not receive `accepted`.
- [x] Verify that a technical error after a partial change does not result in an automatic re-implementation.
- [x] Check in tests the state, order and number of calls, arguments and the absence of unnecessary stages.
- [x] Run `go test ./internal/engine ./cmd/diffmill` and `make check build`.

### Task 8: CLI Interface, Secure Reports and Composition Root

**Files:**
- Modify: `cmd/diffmill/main.go`
- Modify: `cmd/diffmill/main_test.go`
- Modify: `cmd/diffmill/feature_test.go`
- Modify: `internal/cli/cli.go`
- Modify: `internal/cli/report.go`
- Create: `internal/cli/cli_test.go`
- Create: `internal/cli/report_test.go`
- Modify: `internal/engine/types.go`

- [x] Complete the allocation of user interface in `internal/cli`.
- [x] Leave `cmd/diffmill/main.go` responsible for creating dependencies, setting context, running CLI and passing the exit code to the operating system.
- [x] Do not create real agent adapters or substitute test implementations in production composition root.
- [x] Update help with `diffmill run feature <task>` syntax and current stage constraints.
- [x] Validate the number of arguments, workflow name and a non-empty task before referring to the working copy and executors.
- [x] Save the previous behavior of help, version and doctor, including their return codes and no running detected tools.
- [x] Save Code 2 for Incorrect Call and Unsupported Workflow.
- [x] Provide Ctrl-C cancellation through context from the production entry point without implementing M2 process tree management.
- [x] Create a human-readable report from a structured Engine result.
- [x] Display the sequence of stages, number of attempts, status of checks, verdict, changed paths and reason for stopping.
- [x] If there are no checks, output `checks: skipped` before the first call of the executor.
- [x] Do not confuse a successful review with a successful audit.
- [x] Do not automatically output full prompts, environment variables, raw executor responses, stdout and stderr in a standard report.
- [x] Separate safe description of the reason for stopping from raw diagnostics and not print arbitrary adapter messages without processing.
- [x] Add a regression test with synthetic secret in the check diagnostics and error message, checking for its absence in the standard report CLI.
- [x] Compare the results with return codes: `accepted` – 0, `rejected` and `failed` – 1, wrong call – 2, `unverified` – 3, `interrupted` – 130.
- [x] Provide a clear diagnostic message during normal start-up without M1 adapters connected and no changes to the working copy.
- [x] Eliminate production flags, environment variables and other ways to enable a bogus successful run.
- [x] Add tabular CLI syntax tests, return codes and reports for each terminal state.
- [x] Check the order of withdrawal of a warning about missed checks regarding the first call of the executor.
- [x] Save end-to-end testing in `cmd/diffmill`, and place formatting and parsing checks in `internal/cli`.
- [x] Check the standard failure of the production entry point without adapters and no changes in the test repository.
- [x] Run `go test ./internal/cli ./cmd/diffmill` and `make check build`.

### Task 9: Confirmation of architectural boundaries and M1 regression coating

**Files:**
- Modify: `README.md`
- Modify: `docs/ralphex-lessons.md`
- Modify: `docs/mvp.md`

- [x] Update the current status of the project: sequential feature workflow engine is implemented and tested through embedded test dependencies.
- [x] Briefly describe the architectural layers of the project and the direction of dependencies in root README without reference to excluded local documents.
- [x] Describe the purpose of steps, the total limit of fixes and the difference `accepted` from `unverified`.
- [x] It is clear to point out that the real adapters are not connected yet and the regular `run feature` does not perform the task.
- [x] Describe Go, Make and Git requirements for build and integration tests.
- [x] Add M1 verification commands.
- [x] Check actual imports of production packages through `go list` for compliance with the fixed dependency direction.
- [x] Ensure that Domain does not import domestic packages or carry out infrastructure operations.
- [x] Make sure Engine doesn't import CLI, specific adapters and `os/exec`.
- [x] Ensure that specific dependency implementations are linked in composition root rather than selected within the Engine.
- [x] Ensure that the fake executors are exclusively in `_test.go`.
- [x] Comparison each applicable M1 Ralphex lesson with an actual test or clearly documented architectural limitation.
- [x] Supplement the `docs/ralphex-lessons.md` matrix with exact paths and names of implemented Go tests.
- [x] Do not mark M2–M5 scenarios based on tests of fake M1 ports.
- [x] Perform `make check build`.
- [x] Perform `go test -race ./...`.
- [x] Perform `go test ./cmd/diffmill -run TestFeatureFixesThenApproves -v`.
- [x] Check the assembled binary by `bin/diffmill --help`, `bin/diffmill --version` and `bin/diffmill doctor`.
- [x] Verify that the results meet the M1 readiness criteria and no functionality of subsequent stages.
- [x] Update the actual status of M1 in `docs/mvp.md` only if confirmed completion of the readiness criteria.
- [x] In the final report, list modified source and local documents, main script sequence, command results, covered Ralphex regressions, and remaining limitations.
- [x] Finish the work at the M1 boundary without going to the M2.

## Validation

### Automatic checks

Major M1 readiness commands:

```bash
make check build
go test -race ./...
go test ./cmd/diffmill -run TestFeatureFixesThenApproves -v
```

Testing of individual layers:

```bash
go test ./internal/domain
go test ./internal/engine
go test ./internal/adapters/git
go test ./internal/cli
go test ./cmd/diffmill
```

Use existing standard Go testing without additional test frameworks.

Integration scenarios work in networkless temporary repositories, API keys, installed AI agents and changing Git’s global settings.

Diffmill tests should not be dependent on local `pi-toolkit` and Git-excluded documents.

### Architecture check

Getting the actual dependencies of production packages:

```bash
go list -f '{{.ImportPath}}: {{join .Imports " "}}' ./...
```

Check the following invariants:

| Check | Expected output |
|---|---|
| Domain imports domestic packages | No |
| Domain performs file or process operations | No |
| Engine imports specific adapters | No |
| Engine imports CLI | No |
| Engines run processes directly | No |
| CLI contains the acceptance rules | No |
| Git adapter manages workflow | No |
| Composition root links dependencies | Yes |
| Executors are replaced through ports | Yes |
| Test implementations available in production | No |
| Production code depends on Ralphex | No |

Import verification is complemented by the observed division of responsibility in tests. A successful compilation does not in itself confirm the correctness of the architecture.

### The main integration scenario

Command, transferred functions CLI:

```bash
diffmill run feature "Greet the user by name"
```

Expected sequence:

| № | Stage | Result |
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

Expected call counters:

- Planning - 1.
- Initial implementation - 1.
- Corrections - 2.
- Checks - 3.
- Review - 2.

Outcome:

- `greeting.txt` contains `hello Ada!`.
- Each review call receives a full actual diff from the original `hello`.
- HEAD, The index and the current index have not changed.
- The working copy contains an uncommitted change.
- State `accepted`.
- Return code 0.

### Ralphex regression scenarios for the M1

| Source | Diffmill scenario | Expected output |
|---|---|---|
| `4d1fdad` | Multiple attempts to modify different files | The full diff contains all the changes |
| `4d1fdad` | General diff is empty, but fix has not changed anything | `rejected` |
| `f6a8b61` | Verification returns a specific compiler error | Fix Gets Command, Exit and Diagnostics |
| `f6a8b61` | The next attempt is caused by the remark of the auditor | Previous verification error is not re-transmitted |
| `b4f6c19` | The executor returns the result together with a terminal error | `failed` |
| `6ba2f9f` | The answer contains an incorrect data structure | `failed` panic-free |
| `3d61df1` | Agent declares failed check an old mistake | The check is not successful |
| `1abcca2` | Repository without repository HEAD | Failure without automatic baseline creation |
| `21c5005` | An unignored generated file appears | General rules of working copy apply |
| `7361f0f` | Diagnostics contains a synthetic secret | The secret is missing from the standard report |
| Ralphex recovery | The artist changed the file and ended in an error | File saved, repeat does not automatically start |

### Regression scenarios documented for the following stages

| Stage | Scripts |
|---|---|
| M2 | Silent agent, active long-term instrument, hovered instrument, common timeout |
| M2 | Detached offspring ignoring SIGTERM, early closing stdin |
| M2 | Exit 0 for provider error, aborted, retry exhaustion |
| M2 | Broken stream, damaged recording, lack of final response |
| M2 | Intermediate error followed by confirmed recovery |
| M2 | Checking role-playing prompts, tool limitations and fresh sessions |
| M2–M3 | Secrets in JSON, Screened Lines and Diagnostics |
| M3 | Separate logs of attempts, access rights, storage restriction |
| M3 | Interrupt during writing step, save baseline and secure resume |
| M4 | Model priority, unknown model, untrusted configuration, lack of hidden fallback |
| M5 | Project with existing errors and comparison of the result with Ralphex |

These scenarios are requirements for subsequent stages. Documentation does not mean implementation or passage to M1.

### Negative and boundary scenarios of M1

| Script | Expected output |
|---|---|
| Unknown workflow or an empty task | Calling error, exit 2 |
| There are no adapters | `failed`, exit 1, editless |
| No Git Repository or HEAD | `failed` planning |
| Dirty tree or index | `failed` planning |
| Unfinished Git operation | `failed` planning |
| Empty plan | `failed` |
| Initial implementation without diff | `rejected` |
| Correction without new modification | `rejected` |
| The check ended with a non-zero exit | Correction without review on an available budget |
| The check didn't start | `failed`, corrected |
| Error of the executor with correct JSON | `failed` |
| Disabled or broken JSON review | `failed` |
| Exhausted total budget of corrections | `rejected`, third-edit |
| Limit of corrections is 0 | First failure completes run |
| No checks, review approved | `unverified`, exit 3 |
| Removing context | `interrupted`, exit 130 |
| timemouth | `failed`, exit 1 |
| Change in HEAD, branch or index | `failed`, kickbackless |
| Modification of files during check or review | `failed`, endorsement invalidly |
| New unignored file | Includes full diff |
| New ignored file | Not included in diff |
| Unsupported Binary Change | `failed`, understandable |

### Manual check CLI

```bash
bin/diffmill --help
bin/diffmill --version
bin/diffmill doctor
```

In a separate temporary pure Git repository, check the normal run of the assembled binary with `run feature "Test task"`.

Expected clear message about the absence of adapters, return code 1 and an unchanged working copy. Real agents don't run.

### Checking documentation

- `docs/ralphex-lessons.md` Contains validated lessons and references to primary sources.
- Each problem is described in seven mandatory fields.
- For regressions applicable to M1, real Go tests or explicit limitations are indicated.
- Future verifiable scenarios without premature implementation identified for M2–M5.
- `docs/architecture.md` It clearly captures the chosen architecture.
- `docs/contracts.md` Take into account confirmed operational problems.
- `docs/mvp.md` corresponds to the actual placement of components and sequence of development.
- `docs/README.md` contains the procedure for studying mandatory documentation.
- Documents do not contradict each other and remain local.
- Root README Reflects Realized Features Without Promises of M2–M5 Functionality.
- `pi-toolkit` repository unchanged.

## Execution Notes

- Task 2 only updated local documents `docs/architecture.md`, `docs/mvp.md`, `docs/contracts.md` and `docs/README.md`; `.gitignore` did not change.
- The architecture is aligned with the plan and `docs/ralphex-lessons.md`: Clean Lite + Hexagonal, domain/engine/cli/adapters, consumer-owned ports, composition root and RL-001...RL-018 are reflected in the respective sections.
- Document validation is performed by Python-testing of mandatory terms and references, checking for the absence of an outdated path in target documents and confirming the `/docs/` rule in the document `.gitignore`. Compilation, tests and build did not start: this is a documentation-only task.
- The first check of documentation ended in error due to too wide grep, which considered the permissible explanation of the replacement of `internal/workspace` obsolete dependence; verification was refined and after correction passed.
- Local documents remain ignored according to existing `.gitignore`; `pi-toolkit` has not changed.
- Task 3 implemented a minimal Clean Lite framework: domain, engine ports/workflow, CLI composition root and Git workspace adapter; integration scenario uses only fake executors in the game `cmd/diffmill/feature_test.go`.
- Task 3 tested by `make check build`, `go test -race ./...` and `go test ./cmd/diffmill -run TestFeatureFixesThenApproves -v` commands; all were successful.
- Task 4 implemented domain states, verdicts, semantic validation, explicit correction budget and pure acceptance policy; Engine uses these rules to limit, lack of progress, and validate the relevance of a snapshot.
- Task 4 tested by `go test ./internal/domain ./cmd/diffmill` and `make check build` commands; both were successful.
- Task 5 implemented Git baseline with HEAD verification, branch, real index, pure wood and unfinished operations, as well as snapshots through a temporary index with secure full diff.
- Engine checks the metadata of a working copy after stages and file immutability during planning, checks and revision; partial changes are not automatically restored.
- Task 5 added regression for several attempts, lack of progress and safety of the index, as well as checking Git states and file snapshots.
- Task 5 tested by `go test ./internal/adapters/git ./cmd/diffmill` and `make check build` commands; both tests were successful.
- Task 6 added implement/fix typed context, task and plan retransfer, 16 KiB tail-check diagnostic limitation with argv and exit, isolated actual cause of fixing, and rigorous parsing of the single JSON review object.
- Task 6 added modular regression Engine without Git and external processes for empty plan, context transfer, outdated diagnostics, terminal adapter error and invalid review response.
- Task 6 tested by `go test ./internal/domain ./internal/engine ./cmd/diffmill` and `make check build` commands; both were successful.
- Task 7 extended Checker port to batch check result, saved stdout/stderr and added structured milestone history in Result.
- Task 7 implemented a single patch cycle for check errors and request-changes, explicit skipped for missing checks, terminal interrupted/failed outcomes and technical repeat ban.
- Task 7 added modular validation checks to executors, limit 0, technical error verification, multiple checks, skipped and cancellation/timeout.
- Task 7 tested by `go test ./internal/engine ./cmd/diffmill`, `make check build` and `go test ./cmd/diffmill -run TestFeatureFixesThenApproves -v` commands; all successful.
- Task 8 completes CLI allocation: production composition root connects only Git workspace, and Ctrl-C is transmitted via `signal.NotifyContext` without dummy agents.
- CLI checks the syntax before contacting Engine, outputs a structured secure report with stages, checks, reviews, paths and sanitized cause; stdout/stderr and executor diagnostics are not displayed.
- Added CLI tests and reports, including synthetic secret leak protection and understandable failure of conventional run without adapters.
- Task 8 tested by `go test ./internal/cli ./cmd/diffmill` and `make check build` commands; all were successful.

- Task 9 updated the root README with actual M1 status, layers and verification commands; the `docs/ralphex-lessons.md` matrix received exact paths and Go-test names and clearly separates the M2–M5 from the implemented M1; the `docs/mvp.md` marked the M1 criteria after confirmation.
- Task 9 confirms basic order `plan → implement → check → fix → check → review → fix → check → review`, architectural importation through `go list`, Lack of infrastructure operations in Domain, lack of specific adapters and `os/exec` In Engine, composition root in `cmd/diffmill/main.go` and fake executors only in `_test.go`.
- Task 9 tested by `make check build`, `go test -race ./...`, `go test ./cmd/diffmill -run TestFeatureFixesThenApproves -v` and `bin/diffmill --help`, `bin/diffmill --version` and `bin/diffmill doctor` commands; all tests were successful.
- M1 limitations retained: real agent adapters, watchdog/process-tree, provider streams, persistence/resume, model configuration and proof-of-concept non-regression pass remain outside the M1 boundary; regular `run feature` terminates before file changes.

## Acceptance Criteria

- Created local `docs/ralphex-lessons.md` with confirmed problems, root causes, sources, solutions and regression scenarios.
- Ralphex experience is distributed in the corresponding stages M1-M5.
- Confirmed regressions related to M1 are covered by tests or prevented by clearly fixed architectural limitations.
- Clean Lite + Hexagonal Architecture has been confirmed as a solution for further development.
- Domain is dedicated to an independent package and contains pure product rules.
- Engine manages workflow exclusively through ports and domain rules.
- CLI separate from business logic.
- Git is implemented as an infrastructure adapter.
- Specific dependencies are associated in composition root.
- Actual package dependencies meet architectural constraints.
- The basic integration test reproduces all nine stages in a given order.
- Planning is performed once, checks are repeated after each edit.
- A review is never called after a failed check.
- Both causes of corrections are conveyed accurately and without outdated context.
- The general budget of corrections is complied with regardless of the source of failure.
- Initial baseline remains unchanged between attempts.
- Lack of progress is determined relative to the previous snapshot.
- Partial changes persist after error or cancellation.
- All terminal states and return codes are contractually consistent.
- `accepted` It is only possible for a non-empty diff with successful checks and approval of an immutable snapshot.
- Lack of checks is not masked by a successful outcome.
- An agent’s message cannot replace an actual verification of the result.
- Unexpected changes stop startup without losing files.
- The standard report does not disclose raw sensitive diagnostics.
- Fake executors exist exclusively in `_test.go`.
- A conventional binary does not mimic the successful completion of a task.
- Existing Help, Version and Doctor are still available.
- `make check build`, `go test -race ./...` The integration test is completed successfully.
- Root README reflects actual capabilities of M1.
- `docs/` Local Documentation Remains Excluded from Git.
- `pi-toolkit` repository unchanged.
- Implementation halted ahead of M2.
