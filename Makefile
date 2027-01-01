.PHONY: build check test clean snapshot

build:
	go build -trimpath -o bin/diffmill ./cmd/diffmill

snapshot:
	goreleaser check
	goreleaser release --snapshot --clean
	bash scripts/release-check.sh

check:
	@test -z "$$(gofmt -l cmd internal)" || (gofmt -l cmd internal; exit 1)
	go vet ./...
	go test ./...

test:
	go test ./...

clean:
	rm -f bin/diffmill
