# Performance and profiling: measure before touching

> The numbers on this page were measured in this environment (Linux x86-64,
> **2 vCPU**, Go 1.27.5). On your machine they will change: the lesson is not the number,
> it is the method.

## 1. The right order (and the only defensible one)

1. **Define the goal in business units**: p99 < 200 ms, 3,000 rps,
   40 MB of RSS per pod. "Make it go fast" is not a goal.
2. **Measure the baseline** with a reproducible benchmark or real load.
3. **Profile** (`pprof`) to know *where* the time goes.
4. **Change one thing**.
5. **Measure again** and compare. If it does not improve, revert.

Any performance PR without steps 2 and 5 is a disguised hypothesis.

## 2. Benchmarks that do not lie

```go
func BenchmarkParse(b *testing.B) {
    b.ReportAllocs()          // without this, you do not see allocations
    for b.Loop() {            // Go 1.24+: replaces for i := 0; i < b.N; i++
        _ = Parse(input)      // b.Loop keeps the compiler from optimizing the call away
    }
}
```

- `b.Loop()` (verified with `go doc testing.B.Loop`) keeps the loop variable
  alive and avoids the classic "the compiler eliminated my benchmark".
- `-count=5` and compare medians. A `-count=1` on a shared VM is not data.
- `-benchmem` always. `ns/op` without `B/op` and `allocs/op` hides the real problem.
- `benchstat` to compare two runs instead of eyeballing numbers.

```bash
go test -run '^$' -bench . -benchmem -count=10 ./... > old.txt
# ...change...
go test -run '^$' -bench . -benchmem -count=10 ./... > new.txt
benchstat old.txt new.txt
```

## 3. Measured case: `encoding/json` v1 vs v2 in Go 1.27

Payload: order struct with 8 lines (~350 B of JSON). `encoding/json`
API (v1) in both cases, varying **only the engine** with `GOEXPERIMENT=nojsonv2`.

| Operation | Old engine (nojsonv2) | v2 engine (default) | Difference |
|---|---|---|---|
| `Marshal` | ~2,067 ns/op · 432 B · 2 allocs | ~3,023 ns/op · 512 B · 3 allocs | **~46% slower** |
| `Unmarshal` | ~9,225 ns/op · 975 B · 25 allocs | ~6,398 ns/op · 650 B · 15 allocs | **~31% faster** |

Median of 5 runs per configuration.

**Honest conclusions:**
- The release note says "marshal at parity, unmarshal significantly faster".
  In **this** payload and **this** machine, marshal clearly worsens. It is not
  a contradiction: it is proof that you have to measure your case.
- v2 wins mostly on `Unmarshal` (fewer allocs), which is what a
  server receiving JSON does.
- Methodological note: importing `encoding/json/v2` with `GOEXPERIMENT=nojsonv2`
  **does not compile** (`build constraints exclude all Go files`), so the
  comparison was done with the v1 API on both sides.

**What to do with this:** if your service is dominated by *serializing* large
responses, measure before and after upgrading to 1.27; if it is dominated by *parsing*
inputs, you most likely win.

## 4. Available profiles (and what each is for)

`pprof.Profiles()` in 1.27 lists exactly:
`allocs, block, goroutine, goroutineleak, heap, mutex, threadcreate`.

| Profile | Answers | When to look at it |
|---|---|---|
| `cpu` | where is CPU consumed? | high latency with CPU at 100% |
| `heap` (inuse) | what holds memory now? | growing RSS, OOMKilled |
| `allocs` | what allocates (even if freed)? | frequent GC with stable heap |
| `block` | who waits on channels/mutexes? | low throughput with idle CPU |
| `mutex` | lock contention | latency spikes, queues |
| `goroutine` | how many goroutines and where are they? | leaks, memory spikes |
| `goroutineleak` | goroutines **impossible** to unblock | after long tests or in production |

### `goroutineleak` (new, GA in 1.27)

It detects goroutines blocked on a concurrency primitive that is already
unreachable from any runnable goroutine: they *cannot* wake up ever.

```go
// Requires Go 1.27+ (GA). In 1.26 it required GOEXPERIMENT=goroutineleakprofile.
import "runtime/pprof"

func dumpLeaks(path string) error {
    f, err := os.Create(path)
    if err != nil { return err }
    defer f.Close()
    return pprof.Lookup("goroutineleak").WriteTo(f, 0)
}
```

**Real limit:** being based on reachability, it does not detect leaks when the
primitive is reachable from a global variable or from a live goroutine.
It does not replace a test that verifies your workers close.

In tests: `go test -tags=goroutineleak` does not exist; use
`runtime.NumGoroutine()` as an approximate assertion **or** the profile after the test.
For the complete pattern, see `concurrency-and-reliability.md`.

## 5. Allocations: the three cheap wins

```go
// WRONG: append without capacity in a loop of known size
var out []Item
for _, id := range ids { out = append(out, load(id)) }  // 6 reallocs with 1000 ids

// RIGHT: preallocate
out := make([]Item, 0, len(ids))

// WRONG: concatenation in a loop (O(n²) copies)
var s string
for _, p := range parts { s += p }

// RIGHT: strings.Builder with anticipated growth
var b strings.Builder
b.Grow(totalLen)
for _, p := range parts { b.WriteString(p) }
s := b.String()

// WRONG: map without size
m := map[string]int{}

// RIGHT: if you know the order of magnitude
m := make(map[string]int, len(items))
```

And the fourth, the one that matters most: **avoid the work**, do not optimize it.
Cache a computation, do not serialize what nobody reads, do not query what you already
have in memory.

### `sync.Pool`: when yes and when no
- **Yes**: large, short-lived temporary buffers on a hot path (e.g.
  `[]byte` of 64 KB for compressing), where `pprof` shows that that allocation
  dominates.
- **No**: small objects (the GC handles them better), objects with state that
  must be reset by hand (bug source), or "just in case". A badly used `Pool`
  retains memory and adds complexity with no measurable gain.

## 6. Escape analysis

```bash
go build -gcflags='-m=2' ./... 2>&1 | grep -E "escapes to heap|moved to heap"
```

If an object "escapes", it is allocated on the heap and pressures the GC. Typical causes:
returning a pointer to a local variable, storing it in an interface, passing it to
a goroutine, or putting it in a slice of pointers.

**Beware obsession:** moving a 24 B `struct` to the stack saves
nanoseconds; making the API ugly to achieve it costs years of maintenance.
`fieldalignment` is deliberately disabled in this skill's `.golangci.yml`:
it is an optimization applied on measured hot paths, not across the whole repo.

## 7. Containers: `GOMAXPROCS` and `GOMEMLIMIT`

**`GOMAXPROCS` no longer has to be guessed.** Verified with
`go doc runtime.GOMAXPROCS`: the runtime takes the default from logical CPUs,
the affinity mask and, on Linux, the cgroup CPU quota; and it
**updates it periodically** if it changes. It is controlled with
`GODEBUG=containermaxprocs` and `GODEBUG=updatemaxprocs`, and can be returned to the
default with `runtime.SetDefaultGOMAXPROCS()`.

Direct consequence: if your `go.mod` declares `go 1.25` or higher,
**`uber-go/automaxprocs` is redundant**. If you have it, check that it is not
pinning a value below the real one (it penalizes throughput) and consider it
a candidate for removal in the audit.

**`GOMEMLIMIT`** (Go 1.19+) is a *soft* heap memory limit: the GC
works harder not to exceed it, but it is not a guaranteed OOM-kill. Practical
rule in Kubernetes:

```
GOMEMLIMIT = container limit × 0.8   (leaves headroom for stacks, cgo, runtime)
```

Never set it equal to the pod limit: the process will die from a kernel OOM
before the GC reacts.

## 8. Performance checklist before a PR

- [ ] There is a reproducible benchmark or load measurement.
- [ ] `-count>=5`, with `-benchmem`, compared with `benchstat`.
- [ ] The change improves the declared goal, not just a micro-number.
- [ ] No `sync.Pool`, cache or goroutine has been added without a profile justifying it.
- [ ] The public API did not get worse to gain nanoseconds.
- [ ] The binary did not grow unjustifiably (note: +60 KB for
      `SizeSpecializedMalloc` in 1.27 is normal and expected).
