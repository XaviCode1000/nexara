# Modern testing and observability

## 1. The default shape: table + `t.Parallel` + `t.Cleanup`

```go
func TestGetItem(t *testing.T) {
    t.Parallel()

    tests := []struct {
        name       string
        id         string
        wantStatus int
        wantBody   string
    }{
        {name: "exists", id: "1", wantStatus: http.StatusOK, wantBody: "keyboard"},
        {name: "does not exist", id: "999", wantStatus: http.StatusNotFound},
    }

    for _, tc := range tests {
        t.Run(tc.name, func(t *testing.T) {
            t.Parallel()          // subtests run in parallel
            // ... setup with t.Cleanup(func(){ ... }) instead of defer
        })
    }
}
```

- `t.Cleanup` instead of `defer`: it runs even if the test fails with `t.Fatal`
  inside a helper, and it can be registered from a setup function.
- `t.Helper()` in any test function that receives `t`: it makes the error
  line point to the test, not to the helper.
- `t.Context()` (Go 1.24+) gives a context that is canceled when the test ends:
  it avoids goroutines that outlive the test.

**Anti-pattern:** a 2,000-line `_test.go` file with `TestEverything`.
Tests are production code: they are reviewed, refactored and read.

## 2. `testing/synctest`: deterministic concurrency tests (Go 1.25+)

The clock inside a *bubble* is fake and **only advances when all
goroutines are durably blocked**. Consequence: a test that
"takes 5 seconds" runs in microseconds, and there is no flakiness.

```go
func TestRequestTimeout(t *testing.T) {
    synctest.Test(t, func(t *testing.T) {
        slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            select {
            case <-time.After(5 * time.Second):  // fake time
                w.WriteHeader(http.StatusOK)
            case <-r.Context().Done():
            }
        })

        srv := httptest.NewTestServer(t, slow)   // Go 1.27: in-memory network
        client := srv.Client()
        client.Timeout = time.Second             // deadline < 5s

        if _, err := client.Get(srv.URL + "/slow"); err == nil {
            t.Fatal("expected timeout")
        }
    })
}
```

**Verified:** this test runs in `0.00s` real time (compared to 1s of real clock),
and passes with `-race`. It is the `templates/http-server_test.go` template.

Bubble rules:
- do not leave the bubble (no external services, no shared files, no
  other process goroutines);
- use an in-memory network (`httptest.NewTestServer`, Go 1.27) instead of ports;
- if you need explicit `synctest.Wait()`, you have it; `synctest.Sleep` combines
  `time.Sleep` + `Wait`.

**When NOT to use synctest:** integration tests against real Postgres/Redis.
There it is a container and real timeouts (see `project-recipes.md`).

## 3. `httptest`: the right order according to what you test

| Want to test | Use | Why |
|---|---|---|
| Handler logic | `httptest.NewRecorder()` + `handler.ServeHTTP` | no network, no ports, fast |
| Middleware + routes + client | `httptest.NewTestServer(t, mux)` (1.27) | in-memory network, `srv.Client()` already wired |
| Timeouts, retries, concurrency | `NewTestServer` + `synctest` | fake clock |
| TLS, HTTP/2 | `httptest.NewTLSServer` / `EnableHTTP2` | configured for you |
| Goroutine leaks | `NewTestServer` + `goleak` in `TestMain` | detects on finish |

`httptest.NewServer` (the classic one) opens a real TCP port: it is still valid,
but `NewTestServer` avoids port collisions and works inside `synctest`.

## 4. Native fuzzing: 20 lines that find real bugs

```go
func FuzzParseHeader(f *testing.F) {
    f.Add("Content-Type: application/json")
    f.Add("")
    f.Fuzz(func(t *testing.T, raw string) {
        h, err := ParseHeader(raw)
        if err != nil {
            return          // invalid input: legitimate
        }
        // invariant: what is accepted must be re-serializable without losing data
        if got := h.String(); got == "" && raw != "" {
            t.Fatalf("header accepted but serialized to empty: %q", raw)
        }
    })
}
```

```bash
go test -fuzz=FuzzParseHeader -fuzztime=60s     # searches
# failures are saved in testdata/fuzz/... and always run afterwards
```

What matters is not coverage, it is the **invariant**: what must hold for
every accepted input. A fuzzer without an invariant only measures how the
code breaks, not whether the contract breaks.

## 5. Integration tests with build tags

```go
//go:build integration

package postgres_test
```

```bash
go test ./... -tags=integration -race -timeout=10m   # target `make integration`
```

Why the tag and not `testing.Short()`: with the tag, integration tests are not
even compiled in the fast cycle; with `-short` they are compiled and you have to
remember to skip them. The tag is also visible in the PR review.

Real dependencies: `testcontainers-go` v0.45.0 (2026-11) for ephemeral
Postgres/Redis, or `dockertest` v3.12.0. Rule: **one container per test package**,
`t.Cleanup` to terminate it, and `TestMain` if startup is expensive.

## 6. Mocks: the hierarchy of preference

1. **Hand-written fake** (10-30 lines): in-memory map, no dependencies.
   It is the best mock because it does not lie: if the interface changes, the fake does not compile.
2. **`go.uber.org/mock` v0.6.0** (the maintained fork of `golang/mock`, last
   release of the original: 2021-06). Useful for existing wide interfaces.
3. **`go-sqlmock` v1.5.2**: to verify exact SQL and driver errors.
   **Beware:** it couples the test to the query text; an SQL refactor breaks
   tests whose behavior did not change. Prefer integration with real Postgres.
4. `testify` v1.12.1 for assertions (`require` for what must stop the test,
   `assert` for what must not). `testifylint` warns about incorrect uses.

## 7. Observability: `log/slog` well used

```go
// The logger is built ONCE in main and injected.
log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
    Level: slog.LevelInfo,
}))

// Per-request enrichment: a derived logger, not a global variable.
log = log.With("request_id", reqID, "route", r.Pattern)

// Logging with context: respects cancellation and enables correlation.
log.InfoContext(ctx, "order created", "order_id", id, "items", len(items))
```

Rules:
- **JSON in production**, text locally (`LOG_FORMAT=json|text` like in the starter).
- **`*Context` always** when there is a ctx: it lets a slog handler add
  traces or discard logs from canceled requests.
- **Never** stdlib `log.Println` mixed with slog: two formats, two destinations.
- **Do not log the error twice** (once in each layer). Log at the boundary, where
  you have all the information; internal layers only wrap.
- **Stable keys in snake_case** (`request_id`, `order_id`, `duration_ms`).
  `sloglint` with `key-naming-case: snake` verifies it (configured in this skill).

### Metrics and traces
- Prometheus: `prometheus/client_golang` v1.25.0. Name metrics with
  `_total` for counters and `_seconds` for histograms; use low-cardinality
  labels (never a user ID as a label).
- OpenTelemetry: if you need distributed traces, OTel is the standard; its
  integration with `slog` lets the `trace_id` appear in logs.
- **`net/http/pprof`**: mount `/debug/pprof/*` on an **internal listener**
  (another port, another network), never on the public port. The endpoint
  `/debug/pprof/goroutineleak` is new in 1.27 and exposes process internals.

```go
// RIGHT: metrics/pprof on an internal mux that is not published
internalMux := http.NewServeMux()
internalMux.Handle("/debug/pprof/", http.DefaultServeMux)
go func() { _ = http.ListenAndServe("127.0.0.1:6060", internalMux) }()
```

## 8. Coverage: use it as a lighthouse, not as a goal

- `make cover` produces `coverage.html`. Look at **what** is not covered, not the number.
- 100% coverage with empty asserts is worse than 60% with invariants.
- Minimum coverage in CI: reasonable as a ratchet (do not go below the current one), not
  as an absolute gate.

## 9. Testing checklist

- [ ] Table tests with `t.Parallel()` and descriptive names.
- [ ] `t.Cleanup` in all setup; no `defer` in helpers that receive `t`.
- [ ] Handlers tested with `NewRecorder`; full flows with `NewTestServer`.
- [ ] Concurrent code: `-race` in CI + `synctest` or `goleak`.
- [ ] At least one fuzzer with an invariant in every custom parser/decoder.
- [ ] Integration with the `integration` tag and an ephemeral container.
- [ ] Errors tested explicitly (`errors.Is`/`As`), not only the happy path.
- [ ] Structured logs with stable keys and no sensitive data.
