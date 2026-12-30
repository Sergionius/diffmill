# Codex protocol fixtures

`success.jsonl` is an anonymized, hand-written fixture based on the event names and
fields documented by the installed `codex-cli 0.177.4` `codex exec --help` JSONL
interface: thread/turn lifecycle, item lifecycle, and terminal turn completion.
It contains no model output, credentials, repository data, or network capture.

The CLI help confirms the invocation flags and stdin prompt convention, but does
not publish a complete event schema. Therefore this fixture is a protocol-shaped
local test fixture, not evidence of a live model-compatible run. Error, missing
final, and malformed-event cases in tests are intentionally synthetic and verify
fail-closed handling rather than a captured provider response.
