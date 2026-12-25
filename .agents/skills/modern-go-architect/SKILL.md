---
name: modern-go-architect
description: Modern Go architect (1.24-1.27) for creating, refactoring, auditing, optimizing and securing Go projects. Use it when Go (Golang) code or a repository appears, a go.mod, HTTP/REST services, gRPC or Connect, PostgreSQL access with pgx/sqlc, CLIs with Cobra, tests with synctest/httptest, distroless containers, or when having to decide between ecosystem libraries (chi/Echo/Gin, ORM vs SQL, slog vs external logger) and avoid traps from abandoned libraries or libraries replaced by the stdlib.
---

# Modern Go Architect

Go engineering skill with senior judgment: justified decisions, idiomatic
code, concurrency with a controlled lifecycle, and security verified with
real tools.

**Everything this skill claims was validated by running** with `go1.27.5`,
`golangci-lint v2.16.0`, `govulncheck v1.11.0`, `sqlc v1.32.0` and `protoc 34.0`.
What could not be run is marked as such in
[references/sources.md](references/sources.md).

## When to activate

- You need to **create** a service, CLI, worker, RPC API or job in Go.
- You need to **review or refactor** existing Go code.
- You need to **audit** a repo (security, dependencies, concurrency, performance).
- You need to **choose a stack**: router, data layer, logger, RPC client, deployment.
- Any decision appears about `go.mod`, Go versions or `GOEXPERIMENT`.

## First 60 seconds in an unknown repo

```bash
head -20 go.mod                      # language version and direct deps
go version                           # real toolchain (>= 1.26?)
ls -d cmd internal pkg 2>/dev/null    # layout
ls .golangci.yml Makefile 2>/dev/null # are there quality gates?
go build ./... && go vet ./... && go test ./... -count=1
```

With that you decide the mode: **create**, **modernize** or **audit**. If there are no
tests, the first task is never to refactor. See
[references/audit-checklist.md](references/audit-checklist.md) (phase 1).

## Flow A — new project

1. **Decide the project type** (REST API, worker, CLI, RPC, batch, BFF) with
   [references/project-recipes.md](references/project-recipes.md).
2. **Choose the stack** using the tables in:
   [references/web-frameworks.md](references/web-frameworks.md),
   [references/postgres-pgx-sqlc.md](references/postgres-pgx-sqlc.md),
   [references/rpc-grpc-connect.md](references/rpc-grpc-connect.md),
   [references/cli-cobra.md](references/cli-cobra.md).
3. **Copy the matching templates** and adjust them (all of them compile):
   - [templates/http-server-starter.go](templates/http-server-starter.go) — stdlib server with timeouts, `MaxBytesReader`, `slog`, `signal.NotifyContext` and `Shutdown`.
   - [templates/http-server_test.go](templates/http-server_test.go) — table + `-race` + `synctest` + `httptest.NewTestServer`.
   - [templates/chi-api/main.go](templates/chi-api/main.go) — API with chi, per-subtree middleware and bounded pagination.
   - [templates/pgx-postgres/store.go](templates/pgx-postgres/store.go) — pgxpool, transactions, error translation.
   - [templates/pgx-postgres/sqlc.yaml](templates/pgx-postgres/sqlc.yaml) + [schema.sql](templates/pgx-postgres/schema.sql) + [queries.sql](templates/pgx-postgres/queries.sql) — typed SQL.
   - [templates/cobra-cli/main.go](templates/cobra-cli/main.go) — CLI with `RunE`, exit codes and per-context logger.
   - [templates/connect-rpc/main.go](templates/connect-rpc/main.go) and [templates/grpc-go/main.go](templates/grpc-go/main.go) — RPC with health and draining.
   - [templates/Dockerfile](templates/Dockerfile) + [.dockerignore](templates/.dockerignore) — non-root distroless.
   - [templates/.golangci.yml](templates/.golangci.yml) — high-value linters (validated against the v2 schema).
   - [templates/Makefile](templates/Makefile) — `check`/`ci` identical to what CI must run.
4. **Write the domain before the transport.** Schema → domain with tests →
   infrastructure → handlers → `main`.
5. **Close with `make check`**: `fmt-check`, lint, tests, `-race`, `govulncheck`.

## Flow B — modernize existing code

```bash
go get go@1.27.5 toolchain@go1.27.5   # 1. toolchain first
go fix -diff ./...                     # 2. see what the modernizers propose
go fix ./...                           # 3. apply on a branch and review the diff
go mod tidy                            # 4. in 1.27 it consolidates require blocks
go test ./... -race                    # 5. safety net
```

What arrives in 1.26/1.27 and how it affects you: [references/modern-go-features.md](references/modern-go-features.md).
Never enable `GOEXPERIMENT` in production without writing it down and giving it a review date.

## Flow C — audit

Follow [references/audit-checklist.md](references/audit-checklist.md) in order:
reconnaissance → baseline → changes by risk level → report.
Cross your dependencies with [references/ecosystem-and-pitfalls.md](references/ecosystem-and-pitfalls.md)
(23 pitfalls with evidence and a modern alternative).

## Quick decision table

| Question | Default answer | When the alternative |
|---|---|---|
| Router? | `net/http` ServeMux (`"GET /items/{id}"`) | chi v5.5.0 as it grows; Echo/Gin if the team already masters them; Fiber only if you accept leaving `net/http` |
| Data layer? | `pgx` v5 + `sqlc` | `database/sql` if the stack demands it; GORM/ent only for simple CRUD |
| ORM? | Not in the domain core | Yes for administration or prototypes with a trivial schema |
| Logger? | `log/slog` | zap/zerolog through their **slog handlers** |
| Multiple errors? | `errors.Join` | `go-multierror` has had no release since 2021 |
| UUID? | standard `uuid` package (1.27+) | `gofrs/uuid` if you need more versions |
| Generics? | Data and containers | Interfaces for behavior |
| Channel or mutex? | Mutex for state; channel to transfer ownership | — |
| RPC? | Connect | grpc-go if there is already a gRPC ecosystem or intensive streaming |
| CLI? | `flag` if < 5 flags | Cobra for subcommands; urfave/cli v3 if you prefer a simple API |
| Concurrency tests? | `-race` always + `synctest` | Real container for integration |
| Container? | distroless/static, `CGO_ENABLED=0`, nonroot | `debian-slim` if you need cgo |
| `automaxprocs`? | Not with `go >= 1.25` (cgroup-aware runtime) | Only on old language versions |

## Golden rules (what an agent must never generate in Go)

1. `http.DefaultClient` without a timeout, or `http.Server` without `ReadHeaderTimeout`.
2. `io.ReadAll(r.Body)` without `http.MaxBytesReader`.
3. Concatenated SQL; comparing Postgres errors by string instead of SQLSTATE.
4. File paths with `filepath.Join(dir, input)` instead of `os.Root`.
5. `context.Context` as a struct field, or `context.Background()` inside a handler.
6. `go func()` without an owner, without `ctx` and without an exit condition.
7. Channels closed by the receiver.
8. `panic` for expected errors; `os.Exit` outside `main`.
9. `init()` to read configuration or build dependency graphs.
10. Interfaces with many methods defined next to the implementation.
11. `pkg/errors`, `golang/mock`, `satori/go.uuid`, `gorilla/mux`, `httprouter`,
    `alice`, `patrickmn/go-cache`, `chi/middleware.RealIP` in new code.
12. `GOEXPERIMENT` in production without a written justification.
13. Reading bodies, rows or responses without `defer Close()` or checking `Err()`.
14. Claiming something "works" without having compiled, run or profiled it.

## How to report (delivery format)

When closing a task, always separate:

- **Verified by running**: commands and their output (build, vet, tests, lint, vuln).
- **Verified only by documentation**: with the source.
- **Pending / not verified**: with the reason.
- **Decisions made**: and the discarded alternative, with one sentence on why.

## References

| Document | Content |
|---|---|
| [modern-go-features.md](references/modern-go-features.md) | Go 1.26/1.27 verified, stable vs experimental, migration |
| [architecture-and-idioms.md](references/architecture-and-idioms.md) | layout, interfaces, errors, config, thin `main` |
| [concurrency-and-reliability.md](references/concurrency-and-reliability.md) | errgroup, channels vs mutex, orderly shutdown, leaks |
| [performance-and-profiling.md](references/performance-and-profiling.md) | benchmarks, pprof, `goroutineleak`, GOMAXPROCS/GOMEMLIMIT |
| [security-and-supply-chain.md](references/security-and-supply-chain.md) | os.Root, SSRF, timeouts, govulncheck, reproducible build |
| [testing-and-observability.md](references/testing-and-observability.md) | table tests, synctest, fuzzing, slog, metrics |
| [audit-checklist.md](references/audit-checklist.md) | phased audit with greps and report template |
| [ecosystem-and-pitfalls.md](references/ecosystem-and-pitfalls.md) | 23 pitfalls: error → why it fails → alternative (with evidence) |
| [web-frameworks.md](references/web-frameworks.md) | chi/Echo/Gin/Fiber/stdlib and middleware |
| [postgres-pgx-sqlc.md](references/postgres-pgx-sqlc.md) | pgxpool, transactions, sqlc, migrations, N+1 |
| [rpc-grpc-connect.md](references/rpc-grpc-connect.md) | Connect vs grpc-go, protoc in CI, deadlines |
| [cli-cobra.md](references/cli-cobra.md) | Cobra, exit codes, stdout/stderr |
| [deployment-containers.md](references/deployment-containers.md) | static build, distroless, Podman/Docker, Kubernetes |
| [project-recipes.md](references/project-recipes.md) | 6 recipes: REST, worker, CLI, RPC, batch, BFF |
| [sources.md](references/sources.md) | traceability of every figure, tool and limitation |
