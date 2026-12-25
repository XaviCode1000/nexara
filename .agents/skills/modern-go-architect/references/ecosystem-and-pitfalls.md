# Ecosystem and pitfalls: common error → why it fails in production → modern alternative

> **How this page was built.** It is not a dump of `awesome-go`: the relevant
> entries from
> [avelino/awesome-go](https://github.com/avelino/awesome-go) were taken (sections
> *Routers*, *Web Frameworks*, *ORM*, *SQL Query Builders*, *Error Handling*,
> *Logging*, *Mock*, *Testing Frameworks*, *Configuration*, *Caches*, *UUID*,
> *Database Schema Migration*, *Code Analysis*), the **latest release
> date** of each module was checked against `proxy.golang.org`, and it was compared with
> the real behavior of the Go 1.26/1.27 stdlib in this environment.
>
> Underlying conclusion: **"awesome" lists age**. `awesome-go`
> still links `sqlc` to `kyleconroy/sqlc` (today `sqlc-dev/sqlc`) and `ent` to
> `facebook/ent` (today `ent/ent`). No list is a source of truth about
> what is maintained: that is verified with the module proxy and with the official
> release notes.

## Verified health table (proxy.golang.org, 2026-12-24)

| Module | Latest release | Status | Verdict |
|---|---|---|---|
| `github.com/go-chi/chi/v5` | v5.5.0 · 2026-10-14 | active | recommended |
| `github.com/labstack/echo/v4` | v4.16.6 · 2026-11-20 | active | correct |
| `github.com/gin-gonic/gin` | v1.12.0 · 2026-02-28 | active | correct |
| `github.com/gofiber/fiber/v3` | v3.8.0 · 2026-12-14 | active | only if you accept non-`net/http` |
| `github.com/gorilla/mux` | v1.8.1 · **2023-10-18** | maintenance | superseded by `net/http`/chi |
| `github.com/julienschmidt/httprouter` | v1.3.0 · **2019-09-29** | stalled | do not use in a new project |
| `github.com/justinas/alice` | v1.2.0 · **2019-11-05** | stalled | chaining middleware is 15 lines |
| `github.com/jackc/pgx/v5` | v5.13.0 · 2026-11-11 | active | recommended |
| `github.com/jmoiron/sqlx` | v1.4.0 · **2024-04-15** | stable/mature | valid, but pgx covers it |
| `gorm.io/gorm` | v1.31.2 · 2026-06-22 | active | not for a complex domain |
| `entgo.io/ent` | v0.14.6 · 2026-03-17 | active | correct if you wanted ent |
| `github.com/Masterminds/squirrel` | v1.5.4 · **2023-03-17** | stalled | use sqlc or explicit SQL |
| `github.com/pkg/errors` | v0.9.1 · **2020-01-14** | obsolete | `errors.Join`, `%w` (Go 1.20+) |
| `github.com/hashicorp/go-multierror` | v1.1.1 · **2021-03-11** | obsolete | `errors.Join` |
| `golang.org/x/xerrors` | 2024-09 | deprecated | stdlib errors |
| `github.com/sirupsen/logrus` | v1.10.2 · 2026-08-25 | maintenance | `log/slog` |
| `go.uber.org/zap` | v1.28.0 · 2026-04-28 | active | valid via `slog` handler |
| `github.com/rs/zerolog` | v1.35.1 · 2026-04-20 | active | valid via `slog` handler |
| `github.com/golang/mock` | v1.6.0 · **2021-06-11** | archived | `go.uber.org/mock` v0.6.0 |
| `github.com/vektra/mockery/v2` | v2.53.8 · 2026-10-16 | active | alternative to gomock |
| `github.com/stretchr/testify` | v1.12.1 · 2026-08-17 | active | recommended |
| `github.com/testcontainers/testcontainers-go` | v0.45.0 · 2026-11-05 | active | recommended |
| `github.com/ory/dockertest/v3` | v3.12.0 · 2025-03-12 | active | lightweight alternative |
| `github.com/google/uuid` | v1.6.0 · **2024-01-23** | de facto frozen | stdlib **`uuid` package (1.27)** |
| `github.com/satori/go.uuid` | v1.2.0 · **2018-01-03** | abandoned | never |
| `github.com/kelseyhightower/envconfig` | v1.4.0 · **2019-05-24** | stalled | `os.Getenv` + own validation |
| `github.com/joho/godotenv` | v1.5.1 · 2023-02-05 | stable | local development only |
| `github.com/spf13/viper` | v1.21.0 · 2025-09-08 | active | encapsulated, not global |
| `github.com/knadh/koanf/v2` | v2.4.1 · 2026-10-18 | active | recommended if you want layered config |
| `github.com/pressly/goose/v3` | v3.30.2 · 2026-11-25 | active | recommended |
| `github.com/golang-migrate/migrate/v4` | v4.20.1 · 2026-09-09 | active | valid |
| `ariga.io/atlas` | v1.4.0 · 2026-11-17 | active | if you want declarative diff |
| `github.com/patrickmn/go-cache` | v2.1.0 · **2017-07-22** | abandoned | `sync.Map`/map+mutex |
| `github.com/dgraph-io/ristretto/v2` | v2.4.2 · 2026-07-07 | active | memory-bounded cache |
| `github.com/ulule/limiter/v3` | v3.11.2 · **2023-05-24** | stalled | `golang.org/x/time/rate` |
| `github.com/golangci/golangci-lint` | v2.16.0 · 2026-12-09 | active | pinned in this skill |

## Pitfalls, one by one

### 1. `chi/middleware.RealIP` to "get the real IP"
- **Why it fails in production:** it is **deprecated in chi v5.5.0** with security
  advisories (GHSA-3fxj-6jh8-hvhx and related). It rewrites `r.RemoteAddr`
  with the value of `X-Forwarded-For` / `True-Client-IP` **without checking** that the
  request comes from your proxy. Anyone can spoof their IP: rate limits, block lists
  and audits break.
- **How it was detected here:** `golangci-lint` flagged it as `SA1019` when compiling
  the template, and the template removed it.
- **Alternative:** ignore `X-Forwarded-For` unless the request comes from a
  CIDR of your own proxies; in that case parse the chain from right to left and
  keep the first untrusted IP. Always log the real `RemoteAddr`.

### 2. Router abandoned out of inertia (`httprouter`, `gorilla/mux`, `alice`)
- **Why it fails:** `httprouter` has no release since **2019**; `gorilla/mux`
  since **2023-10** and is in maintenance mode; `alice` since **2019**. They
  will not receive support for stdlib changes (for example, the semantics of
  `ServeMux` with methods from 1.22+, the new pprof profiles or the changes
  to `net/http` in `MaxHeaderValueCount` of 1.27).
- **Alternative:** `net/http` ServeMux (patterns `"GET /items/{id}"`) or chi
  v5.5.0. Chaining middleware is 15 lines and zero dependencies.

### 3. `pkg/errors` and `go-multierror` in new code
- **Why it fails:** `pkg/errors` (last release **2020**) and `go-multierror`
  (**2021**) solved problems the stdlib already solved: `%w`, `errors.Is`,
  `errors.As` (1.13) and `errors.Join` (1.20). Keeping them adds a wrapping layer
  that interacts badly with third-party `errors.Is`.
- **Alternative:** wrap with `%w`, group with `errors.Join`, define
  sentinels with `errors.New` and error types when you need data.

### 4. `golang/mock` (archived) and generated mocks by default
- **Why it fails:** `github.com/golang/mock` is **archived** (last
  release 2021-06). Moreover, generating mocks for everything produces tests that verify
  *calls* instead of *behavior*: you refactor without changing
  behavior and 30 tests break.
- **Alternative:** hand-written fake (10-30 lines) for most cases;
  `go.uber.org/mock` v0.6.0 only if you already have wide interfaces.

### 5. `logrus` (or any logger) in new code
- **Why it fails:** logrus still receives patches (v1.10.2, 2026-08) but it is
  maintenance; and any external logger forces you into two logging APIs if
  a dependency uses `slog`.
- **Alternative:** `log/slog` (stdlib since 1.21). If you need zap or zerolog
  for their performance, use their **slog handlers** (`slog-zap`, `slog-zerolog`
  appear in the *Logging* section of awesome-go): you keep a single API.

### 6. `automaxprocs` in containers with Go 1.25+
- **Why it fails:** it is no longer needed and can **worsen** performance if it
  pins a value below the real one. Verified with `go doc runtime.GOMAXPROCS`:
  the runtime derives the default from logical CPUs, the affinity mask and the
  cgroup CPU quota, and **updates it periodically**; it is controlled with
  `GODEBUG=containermaxprocs` / `updatemaxprocs` and `runtime.SetDefaultGOMAXPROCS()`.
- **Alternative:** remove the dependency. If your `go.mod` declares `go 1.24` or
  lower, raise the language and then the new behavior activates.

### 7. `GOMEMLIMIT` equal to the pod limit
- **Why it fails:** `GOMEMLIMIT` is a *soft* heap limit. If you equal it to the
  container limit, the kernel kills the process by OOM before the GC
  reacts: the runtime needs headroom for stacks, cgo and metadata.
- **Alternative:** `GOMEMLIMIT ≈ 0.8 × pod limit`, and measure with the `heap`
  profile.

### 8. `http.Client` without a timeout or `http.DefaultClient` for external URLs
- **Why it fails:** the default timeout is **zero** (infinite). A server
  that does not respond leaves goroutines hanging until memory is exhausted; and the
  default `Transport` is global and shared, so a connection leak
  affects the whole process.
- **Alternative:** own client with `Timeout`, `DialContext` with a timeout,
  `TLSHandshakeTimeout`, `ResponseHeaderTimeout`, redirect limit and
  host validation (SSRF). See `security-and-supply-chain.md`.

### 9. `http.Server` without `ReadHeaderTimeout`
- **Why it fails:** the default value of `ReadTimeout`/`ReadHeaderTimeout`
  is 0 = **no limit**. Slowloris opens thousands of connections and keeps them alive
  with one byte per minute: the server runs out of descriptors.
- **Alternative:** `ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`,
  `IdleTimeout` and, in 1.27, `MaxHeaderValueCount` if you want to lower the default 500.

### 10. `io.ReadAll(r.Body)` without a limit
- **Why it fails:** a 2 GB POST is materialized in memory (or on temporary disk)
  before your code sees it. It is a single-packet DoS.
- **Alternative:** `http.MaxBytesReader(w, r.Body, 1<<20)` and map
  `*http.MaxBytesError` to 413. **Verified in this session:** the first attempt
  returned 400 because the test body was invalid before reaching the
  limit; the correct test uses a valid, large JSON body and checks for 413.

### 11. `encoding/json/v2` as an "optimization" without measuring
- **Why it fails:** in Go 1.27 `encoding/json` **already uses the v2 engine** by
  default, so "migrating to v2" does not change the engine: it changes the **contract**
  (it rejects invalid UTF-8 and duplicate names). And the new engine is not faster
  at everything: measured here, `Marshal` worsened ~46% (~2,067 → ~3,023 ns/op)
  while `Unmarshal` improved ~31% (~9,225 → ~6,398 ns/op).
- **How it was detected:** own benchmark with `GOEXPERIMENT=nojsonv2` to isolate
  the engine.
- **Alternative:** measure your payload. If responses dominate (marshal), do not
  assume an improvement; if inputs dominate (unmarshal), you probably win. And
  test contract compatibility with real clients before deploying.

### 12. `google/uuid` in projects with Go 1.27
- **Why it fails:** it does not "fail", but it is an unnecessary dependency:
  `github.com/google/uuid` is de facto frozen (last release 2024-01) and
  since Go 1.27 there is the **standard `uuid` package** (`NewV4`, `NewV7`,
  `Parse`). Also, the *UUID* entry in awesome-go points to `agext/uuid`, which
  is not what most people use: proof that lists are not normative.
- **Alternative:** `import "uuid"` (stdlib, 1.27+). **Verified:** `sqlc`
  can generate code that uses it — with the override `db_type: "uuid"` →
  `go_type: {import: "uuid", type: "UUID"}`, the generated code imports `uuid`
  from the stdlib and compiles without `google/uuid`.

### 13. `satori/go.uuid`
- **Why it fails:** last release **2018**; the project is abandoned and
  had known UUID v1 generation issues. It is a transitive dependency worth
  hunting down.
- **Alternative:** stdlib `uuid` (1.27+) or `gofrs/uuid/v5` (v5.5.1, 2026-08).

### 14. ORM for everything (`GORM`/`ent` in the domain core)
- **Why it fails:** the schema is the heart of the business and the ORM hides it.
  Problematic queries (N+1, `SELECT *`, missing index) are not visible in the
  code, and automatic migrations in production are a serious risk.
- **Alternative:** `sqlc` (v1.32.0) + `pgx` (v5.13.0): reviewable SQL,
  generated types, zero reflection at runtime. ORM only for simple administrative CRUD.

### 15. `SELECT *` and forgotten `rows.Err()`
- **Why it fails:** `SELECT *` couples your struct to the schema (a new column
  breaks the `Scan`), and not checking `rows.Err()` after the loop hides network
  errors mid-read: you return partial data as if it were complete.
- **Alternative:** explicit columns always; `pgx.CollectRows` (which already
  propagates the error) or a mandatory `if err := rows.Err(); err != nil`.

### 16. Comparing Postgres errors with strings
- **Why it fails:** `strings.Contains(err.Error(), "duplicate key")` depends on the
  server language and version. In production, with `lc_messages` different
  from your machine's, detection stops working silently.
- **Alternative:** `errors.As(err, &pgErr)` and `pgErr.Code` (`23505` uniqueness,
  `40001` serialization, `23503` FK).

### 17. `sync.Pool` "just in case"
- **Why it fails:** it adds complexity, keeps memory longer and, if
  you forget to reset the object, produces hard bugs. For small objects the
  GC is more efficient.
- **Alternative:** use it only if `pprof` (the `allocs` profile) proves that that
  allocation dominates, and with short-lived buffers (large `[]byte`s).

### 18. `time.Sleep` as synchronization in tests
- **Why it fails:** it is the #1 cause of flaky tests: in slow CI the
  sleep is short, locally it is long, and the test "sometimes" fails.
- **Alternative:** `testing/synctest` (deterministic fake clock) +
  `httptest.NewTestServer` (in-memory network). **Verified:** a 1 s timeout test
  runs in **0.00 s** real time and passes with `-race`.

### 19. `golangci-lint` with `latest` and configs inherited from v1
- **Why it fails:** the schema changed in v2 (`linters-settings` → `linters.settings`,
  `run.skip-*` removed, `version: "2"`). A v1 config in a v2 binary fails
  on startup in CI, and `latest` can break the build overnight.
- **Alternative:** pin the version (`v2.16.0`), use `golangci-lint config verify`
  and migrate with `golangci-lint migrate`.
- **Extra verified:** in v2.16, `sloglint` with `kv-only: true` **and**
  `attr-only: true` at the same time makes the linter fail ("Options.KeyValuePairsOnly
  and Options.AttributesOnly are incompatible"). You have to choose one.

### 20. Unbounded caches without expiration (`patrickmn/go-cache`)
- **Why it fails:** last release **2017**; and a map that grows without limit is
  a timed OOM. In Go, the GC does not save you from a cache that holds
  references.
- **Alternative:** map + `sync.RWMutex` with your own TTL and max size (30
  lines, testable) or `ristretto` v2.4.2 if you need an admission policy and
  a per-byte limit.

### 21. Rate limiting with a stalled library (`ulule/limiter` v3.11.2, 2023)
- **Why it fails:** it receives no maintenance and adds a backend (Redis) for something
  that is often solved in-process.
- **Alternative:** `golang.org/x/time/rate` (token bucket, extended stdlib) for
  per-instance limits; at the edge (ingress/mesh) for global limits.

### 22. Large interfaces "for mocking"
- **Why it fails:** a 14-method `UserRepository` forces every fake to
  implement 14 methods and every signature change to touch 5 files. It is the
  symptom of having defined the interface in the wrong package.
- **Alternative:** small interfaces defined by the consumer (1-3 methods).
  `containedctx` + PR review catch the rare cases.

### 23. Trusting an `awesome-*` list as a source of truth
- **Why it fails:** it was shown in this very session: outdated links
  (`sqlc` → `kyleconroy/sqlc`, `ent` → `facebook/ent`), projects with 7 years without a
  release listed alongside active ones, and entries that are not the majority
  option (`agext/uuid` in the *UUID* section).
- **Alternative:** use the list to **discover**, and verify health with
  `proxy.golang.org/<module>/@latest` (version + date) and with the official
  Go release notes. That is exactly the method with which this
  page was built.

## How to reuse this page in an audit

1. Generate the list of direct dependencies:
   ```bash
   go list -m -f '{{if not .Indirect}}{{.Path}} {{.Version}}{{end}}' all
   ```
2. For each one, query `https://proxy.golang.org/<path>/@latest` and compare
   dates. More than 3 years without a release = candidate for replacement or for "frozen with
   written justification".
3. Cross with the health table above: if it matches a known pitfall,
   apply the indicated alternative.
4. Note the result in the audit report (see `audit-checklist.md`).
