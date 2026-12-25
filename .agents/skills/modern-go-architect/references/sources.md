# Sources consulted and traceability

Construction session: **2026-12-24**. Everything marked as *primary* was
consulted directly; what is *secondary* served to discover or contrast.

## Tools used (and actual result)

| Tool | Version / status | What it was used for |
|---|---|---|
| Go toolchain | **go1.27.5 linux/amd64** (installed in `/tmp/tc`, not persistent) | compile, `go doc`, `go vet`, `go test`, `go fix`, `go tool fix help`, read `api/*.txt` and `internal/buildcfg/exp.go` |
| Sandbox's previous Go toolchain | go1.24.4 | detected and **discarded** for being older than 1.26/1.27 |
| `golangci-lint` | **v2.16.0** (built with go1.27.4) | `config verify`, `run`, `fmt`, `migrate` |
| `govulncheck` | **v1.11.0**, DB updated 2026-12-16 | reachability analysis |
| `sqlc` | **v1.32.0** | `generate` on `schema.sql` + `queries.sql`, and compiling the generated code |
| `protoc` | **34.0** | real generation of `.pb.go` and `.connect.go` |
| `protoc-gen-go` / `protoc-gen-connect-go` | v1.36.12 / v1.21.1 | generation plugins |
| `obscura` | **v0.2.9** (`obscura-x86_64-linux`) | reading go.dev release notes as markdown |
| `ctx7` (`npx -y ctx7`) | **0.5.13**, with `npm warn EBADENGINE` (Node 20.20.2 < 22.13) | startup check only; **not used as a source for any datum** |
| `curl` | — | `go.dev/VERSION?m=text`, `proxy.golang.org`, `api.github.com`, raw.githubusercontent |
| `podman` / `docker` / `buildah` / `hadolint` | **not available** | the `Dockerfile` was not built (see limitations) |

## Primary sources

| Source | Version / date | Tool | What was extracted |
|---|---|---|---|
| `https://go.dev/VERSION?m=text` | 2026-12-04 | curl | `go1.27.5` is the latest stable |
| `https://go.dev/doc/go1.26` | release notes 1.26 | obscura | `new(expr)`, self-referential generic types, Green Tea by default, `go fix` with modernizers, `crypto/hpke`, `testing/cryptotest`, experimental `simd/archsimd` and `runtime/secret`, `goroutineleak` as an experiment |
| `https://go.dev/doc/go1.27` | release notes 1.27 | obscura | generic methods, `go doc pkg@version`, `go mod tidy` with consolidated blocks, `SizeSpecializedMalloc`, `goroutineleak` GA, `encoding/json/v2`, `uuid`, `crypto/mldsa`, `httptest.NewTestServer`, `MaxHeaderValueCount`, `synctest.Sleep`, `strings.CutLast`, `slog.DiscardHandler` |
| `GOROOT/api/go1.26.txt` and `api/go1.27.txt` | go1.27.5 | direct read (SDK) | **exact list** of new symbols per package; basis for all cited signatures |
| `GOROOT/src/internal/buildcfg/exp.go` + `src/internal/goexperiment/flags.go` | go1.27.5 and `go1.26.0` tag | direct read + raw.githubusercontent | experiment baseline: 1.26 `GreenTeaGC: true`; 1.27 `+JSONv2`, `+SizeSpecializedMalloc` |
| `GOROOT/doc/go_spec.html` | go1.27.5 | direct read | `[Go 1.27]` on generic methods and on `TypeParameters` |
| `https://raw.githubusercontent.com/golang/go/go1.26.0/src/internal/buildcfg/exp.go` | go1.26.0 tag | curl | cross-confirmation of Green Tea's default in 1.26 |
| `git ls-remote --tags https://github.com/golang/go` | 2026-12-24 | git | existing branches: go1.26.11, go1.26.12, go1.27.0…go1.27.5 |
| `go doc` on the real toolchain | go1.27.5 | go doc | verified signatures: `os.Root`, `sync.WaitGroup.Go`, `testing.B.Loop`, `slog.DiscardHandler`, `runtime.GOMAXPROCS`, `httptest.NewTestServer`, `json/v2`, `jsontext`, `hpke`, `mldsa`, `uuid.NewV7`, `cryptotest`, `synctest` |
| `go tool fix help` / `go help fix` / `go tool vet help` | go1.27.5 | run | real list of modernizers (`atomictypes`, `embedlit`, `slicesbackward`, `unsafefuncs`, `waitgroupgo`, `newexpr`…) and vet analyzers |
| `https://proxy.golang.org/<module>/@latest` | consulted 2026-12-24 | curl | version + publication date of ~50 ecosystem modules (health table in `ecosystem-and-pitfalls.md`) |
| `https://api.github.com/repos/<owner>/<repo>` | 2026-12-24 (9 repos, then rate limit 403) | curl | `archived` and `pushed_at` status of mux, httprouter, gin, echo, fiber, chi, negroni, alice |

## Secondary / discovery sources

| Source | Date | Tool | Use |
|---|---|---|---|
| `https://github.com/avelino/awesome-go` (README, 4,237 lines / 3,249 entries) | 2026-12-24 | curl (raw) | **discovery and contrast**, not absolute truth. Entries actually consulted and cited: *Routers* (`chi`, `httprouter`, `mux`), *Web Frameworks* (`Echo`, `Fiber`, `Gin`), *ORM* (`GORM`, `SQLBoiler`, `bun`, `ent`), *SQL Query Builders* (`Squirrel`, `sqlc`), *Error Handling* (`go-multierror`), *Logging* (`logrus`, `zap`, `zerolog`), *Mock* (`gomock`, `mockery`, `go-sqlmock`), *Testing Frameworks* (`Testify`, `testcontainers-go`), *Configuration* (`viper`, `koanf`, `godotenv`, `envconfig`), *Caches* (`ristretto`, `go-cache`), *UUID* (`agext/uuid`), *Database Schema Migration* (`goose`, `migrate`, `atlas`), *Code Analysis* (`golangci-lint`), *Standard CLI* (`cobra`, `urfave/cli`), *Libraries for creating HTTP middleware* (`negroni`), *Actual middleware* (`Tollbooth`) |
| `https://github.com/h4ckf0r0day/obscura` (releases) | v0.2.9 | api.github.com | download of the headless browser used for the release notes |

### Curation findings about `awesome-go` (documented as a warning)

- `sqlc` appears linked to `github.com/kyleconroy/sqlc`; the live repository is
  `github.com/sqlc-dev/sqlc` (the tool installed and used here was v1.32.0).
- `ent` appears linked to `github.com/facebook/ent`; the current one is `github.com/ent/ent`.
- The *UUID* section lists `agext/uuid`, not the majority option; and since Go 1.27
  the standard `uuid` package exists.
- The *Error Handling* section still lists `go-multierror` without pointing out that
  `errors.Join` (Go 1.20+) covers the case.
- `alice` and `httprouter` appear without an inactivity mark despite having no
  releases since 2019.

## Verifications run (not only documented)

| Claim | How it was verified |
|---|---|
| Generic methods compile in 1.27 | program with `func (b Box) Map[T any]...` compiled with go1.27.5 |
| `new(expr)` works | `new(len("hello"))` run, prints `5` |
| `encoding/json/v2` importable by default | `go run` of a program importing `encoding/json/v2` without flags |
| `json/v2` disappears with the experiment off | `GOEXPERIMENT=nojsonv2 go vet` → `build constraints exclude all Go files` |
| `simd/archsimd` and `runtime/secret` are experimental | `go doc` → same build constraints error |
| `goroutineleak` is GA | `pprof.Profiles()` lists it without any flag |
| `httptest.NewTestServer` + `synctest` | real test that runs in 0.00 s with `-race` |
| `os.Root` blocks path traversal | program trying `../secret.txt` and `/etc/passwd` → `path escapes from parent` |
| `MaxBytesReader` → 413 | test verifying `*http.MaxBytesError` → `StatusRequestEntityTooLarge` |
| `GOMAXPROCS` cgroup-aware | `go doc runtime.GOMAXPROCS` (*Default* and *Updates* section) |
| `sqlc` generates stdlib `uuid` | `sqlc generate` + `go build` with override `import: "uuid"` |
| `sqlc` propagates comments to code | inspection of generated `internal/db/querier.go` |
| Connect compiles with real generated code | `protoc` + `go build`/`go vet` of the template |
| gRPC + health + reflection compile | `go build`/`go vet` of the template |
| `chi/middleware.RealIP` deprecated | `golangci-lint` → `SA1019` with reference to GHSA |
| `sloglint` kv-only/attr-only incompatible | `golangci-lint` aborted with an explicit message |
| Templates clean | `gofmt -l`, `go vet`, `golangci-lint run` → 0 issues; `govulncheck` → no vulnerabilities |
| `json` v1 vs v2 (engine) | own benchmark, 5 runs, with and without `GOEXPERIMENT=nojsonv2` |
| `govulncheck` distinguishes 3 reachability levels | real output on a module with chi+pgx+cobra+grpc: "affected by 0 / 2 in packages you import / 2 in modules you require" |
| The 5 template packages are clean | `gofmt -l`, `go build`, `go vet`, `golangci-lint` → **0 issues** in api, chi, pgx, cli, grpc and connect |
| `sqlc generate` reproducible with the final files | deleting `internal/` + regeneration + `go build` OK |
| `make` targets operational | `fmt-check`, `test`, `race`, `cover`, `build` (static binary), `fix-check`, `vuln` run |
| Static binary | `file bin/app` → `statically linked, stripped` |

## Declared limitations (not verified by running)

1. **distroless `Dockerfile`:** not built (no podman/docker/buildah in the
   environment). Reviewed against distroless documentation; the prerequisite
   (static binary) was validated.
2. **`compose.yaml` and the Kubernetes manifests** cited in
   `deployment-containers.md`: documented fragments, not applied in a
   cluster.
3. **Real Postgres:** `sqlc` was run and the generated code compiles, but no
   queries were run against a live database (`sqlc vet` was not
   validated against a DSN either). Claims about `pgx` come from its
   documentation and from compiling the template, not from a real server.
4. **`testcontainers-go`, `goose`, `atlas`:** versions and dates verified in
   the proxy; not run.
5. **Specific CVEs:** none specific is claimed; the tool for that
   is `govulncheck` against the day's DB. The GHSA references for `chi.RealIP`
   come from the `staticcheck` message in v5.5.0.
6. **Benchmarks:** measured on a 2 vCPU VM; they serve to compare with each other in
   that environment, not as absolute figures for your hardware.
7. **`ctx7`:** started with an engine warning; not used for any datum of this
   skill.
8. **`make build` at the root of the verification module:** fails with "no Go files"
   because there the templates live in subpackages; it was validated inside a
   `main` package, which is its real use.
9. **`govulncheck` on the chi+pgx+cobra+grpc module:** reports 2
   vulnerabilities in imported packages and 2 in required modules that the code
   does not call. Their IDs are intentionally not listed here: the DB changes daily
   and your `govulncheck` output for the day is the correct source.
