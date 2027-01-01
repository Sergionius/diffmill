# Agent observation loop

The first dogfood run of staged execution was monitored with an ad hoc polling script. Agents need a supported way to observe a detached run: one bounded command per step that reports new events without dumping history, losing place or hiding the end state.

- `diffmill watch RUN_ID` in a terminal streams the same live progress as `logs --follow` and also reports approved task counts.
- `diffmill watch RUN_ID --json [--after CURSOR] [--timeout DURATION]` returns one object: the safe `status` summary plus `data.events`, `data.cursor` and `data.heartbeat`. The cursor is the durable event ID, so an agent resumes exactly where it stopped and never re-reads the whole log.
- A call blocks only until a new event exists or the worker releases its lock; idle polling checks a single existence query instead of loading checkpoints. On timeout it returns a heartbeat, not an error.
- The final rejection checkpoint now retains private reviewer findings. `status` and `watch` expose only `findings_count` and `next_action: inspect_findings`; `diffmill findings RUN_ID` prints the text for the user. No review content appears in JSON or logs.
- JSON v1 is unchanged for existing commands; `status`/`watch`/`logs` JSON never contain private plan, diff or review text.

Tested with local provider doubles: cursor continuity across a finished run, heartbeat timing, argument validation and absence of private markers in every public output.
