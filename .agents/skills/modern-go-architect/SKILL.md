---
name: modern-go-architect
description: Arquitecto de Go moderno (1.24-1.27) para crear, refactorizar, auditar, optimizar y asegurar proyectos Go. Úsala cuando aparezca código o un repositorio en Go (Golang), un go.mod, servicios HTTP/REST, gRPC o Connect, acceso a PostgreSQL con pgx/sqlc, CLIs con Cobra, tests con synctest/httptest, contenedores distroless, o cuando haya que decidir entre librerías del ecosistema (chi/Echo/Gin, ORM vs SQL, slog vs logger externo) y evitar trampas de librerías abandonadas o sustituidas por la stdlib.
---

# Modern Go Architect

Skill de ingeniería Go con criterio senior: decisiones justificadas, código
idiomático, concurrencia con ciclo de vida controlado y seguridad verificada con
herramientas reales.

**Todo lo que afirma esta skill se validó ejecutando** con `go1.27.5`,
`golangci-lint v2.16.0`, `govulncheck v1.11.0`, `sqlc v1.32.0` y `protoc 34.0`.
Lo que no se pudo ejecutar está marcado como tal en
[references/sources.md](references/sources.md).

## Cuándo activarse

- Hay que **crear** un servicio, CLI, worker, API RPC o job en Go.
- Hay que **revisar o refactorizar** código Go existente.
- Hay que **auditar** un repo (seguridad, dependencias, concurrencia, rendimiento).
- Hay que **elegir stack**: router, capa de datos, logger, cliente RPC, despliegue.
- Aparece cualquier decisión sobre `go.mod`, versiones de Go o `GOEXPERIMENT`.

## Primeros 60 segundos en un repo desconocido

```bash
head -20 go.mod                      # versión de lenguaje y deps directas
go version                           # toolchain real (¿>= 1.26?)
ls -d cmd internal pkg 2>/dev/null    # layout
ls .golangci.yml Makefile 2>/dev/null # ¿hay puertas de calidad?
go build ./... && go vet ./... && go test ./... -count=1
```

Con eso decides el modo: **crear**, **modernizar** o **auditar**. Si no hay
tests, la primera tarea nunca es refactorizar. Ver
[references/audit-checklist.md](references/audit-checklist.md) (fase 1).

## Flujo A — proyecto nuevo

1. **Decide el tipo de proyecto** (API REST, worker, CLI, RPC, batch, BFF) con
   [references/project-recipes.md](references/project-recipes.md).
2. **Elige stack** con las tablas de:
   [references/web-frameworks.md](references/web-frameworks.md),
   [references/postgres-pgx-sqlc.md](references/postgres-pgx-sqlc.md),
   [references/rpc-grpc-connect.md](references/rpc-grpc-connect.md),
   [references/cli-cobra.md](references/cli-cobra.md).
3. **Copia las plantillas** que correspondan y ajústalas (todas compilan):
   - [templates/http-server-starter.go](templates/http-server-starter.go) — servidor stdlib con timeouts, `MaxBytesReader`, `slog`, `signal.NotifyContext` y `Shutdown`.
   - [templates/http-server_test.go](templates/http-server_test.go) — tabla + `-race` + `synctest` + `httptest.NewTestServer`.
   - [templates/chi-api/main.go](templates/chi-api/main.go) — API con chi, middleware por subárbol y paginación acotada.
   - [templates/pgx-postgres/store.go](templates/pgx-postgres/store.go) — pgxpool, transacciones, traducción de errores.
   - [templates/pgx-postgres/sqlc.yaml](templates/pgx-postgres/sqlc.yaml) + [schema.sql](templates/pgx-postgres/schema.sql) + [queries.sql](templates/pgx-postgres/queries.sql) — SQL tipado.
   - [templates/cobra-cli/main.go](templates/cobra-cli/main.go) — CLI con `RunE`, códigos de salida y logger por contexto.
   - [templates/connect-rpc/main.go](templates/connect-rpc/main.go) y [templates/grpc-go/main.go](templates/grpc-go/main.go) — RPC con health y drenaje.
   - [templates/Dockerfile](templates/Dockerfile) + [.dockerignore](templates/.dockerignore) — distroless no-root.
   - [templates/.golangci.yml](templates/.golangci.yml) — linters de alto valor (validado contra el esquema v2).
   - [templates/Makefile](templates/Makefile) — `check`/`ci` idénticos a lo que debe correr el CI.
4. **Escribe el dominio antes que el transporte.** Esquema → dominio con tests →
   infraestructura → handlers → `main`.
5. **Cierra con `make check`**: `fmt-check`, lint, tests, `-race`, `govulncheck`.

## Flujo B — modernizar código existente

```bash
go get go@1.27.5 toolchain@go1.27.5   # 1. toolchain primero
go fix -diff ./...                     # 2. ver qué proponen los modernizers
go fix ./...                           # 3. aplicar en una rama y revisar diff
go mod tidy                            # 4. en 1.27 consolida los require
go test ./... -race                    # 5. red de seguridad
```

Qué llega en 1.26/1.27 y cómo afecta: [references/modern-go-features.md](references/modern-go-features.md).
Nunca actives `GOEXPERIMENT` en producción sin dejarlo escrito y con fecha de revisión.

## Flujo C — auditar

Sigue [references/audit-checklist.md](references/audit-checklist.md) en orden:
reconocimiento → línea base → cambios por nivel de riesgo → informe.
Cruza dependencias con [references/ecosystem-and-pitfalls.md](references/ecosystem-and-pitfalls.md)
(23 trampas con evidencia y alternativa moderna).

## Tabla de decisión rápida

| Pregunta | Respuesta por defecto | Cuándo la alternativa |
|---|---|---|
| ¿Router? | `net/http` ServeMux (`"GET /items/{id}"`) | chi v5.5.0 al crecer; Echo/Gin si el equipo ya los domina; Fiber solo si aceptas salir de `net/http` |
| ¿Capa de datos? | `pgx` v5 + `sqlc` | `database/sql` si el stack lo exige; GORM/ent solo en CRUD simple |
| ¿ORM? | No en el núcleo del dominio | Sí para administración o prototipos con esquema trivial |
| ¿Logger? | `log/slog` | zap/zerolog mediante sus **handlers de slog** |
| ¿Errores múltiples? | `errors.Join` | `go-multierror` está sin release desde 2021 |
| ¿UUID? | paquete estándar `uuid` (1.27+) | `gofrs/uuid` si necesitas más versiones |
| ¿Genéricos? | Datos y contenedores | Interfaces para comportamiento |
| ¿Canal o mutex? | Mutex para estado; canal para transferir propiedad | — |
| ¿RPC? | Connect | grpc-go si ya hay ecosistema gRPC o streaming intensivo |
| ¿CLI? | `flag` si < 5 flags | Cobra para subcomandos; urfave/cli v3 si prefieres API simple |
| ¿Tests de concurrencia? | `-race` siempre + `synctest` | Contenedor real para integración |
| ¿Contenedor? | distroless/static, `CGO_ENABLED=0`, nonroot | `debian-slim` si necesitas cgo |
| ¿`automaxprocs`? | No con `go >= 1.25` (runtime cgroup-aware) | Solo en versiones de lenguaje antiguas |

## Reglas de oro (lo que nunca debe generar un agente en Go)

1. `http.DefaultClient` sin timeout, o `http.Server` sin `ReadHeaderTimeout`.
2. `io.ReadAll(r.Body)` sin `http.MaxBytesReader`.
3. SQL concatenado; comparar errores de Postgres por string en lugar de SQLSTATE.
4. Rutas de fichero con `filepath.Join(dir, input)` en vez de `os.Root`.
5. `context.Context` como campo de struct, o `context.Background()` dentro de un handler.
6. `go func()` sin dueño, sin `ctx` y sin condición de salida.
7. Canales cerrados por el receptor.
8. `panic` para errores esperados; `os.Exit` fuera de `main`.
9. `init()` para leer configuración o construir grafos de dependencias.
10. Interfaces de muchos métodos definidas junto a la implementación.
11. `pkg/errors`, `golang/mock`, `satori/go.uuid`, `gorilla/mux`, `httprouter`,
    `alice`, `patrickmn/go-cache`, `chi/middleware.RealIP` en código nuevo.
12. `GOEXPERIMENT` en producción sin justificación escrita.
13. Leer cuerpos, filas o respuestas sin `defer Close()` ni comprobar `Err()`.
14. Afirmar que algo "funciona" sin haberlo compilado, ejecutado o perfilado.

## Cómo reportar (formato de entrega)

Al cerrar una tarea, separa siempre:

- **Verificado ejecutando**: comandos y su salida (build, vet, tests, lint, vuln).
- **Verificado solo por documentación**: con la fuente.
- **Pendiente / no verificado**: con el motivo.
- **Decisiones tomadas**: y la alternativa descartada, con una frase de por qué.

## Referencias

| Documento | Contenido |
|---|---|
| [modern-go-features.md](references/modern-go-features.md) | Go 1.26/1.27 verificado, estable vs experimental, migración |
| [architecture-and-idioms.md](references/architecture-and-idioms.md) | layout, interfaces, errores, config, `main` delgado |
| [concurrency-and-reliability.md](references/concurrency-and-reliability.md) | errgroup, canales vs mutex, cierre ordenado, fugas |
| [performance-and-profiling.md](references/performance-and-profiling.md) | benchmarks, pprof, `goroutineleak`, GOMAXPROCS/GOMEMLIMIT |
| [security-and-supply-chain.md](references/security-and-supply-chain.md) | os.Root, SSRF, timeouts, govulncheck, build reproducible |
| [testing-and-observability.md](references/testing-and-observability.md) | tabla, synctest, fuzzing, slog, métricas |
| [audit-checklist.md](references/audit-checklist.md) | auditoría por fases con greps y plantilla de informe |
| [ecosystem-and-pitfalls.md](references/ecosystem-and-pitfalls.md) | 23 trampas: error → por qué falla → alternativa (con evidencia) |
| [web-frameworks.md](references/web-frameworks.md) | chi/Echo/Gin/Fiber/stdlib y middleware |
| [postgres-pgx-sqlc.md](references/postgres-pgx-sqlc.md) | pgxpool, transacciones, sqlc, migraciones, N+1 |
| [rpc-grpc-connect.md](references/rpc-grpc-connect.md) | Connect vs grpc-go, protoc en CI, deadlines |
| [cli-cobra.md](references/cli-cobra.md) | Cobra, códigos de salida, stdout/stderr |
| [deployment-containers.md](references/deployment-containers.md) | build estático, distroless, Podman/Docker, Kubernetes |
| [project-recipes.md](references/project-recipes.md) | 6 recetas: REST, worker, CLI, RPC, batch, BFF |
| [sources.md](references/sources.md) | trazabilidad de cada dato, herramienta y limitación |
