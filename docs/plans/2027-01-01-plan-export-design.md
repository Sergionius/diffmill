# Exporting a saved plan for review

A workflow should not silently put private planner output into version control. Teams that track plans need a deliberate way to choose what to publish.

1. **Keep automatic copies private.** Auto-save is off by default. When enabled, preflight and publication require a Git-ignored `docs/plans/` with no symlink components. Preflight checks the destination without creating it. Publication checks the individual filename too and never replaces an existing file.
2. **Make documentation an explicit choice.** `diffmill plan export RUN_ID` reads the selected repository-local artifact without initializing a workflow or opening the run database. It validates the private path and plan before printing Markdown. Both paths use the same renderer, preserving task order, criteria, required paths and the distinction between tracked results and local materials.

The command accepts neither a destination nor `--json`. Review the private text before sharing it. A shell redirect to a new file under a visible `docs/plans/` is independent of auto-save; `>` can truncate a file even if the command fails. Leave auto-save disabled for that layout.

Markdown is a snapshot, not an input. Editing it cannot replan a run, change its checkpoint or affect resume decisions.
