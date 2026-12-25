# Concurrency and reliability: lifecycle before speed

> 90% of concurrency incidents in Go are not exotic race
> conditions: they are ownerless goroutines, contexts that are not propagated and shutdowns without
> order. This page attacks that.

## 1. Rules that are not negotiable

1. **Every goroutine has an owner and a way to finish.** If you cannot
   write in one sentence when it ends, do not launch it.
2. **`context.Context` is the first parameter**, never a struct field
   (`containedctx` detects it), never `context.TODO()` in code that already has one.
3. **Whoever creates the channel closes it.** Nobody else.
4. **The sender closes; the receiver does not.** Closing in the receiver is a panic
   waiting for its turn.
5. **No `time.Sleep` as synchronization.** It is the #1 cause of flaky tests
   and bugs that "disappear" in production.

## 2. `errgroup`: the default pattern for N tasks

```go
import "golang.org/x/sync/errgroup"

func (s *Service) LoadAll(ctx context.Context, ids []int64) ([]Order, error) {
    g, ctx := errgroup.WithContext(ctx)      // ctx is canceled on the first error
    g.SetLimit(8)                            // backpressure: at most 8 in flight

    results := make([]Order, len(ids))
    for i, id := range ids {
        g.Go(func() error {
            o, err := s.store.Get(ctx, id)
            if err != nil {
                return fmt.Errorf("order %d: %w", id, err)
            }
            results[i] = o                   // each goroutine writes its index: no locks
            return nil
        })
    }
    if err := g.Wait(); err != nil {
        return nil, err
    }
    return results, nil
}
```

Why this and not a hand-rolled `sync.WaitGroup`:
- it propagates the first error and **cancels** the rest;
- `SetLimit` avoids launching 10,000 goroutines against the database;
- writing by index avoids the mutex and races.

**Trap:** `g.Go` with captured loop variables. Since Go 1.22 each
iteration has its own variable, so `for _, id := range ids` is safe
—but if your `go.mod` declares `go 1.21` or earlier, **it is not**. `copyloopvar`
acts as a safety net.

### `WaitGroup.Go` (Go 1.25+)
When you do not need to propagate errors or set a limit:

```go
var wg sync.WaitGroup
for _, id := range ids {
    wg.Go(func() { process(id) })   // add + launch + Done in one call
}
wg.Wait()
```
Outwardly simpler and it removes the classic forgotten `wg.Add(1)` (which
`go vet`'s `waitgroup` detects, and `go fix` modernizes to this form).

**When NOT to use `errgroup`:** if tasks must continue after a failure
(collecting partial results), use a `WaitGroup` and accumulate errors with
`errors.Join`.

## 3. Channels vs `sync` — the table that settles arguments

| Situation | Tool | Why |
|---|---|---|
| Counter, flag, simple shared state | `sync/atomic` | 1 instruction, no lock |
| Cached map with many reads | `sync.RWMutex` or `sync.Map` (only if the pattern fits) | `Map` is for stable keys and heavy reads |
| Protect a business struct | `sync.Mutex` | simple, predictable, easy to reason about |
| Pass data between stages (pipeline) | channels | the channel **is** the interface between stages |
| Notify an event to several | `close(channel)` + broadcast | close = "finished" signal |
| Distribute work to N workers | channel + `errgroup.SetLimit` | natural backpressure |
| Wait for N tasks to finish | `WaitGroup` / `errgroup` | that is exactly their job |
| Deduplicate identical concurrent requests | `singleflight` | collapses N calls into 1 |

**Rule:** use channels to **transfer ownership** of data; use mutexes to
**share state**. A `Mutex` protecting a struct is easier to review
than a channel with two goroutines and a four-branch `select`.

```go
// WRONG: channel used as a mutex (slower, more code, more fragile)
mu := make(chan struct{}, 1)
mu <- struct{}{}
counter++
<-mu

// RIGHT
var mu sync.Mutex
mu.Lock(); counter++; mu.Unlock()

// EVEN BETTER if you only increment
var counter atomic.Int64
counter.Add(1)
```

## 4. Orderly shutdown: the complete pattern

```go
func (s *Worker) Run(ctx context.Context) error {
    g, ctx := errgroup.WithContext(ctx)
    g.Go(func() error { return s.consume(ctx) })
    g.Go(func() error { return s.flushPeriodically(ctx, 5*time.Second) })
    return g.Wait()   // returns when ctx is canceled or something fails
}

func (s *Worker) consume(ctx context.Context) error {
    for {
        select {
        case <-ctx.Done():
            return ctx.Err()          // normal cancellation, not a business error
        case msg, ok := <-s.in:
            if !ok { return nil }     // channel closed: normal end
            if err := s.handle(ctx, msg); err != nil { return err }
        }
    }
}
```

A note on `ctx.Err()` in the return: if the caller distinguishes "canceled" from
"failure", do not wrap it with `%w` in a business error; and do not treat it as an
alarm in the logs (`errors.Is(err, context.Canceled)`).

**Never** do `defer cancel()` without using the resulting ctx, nor create a
`context.WithTimeout` inside a loop without canceling it (`fatcontext` detects it:
it is a silent memory leak).

## 5. Leaking goroutines: how it is detected in 1.27

Three levels, from cheapest to most expensive:

```go
// 1. In tests: goroutine count (approximate, but cheap)
before := runtime.NumGoroutine()
runThing(t)
time.Sleep(50 * time.Millisecond)      // margin for them to finish
if after := runtime.NumGoroutine(); after > before {
    t.Fatalf("leak: %d -> %d goroutines", before, after)
}

// 2. The goroutineleak profile (GA in 1.27): detects those impossible to unblock
f, _ := os.Create("leak.pprof")
defer f.Close()
_ = pprof.Lookup("goroutineleak").WriteTo(f, 0)

// 3. uber-go/goleak in TestMain: fails the test if goroutines remain
```

**Honest limit of the `goroutineleak` profile:** it is based on reachability. If the
primitive blocking the goroutine is reachable from a global or from a live
goroutine, it does not report it. And vice versa: a deliberately sleeping worker
can show up if nothing references it.

## 6. `singleflight`: caching in-flight requests

```go
import "golang.org/x/sync/singleflight"

type Cache struct {
    sf   singleflight.Group
    store Store
}

func (c *Cache) Get(ctx context.Context, id int64) (Order, error) {
    v, err, _ := c.sf.Do(strconv.FormatInt(id, 10), func() (any, error) {
        return c.store.Get(ctx, id)
    })
    if err != nil { return Order{}, err }
    return v.(Order), nil
}
```

It collapses 500 simultaneous requests for the same resource into 1 database query.
**Trap:** if the function returns an error, **all** waiters receive the
same error; and if the first one had a canceled ctx, the shared result
may be a `context.Canceled` that does not correspond to the others. Use it for
idempotent, short-lived reads.

## 7. Race detection: it is not optional

```bash
go test -race ./...              # locally and in CI, always
go test -race -count=5 ./...     # higher chance of catching the intermittent one
```

`-race` costs ~10× CPU and 5-10× memory: that is why it is not used in production,
but **yes** in all tests of a concurrent service. A service with
goroutines and no `-race` in CI is a service with no concurrency tests.

## 8. Concurrency review checklist

- [ ] Each `go func()` has an owner and an exit condition.
- [ ] There is no `go func()` without `ctx` or with `context.Background()` inside a handler.
- [ ] Channels are closed by the sender; receivers never.
- [ ] `select` with `<-ctx.Done()` in all long-lived loops.
- [ ] Bounded parallelism (`SetLimit`, semaphore, pool) in everything touching network or disk.
- [ ] `-race` green, and `go test -race` is in the `Makefile`/CI.
- [ ] No `time.Sleep` as synchronization; in tests, `synctest` or signal channels.
- [ ] Background goroutines are awaited before closing the process (`Shutdown` + `Wait`).
