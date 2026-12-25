# Web frameworks: chi, Echo, Gin, Fiber and the stdlib

> Versions verified against `proxy.golang.org` on 2026-12-24. The
> "latest release" column is the health check: a router with no release in 5 years is not
> a bet, it is a legacy.

## 1. Decision table

| Option | Latest release | When to choose it | When NOT to |
|---|---|---|---|
| **`net/http` ServeMux** | stdlib 1.27.5 | <= 15 routes, internal API, zero dependencies; `"GET /items/{id}"` patterns since 1.22 | you need per-group middleware, nested sub-routers or binding helpers |
| **chi** v5.5.0 (2026-10) | `github.com/go-chi/chi/v5` | medium/large REST API, per-subtree middleware, 100% compatible `http.Handler` | teams that need built-in binding/validation |
| **Echo** v4.16.6 (2026-11) | `github.com/labstack/echo/v4` | you want built-in binding, validation, groups and rendering without leaving `net/http` | you do not want to couple your handlers to its `echo.Context` types |
| **Gin** v1.12.0 (2026-02) | `github.com/gin-gonic/gin` | team already trained on Gin; largest community and examples | new project without constraints: its `*gin.Context` pushes you away from the stdlib |
| **Fiber** v3.8.0 (2026-12) | `github.com/gofiber/fiber/v3` | you come from Express and want its API | you need compatibility with `http.Handler`/standard middleware: Fiber runs on **fasthttp**, not `net/http` |
| ~~gorilla/mux~~ | v1.8.1 (**2023-10**) | — | maintenance mode; the stdlib already covers patterns and chi covers groups |
| ~~httprouter~~ | v1.3.0 (**2019**) | — | no releases since 2019; no modern `http.Handler` support or middleware |
| ~~justinas/alice~~ | v1.2.0 (**2019**) | — | chaining middleware is 15 lines of your own; not worth a stalled dependency |

Fiber is the only entry in the table that **breaks** the `net/http` ecosystem.
That decides more projects than it seems: third-party middlewares, `httptest`,
`pprof`, OTel tracing and `http.Server` itself stop applying as-is.

## 2. `net/http` first: what you can already do without dependencies

```go
mux := http.NewServeMux()
mux.HandleFunc("GET /items/{id}", h.get)     // method + path param (Go 1.22+)
mux.HandleFunc("POST /items", h.create)
id := r.PathValue("id")                      // without parsing the URL
```

And middleware as functions wrapping `http.Handler`:

```go
func withTimeout(d time.Duration, next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        ctx, cancel := context.WithTimeout(r.Context(), d)
        defer cancel()
        next.ServeHTTP(w, r.WithContext(ctx))
    })
}
```

If this is enough, **do not add a framework**. One fewer dependency is one fewer CVE,
one fewer version to update and a smaller `go.mod`.

## 3. chi: the middle ground

```go
r := chi.NewRouter()
r.Use(middleware.RequestID)
r.Use(middleware.Recoverer)                       // panics -> 500
r.Use(middleware.Timeout(10 * time.Second))       // cancels the ctx
// DO NOT use middleware.RealIP: deprecated for spoofing (see pitfalls)

r.Route("/api/v1", func(r chi.Router) {
    r.Route("/items/{itemID}", func(r chi.Router) {
        r.Use(loadItemCtx)                        // subtree middleware
        r.Get("/", h.get)
        r.Delete("/", h.delete)
    })
})
```

Real advantages: `r.Route` allows middleware **only** for a subtree (load
a resource once instead of repeating it in every handler), and handlers are
normal `http.HandlerFunc`, so you can test and reuse them.

**Verified warning:** `chi/middleware.RealIP` is **deprecated** in v5.5.0
(`SA1019`, advisories GHSA-3fxj-6jh8-hvhx and related) because it rewrites
`r.RemoteAddr` with the value of `X-Forwarded-For`/`True-Client-IP` **without
verifying** that the request comes from a trusted proxy. The linter flags it
and this skill's template has removed it. If you need the real IP, do it yourself
by validating the chain of your own proxies.

Full template: `templates/chi-api/main.go` (compiles, clean `go vet` and lint
against chi v5.5.0).

## 4. Echo and Gin: what you gain and what you pay

**You gain**: binding (`c.Bind`), built-in validation, groups, response
helpers, and a huge community of examples.

**You pay**: your handlers depend on `*echo.Context` / `*gin.Context`. That
means:
- your transport layer is not testable with plain `httptest` without adapters;
- your middleware does not work in other `net/http` services;
- migrating later costs more than having started with `net/http`.

```go
// Gin: the handler knows the framework
func (h *Handler) GetItem(c *gin.Context) {
    id := c.Param("id")
    it, err := h.svc.Get(c.Request.Context(), id)  // uses the REAL ctx, not c.Copy() without reason
    if err != nil { c.JSON(http.StatusInternalServerError, gin.H{"error": "internal"}); return }
    c.JSON(http.StatusOK, it)
}
```

Golden rule if you choose Gin or Echo: keep **business logic outside** the
handlers. The handler translates HTTP ↔ domain; if the domain imports `gin`, you have
lost the separation.

## 5. Middleware: correct order (applies to all)

```
recoverer      <- the outermost: catches panics from everything else
  request_id   <- generates the id the logs will use
    logger     <- measures and records the final status
      metrics
        auth        <- cuts unauthorized requests early
          rate_limit
            timeout     <- handler deadline
              body_limit
                handler
```

If you put `recoverer` inside the logger, a panic in the logger is not caught.
If you put `auth` after `rate_limit`, you spend CPU on unauthenticated
attackers. Order is part of security, not an aesthetic detail.

## 6. HTTP errors: centralized mapping

```go
func (s *Server) handleError(w http.ResponseWriter, r *http.Request, err error) {
    switch {
    case errors.Is(err, order.ErrNotFound):
        writeError(w, http.StatusNotFound, "does not exist")
    case errors.Is(err, order.ErrConflict):
        writeError(w, http.StatusConflict, "conflict")
    case errors.Is(err, context.DeadlineExceeded):
        writeError(w, http.StatusGatewayTimeout, "time exceeded")
    default:
        var ve *order.ValidationError
        if errors.As(err, &ve) {
            writeError(w, http.StatusUnprocessableEntity, ve.Msg)
            return
        }
        // Never expose the internal error to the client.
        s.log.ErrorContext(r.Context(), "unhandled error", "err", err)
        writeError(w, http.StatusInternalServerError, "internal error")
    }
}
```

A single translation point avoids the classic `if err != nil { c.JSON(500, err) }`
repeated 40 times, which also leaks internal details to the client.

## 7. When the framework is NOT the problem

If your API responds in 800 ms at 1,000 rps, changing the router gives you
microseconds. The problem will be in the database (N+1), in a 4 MB `json.Marshal`,
or in an uncached HTTP call. Profile before migrating frameworks:
the difference between chi and Gin in a handler that queries Postgres is statistical
noise.
