# Analysis: running Diffmill without project trust

Date: 2027-01-01 · Version: v0.2.0 (HEAD `30f60c7`) · Status: research only, no code changes.

## 1. How trust works in v0.2.0

**Definition.** Project trust is a person's explicit consent to execute a *specific* `diffmill.yaml` in a *specific* repository. The record identifies the following combination:

```
canonical Git root + SHA-256(diffmill.yaml bytes) [+ HEAD^{tree} if the configuration includes a processor]
```

**Storage.** Diffmill writes `<os.UserConfigDir()>/diffmill/trust/<sha256(root)>.json` atomically, with file mode 0600 and directory mode 0700 (`internal/config/trust.go`). The record contains neither YAML nor commands.

**Granting trust.** An interactive TTY is required for `diffmill trust` or the first interactive `run`/`resume` (`internal/cli/trust.go`). Empty input, `N`, EOF, Ctrl-C, a non-TTY, piped input, `--json`, or a file change after the prompt all result in denial. The design deliberately excludes `--yes`, `--trust-all` and environment variable overrides (M4 plan, items 7–8).

**Where Diffmill checks trust before taking action:**

| Entry point | File | Without trust |
|---|---|---|
| `run` (foreground/detached) | `cmd/diffmill/providers.go` → `ensureProjectTrust` | `trust_required`; no agent or command starts |
| `resume` | Same as above | Same, plus a separate comparison against the saved hash |
| `preflight` | `cmd/diffmill/setup.go` | `trust_required` |
| `trust` | `cmd/diffmill/setup.go` | Interactive prompt |
| `--isolated` | `internal/cli/cli.go`, `detach_unix.go` | `trust_required` and the worktree path |

**What the prompt shows:** path, hash, roles and models, limits, all quoted `run:` and `processor:` argument lists, `auto_commit`/`auto_push`/`auto_save_plan` flags, and a warning that commands run with your permissions.

**Code and documentation inventory:**

| Category | Scope |
|---|---|
| Core (excluding tests) | `internal/config/trust.go` (200 lines), `internal/cli/trust.go` (203 lines), and about 45 lines of integration code across 8 files |
| Tests | 14 functions, 241 lines of dedicated tests and about 75 references in 8 other test files (376 tests in total) |
| Documentation | 21 README lines (Quick Start, “Trust and non-interactive use”, resume, processors, help), SECURITY.md, CONTRIBUTING.md, SKILL.md (4 rules), `docs/contracts.md`, RL-014 in `ralphex-lessons.md` |
| Public interface | `diffmill trust`, JSON schema v1 error codes `trust_required` and `trust_requires_interactive`, and the `trusted` preflight field |

## 2. What trust actually protects (threat model)

Trust provides **informed consent**, not a security boundary, as both README and SECURITY.md state. Comparable mechanisms include VS Code Workspace Trust, `direnv allow`, `mise trust` and `git safe.directory`. Examples *without* a similar gate include `Makefile`, `justfile`, `npm scripts`, `.github/workflows` and `.vscode/tasks.json`.

**What `diffmill.yaml` controls:**

| Vector | Capability | What the prompt provides |
|---|---|---|
| `run:` arguments | Direct execution of any program with the user's permissions (no implicit shell, but `[bash, -c, …]` is valid) | The user sees the arguments before execution |
| `processor:` arguments | Runs code from the HEAD tree and passes it the full stdout/stderr of checks, which may contain secrets | The user sees which processor receives each check's output |
| `auto_commit` / `auto_push` | Commits accepted changes, runs Git hooks and **pushes upstream** | The only explicit approval for a push |
| `engine` / `model` | Selects the provider that receives code and determines cost; **project settings override global settings** | The user sees where code goes |
| Agent-driven runs | Pi, Orca and CI cannot approve the project configuration themselves | Human oversight of autonomous agents |

**What trust does NOT cover, even now:**

- The contents of files invoked by `run:`, such as `Makefile`, tests and scripts. Strict configurations hash only the YAML. Approving `make check` does not mean approving the `Makefile` contents.
- Git hooks triggered by `auto_commit`. Hooks live in `.git/`, outside the hash.
- The Developer agent has `bash` access (`internal/adapters/pi/adapter.go:23`), the broadest execution capability in the repository. Adapter flags, not trust, limit exposure to project instructions: `--no-extensions --no-mcp --no-skills --no-context-files`, `--safe-mode --strict-mcp-config`, and `--sandbox` for Codex.
- CLI `--check`, global configuration and the contents of `.diffmill/`.

**Conclusion:** trust is most valuable for `auto_push`, `processor`, and ensuring that someone has reviewed the configuration of an unfamiliar repository or branch at least once. The prompt offers little protection for models, step order, strict checks, limits or comments.

## 3. Friction observed in practice

The tests used a binary built from HEAD and an isolated `HOME`. The reproduction script, `docs/2027-01-01-no-trust-analysis-probe.sh`, removes only the worktrees and directories it creates.

| # | Scenario | Result |
|---|---|---|
| 1 | `preflight --json` in a new repository | `trust_required` |
| 2 | `run --isolated --json` with `diffmill.yaml` present | `trust_required`; the worktree is created and left in place. `next_action`: enter it, grant trust and retry **without** `--isolated` |
| 3 | `run --json` without isolation | `trust_required` |
| 4 | `echo y \| diffmill trust --json` | `trust_requires_interactive` (piped input does not count as consent) |
| 5 | A person runs `diffmill trust` on a TTY | `trust: yes` |
| 6 | Add a comment to `diffmill.yaml` and commit | `trust_required` again (byte-level hash) |
| 7 | Trust a processor configuration, then make an **unrelated** commit (`c.txt`) | `trust_required` again (bound to `HEAD^{tree}`) |
| 8 | Second worktree of the same repository (`git worktree add`), identical bytes | `trust_required` (trust is per root) |

Consequences:

- **Scenarios 2 and 3:** the skill's `--detach`/`--json`/`--isolated` workflow (M6, “agent-first”) **cannot** finish without human intervention when the repository contains `diffmill.yaml`. The random temporary worktree path makes advance approval impossible.
- **Scenario 7:** projects with processors require renewed trust **after every commit**, including Diffmill's own `auto_commit`.
- **Scenario 6:** correcting a typo or editing a YAML comment triggers another prompt.
- **Real example:** the Diffmill checkout has a trust record dated December 31, but `preflight --json` now returns `trust_required` because the YAML changed. The M6 notes say “Verified trust failures in isolated worktrees” and “Trust was not confirmed in the main repository”.
- Every approved worktree leaves a permanent record. There is no garbage collection.

## 4. Alternatives to the current trust model

| Option | Approach | Friction | Protection |
|---|---|---|---|
| **A. Remove trust entirely** | Always apply YAML; remove `trust` and `trust_required` | None | None |
| **B. Committed = trusted** | Prompt only for untracked files or working tree changes | Almost none (a clean tree is already required) | Effectively none: a stranger's committed configuration is trusted automatically, while the user's own local file triggers a prompt |
| **C. Semantic trust** | Hash only `{run argv, processor argv, auto_commit, auto_push, engine}`. For processors, hash processor files rather than the entire tree. Share trust across worktrees with a common `.git` directory when those inputs match | Low | Retains consent for the important settings |
| **D. Prompt only for risky actions** | No prompt for models, steps, limits, strict `run:`, `auto_save_plan` or `auto_commit`; prompt only for `auto_push` and any `processor` | Low | Consent for pushes and processors |
| **E. User-level opt-out** | `trust_mode: prompt\|none` in the **global** user configuration | User's choice | Retained for those who want it |
| **F. Keep the current model with targeted fixes** | Semantic hash, worktree inheritance and record cleanup | Medium | Current level |

Notes:

- A and B break the public promise of explicit trust in README, SECURITY.md and CONTRIBUTING.md. RL-014 documents the Ralphex issue of applying configuration without trust.
- E technically violates M4's “no bypass” principle. However, changing a *user-owned* file (0600, outside the repository) is a deliberate user action, unlike `--yes` or an environment variable that an agent could supply itself.
- CI **already has** an undocumented non-interactive option: the trust record is ordinary JSON in UserConfigDir, so CI can provision it as a secret.

## 5. Benefits of removal (A) or narrower checks (C+D)

1. Non-interactive workflows work out of the box: Pi, Orca, CI, `--detach`, `--json` and `--isolated`. The M6 agent-first workflow becomes fully autonomous, unlike today.
2. No renewed approval for comments, whitespace, each commit with processors or each worktree.
3. Full removal eliminates about 400 lines of core code, 14 tests, one command, two error codes, a README section and four skill rules. It simplifies Quick Start steps 3–4, SECURITY.md and CONTRIBUTING.md.
4. Matches common practice: running `make check` in a clone requires no separate approval.
5. Fewer failure states (`trust_required`, `trust_requires_interactive`, `ErrTrustUnsafe`, `ErrTrustMismatch`, `ErrProjectConfigChanged`) and fewer JSON mapping branches.
6. Easier internal testing and adoption: the first run no longer requires a TTY.

## 6. Risks of removal

| Risk | Likelihood | Impact | Notes and mitigation |
|---|---|---|---|
| Malicious `run:` arguments in an unfamiliar repository, branch or PR execute code on the first `diffmill run` without human review | Low | High | The Developer agent already has `bash` in the same repository, so the incremental risk is small. However, reviewing a PR branch locally is a classic Workspace Trust use case. Under C/D, prompt for arguments outside an allowlist, or add “project checks: N, see diffmill.yaml” to the report |
| Someone else's YAML sets `auto_push: true`, triggering a push after acceptance | Low | Medium | The push targets the current branch's upstream. A clone usually lacks write permission, but forks and shared branches may allow it. **The only risk identified here with a direct external effect.** Under D, keep a prompt specifically for pushes |
| A processor from an unfamiliar repository receives check stdout/stderr | Low | Medium | The processor and tests already live in the same repository. Mitigation: D |
| Project settings silently override engine/model (project > global) | Medium | Low/medium | Cost and code routing may change to a provider the user did not choose. Independently of trust, consider global > project for `agents`, or show effective models in the report |
| An autonomous agent in a restricted environment uses Diffmill as a confused deputy | Very low | High | Use `trust_mode: prompt` (E) in those environments |
| Loss of human oversight for agent-driven runs | — | Product | The skill currently promises “only the human approves project trust” |
| Public interface compatibility with v0.1.0/v0.2.0 | — | Low | Removing `trust_required`, the `trust` command and the `trusted` field affects installed skills. Keep `trust` as a no-op with an explanation for one release |
| Conflict with SECURITY.md, CONTRIBUTING.md and RL-014 | — | Reputational | Update the wording. The existing text already makes clear that trust is not a sandbox |
| Reducing Diffmill to “make for agents” without consent to repository commands | — | Product | A deliberate trade-off |

## 7. Scope of work

**A. Full removal** (about 0.5–1 day):

- Delete `internal/config/trust.go`, `internal/cli/trust.go` and three test files.
- Edit `cmd/diffmill/{config,setup,providers,detach_unix}.go`, `internal/cli/{cli,json,report,options}.go`, `internal/config/files.go` (`TrustDir`), `setup_test`, `config_integration_test`, `baseline_integration_test`, `publication_test`, `config_resume_test`, `plan_export_test`, `options_test` and `report_test`.
- Update README (Quick Start 3–4, Trust section, resume, processors, help), SECURITY.md, CONTRIBUTING.md, SKILL.md, `docs/contracts.md`, RL-014 and CHANGELOG (0.3.0, breaking change).
- **Keep regardless of trust:** `ProjectConfigSHA256` comparison on resume, processor materialization from the committed tree (`processor_source.go`), the clean-tree requirement and adapter hardening flags.

**C+D. Narrower checks** (about 1.5–2 days):

- Restrict `TrustDetails` to risk-relevant inputs. Introduce `TrustRecord` v2 with a semantic hash. Migrate or ignore v1 records.
- Share trust across worktrees using `git rev-parse --git-common-dir` and matching inputs.
- Bind processors to the blobs for the processor path and its directory rather than the entire tree, or keep the tree binding and accept repeated prompts.
- Prompt only for `auto_push` and `processor`. Apply everything else unconditionally.
- Update 14 tests and add coverage for inheritance and semantic hashing. Keep `trust_required` in JSON only for risky actions.
- Clean up records for deleted roots.

## 8. Recommendation

Avoid both full removal (A) and “committed = trusted” (B). **Limit trust checks to risky actions and remove them elsewhere (C + D):**

1. Apply `diffmill.yaml` without prompting for models, steps, limits, strict `run:`, `auto_save_plan` and `auto_commit`.
2. Keep the TTY prompt only for `auto_push: true` and any `processor:`. Continue to disallow flag and environment overrides.
3. Replace the byte-level hash with a semantic hash and share trust across worktrees of the same repository. This fixes non-interactive `--isolated` and avoids repeated prompts for comment edits.
4. Bind processors to processor files rather than all of `HEAD^{tree}` to avoid renewed approval after each commit.
5. Offer `trust_mode: prompt` in global configuration for environments that require the full gate, such as restricted agents and CI.
6. Independently of trust, consider `global > project` for `agents` so repositories cannot override users' model choices.
7. Keep `trust` as a no-op with an explanation for one release. Mark the change as breaking in the 0.3.0 changelog.

Expected result: M6 non-interactive workflows run without human intervention. Prompts remain only for external effects (push) or executable code from the tree (processor).

## Appendix A. Reproduction

```sh
go build -o /tmp/diffmill-probe ./cmd/diffmill
bash docs/2027-01-01-no-trust-analysis-probe.sh   # isolated $HOME, scenarios 1–15, cleans up only its own artifacts
```

No scenario starts an agent or project command. All stop at configuration validation or the trust check, except for interactive `diffmill trust` approvals (steps 5, 9, 13 and 15).

## Appendix B. Side effect of the investigation

During the original probe cleanup, `rm -rf "$TMPDIR"/diffmill-isolated-*` removed not only the two worktrees created by the probe but also **seven pre-existing** `diffmill-isolated-*` directories in `$TMPDIR`. The actual trust store contained just two records (`Developer/diffmill` and `Developer/orca-flutter-toolkit`), neither for an isolated worktree.

Because `trust_required` stops execution before agents or commands start (scenario 2), no run could have proceeded in one of those worktrees with `diffmill.yaml` present. These appeared to be clean HEAD checkouts from failed `--isolated` attempts (M6: “Verified trust failures in isolated worktrees”). One possibility cannot be ruled out: a worktree from a repository *without* `diffmill.yaml` could have run without trust. Its history would have been in the deleted `.diffmill/` directory inside that worktree. According to the M6 notes, all checks used temporary copies.
