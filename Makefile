VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -s -w \
	-X github.com/CaravanOss/caravan/internal/version.Version=$(VERSION) \
	-X github.com/CaravanOss/caravan/internal/version.Commit=$(COMMIT)

.PHONY: all build web go site test e2e lint fmt dev clean generate proto proto-lint sqlc dev-db

all: build

## build: build the web UI and the caravan binary
build: web go

## web: build the web UI into internal/ui/dist
web:
	cd web && npm ci && npm run build
	touch internal/ui/dist/.gitkeep

## go: build bin/caravan (embeds the last web build)
go:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/caravan ./cmd/caravan

## site: build the website into dist/site
site:
	node site/build.mjs

## test: run the Go tests with the race detector (control plane tests need CARAVAN_TEST_DATABASE_URL, see dev-db)
test:
	go test -race ./...

BUF  := go run github.com/bufbuild/buf/cmd/buf@v1.76.0
SQLC := go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.30.0

## generate: regenerate the API code (proto/) and the database queries (sqlc)
generate: proto sqlc

## proto: generate gen/ from proto/
proto:
	$(BUF) generate

## proto-lint: lint the API definitions
proto-lint:
	$(BUF) lint

## sqlc: generate the typed queries of the control plane
sqlc:
	cd internal/controlplane/db && $(SQLC) generate

## dev-db: start a disposable PostgreSQL for the control plane tests on 127.0.0.1:55432
dev-db:
	docker run -d --rm --name caravan-dev-pg -e POSTGRES_USER=caravan -e POSTGRES_PASSWORD=caravan \
		-e POSTGRES_DB=caravan -p 127.0.0.1:55432:5432 postgres:17-alpine
	@echo "export CARAVAN_TEST_DATABASE_URL='postgres://caravan:caravan@127.0.0.1:55432/caravan?sslmode=disable'"

## e2e: end-to-end test against a disposable Nomad dev agent (CARAVAN_E2E_NOMAD_ADDR)
e2e:
	@test -n "$$CARAVAN_E2E_NOMAD_ADDR" || (echo "Start 'nomad agent -dev -config test/e2e/nomad.hcl' and set CARAVAN_E2E_NOMAD_ADDR"; exit 1)
	go test -tags e2e -count=1 -v ./test/e2e/

## lint: check formatting, vet and type-check the UI
lint:
	@test -z "$$(gofmt -l cmd internal test)" || (echo "Run 'make fmt' to format:"; gofmt -l cmd internal test; exit 1)
	go vet ./...
	go vet -tags e2e ./test/...
	cd web && npm run typecheck

## fmt: format the Go code
fmt:
	gofmt -w cmd internal test

## dev: run the UI with hot reload against an agent on 127.0.0.1:9090
dev:
	cd web && npm run dev

## clean: remove build output
clean:
	rm -rf bin dist/site
	find internal/ui/dist -mindepth 1 ! -name .gitkeep -delete

help:
	@grep -E '^## ' Makefile | sed 's/## //'
