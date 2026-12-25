# Testing moderno y observabilidad

## 1. La forma por defecto: tabla + `t.Parallel` + `t.Cleanup`

```go
func TestGetItem(t *testing.T) {
    t.Parallel()

    tests := []struct {
        name       string
        id         string
        wantStatus int
        wantBody   string
    }{
        {name: "existe", id: "1", wantStatus: http.StatusOK, wantBody: "teclado"},
        {name: "no existe", id: "999", wantStatus: http.StatusNotFound},
    }

    for _, tc := range tests {
        t.Run(tc.name, func(t *testing.T) {
            t.Parallel()          // los subtests corren en paralelo
            // ... setup con t.Cleanup(func(){ ... }) en lugar de defer
        })
    }
}
```

- `t.Cleanup` en vez de `defer`: se ejecuta aunque el test falle con `t.Fatal`
  dentro de un helper, y se puede registrar desde una función de setup.
- `t.Helper()` en cualquier función de test que reciba `t`: hace que la línea
  del error apunte al test, no al helper.
- `t.Context()` (Go 1.24+) da un contexto que se cancela al terminar el test:
  evita goroutines que sobreviven al test.

**Anti-patrón:** un fichero `_test.go` de 2 000 líneas con `TestEverything`.
Los tests son código de producción: se revisan, se refactorizan y se leen.

## 2. `testing/synctest`: tests de concurrencia deterministas (Go 1.25+)

El reloj dentro de un *bubble* es falso y **solo avanza cuando todas las
goroutines están bloqueadas de forma duradera**. Consecuencia: un test que
"tarda 5 segundos" corre en microsegundos, y no hay flakiness.

```go
func TestRequestTimeout(t *testing.T) {
    synctest.Test(t, func(t *testing.T) {
        slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            select {
            case <-time.After(5 * time.Second):  // tiempo falso
                w.WriteHeader(http.StatusOK)
            case <-r.Context().Done():
            }
        })

        srv := httptest.NewTestServer(t, slow)   // Go 1.27: red en memoria
        client := srv.Client()
        client.Timeout = time.Second             // deadline < 5s

        if _, err := client.Get(srv.URL + "/lento"); err == nil {
            t.Fatal("esperaba timeout")
        }
    })
}
```

**Verificado:** este test corre en `0.00s` reales (frente a 1s de reloj real),
y pasa con `-race`. Es la plantilla `templates/http-server_test.go`.

Reglas del bubble:
- no salgas del bubble (nada de servicios externos, ni ficheros compartidos, ni
  otras goroutines del proceso);
- usa red en memoria (`httptest.NewTestServer`, Go 1.27) en lugar de puertos;
- si necesitas `synctest.Wait()` explícito, lo tienes; `synctest.Sleep` combina
  `time.Sleep` + `Wait`.

**Cuándo NO usar synctest:** tests de integración contra Postgres/Redis reales.
Ahí es un contenedor y timeouts reales (ver `project-recipes.md`).

## 3. `httptest`: el orden correcto según lo que pruebes

| Quieres probar | Usa | Por qué |
|---|---|---|
| Lógica de un handler | `httptest.NewRecorder()` + `handler.ServeHTTP` | sin red, sin puertos, rápido |
| Middleware + rutas + cliente | `httptest.NewTestServer(t, mux)` (1.27) | red en memoria, `srv.Client()` ya cableado |
| Timeouts, reintentos, concurrencia | `NewTestServer` + `synctest` | reloj falso |
| TLS, HTTP/2 | `httptest.NewTLSServer` / `EnableHTTP2` | configurado para ti |
| Fugas de goroutines | `NewTestServer` + `goleak` en `TestMain` | detecta al terminar |

`httptest.NewServer` (el clásico) abre un puerto TCP real: sigue siendo válido,
pero `NewTestServer` evita colisiones de puerto y funciona dentro de `synctest`.

## 4. Fuzzing nativo: 20 líneas que encuentran bugs reales

```go
func FuzzParseHeader(f *testing.F) {
    f.Add("Content-Type: application/json")
    f.Add("")
    f.Fuzz(func(t *testing.T, raw string) {
        h, err := ParseHeader(raw)
        if err != nil {
            return          // entrada inválida: es legítimo
        }
        // invariante: lo aceptado debe poder re-serializarse sin perder datos
        if got := h.String(); got == "" && raw != "" {
            t.Fatalf("header aceptado pero serializado a vacío: %q", raw)
        }
    })
}
```

```bash
go test -fuzz=FuzzParseHeader -fuzztime=60s     # busca
# los fallos se guardan en testdata/fuzz/... y se ejecutan siempre después
```

Lo importante no es la cobertura, es la **invariante**: qué debe cumplirse para
toda entrada aceptada. Un fuzzer sin invariante solo mide cómo se rompe el
código, no si se rompe el contrato.

## 5. Tests de integración con build tags

```go
//go:build integration

package postgres_test
```

```bash
go test ./... -tags=integration -race -timeout=10m   # target `make integration`
```

Por qué el tag y no `testing.Short()`: con el tag, los tests de integración ni
siquiera se compilan en el ciclo rápido; con `-short` se compilan y hay que
acordarse de saltarlos. El tag también se ve en la revisión del PR.

Dependencias reales: `testcontainers-go` v0.45.0 (2026-11) para Postgres/Redis
efímeros, o `dockertest` v3.12.0. Regla: **un contenedor por paquete de test**,
`t.Cleanup` para terminarlo, y `TestMain` si el arranque es caro.

## 6. Mocks: la jerarquía de preferencia

1. **Fake escrito a mano** (10-30 líneas): mapa en memoria, sin dependencias.
   Es el mejor mock porque no miente: si la interfaz cambia, el fake no compila.
2. **`go.uber.org/mock` v0.6.0** (el fork mantenido de `golang/mock`, última
   release del original: 2021-06). Útil para interfaces anchas ya existentes.
3. **`go-sqlmock` v1.5.2**: para verificar SQL exacto y errores del driver.
   **Cuidado:** acopla el test al texto de la query; un refactor de SQL rompe
   tests que no cambiaron de comportamiento. Prefiere integración con Postgres real.
4. `testify` v1.12.1 para aserciones (`require` para lo que debe parar el test,
   `assert` para lo que no). `testifylint` avisa de los usos incorrectos.

## 7. Observabilidad: `log/slog` bien usado

```go
// El logger se construye UNA vez en main y se inyecta.
log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
    Level: slog.LevelInfo,
}))

// Enriquecimiento por petición: un logger derivado, no una variable global.
log = log.With("request_id", reqID, "route", r.Pattern)

// Logging con contexto: respeta cancelación y permite correlación.
log.InfoContext(ctx, "pedido creado", "order_id", id, "items", len(items))
```

Reglas:
- **JSON en producción**, texto en local (`LOG_FORMAT=json|text` como en el starter).
- **`*Context` siempre** que haya un ctx: permite que un handler de slog añada
  trazas o descarte logs de peticiones canceladas.
- **Nunca** `log.Println` de la stdlib mezclado con slog: dos formatos, dos destinos.
- **No loguees el error dos veces** (una en cada capa). Log en el borde, donde
  tienes toda la información; las capas internas solo envuelven.
- **Claves estables y en snake_case** (`request_id`, `order_id`, `duration_ms`).
  `sloglint` con `key-naming-case: snake` lo verifica (configurado en esta skill).

### Métricas y trazas
- Prometheus: `prometheus/client_golang` v1.25.0. Nombra métricas con
  `_total` para contadores y `_seconds` para histogramas; usa labels de baja
  cardinalidad (nunca un ID de usuario como label).
- OpenTelemetry: si necesitas trazas distribuidas, OTel es el estándar; su
  integración con `slog` permite que el `trace_id` aparezca en los logs.
- **`net/http/pprof`**: monta `/debug/pprof/*` en un **listener interno**
  (otro puerto, otra red), nunca en el puerto público. El endpoint
  `/debug/pprof/goroutineleak` es nuevo en 1.27 y expone internals del proceso.

```go
// BIEN: métricas/pprof en un mux interno que no se publica
internalMux := http.NewServeMux()
internalMux.Handle("/debug/pprof/", http.DefaultServeMux)
go func() { _ = http.ListenAndServe("127.0.0.1:6060", internalMux) }()
```

## 8. Cobertura: úsala como faro, no como meta

- `make cover` produce `coverage.html`. Mira **qué** no está cubierto, no el número.
- Un 100 % de cobertura con asserts vacíos es peor que un 60 % con invariantes.
- Cobertura mínima en CI: razonable como ratchet (no bajar de lo actual), no
  como puerta absoluta.

## 9. Checklist de testing

- [ ] Tests de tabla con `t.Parallel()` y nombres descriptivos.
- [ ] `t.Cleanup` en todo setup; sin `defer` en helpers que reciben `t`.
- [ ] Handlers probados con `NewRecorder`; flujos completos con `NewTestServer`.
- [ ] Código concurrente: `-race` en CI + `synctest` o `goleak`.
- [ ] Al menos un fuzzer con invariante en cada parser/decoder propio.
- [ ] Integración con tag `integration` y contenedor efímero.
- [ ] Errores probados explícitamente (`errors.Is`/`As`), no solo el camino feliz.
- [ ] Logs estructurados con claves estables y sin datos sensibles.
