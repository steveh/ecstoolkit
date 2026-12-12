.PHONY: all
all: generate lint test

.PHONY: test
test:
	go test ./...

.PHONY: race
race:
	go test -race ./... -timeout 30s

.PHONY: generate
generate:
	go generate ./...
	go tool mockery --log-level=error

.PHONY: lint
lint:
	golangci-lint run --fix

.PHONY: mutation
mutation:
	go tool gremlins unleash ./...
