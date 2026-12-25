# Modern Go (1.24 → 1.27): what really changed and how to migrate

> Everything on this page was checked **by running code** with the
> `go1.27.5` toolchain and reading `api/go1.26.txt` / `api/go1.27.txt` from the SDK itself, plus
> the official release notes. Where something could not be run, it is said.

## 0. Ecosystem status as of December 2026

| Item | Verified value | How it was checked |
|---|---|---|
| Latest stable | `go1.27.5` (published 2026-12-04) | `curl https://go.dev/VERSION?m=text` |
| Supported branches | 1.27.x and 1.26.x (1.26.12 is the last patch of that branch) | `git ls-remote --tags` on `golang/go` + 2-release policy |
| Recommended module token | `go 1.27` in `go.mod` for new projects | consequence of `stdversion` vet + `go mod tidy` changing behavior by version |

**Version policy rule:** Go supports the last two minor releases.
A `go.mod` with `go 1.24` today means you do not receive toolchain security patches
when building. Check `go.mod` in every audit.

## 1. Go 1.26 — what actually arrived

### Language
- **`new(expr)`**: `new` accepts an expression and returns `*T`.
  Verified by compiling `p := new(len("hello"))` → prints `5`.
  ```go
  type Person struct {
      Name string `json:"name"`
      Age  *int   `json:"age,omitempty"` // nil if unknown
  }
  // bad (Go <= 1.25): two lines and a temporary variable
  //   age := yearsSince(born); p := Person{Age: &age}
  // good (Go 1.26+):
  p := Person{Age: new(yearsSince(born))}
  ```
  **When NOT to use it:** if the expression has side effects or is long,
  a named variable communicates the intent better. `new(f())` hides that
  something is being called.

- **Self-referential generic types**: the restriction that a generic
  type could not refer to itself in its parameter list was lifted.
  ```go
  // Requires Go 1.26+
  type Adder[A Adder[A]] interface{ Add(A) A }
  func algo[A Adder[A]](x, y A) A { return x.Add(y) }
  ```
  It is a library technique (F-bounded polymorphism). In business code
  it is usually a sign that you are over-abstracting.

### Runtime
- **Green Tea GC enabled by default.** Confirmed by reading
  `src/internal/buildcfg/exp.go` from the `go1.26.0` tag: `GreenTeaGC: true` in the
  baseline. It could be disabled with `GOEXPERIMENT=nogreenteagc` (opt-out
  planned to disappear).
  What it means for you: no action; it does explain memory profile changes
  when upgrading from 1.25 to 1.26. **Re-measure your GC benchmarks.**
- **`goroutineleak` as an experiment** (`GOEXPERIMENT=goroutineleakprofile`).

### Tools
- **Rewritten `go fix`**: it is now home to the *modernizers*, built
  on the `go vet` analysis framework, plus a source inliner
  that applies `//go:fix inline` directives.

### Library
- `crypto/hpke` (RFC 9180, with post-quantum ML-KEM support).
- `testing/cryptotest.SetGlobalRandom(t, seed)` for deterministic tests.
- `log/slog.NewMultiHandler`, `errors.AsType[T]`, `reflect` iterators.
- `crypto/ecdsa` stops exposing `D`, `X`, `Y` fields (deprecated).

## 2. Go 1.27 — what actually arrived

### Language (verified by compiling)
- **Generic methods.** A method can declare its own type parameters.
  The spec marks it `[Go 1.27]` and it compiles:
  ```go
  // Requires Go 1.27+
  type Box struct{ v []int }

  func (b Box) Map[T any](f func(int) T) []T {
      out := make([]T, len(b.v))
      for i, x := range b.v { out[i] = f(x) }
      return out
  }
  ```
  **Limits:** **interface** methods cannot declare type parameters,
  and a generic method **cannot implement** an interface method.
  This has a design consequence: if your abstraction needs polymorphism
  on the method, keep using package-level generic functions.
- Struct literal keys can be any valid selector
  (`Outer{Inner.Field: 1}`), not just the top-level field name.
- Generalized type inference in generic function assignment.

### Runtime
- **Allocation with routines specialized by size** (`SizeSpecializedMalloc`,
  active in the 1.27 baseline): up to 30% lower cost for allocations < 80 B,
  ~1% overall, +60 KB of binary. It is disabled with
  `GOEXPERIMENT=nosizespecializedmalloc` (planned to disappear in 1.28).
- **`goroutineleak` profile GA.** Checked: `pprof.Profiles()` without any flag
  lists `allocs, block, goroutine, goroutineleak, heap, mutex, threadcreate`.
  Also at `/debug/pprof/goroutineleak`.
- `asynctimerchan` **removed**: `time` channels are always synchronous.

### Tools
- `go doc package@version` (verified: `go doc golang.org/x/sync/errgroup@latest`).
- `go doc -ex` to list runnable examples.
- `go test` runs the vet `stdversion` check by default: it warns you if you use
  a symbol newer than the `go` in your `go.mod`.
- `go mod tidy` **consolidates duplicate `require` blocks** for modules with
  `go 1.27+`: at most one direct block and one indirect block.
- New modernizers (`atomictypes`, `embedlit`, `slicesbackward`,
  `unsafefuncs`); `waitgroup` renamed to `waitgroupgo`; `fmtappendf` removed.

### Library (confirmed in `api/go1.27.txt`)
- `encoding/json/v2` + `encoding/json/jsontext`, **and `encoding/json` now
  uses the v2 engine**. Verified: importing `encoding/json/v2` compiles without
  flags; with `GOEXPERIMENT=nojsonv2` it **stops compiling**
  (`build constraints exclude all Go files`), which confirms that the presence
  of the package is tied to the experiment, active by default.
- `crypto/mldsa` (FIPS 204) + ML-DSA support in `crypto/tls` and `crypto/x509`.
- **Standard `uuid` package** (`uuid.NewV4`, `NewV7`, `Parse`, `MustParse`).
  Also verified that `sqlc` can target it (see
  `postgres-pgx-sqlc.md`).
- `net/http/httptest.NewTestServer(t, handler)`: in-memory network server,
  compatible with `testing/synctest`. Verified with a real test.
- `testing/synctest.Sleep`, `net/http.Server.MaxHeaderValueCount` (default 500),
  `strings.CutLast` / `bytes.CutLast`, `url.URL.Clone`, `math/rand/v2.Rand.N`,
  `hash/maphash.ComparableHasher`, `log/slog.DiscardHandler`.

## 3. Stable vs experimental — the table that avoids production disasters

| Feature | Status Dec 2026 | How to enable | Production? |
|---|---|---|---|
| Generic methods | Stable (1.27) | nothing | Yes |
| `new(expr)` | Stable (1.26) | nothing | Yes |
| Green Tea GC | Stable, default (1.26) | nothing | Yes |
| `encoding/json/v2` | Stable, default (1.27) | nothing | Yes, with a compatibility test |
| `goroutineleak` pprof | Stable (1.27) | nothing | Yes |
| `uuid`, `crypto/mldsa`, `crypto/hpke` | Stable (1.27/1.26) | nothing | Yes |
| `httptest.NewTestServer` | Stable (1.27) | nothing | Yes (tests) |
| `simd/archsimd` | **Experimental** | `GOEXPERIMENT=simd` | No |
| `runtime/secret` | **Experimental** | `GOEXPERIMENT=runtimesecret` | No |
| `SizeSpecializedMalloc` | Default, opt-out | `GOEXPERIMENT=nosizespecializedmalloc` | Yes (default) |

Check of what is experimental, done in the SDK:
```
$ go doc simd/archsimd
doc: package simd/archsimd: build constraints exclude all Go files
$ go doc runtime/secret
doc: package runtime/secret: build constraints exclude all Go files
```

**Rule for agents:** never add `GOEXPERIMENT` to the `Dockerfile` or CI
without an explicit note that it is experimental, with a review date and exit
plan. A forgotten `GOEXPERIMENT` is invisible debt: it changes the behavior
of the binary and does not appear in `go.mod`.

## 4. Safe migration: recommended order

```bash
# 1. Baseline before touching anything
go test ./... -race -count=1 && go vet ./... && govulncheck ./...

# 2. Raise the toolchain, not the language
go get go@1.27.5 toolchain@go1.27.5

# 3. See the diff the modernizers propose, without applying it
go fix -diff ./...

# 4. Apply and review as if it were someone else's code
go fix ./... && git diff

# 5. Raise the `go` in go.mod (activates stdversion and the new go mod tidy)
go mod tidy && go test ./... -race
```

`go fix` touches real code: run it on a branch, not on `main`, and review the
diff. The modernizers rewrite `sort.Slice` → `slices.Sort`,
`wg.Add(1)/go/wg.Done()` → `wg.Go`, `interface{}` → `any`, etc.

## 5. "Modern code" anti-patterns

- **Using a new feature because it exists.** Generic methods on a type that
  is used in only one way: noise. `new(expr)` with an expensive call:
  obscures the cost.
- **Confusing `go 1.27` with "I can deploy on Go 1.27".** The `go` in
  `go.mod` is the language minimum; the toolchain that compiles may be another.
  Pin both in CI.
- **Enabling `GOEXPERIMENT` to "stay ahead".** It is R&D, not engineering.
- **Migrating to `json/v2` without testing your API contract.** v2 rejects invalid
  UTF-8 and duplicate names: two real clients break with that.
