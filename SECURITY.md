# Security policy

## Reporting a vulnerability

Report issues privately to the repository owner. Use [GitHub private vulnerability reporting](https://github.com/Sergionius/diffmill/security/advisories/new) if available, or request a private contact in a public issue **without disclosing the vulnerability**. Include the Diffmill version, OS, provider CLI version and a minimal reproduction using synthetic inputs. Never attach credentials, raw prompts, `.diffmill/` or a private project. Security fixes target the latest release.

## Trust boundary

- Use Diffmill only in repositories you trust. Diffmill applies `diffmill.yaml` without prompting. Review the current branch, commands and provider settings before starting. Use an isolated environment for untrusted code. Git hooks, agents, processors and checks can run code with your account's permissions. A worktree isolates edits, not processes, network access or credentials. A configuration hash is not a review of every file that a command can execute.
- Local-first refers to orchestration and history, not offline inference. Providers can send source code, task text, diffs and diagnostics to third parties and can keep their own logs. Review each CLI's privacy, permissions and billing settings.
- Use `--task-file -` or `--task-file PATH` to avoid putting the task in the Diffmill command line. OpenCode receives its prompt as a positional argument; it may be visible to local process monitors. Avoid that adapter on shared hosts with sensitive workloads.
- Keep secrets out of YAML and tasks. Treat `.diffmill/`, exported plans and provider history as private. Check processors receive stdout and stderr. Terminal previews cannot reliably redact arbitrary text: use `--quiet` when sharing a screen.
- Global `allow_auto_push: true` lets any project request a built-in push; leaving it off does not prevent scripts or agents from running `git push`. Keep it off unless you have checked the upstream, push URL and outstanding local commits. Review hooks and the final Git state. An accepted run and a successful push are separate outcomes.
- Verify downloaded archives against the published SHA-256 checksums. Checksums detect corruption, not compromise of the release channel.
