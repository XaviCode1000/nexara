# Go architecture and idioms: decisions that age well

## 1. Layout: the minimum that works

```
my-service/
├── cmd/
│   └── api/
│       └── main.go          # only wires dependencies and starts
├── internal/
│   ├── order/               # domain: types, rules, errors
│   │   ├── order.go
│   │   ├── service.go
│   │   └── store.go         # interface defined by the consumer
│   ├── postgres/            # infrastructure: implements internal/order.Store
│   ├── httpapi/             # HTTP transport: handlers, DTOs, error mapping
│   └── platform/            # logger, config, cross-cutting telemetry
├── migrations/
├── go.mod
└── Makefile
```

**Why not `pkg/`:** `pkg/` means nothing to the compiler and encourages
publishing things that should be `internal/`. If something must be importable by
other modules, move it to its own module with its own `go.mod`; otherwise,
`internal/` protects you for free (the compiler rejects external imports).

**Why not Java-style layers** (`controllers/`, `services/`, `repositories/`):
you end up with packages that only contain *pass-throughs*: a handler that calls a
service that calls a repository that calls SQL, with the same struct
copied three times. Group by **business capability** (`order`, `billing`,
`auth`) and let each package have its handler, its service and its store.

**Frequent mistake:** a single `models` package with all the structs. It breaks
cohesion and creates a dependency node everything passes through.

## 2. Interfaces: the rule almost nobody respects

> "Accept interfaces, return structs." And the interface is defined **where it is used**,
> not where it is implemented.

```go
// WRONG: the implementation imposes the interface (postgres package)
package postgres

type Store interface{ Get(context.Context, int64) (Order, error) }

type PGStore struct{ /* ... */ }
func New() *PGStore { /* ... */ }

// The consumer now depends on postgres just to declare its dependency.
```

```go
// RIGHT: the consumer declares the minimum it needs (order package)
package order

type Store interface {
    Get(ctx context.Context, id int64) (Order, error)
}

type Service struct{ store Store }
func NewService(s Store) *Service { return &Service{store: s} }
```

Concrete advantages: tests use a 10-line fake without mockgen, the
`order` package imports nothing from infrastructure, and the interface does not grow
just because another consumer needs more methods.

**When NOT to use an interface:** if there is only one implementation and no test
substitutes it, the interface is ceremony. Start with the concrete type and extract
the interface when the second consumer or the first fake appears.

**Large interfaces = debt.** `interface{ Read, Write, Close, Sync, Stat, Name, ... }`
is not reusable: it is a concrete type in disguise.

## 3. Generics: when yes

**Yes:**
- Containers and collection utilities (`Set[T]`, `Map[K,V]`, `Result[T]`).
- Functions that operate on `[]T` without business logic.
- Removing `interface{}` + type assertion from an internal API.

**No:**
- For behavior "polymorphism" between business entities: there you
  want interfaces (and probably neither).
- When the concrete type is always known: `<T>` adds nothing if it is only
  instantiated with one type.
- If the API user has to write three constraints to call it.

```go
// RIGHT: the consumer needs to know nothing about types
func Keys[K comparable, V any](m map[K]V) []K { /* ... */ }

// WRONG: an abstraction hiding a simple sum
func Sum[T Number](xs []T) T  // use it only if you really vary the type
```

With **generic methods** (Go 1.27) remember the structural limit: they
cannot satisfy an interface method. If you need both, the method must
delegate to a generic function.

## 4. Errors: values with context, not strings

```go
// WRONG 1: no context, impossible to debug
if err != nil { return err }

// WRONG 2: loses the chain, errors.Is stops working
return fmt.Errorf("loading order: %v", err)

// RIGHT: wrap with %w and add the missing datum
return fmt.Errorf("load order %d: %w", id, err)
```

**When NOT to wrap:** at the system boundary. An HTTP handler must not
return to the client `pq: duplicate key value violates unique constraint`.
There you **translate** it into a domain error or a status code; the detail is
logged.

```go
var ErrNotFound = errors.New("not found")     // sentinel: expected case
type ValidationError struct{ Field, Msg string }  // type: carries data

// The caller decides with errors.Is (sentinels) or errors.As (types).
if errors.Is(err, order.ErrNotFound) { /* 404 */ }
var ve *order.ValidationError
if errors.As(err, &ve) { /* 422 with ve.Field */ }
```

When to use each: **sentinel** if the caller only needs "is this the
case?"; **type** if it needs data about the failure. If there are several independent
errors, `errors.Join` (Go 1.20+) instead of
`github.com/hashicorp/go-multierror` (last release 2021-03).

**Never** `panic` for expected errors. `panic` is for broken programmer
invariants; in an HTTP server, `recover` at the boundary and move on.

## 5. Configuration

```go
// RIGHT: explicit struct, validated once, injected
type Config struct {
    Addr            string
    DatabaseURL     string
    ShutdownTimeout time.Duration
}

func Load() (Config, error) {
    cfg := Config{Addr: envOr("ADDR", ":8080"), /* ... */ }
    if cfg.DatabaseURL == "" {
        return Config{}, errors.New("DATABASE_URL is required")
    }
    return cfg, nil
}
```

- **Validate at startup and fail fast.** An invalid config must kill the
  pod at startup, not on a user's first request.
- **Do not use `init()` to read the environment**: it makes the package untestable and the
  initialization order implicit.
- **12-factor**: environment variables in production, file only locally.
  `godotenv` (last release 2023-02) is fine for development; do not put it into
  the production image.
- A global `viper` (`viper.GetString` anywhere) couples the whole
  program to a mutable global variable. If you use it, encapsulate it behind a
  `Load()` that returns a struct.

## 6. Thin `main` and explicit wiring

```go
func main() {
    if err := run(); err != nil {
        fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
        os.Exit(1)
    }
}

func run() error {
    cfg, err := platform.Load()          // 1. config
    if err != nil { return err }
    log := platform.NewLogger(cfg)       // 2. logger
    pool, err := postgres.NewPool(ctx, cfg.DatabaseURL)  // 3. infra
    if err != nil { return err }
    defer pool.Close()
    svc := order.NewService(postgres.NewOrderStore(pool)) // 4. domain
    srv := httpapi.NewServer(svc, log)                    // 5. transport
    return srv.Run(ctx)                                   // 6. lifecycle
}
```

`func run() error` is the pattern that makes startup testable and removes
scattered `os.Exit` calls. See `templates/http-server-starter.go` for the full
version with signals and `Shutdown`.

## 7. Quick decision table

| Question | Short answer | When the alternative |
|---|---|---|
| Interface or concrete struct? | Concrete struct | Small interface when there are 2+ implementations or a fake in tests |
| Generics or `interface{}`? | Generics | Never `interface{}` + assertion in internal APIs |
| Generics or interface? | Interface for behavior, generics for data | — |
| Channel or mutex? | Mutex for shared state; channel to transfer ownership | see `concurrency-and-reliability.md` |
| `slog` or external logger? | `slog` (stdlib, zero deps) | zap/zerolog if they are already there and you need their ecosystem; `slog` has handlers for both |
| Own router or framework? | `net/http` ServeMux; chi as it grows | see `web-frameworks.md` |
| ORM or SQL? | SQL + `sqlc` if the schema is the business | ORM only for simple administrative CRUD |
| `pkg/`? | No | Separate module if it must be published |
| `init()`? | No | Only in packages that register a driver (and even then, document it) |

## 8. Anti-patterns a senior reviewer rejects

1. `context.Context` stored in a struct (`containedctx` detects it).
2. Mutable global logger (`log.SetOutput` at runtime).
3. Interfaces with 10 methods "just in case".
4. `panic` in libraries.
5. `os.Exit` outside `main`.
6. Domain structs with JSON *and* DB *and* validation tags on the same type.
7. A `utils` package (or `helpers`, or `common`): a name that guarantees it will grow uncontrollably.
8. Returning `interface{}` from a public API.
9. `time.Sleep` as synchronization.
10. A `TODO` without an associated issue.
