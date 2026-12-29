.PHONY: build check test clean

build:
	go build -o bin/diffmill ./cmd/diffmill

check:
	@test -z "$$(gofmt -l cmd)" || (gofmt -l cmd; exit 1)
	go vet ./...
	go test ./...

test:
	go test ./...

clean:
	rm -f bin/diffmill
