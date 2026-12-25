# Recetas por tipo de proyecto

> Cada receta indica: stack mínimo, layout, orden de construcción y las tres
> trampas que más duelen en ese tipo de proyecto. Todas usan las plantillas
> validadas de esta skill.

## Receta 1 — API REST de negocio (la más común)

**Stack:** `net/http` (o chi v5.5.0) · `pgx` v5.13.0 + `sqlc` v1.32.0 ·
`log/slog` · `goose` o `golang-migrate` · `testify` + `testcontainers-go`.

**Layout:**
```
cmd/api/main.go
internal/order/{order.go,service.go,store.go}     # dominio + interfaz Store
internal/postgres/{store.go}                       # implementa order.Store
internal/httpapi/{server.go,handlers.go,errors.go}
internal/db/                                       # generado por sqlc
migrations/
```

**Orden de construcción:**
1. Esquema SQL + migración (y `schema.sql` para sqlc).
2. `sqlc generate` → `internal/db`.
3. Dominio con su interfaz `Store` y un fake en memoria para tests.
4. Servicio de dominio con los casos de uso.
5. Adaptador `internal/postgres` (implementa la interfaz).
6. Transporte HTTP: handlers finos + mapeo de errores centralizado.
7. `main` que cablea todo (ver `templates/http-server-starter.go`).
8. Tests: handlers con `httptest`, integración con Postgres real por tag.

**Trampas:** N+1 en listados; `SELECT *`; mapear `pgx.ErrNoRows` a 500 en vez
de 404; y timeouts del servidor ausentes.

## Receta 2 — Worker / consumidor de cola

**Stack:** `pgx` (o `nats.go`/`redis`) · `errgroup` · `log/slog` · Prometheus.

**Layout:**
```
cmd/worker/main.go
internal/queue/{consumer.go}      # bucle de consumo con ctx
internal/order/                   # reutiliza el dominio de la API
internal/obs/metrics.go
```

**Orden:**
1. Definir el contrato del mensaje (versión incluida) y su validación.
2. Bucle de consumo con `select` sobre `ctx.Done()` y manejo de cierre de canal.
3. Idempotencia: clave de mensaje + tabla de "ya procesado".
4. Reintentos con backoff exponencial **y jitter**; dead-letter queue tras N.
5. Métricas: procesados, fallidos, latencia, tamaño de cola.
6. Graceful shutdown: dejar de aceptar, drenar en vuelo, `Wait` de las goroutines.

**Trampas:** reintentar sin idempotencia (duplicas pedidos); `time.Sleep` como
espera de cola vacía (usa el bloqueo del propio broker); no acotar la
concurrencia de procesamiento.

## Receta 3 — CLI de operaciones

**Stack:** `cobra` v1.10.2 · `log/slog` (stderr) · `pgx` si toca BD.

**Layout:** `cmd/app/main.go` + `internal/cli/{root,serve,version}.go`.

**Orden:**
1. Árbol de comandos en funciones (`newRootCmd()`), sin `init()`.
2. Flags con defaults seguros y validación antes de tocar nada.
3. Datos por stdout, logs por stderr, `--json` opcional.
4. `ExecuteContext` + `signal.NotifyContext`.
5. Códigos de salida: 2 para uso incorrecto, 1 para fallo de ejecución.
6. Tests con `cmd.SetArgs/SetOut/SetErr`.

**Trampas:** `Run` en lugar de `RunE`; `os.Exit` dentro de comandos; imprimir
logs por stdout y romper los pipes de los scripts.

## Receta 4 — Servicio RPC

**Stack:** Connect v1.21.1 (recomendado) o grpc-go v1.86.0 · `protoc` + plugins
fijados · `slog`.

**Layout:**
```
proto/greet/v1/greet.proto
gen/greet/v1/                      # generado (versionado o en build)
cmd/server/main.go
internal/greet/service.go
```

**Orden:**
1. `.proto` con `go_package` correcto y versionado en el paquete (`v1`).
2. `make proto` con plugins fijados; `make proto-check` en CI.
3. Implementación con la aserción `var _ Handler = (*impl)(nil)`.
4. Errores con códigos canónicos.
5. Health checking + drenaje (`NOT_SERVING` antes de `GracefulStop`).
6. Interceptores: logging, métricas, auth.

**Trampas:** plugins sin fijar (error de versión de protobuf); `fmt.Errorf` en
handlers (pierdes el código); RPC sin deadline en el cliente.

## Receta 5 — Job por lotes / migración de datos

**Stack:** `pgx` (COPY) · `cobra` para invocarlo · `errgroup` con límite.

**Orden:**
1. Idempotente por diseño (se puede relanzar sin duplicar).
2. Progreso persistido por lotes (checkpoint) para reanudar.
3. `COPY` para volumen alto; lotes de 1 000-10 000 filas.
4. Métricas/logs de avance cada N filas.
5. `--dry-run` obligatorio antes de escribir.

**Trampas:** cargar todo en memoria; transacciones gigantes que bloquean;
no medir el tiempo por lote (no sabes si vas a tardar horas).

## Receta 6 — BFF / proxy de APIs

**Stack:** `net/http` + `singleflight` + `golang.org/x/time/rate` + cliente HTTP
propio con timeouts.

**Orden:**
1. Cliente HTTP por upstream, con timeouts y límite de redirects.
2. `singleflight` para colapsar peticiones idénticas concurrentes.
3. Rate limit por cliente y por upstream.
4. Timeout del handler **menor** que la suma de upstreams; si no, el cliente
   se va antes de que respondas.
5. Cache con TTL y tamaño máximo.

**Trampas:** SSRF en URLs que vienen del cliente; un upstream lento que arrastra
todo el servicio; cachear errores (amplificas el fallo).

## Cómo elegir receta

| Señal | Receta |
|---|---|
| Expone HTTP a usuarios o servicios | 1 (o 6 si solo compone APIs) |
| Consume una cola o procesa eventos | 2 |
| Lo usan personas en una terminal o CI | 3 |
| Comunicación servicio-a-servicio tipada | 4 |
| Mueve datos una vez o periódicamente | 5 |
| No tiene estado propio, agrega terceros | 6 |

Y el orden de arranque en todos los casos: **esquema → dominio con tests →
infraestructura → transporte → main**. Al revés acabas con handlers que dictan
el modelo de datos.
