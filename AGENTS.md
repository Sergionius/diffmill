# Diffmill contributor guidance

- Keep acceptance and recovery decisions in `internal/engine`. Keep provider protocols, Git operations and storage in `internal/adapters`.
- Preserve the versioned CLI JSON contract. Update help and `README.md` when user-facing behavior changes.
- Add regression tests for behavior changes. Use temporary Git repositories, synthetic fixtures and provider doubles. Tests must work without credentials, network access or ignored files.
- Keep secrets, private agent output and `.diffmill/` run data out of Git and public reports.
- Track project documentation and plans in `docs/`, including completed plans in `docs/plans/`.
- Before committing, run `make check` (formatting, vet and tests) and `git diff --cached --check`. Report any checks you could not run.
- Follow `CONTRIBUTING.md` for release verification. Do not publish a release or run paid providers without explicit approval.
