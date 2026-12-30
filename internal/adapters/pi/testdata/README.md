# Pi protocol fixtures

These fixtures document the Pi `--mode rpc` boundary used by the adapter. They contain protocol envelopes and redacted placeholders only; they are **not recorded provider sessions** and must not be presented as evidence of a successful LLM call.

## Confirmed contract

- **Version/source.** The locally installed CLI reports `pi 1.12.0` (`pi --version`). The option names were checked with `pi --help`; the RPC implementation was inspected at `@earendil-works/pi-coding-agent/dist/modes/rpc/rpc-mode.js` in that installation. This is the source for the JSONL command and shutdown behavior documented here.
- **Request transport.** Start `pi --mode rpc` with an explicit process working directory. Send one JSON object per line on stdin. The required request is a `prompt` command, normally with a correlation `id` and the prompt in `message`:
  `{"id":"...","type":"prompt","message":"..."}`.
  The command response is a JSON object with `type: "response"`, the same `id`, `command: "prompt"`, and `success`; it only confirms prompt preflight/acceptance, not completion of the agent run.
- **Final result.** Consume stdout as JSONL while the process is running. A prompt is complete only after the stream reports `agent_settled` and the adapter has observed a valid role-specific final message (for example the text in `message_end`/`turn_end`). `agent_end` is a lifecycle event, not by itself the required final answer. The response to `prompt` is never a substitute for this final result.
- **EOF and shutdown.** Keep stdin open for the RPC exchange. After the settled event and all required result checks, close stdin and wait for process exit. The inspected implementation also treats stdin `end` as a shutdown request and waits for active commands to become idle; an early EOF therefore cannot be used as a successful completion signal.
- **Fresh sessions.** Every plan, implement, fix, and review call starts a new process with `--no-session`. Diffmill additionally uses `--no-extensions --no-mcp --no-skills --no-prompt-templates --no-context-files` so local resources cannot silently extend the session. No `--continue`, `--resume`, `--session`, or `--session-id` is used.
- **Role tool limits.** Planner and Reviewer use a read-only allowlist (`read,grep,find,ls`). Developer uses the explicitly allowed read/write/command tools (`read,grep,find,ls,bash,edit,write`). These flags are enforced by Pi's `--tools` option; the role prompt is not the security boundary. The exact tool names and allowlist semantics were confirmed in `pi --help`.

## Events and confidence

The success fixture covers the confirmed lifecycle shape `agent_start`, `turn_start`, `message_start`, `tool_execution_start`, `tool_execution_update`, `tool_execution_end`, `message_end`, `turn_end`, `agent_end`, and `agent_settled`. Tool start/end identify a tool invocation; updates are progress, not completion. The fixture has no retry or terminal-error event.

- **Verified facts:** JSONL output, `prompt`/`abort` command family, `response` envelopes, the lifecycle and tool event names above, `agent_settled`, and the separation between prompt acceptance and settled completion (source inspection plus `pi --help`).
- **Synthetic scenarios:** `synthetic-invalid/truncated.jsonl` is deliberately incomplete and is for parser-negative tests only. It is not a Pi capture. No fixture currently represents a temporary error, recovery, terminal error, or exhausted retry.
- **Requires a real permitted call:** exact provider error payloads, the event sequence for `auto_retry_*`, whether a particular model emits every intermediate event, and the final text shape for each Diffmill role. The adapter must fail closed on terminal errors or missing final output rather than infer success from exit code 0.

## Fixture expectations

- `rpc-success.jsonl`: parser should accept the lifecycle only when it also finds the required final role result and settled event; it should not treat an individual tool or command response as the result.
- `synthetic-invalid/truncated.jsonl`: parser should reject the incomplete stream as missing required completion/final state.

No paid call is performed by fixture tests. Compatibility with the installed, authenticated Pi CLI remains a separate manual check.
