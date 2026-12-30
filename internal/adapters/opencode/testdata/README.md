# OpenCode protocol fixtures

`success.jsonl` is an anonymized, hand-written fixture based on the locally
installed OpenCode v2.6.6 `run --format json` message-part names (`step_start`,
`text`, `tool_use`, and `step_finish`). It is a protocol parser fixture, not a
live-model capture: the CLI help and local agent catalog confirm invocation,
agent names, permission rules, and JSON mode, but do not guarantee every event
shape across releases. No network request or model call is made by tests.

A successful result requires both non-empty assistant text and a
`step_finish` event whose reason is exactly `stop`. JSON output alone is not
considered terminal success.
