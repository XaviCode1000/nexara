# Auditing an existing Go repository without breaking production

> Goal: go from "I don't know what's in here" to an actionable report, ordered by
> risk, without touching behavior in the first step.

## Phase 0 — Reconnaissance (read-only, 15 min)

```bash
# What language and toolchain version does it require?
head -20 go.mod
go version

# What direct dependencies, and how many in total?
go list -m -f '{{if not .Indirect}}{{.Path}} {{.Version}}{{end}}' all | sort
go mod graph | wc -l

# How much code, and where is the bulk?
find . -name '*.go' -not -name '*_test.go' | xargs wc -l | tail -1
find . -name '*.go' | sed 's|/[^/]*$||' | sort | uniq -c | sort -rn | head -15

# Are there obvious danger signs?
grep -rn "http.DefaultClient\|InsecureSkipVerify\|SELECT \*\|fmt.Sprintf(\"SELECT" --include='*.go' . | head -20
grep -rn "time.Sleep" --include='*_test.go' . | wc -l
grep -rn "os.Exit" --include='*.go' . | grep -v "cmd/" | head
grep -rln "context.Background()" --include='*.go' . | head
```

Expected output of this phase: Go version, number of direct dependencies,
largest packages, and a list of "suspects" to confirm or discard
in phase 1.

## Phase 1 — Baseline: what is broken **today**

Run everything before changing a line. Save the output; it is your "before".

```bash
go build ./... 2>&1 | tee /tmp/audit-build.txt
go vet ./... 2>&1 | tee /tmp/audit-vet.txt
go test ./... -count=1 2>&1 | tee /tmp/audit-test.txt
go test ./... -race -count=1 2>&1 | tee /tmp/audit-race.txt    # the one that fails most often
govulncheck ./... 2>&1 | tee /tmp/audit-vuln.txt
golangci-lint run ./... 2>&1 | tee /tmp/audit-lint.txt
```

Quick interpretation:

| Symptom | Meaning | Priority |
|---|---|---|
| `go build` fails | the repo does not compile with the current toolchain | blocking |
| `go vet` with `lostcancel` | `cancel()` not called: resource leak | high |
| `go vet` with `waitgroup` | `wg.Add` misplaced | high |
| `-race` with races | real, reproducible bug | critical |
| `govulncheck`: *affected by* > 0 | CVE **called** from your code | critical |
| `govulncheck`: only *in packages/modules* | vulnerable dependency not invoked | medium (plan) |
| `staticcheck` SA1019 | use of deprecated API (e.g. `chi.RealIP`) | medium |
| `errcheck` en masse | silenced errors | medium |
| no tests in `internal/` | change without a safety net | **high before touching anything** |

If there are no tests, the first deliverable of the audit **is not a refactor**: it is
a minimal safety net (characterization tests of the 3-5 main flows) that allows
refactoring without fear.

## Phase 2 — Order of changes by risk (lowest to highest)

### Level 0 — No behavior change, zero risk
1. `gofmt`/`gofmt -l -w .` and `goimports`.
2. Add `.golangci.yml` with this skill's config and **do not fix anything
   yet**: only measure the real noise.
3. Add a `Makefile` with `check`/`ci` (see template) and run it locally.
4. Add `govulncheck` to CI.
5. Document the phase 1 findings in a `.md`.

### Level 1 — Mechanical changes, verifiable by the compiler
6. `go fix ./...` on a branch, reviewing the diff (modernizers).
7. Replace deprecated APIs with their equivalent (`staticcheck` SA1019).
8. Remove dead dependencies: `go mod tidy` and verify with
   `go list -m all` that they do not reappear.
9. `-trimpath`/`-buildvcs` in the build.

### Level 2 — Localized changes with a test
10. Timeouts on `http.Client` and `http.Server` (those missing).
11. `http.MaxBytesReader` on endpoints that read a body.
12. Context: propagate `ctx` instead of an internal `context.Background()`.
13. Errors: `%v` → `%w` where the chain was lost; sentinels where strings
    are compared.
14. Logging: move to `log/slog` only if those files have to be touched anyway.

### Level 3 — Structural changes (need a team)
15. Introduce consumer interfaces and fakes instead of generated mocks.
16. Move packages to `cmd/` + `internal/` (coordinate imports).
17. Switch from ORM to `sqlc`/pgx (module by module, not all at once).
18. Raise the `go` in `go.mod` and enable the new behavior
    (`GOMAXPROCS` cgroup-aware, `stdversion`, consolidated `go mod tidy`).

**Golden rule:** each level is an independent PR. A PR that mixes "fix
timeouts" with "restructure packages" can be neither reviewed nor reverted.

## Phase 3 — Go-specific risks (inspection checklist)

Search and confirm/discard one by one. Each line is a concrete grep.

### Concurrency
- [ ] `go func()` without `ctx` or a clear exit condition.
      `grep -rn "go func" --include='*.go' .`
- [ ] `sync.WaitGroup` with `Add` inside the goroutine (race with `Wait`).
- [ ] Channels closed by the receiver.
- [ ] `select` without `<-ctx.Done()` in background loops.
- [ ] `context.WithTimeout` inside a loop without `cancel()` (`fatcontext`).
- [ ] Unbounded parallelism in network/DB calls (`errgroup.SetLimit`).

### Errors and resources
- [ ] `defer resp.Body.Close()` after every `http.Client` (and before reading errors).
- [ ] `rows.Close()` and `rows.Err()` on every manual query.
- [ ] `defer cancel()` after every `WithContext`/`WithTimeout`.
- [ ] `os.Open`/`os.Create` with `defer Close()`.

### Security
- [ ] `http.DefaultClient` in production → missing timeouts.
- [ ] `InsecureSkipVerify: true` → MITM.
- [ ] paths built with `filepath.Join(dir, input)` → path traversal
      (use `os.Root`).
- [ ] concatenated SQL → injection.
- [ ] `text/template` rendering HTML → XSS.
- [ ] CORS with `Access-Control-Allow-Origin: *` + credentials.
- [ ] `/debug/pprof` exposed on the public port.
- [ ] secrets in the repo, in logs or in printed environment variables.

### Configuration and startup
- [ ] Config read with `init()` or a mutable global variable.
- [ ] Missing config validation (starts with empty values).
- [ ] `os.Exit` outside `main` (makes `defer`s impossible).
- [ ] No graceful shutdown (`Shutdown`/`GracefulStop`).
- [ ] No health/readiness endpoints, or liveness that queries the DB.

### Dependencies
- [ ] Any of the "pitfalls" from `ecosystem-and-pitfalls.md`
      (`pkg/errors`, `golang/mock`, `satori/go.uuid`, `patrickmn/go-cache`,
      `gorilla/mux`, `httprouter`, `automaxprocs` with `go >= 1.25`).
- [ ] Dependencies with no release in > 3 years.
- [ ] `go.sum` outdated or missing.

## Phase 4 — Audit report (template)

```markdown
# Go Audit — <repo> — <date>

## Environment
- Repo Go: <go.mod> · Toolchain used: <go version>
- Direct dependencies: N · Total modules: M

## Baseline
- build: OK/FAIL (details)
- vet: N warnings (top 3)
- tests: N packages, X % coverage, -race OK/FAIL
- govulncheck: N reachable vulnerabilities (IDs)
- golangci-lint: N issues (by linter)

## Risks by severity
| # | Risk | Evidence | Impact | Action | Level |
|---|------|----------|--------|--------|-------|
| 1 | No ReadHeaderTimeout | main.go:42 | Slowloris DoS | add timeout | 2 |
| 2 | pkg/errors | go.mod | no maintenance | migrate to %w | 1 |

## Ecosystem pitfalls detected
- (from ecosystem-and-pitfalls.md) ...

## Phased proposal
- PR 1 (level 0): ...
- PR 2 (level 1): ...

## What was NOT touched and why
- (explicit justification, with assumed risks)
```

The "what was NOT touched" section is what distinguishes an honest report from a
wish list.

## Phase 5 — Post-change verification

```bash
go build ./... && go vet ./... && go test ./... -race && govulncheck ./... && golangci-lint run
```

And compare with the baseline: if the number of issues went up, the change introduced
regressions. If it went down but behavior changed, it is not an improvement: it is a
functional change in disguise.
