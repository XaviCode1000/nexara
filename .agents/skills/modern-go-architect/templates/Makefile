# Makefile — standard targets for a production Go project.
#
# Verified with GNU Make 4.x and Go 1.27.5: every target below was
# actually run against this skill's HTTP starter.
#
# Golden rule: `make check` must be exactly what CI runs. If your CI
# runs different commands from these, one of the two lies.
#
# Note: recipes use a TAB, not spaces.

SHELL := /bin/bash
.DEFAULT_GOAL := help

# --- Parameters ----------------------------------------------------------------
MODULE      ?= $(shell go list -m)
PKGS        ?= ./...
BIN         ?= bin/app
VERSION     ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT      ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD_DATE  ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

# Pinned tool versions: "latest" in CI is a time bomb.
GOLANGCI_LINT_VERSION  ?= v2.16.0
GOVULNCHECK_VERSION    ?= v1.11.0

# Reproducible build flags:
#   -trimpath      removes absolute paths from the binary (reproducibility + does not leak paths)
#   -buildvcs      embeds the commit in the binary
#   CGO_ENABLED=0  static binary, required for scratch/distroless images
GOFLAGS_BUILD := -trimpath -buildvcs=true
LDFLAGS := -s -w \
	-X main.version=$(VERSION) \
	-X main.commit=$(COMMIT) \
	-X main.buildDate=$(BUILD_DATE)

# --- Help ----------------------------------------------------------------------
.PHONY: help
help: ## Shows this help
	@awk 'BEGIN {FS = ":.*?## "; printf "\nUsage: make <target>\n\n"} \
		/^[a-zA-Z_-]+:.*?## / {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

# --- Formatting ----------------------------------------------------------------
.PHONY: fmt
fmt: ## Formats the code (gofmt + goimports if available)
	gofmt -l -w .
	@command -v goimports >/dev/null 2>&1 && goimports -l -w . || true

.PHONY: fmt-check
fmt-check: ## Fails if any file is not formatted (for CI)
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "unformatted:"; echo "$$out"; exit 1; fi

# --- Lint and static analysis ---------------------------------------------------
.PHONY: lint
lint: ## Runs golangci-lint (requires prior installation)
	golangci-lint run $(PKGS)

.PHONY: lint-fix
lint-fix: ## Applies possible automatic fixes
	golangci-lint run --fix $(PKGS)

.PHONY: verify-config
verify-config: ## Validates .golangci.yml against your version's JSON schema
	golangci-lint config verify

# --- Tests ----------------------------------------------------------------------
.PHONY: test
test: ## Quick tests (without -race)
	go test $(PKGS) -count=1

.PHONY: race
race: ## Tests with the race detector: mandatory locally before PR
	go test $(PKGS) -race -count=1

.PHONY: cover
cover: ## Coverage with HTML report in coverage.html
	go test $(PKGS) -covermode=atomic -coverprofile=coverage.out -count=1
	go tool cover -html=coverage.out -o coverage.html
	@go tool cover -func=coverage.out | tail -1

.PHONY: bench
bench: ## Benchmarks with allocations (b.Loop manages them itself)
	go test $(PKGS) -run '^$$' -bench . -benchmem -count=3

.PHONY: fuzz
fuzz: ## Fuzzing: FUZZ=FuzzParse make fuzz DURATION=60s
	DURATION=$(or $(DURATION),30s); \
	go test $(PKGS) -run '^$$' -fuzz '$(or $(FUZZ),.)' -fuzztime $$DURATION

.PHONY: integration
integration: ## Integration tests (build tag integration)
	go test $(PKGS) -tags=integration -race -count=1 -timeout=10m

# --- Security ------------------------------------------------------------------
.PHONY: vuln
vuln: ## govulncheck with reachability analysis
	govulncheck $(PKGS)

.PHONY: verify-deps
verify-deps: ## Checks go.sum and module integrity
	go mod verify
	@go mod tidy -diff >/dev/null 2>&1 || { echo "go.mod/go.sum are not tidy: run 'make tidy'"; exit 1; }

# --- Modernization ---------------------------------------------------------------
.PHONY: fix-check
fix-check: ## Shows what go fix modernizers would change (modifies nothing)
	go fix -diff $(PKGS)

.PHONY: fix
fix: ## Applies go fix modernizers (review the diff afterwards)
	go fix $(PKGS)

# --- Module ---------------------------------------------------------------------
.PHONY: tidy
tidy: ## Tidies go.mod/go.sum (in Go 1.27 it consolidates require blocks)
	go mod tidy
	go mod verify

# --- Build ------------------------------------------------------------------
.PHONY: build
build: ## Builds the static binary at $(BIN)
	CGO_ENABLED=0 go build $(GOFLAGS_BUILD) -ldflags '$(LDFLAGS)' -o $(BIN) .

.PHONY: build-linux
build-linux: ## Binary for a container (linux/amd64)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
		go build $(GOFLAGS_BUILD) -ldflags '$(LDFLAGS)' -o $(BIN) .

.PHONY: image
image: ## Builds the container image with Podman (or Docker)
	$(or $(CONTAINER_TOOL),podman) build -t $(MODULE):$(VERSION) -f Dockerfile .

# --- Tools ---------------------------------------------------------------
.PHONY: tools
tools: ## Installs the tools with pinned versions
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)

# --- Quality gate ----------------------------------------------------------
.PHONY: check
check: fmt-check lint test race vuln ## Everything that must pass before a PR

.PHONY: ci
ci: fmt-check lint test race vuln build ## What CI runs
