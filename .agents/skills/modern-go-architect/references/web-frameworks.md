# Frameworks web: chi, Echo, Gin, Fiber y la stdlib

> Versiones verificadas contra `proxy.golang.org` el 2026-12-24. La columna
> "última release" es la prueba de salud: un router sin release en 5 años no es
> una apuesta, es una herencia.

## 1. Tabla de decisión

| Opción | Última release | Cuándo elegirla | Cuándo NO |
|---|---|---|---|
| **`net/http` ServeMux** | stdlib 1.27.5 | <= 15 rutas, API interna, cero dependencias; patrones `"GET /items/{id}"` desde 1.22 | necesitas middleware por grupo, sub-routers anidados o helpers de binding |
| **chi** v5.5.0 (2026-10) | `github.com/go-chi/chi/v5` | API REST mediana/grande, middleware por subárbol, `http.Handler` 100 % compatible | equipos que necesitan binding/validación integrados |
| **Echo** v4.16.6 (2026-11) | `github.com/labstack/echo/v4` | quieres binding, validación, grupos y renderizado integrados sin salir de `net/http` | no quieres acoplarte a sus tipos `echo.Context` en todos los handlers |
| **Gin** v1.12.0 (2026-02) | `github.com/gin-gonic/gin` | equipo ya formado en Gin; máxima comunidad y ejemplos | proyecto nuevo sin restricción: su `*gin.Context` te aleja de la stdlib |
| **Fiber** v3.8.0 (2026-12) | `github.com/gofiber/fiber/v3` | vienes de Express y quieres su API | necesitas compatibilidad con `http.Handler`/middleware estándar: Fiber va sobre **fasthttp**, no sobre `net/http` |
| ~~gorilla/mux~~ | v1.8.1 (**2023-10**) | — | modo mantenimiento; la stdlib ya cubre los patrones y chi cubre los grupos |
| ~~httprouter~~ | v1.3.0 (**2019**) | — | sin releases desde 2019; sin soporte de `http.Handler` moderno ni middleware |
| ~~justinas/alice~~ | v1.2.0 (**2019**) | — | encadenar middleware son 15 líneas propias; no merece una dependencia parada |

Fiber es la única entrada de la tabla que **rompe** el ecosistema `net/http`.
Eso decide más proyectos de los que parece: middlewares de terceros, `httptest`,
`pprof`, tracing de OTel y el propio `http.Server` dejan de aplicar tal cual.

## 2. `net/http` primero: lo que ya puedes hacer sin dependencias

```go
mux := http.NewServeMux()
mux.HandleFunc("GET /items/{id}", h.get)     // método + path param (Go 1.22+)
mux.HandleFunc("POST /items", h.create)
id := r.PathValue("id")                      // sin parsear la URL
```

Y middleware como funciones que envuelven `http.Handler`:

```go
func withTimeout(d time.Duration, next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        ctx, cancel := context.WithTimeout(r.Context(), d)
        defer cancel()
        next.ServeHTTP(w, r.WithContext(ctx))
    })
}
```

Si esto te basta, **no añadas un framework**. Una dependencia menos es un CVE
menos, una versión menos que actualizar y un `go.mod` más pequeño.

## 3. chi: el punto medio

```go
r := chi.NewRouter()
r.Use(middleware.RequestID)
r.Use(middleware.Recoverer)                       // panics -> 500
r.Use(middleware.Timeout(10 * time.Second))       // cancela el ctx
// NO usar middleware.RealIP: deprecado por spoofing (ver pitfalls)

r.Route("/api/v1", func(r chi.Router) {
    r.Route("/items/{itemID}", func(r chi.Router) {
        r.Use(loadItemCtx)                        // middleware de subárbol
        r.Get("/", h.get)
        r.Delete("/", h.delete)
    })
})
```

Ventajas reales: `r.Route` permite middleware **solo** para un subárbol (cargar
un recurso una vez en lugar de repetirlo en cada handler), y los handlers son
`http.HandlerFunc` normales, así que puedes testearlos y reutilizarlos.

**Aviso verificado:** `chi/middleware.RealIP` está **deprecado** en v5.5.0
(`SA1019`, avisos GHSA-3fxj-6jh8-hvhx y relacionados) porque reescribe
`r.RemoteAddr` con el valor de `X-Forwarded-For`/`True-Client-IP` **sin
verificar** que la petición venga de un proxy de confianza. El linter lo marca
y la plantilla de esta skill lo ha eliminado. Si necesitas la IP real, hazlo tú
validando la cadena de proxies propios.

Plantilla completa: `templates/chi-api/main.go` (compila, `go vet` y lint
limpios contra chi v5.5.0).

## 4. Echo y Gin: lo que ganas y lo que pagas

**Ganas**: binding (`c.Bind`), validación integrada, grupos, helpers de
respuesta, y una comunidad enorme de ejemplos.

**Pagas**: tus handlers dependen de `*echo.Context` / `*gin.Context`. Eso
significa que:
- tu capa de transporte no es testeable con `httptest` puro sin adaptadores;
- tu middleware no sirve en otros servicios `net/http`;
- migrar después cuesta más que haber empezado con `net/http`.

```go
// Gin: el handler conoce el framework
func (h *Handler) GetItem(c *gin.Context) {
    id := c.Param("id")
    it, err := h.svc.Get(c.Request.Context(), id)  // usa el ctx REAL, no c.Copy() sin motivo
    if err != nil { c.JSON(http.StatusInternalServerError, gin.H{"error": "interno"}); return }
    c.JSON(http.StatusOK, it)
}
```

Regla de oro si eliges Gin o Echo: mantén la **lógica de negocio fuera** de los
handlers. El handler traduce HTTP ↔ dominio; si el dominio importa `gin`, has
perdido la separación.

## 5. Middleware: orden correcto (aplica a todos)

```
recoverer      <- el más externo: captura panics de todo lo demás
  request_id   <- genera el id que usarán los logs
    logger     <- mide y registra el status final
      metrics
        auth        <- corta pronto lo no autorizado
          rate_limit
            timeout     <- deadline del handler
              body_limit
                handler
```

Si pones `recoverer` dentro del logger, un panic en el logger no se captura.
Si pones `auth` después de `rate_limit`, gastas CPU en atacantes no
autenticados. El orden es parte de la seguridad, no un detalle estético.

## 6. Errores HTTP: mapeo centralizado

```go
func (s *Server) handleError(w http.ResponseWriter, r *http.Request, err error) {
    switch {
    case errors.Is(err, order.ErrNotFound):
        writeError(w, http.StatusNotFound, "no existe")
    case errors.Is(err, order.ErrConflict):
        writeError(w, http.StatusConflict, "conflicto")
    case errors.Is(err, context.DeadlineExceeded):
        writeError(w, http.StatusGatewayTimeout, "tiempo agotado")
    default:
        var ve *order.ValidationError
        if errors.As(err, &ve) {
            writeError(w, http.StatusUnprocessableEntity, ve.Msg)
            return
        }
        // Nunca expongas el error interno al cliente.
        s.log.ErrorContext(r.Context(), "error no controlado", "err", err)
        writeError(w, http.StatusInternalServerError, "error interno")
    }
}
```

Un único punto de traducción evita el clásico `if err != nil { c.JSON(500, err) }`
repetido 40 veces, que además filtra detalles internos al cliente.

## 7. Cuándo el framework NO es el problema

Si tu API responde en 800 ms con 1 000 rps, cambiar de router te da
microsegundos. El problema estará en la base de datos (N+1), en un `json.Marshal`
de 4 MB, o en una llamada HTTP sin caché. Perfila antes de migrar de framework:
la diferencia entre chi y Gin en un handler que consulta Postgres es ruido
estadístico.
