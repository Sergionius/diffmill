# Stage failure diagnostics

A detached dogfood run recorded a technical error during implementation after about five minutes. Its event contained no cause. Elapsed time alone cannot identify the failure.

Classify failures in the engine, using typed signals from adapters. Persist a bounded category in the existing completion event, not in the recovery checkpoint or a new raw log. Keep status scoped to the latest invocation and retain earlier failures in logs. Reject unknown categories when displaying history. Do not change acceptance, retry policy or JSON v1 error codes.

Exercise a partial write and a synthetic Pi failure, verify safe CLI reports, then resume the fixture and verify that only historical logs retain the failure.
