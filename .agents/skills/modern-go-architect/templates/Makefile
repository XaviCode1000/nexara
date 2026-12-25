# Makefile — objetivos estándar para un proyecto Go de producción.
#
# Verificado con GNU Make 4.x y Go 1.27.5: todos los targets de abajo se
# ejecutaron realmente contra el starter HTTP de esta skill.
#
# Regla de oro: `make check` debe ser exactamente lo que corre CI. Si tu CI
# ejecuta comandos distintos a los de este fichero, uno de los dos miente.
#
# Ojo: las recetas llevan TABULADOR, no espacios.

SHELL := /bin/bash
.DEFAULT_GOAL := help

# --- Parámetros -----------------------------------------------------------------
MODULE      ?= $(shell go list -m)
PKGS        ?= ./...
BIN         ?= bin/app
VERSION     ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT      ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD_DATE  ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

# Versiones fijas de las herramientas: "latest" en CI es una bomba de relojería.
GOLANGCI_LINT_VERSION  ?= v2.16.0
GOVULNCHECK_VERSION    ?= v1.11.0

# Flags de compilación reproducibles:
#   -trimpath      quita rutas absolutas del binario (reproducibilidad + no filtra rutas)
#   -buildvcs      incrusta el commit en el binario
#   CGO_ENABLED=0  binario estático, necesario para imagenes scratch/distroless
GOFLAGS_BUILD := -trimpath -buildvcs=true
LDFLAGS := -s -w \
	-X main.version=$(VERSION) \
	-X main.commit=$(COMMIT) \
	-X main.buildDate=$(BUILD_DATE)

# --- Ayuda ----------------------------------------------------------------------
.PHONY: help
help: ## Muestra esta ayuda
	@awk 'BEGIN {FS = ":.*?## "; printf "\nUso: make <target>\n\n"} \
		/^[a-zA-Z_-]+:.*?## / {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

# --- Formato --------------------------------------------------------------------
.PHONY: fmt
fmt: ## Formatea el código (gofmt + goimports si están disponibles)
	gofmt -l -w .
	@command -v goimports >/dev/null 2>&1 && goimports -l -w . || true

.PHONY: fmt-check
fmt-check: ## Falla si algún fichero no está formateado (para CI)
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "sin formatear:"; echo "$$out"; exit 1; fi

# --- Lint y análisis estático ---------------------------------------------------
.PHONY: lint
lint: ## Ejecuta golangci-lint (requiere instalación previa)
	golangci-lint run $(PKGS)

.PHONY: lint-fix
lint-fix: ## Aplica las correcciones automáticas posibles
	golangci-lint run --fix $(PKGS)

.PHONY: verify-config
verify-config: ## Valida .golangci.yml contra el esquema JSON de tu versión
	golangci-lint config verify

# --- Tests ----------------------------------------------------------------------
.PHONY: test
test: ## Tests rápidos (sin -race)
	go test $(PKGS) -count=1

.PHONY: race
race: ## Tests con el detector de carreras: obligatorio en local antes de PR
	go test $(PKGS) -race -count=1

.PHONY: cover
cover: ## Cobertura con informe HTML en coverage.html
	go test $(PKGS) -covermode=atomic -coverprofile=coverage.out -count=1
	go tool cover -html=coverage.out -o coverage.html
	@go tool cover -func=coverage.out | tail -1

.PHONY: bench
bench: ## Benchmarks con asignaciones (b.Loop los gestiona solo)
	go test $(PKGS) -run '^$$' -bench . -benchmem -count=3

.PHONY: fuzz
fuzz: ## Fuzzing: FUZZ=FuzzParse make fuzz DURATION=60s
	DURATION=$(or $(DURATION),30s); \
	go test $(PKGS) -run '^$$' -fuzz '$(or $(FUZZ),.)' -fuzztime $$DURATION

.PHONY: integration
integration: ## Tests de integración (build tag integration)
	go test $(PKGS) -tags=integration -race -count=1 -timeout=10m

# --- Seguridad ------------------------------------------------------------------
.PHONY: vuln
vuln: ## govulncheck con análisis de alcanzabilidad
	govulncheck $(PKGS)

.PHONY: verify-deps
verify-deps: ## Comprueba la integridad de go.sum y del módulo
	go mod verify
	@go mod tidy -diff >/dev/null 2>&1 || { echo "go.mod/go.sum no están ordenados: ejecuta 'make tidy'"; exit 1; }

# --- Modernización ---------------------------------------------------------------
.PHONY: fix-check
fix-check: ## Muestra qué cambiarían los modernizers de go fix (no modifica nada)
	go fix -diff $(PKGS)

.PHONY: fix
fix: ## Aplica los modernizers de go fix (revisa el diff después)
	go fix $(PKGS)

# --- Módulo ---------------------------------------------------------------------
.PHONY: tidy
tidy: ## Ordena go.mod/go.sum (en Go 1.27 consolida los bloques require)
	go mod tidy
	go mod verify

# --- Build ------------------------------------------------------------------
.PHONY: build
build: ## Compila el binario estático en $(BIN)
	CGO_ENABLED=0 go build $(GOFLAGS_BUILD) -ldflags '$(LDFLAGS)' -o $(BIN) .

.PHONY: build-linux
build-linux: ## Binario para contenedor (linux/amd64)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
		go build $(GOFLAGS_BUILD) -ldflags '$(LDFLAGS)' -o $(BIN) .

.PHONY: image
image: ## Construye la imagen de contenedor con Podman (o Docker)
	$(or $(CONTAINER_TOOL),podman) build -t $(MODULE):$(VERSION) -f Dockerfile .

# --- Herramientas ---------------------------------------------------------------
.PHONY: tools
tools: ## Instala las herramientas con versiones fijas
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)

# --- Puerta de calidad ----------------------------------------------------------
.PHONY: check
check: fmt-check lint test race vuln ## Todo lo que debe pasar antes de un PR

.PHONY: ci
ci: fmt-check lint test race vuln build ## Lo que ejecuta CI
