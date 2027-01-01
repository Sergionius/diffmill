# M8 — MVP release candidate (local plan)

Prepare v0.1.0 without changing repository visibility or granting trust. No package upload, public tags, paid provider calls or history rewriting during preparation.

- [x] Make setup explain how to keep the project config local or track it. Retain the clean-tree and trust checks.
- [x] Build four versioned, path-trimmed archives with GoReleaser, notices, checksums and a Homebrew formula. Exercise a snapshot before tagging.
- [x] Update public documentation, MIT license, security reporting and contributor guide. Check dependency advisories.
- [x] Test a fresh checkout, local provider doubles and CI. Check real CLI contracts without sending tasks.
- [x] After the owner made the repository public and requested publication, run live smoke tests and publish v0.1.0 and the Homebrew tap.

Private main 5a29cc7: CI 52995990458 passed on macOS and Linux. Isolated local v0.1.0 rehearsal passed without publishing. Homebrew parsed the generated formula via Formulary.from_contents, but no tap or remote installation was tested. Module advisory scan clean. Fresh install confirmed config guidance and trust_required. Provider verification was limited to installed versions/help and local doubles. No public tags or visibility changes during preparation.

Release: v0.1.0 at be14d03. CI 53009160240 and release 53009160325 passed on Ubuntu only. All four archive digests verified. GitHub latest is public. Homebrew tap 2b459c1, brew install/test and go install @v0.1.0 verified. Live Codex → Pi → Claude accepted; OpenCode → Pi → OMP accepted after resume. Fixed OMP early EOF; a separate invalid review was correctly refused and resumed. A failing check with a no-op fix was rejected.
