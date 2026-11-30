# MigraGuard development tasks. Run `make help` to list them.

SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

BINARY      := migra-guard
BIN_DIR     := bin
MODULE      := $(shell go list -m)
VERSION_PKG := $(MODULE)/internal/version

# Build metadata, taken from git when available. The commit time, rather than
# the build time, keeps builds reproducible.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse HEAD 2>/dev/null)
DATE    ?= $(shell git log -1 --format=%cI 2>/dev/null)

LDFLAGS := -s -w \
	-X $(VERSION_PKG).version=$(VERSION) \
	-X $(VERSION_PKG).commit=$(COMMIT) \
	-X $(VERSION_PKG).date=$(DATE)

# Tool versions; keep them in sync with .github/workflows/ci.yml.
GOLANGCI_LINT_VERSION := v2.15.0
GOVULNCHECK_VERSION   := v1.10.0

# Tools run through `go run`, so no installation is required (the first run
# compiles them). Override to use installed binaries, for example:
#   make lint GOLANGCI_LINT=golangci-lint
GOLANGCI_LINT ?= go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
GOVULNCHECK   ?= go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)

.PHONY: help
help: ## List the available targets
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "}; {printf "  %-12s %s\n", $$1, $$2}'

.PHONY: build
build: ## Build bin/migra-guard with version information
	go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN_DIR)/$(BINARY) ./cmd/migra-guard

.PHONY: install
install: ## Install migra-guard into $GOBIN (or $GOPATH/bin)
	go install -trimpath -ldflags '$(LDFLAGS)' ./cmd/migra-guard

.PHONY: test
test: ## Run the tests with the race detector
	go test -race ./...

# Integration tests need a PostgreSQL server: "make db-up" starts one in a
# container (CONTAINER_RUNTIME=podman to use Podman), POSTGRES_VERSION picks
# the version.
CONTAINER_RUNTIME ?= docker
POSTGRES_VERSION  ?= 17
DB_CONTAINER      := migra-guard-postgres
DB_PORT           ?= 55432
TEST_DATABASE_URL ?= postgres://postgres:migraguard@127.0.0.1:$(DB_PORT)/postgres?sslmode=disable

.PHONY: db-up
db-up: ## Start a PostgreSQL server for integration tests (POSTGRES_VERSION=17)
	$(CONTAINER_RUNTIME) run -d --rm --name $(DB_CONTAINER) -e POSTGRES_PASSWORD=migraguard \
		-p 127.0.0.1:$(DB_PORT):5432 --tmpfs /var/lib/postgresql docker.io/library/postgres:$(POSTGRES_VERSION)
	@for i in $$(seq 60); do $(CONTAINER_RUNTIME) exec $(DB_CONTAINER) pg_isready -U postgres -h 127.0.0.1 >/dev/null 2>&1 && exit 0; sleep 1; done; \
		echo "PostgreSQL did not become ready"; exit 1

.PHONY: db-down
db-down: ## Stop the integration test server
	$(CONTAINER_RUNTIME) rm -f $(DB_CONTAINER)

.PHONY: test-integration
# -count=1: results depend on the server, which the test cache cannot see.
test-integration: ## Run unit and integration tests against TEST_DATABASE_URL
	MIGRAGUARD_TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -count=1 -race -tags integration ./...

.PHONY: cover
cover: ## Run the tests and write coverage.out
	go test -race -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -n 1

.PHONY: fuzz
fuzz: ## Fuzz the connection string redaction (FUZZTIME=1m)
	go test ./internal/config -run '^$$' -fuzz=FuzzRedactURLMasksPasswords -fuzztime=$(or $(FUZZTIME),1m)

.PHONY: fmt
fmt: ## Format the code
	gofmt -s -w .

.PHONY: fmt-check
fmt-check: ## Fail if the code is not formatted
	@unformatted="$$(gofmt -s -l .)"; \
	if [ -n "$$unformatted" ]; then echo "Run 'make fmt' to format:"; echo "$$unformatted"; exit 1; fi

.PHONY: vet
vet: ## Run go vet
	go vet ./...

.PHONY: lint
lint: ## Run golangci-lint
	$(GOLANGCI_LINT) run ./...

.PHONY: vuln
vuln: ## Report known vulnerabilities affecting the code
	$(GOVULNCHECK) ./...

.PHONY: tidy
tidy: ## Tidy go.mod and go.sum
	go mod tidy

.PHONY: tidy-check
tidy-check: ## Fail if go.mod or go.sum are not tidy, or modules were altered
	go mod tidy -diff
	go mod verify

.PHONY: check
check: fmt-check tidy-check vet lint test vuln ## Run every check CI runs

.PHONY: clean
clean: ## Remove build and test artifacts
	rm -rf $(BIN_DIR) dist coverage.out
