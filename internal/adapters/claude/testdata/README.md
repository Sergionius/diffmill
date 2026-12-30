# Claude protocol fixtures

These fixtures document the Claude Code non-interactive stream boundary. They contain protocol envelopes and redacted placeholders only; they are **not recorded provider sessions** and must not be presented as evidence of a successful LLM call.

## Confirmed contract

- **Version/source.** The locally installed CLI reports `Claude Code 2.1.346` (`claude --version`). Option names and their stated constraints were checked with `claude --help`. The stream envelopes in this directory are the local protocol fixtures used by the parser; no real model call was made.
- **Request transport.** Run Claude in print mode with an explicit process working directory, `--input-format text`, and `--output-format stream-json`. Write exactly one required task prompt to stdin, then close stdin; this is the one-shot input mode. Do not put task content in a resumed conversation or rely on implicit project context. `--input-format stream-json` is available for a future streaming-input implementation but is not the one-shot contract described by these fixtures.
- **Final result and EOF.** Read stdout as JSONL until a terminal `result` envelope is received, then wait for process exit. The `result` object is the only authoritative final response; `assistant` text is intermediate output and must not be accepted as the role result. A clean exit without a valid terminal result is a protocol failure. EOF on stdin means that the request has been fully sent, not that the model succeeded.
- **Fresh sessions.** Every plan, implement, fix, and review call is a new `claude --print` process with `--no-session-persistence`; no `--continue`, `--resume`, or session id is supplied. Diffmill also uses `--safe-mode --strict-mcp-config --permission-prompts none` to avoid inherited customizations, MCP configuration, or an interactive permission wait.
- **Role tool limits.** Planner and Reviewer receive a read-only Claude allowlist (for example `Read,Glob,Grep`; the exact built-in names are passed through `--tools`/`--allowed-tools`). Developer receives only the required built-in read/write/command tools. The adapter must not use `--dangerously-skip-permissions` or `--allow-dangerously-skip-permissions`; permission denial is a technical failure, not a request for user input. The CLI help confirms that tool and permission options exist; the precise tool availability and permission behavior still require a real permitted call.

## Events and confidence

The success fixture contains `system`/`init`, one `assistant` message, and a terminal `result` with `subtype: "success"` and `is_error: false`. This is the minimal confirmed success shape in the local fixture. No tool-use, progress, retry, permission-denied, recovery, or terminal-error stream is captured here.

- **Verified facts:** the installed CLI supports `--print`, `--input-format text|stream-json`, `--output-format stream-json`, `--no-session-persistence`, `--safe-mode`, `--strict-mcp-config`, `--tools`, `--allowed-tools`, and `--permission-prompts`; the fixture's success envelope has `system`, `assistant`, and terminal `result` records (help inspection and local fixture inspection).
- **Synthetic scenarios:** `synthetic-invalid/missing-result.jsonl` is intentionally missing the terminal result and is for parser-negative tests only. It is not a Claude capture. There are currently no fixtures for a temporary error, recovery, tool lifecycle, permission denial, or terminal failure.
- **Requires a real permitted call:** exact progress/tool event variants, retry and recovery semantics, terminal-error text/subtypes, permission-denied payloads, and whether all successful invocations emit the same `init` fields. These must be checked separately against the installed authenticated CLI; fixtures do not establish them.

## Fixture expectations

- `stream-success.jsonl`: parser should accept the final text only from the terminal successful `result`, while tolerating the preceding `system` and `assistant` records.
- `synthetic-invalid/missing-result.jsonl`: parser should reject the stream as having no mandatory final result, even if the process would exit 0.

No paid call is performed by fixture tests. Compatibility with the installed, authenticated Claude CLI remains a separate manual check.
