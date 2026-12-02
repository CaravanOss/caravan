VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -s -w \
	-X github.com/Ward-Oss/ward/internal/version.Version=$(VERSION) \
	-X github.com/Ward-Oss/ward/internal/version.Commit=$(COMMIT)

.PHONY: all build web go test lint fmt dev clean

all: build

## build: build the web UI and the ward binary
build: web go

## web: build the web UI into internal/ui/dist
web:
	cd web && npm ci && npm run build
	touch internal/ui/dist/.gitkeep

## go: build bin/ward (embeds the last web build)
go:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/ward ./cmd/ward

## test: run the Go tests with the race detector
test:
	go test -race ./...

## lint: check formatting, vet and type-check the UI
lint:
	@test -z "$$(gofmt -l cmd internal)" || (echo "Run 'make fmt' to format:"; gofmt -l cmd internal; exit 1)
	go vet ./...
	cd web && npm run typecheck

## fmt: format the Go code
fmt:
	gofmt -w cmd internal

## dev: run the UI with hot reload against an agent on 127.0.0.1:8080
dev:
	cd web && npm run dev

## clean: remove build output
clean:
	rm -rf bin
	find internal/ui/dist -mindepth 1 ! -name .gitkeep -delete

help:
	@grep -E '^## ' Makefile | sed 's/## //'
