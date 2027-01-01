# Contributing to Diffmill

Use Go 1.26 or newer, Git and Make on macOS or Linux. Start from a clean branch and keep changes focused. Explain the behavior, include a regression test and update the CLI help and README when appropriate.

```sh
make check build
bin/diffmill --version
go test -count=1 ./...
```

Tests use local Git repositories and provider doubles; they must not require accounts, paid calls, credentials or ignored files. Keep fixtures synthetic or anonymized. Do not commit project-local configuration, run data, private agent output or keys. Do not bypass repository hooks.

Project documentation and implementation plans are versioned in [docs/](docs/README.md), including completed plans in `docs/plans/`. Review changes for secrets and machine-specific details before committing.

The engine owns acceptance policy. Keep provider protocols and Git operations in adapters. Preserve the versioned JSON interface, global push permission, resume configuration checks, cancellation, private history and recoverability of partial work. Report security issues as described in [SECURITY.md](SECURITY.md).

## Release rehearsal

Install GoReleaser v2.20.7 and run `make snapshot` in a clean clone. This builds and verifies four local archives, checksums and a draft Homebrew formula without uploading anything. Run the native binary and inspect the license bundle, changelog and formula. For a live provider check, use a throwaway repository with a local check and a reviewed configuration. Get approval for costs first, keep automatic Git actions disabled and verify both a successful and a rejected run.

## Maintainers

Before tagging, check license rights, author metadata, dependency notices, the public name and release visibility. Run the full CI suite. Replace the Unreleased heading with the release date and review the release notes. A pushed `vMAJOR.MINOR.PATCH` tag on a tested main commit creates a **draft** GitHub release. Review its assets and checksums before publishing. The workflow never changes repository visibility or writes to a Homebrew tap. After publication, generate the tap formula using `bash scripts/homebrew.sh VERSION checksums.txt` with the release's verified checksum file. Review it and test it in a separate tap before distribution.
