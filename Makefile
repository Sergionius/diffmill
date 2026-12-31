.PHONY: build check check-docs test clean snapshot

build:
	go build -trimpath -o bin/diffmill ./cmd/diffmill

snapshot: check-docs
	goreleaser check
	goreleaser release --snapshot --clean
	bash scripts/release-check.sh

check: check-docs
	@test -z "$$(gofmt -l cmd internal)" || (gofmt -l cmd internal; exit 1)
	go vet ./...
	go test ./...

# Root docs/ is local-only (see .gitignore rule /docs/). This guard fails when
# any file under docs/ re-enters Git tracking, for example via git add -f.
# It must not depend on the local documents existing: a clean clone has no
# docs/ directory and must still build and test.
check-docs:
	@if ! tracked=$$(git ls-files -- docs/ 2>/dev/null); then \
		echo "error: git ls-files failed; cannot verify that root docs/ is untracked" >&2; \
		exit 1; \
	fi; \
	if [ -n "$$tracked" ]; then \
		echo "error: root docs/ must stay local; tracked files detected (untrack them, e.g. git rm -r --cached docs/):" >&2; \
		printf '%s\n' "$$tracked" >&2; \
		exit 1; \
	fi
	@if ! found=$$(git log -1 --full-history --format=%h HEAD -- docs/); then \
		echo 'error: cannot verify local docs history' >&2; exit 1; \
	elif [ -n "$$found" ]; then \
		echo "error: root docs/ appears in reachable history ($$found); removing it from the index alone is insufficient" >&2; exit 1; \
	fi

test:
	go test ./...

clean:
	rm -f bin/diffmill
