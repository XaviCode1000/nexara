# Fuentes consultadas y trazabilidad

Sesión de construcción: **2026-12-24**. Todo lo marcado como *primaria* se
consultó directamente; lo *secundaria* sirvió para descubrir o contrastar.

## Herramientas usadas (y resultado real)

| Herramienta | Versión / estado | Para qué se usó |
|---|---|---|
| Toolchain Go | **go1.27.5 linux/amd64** (instalado en `/tmp/tc`, no persistente) | compilar, `go doc`, `go vet`, `go test`, `go fix`, `go tool fix help`, leer `api/*.txt` y `internal/buildcfg/exp.go` |
| Toolchain Go previo del sandbox | go1.24.4 | detectado y **descartado** por ser anterior a 1.26/1.27 |
| `golangci-lint` | **v2.16.0** (built with go1.27.4) | `config verify`, `run`, `fmt`, `migrate` |
| `govulncheck` | **v1.11.0**, DB actualizada 2026-12-16 | análisis de alcanzabilidad |
| `sqlc` | **v1.32.0** | `generate` sobre `schema.sql` + `queries.sql`, y compilación del código generado |
| `protoc` | **34.0** | generación real de `.pb.go` y `.connect.go` |
| `protoc-gen-go` / `protoc-gen-connect-go` | v1.36.12 / v1.21.1 | plugins de generación |
| `obscura` | **v0.2.9** (`obscura-x86_64-linux`) | lectura de las release notes de go.dev como markdown |
| `ctx7` (`npx -y ctx7`) | **0.5.13**, con `npm warn EBADENGINE` (Node 20.20.2 < 22.13) | solo comprobación de arranque; **no se usó como fuente de ningún dato** |
| `curl` | — | `go.dev/VERSION?m=text`, `proxy.golang.org`, `api.github.com`, raw.githubusercontent |
| `podman` / `docker` / `buildah` / `hadolint` | **no disponibles** | el `Dockerfile` no se construyó (ver limitaciones) |

## Fuentes primarias

| Fuente | Versión / fecha | Herramienta | Qué se extrajo |
|---|---|---|---|
| `https://go.dev/VERSION?m=text` | 2026-12-04 | curl | `go1.27.5` es la última estable |
| `https://go.dev/doc/go1.26` | release notes 1.26 | obscura | `new(expr)`, tipos genéricos autorreferenciales, Green Tea por defecto, `go fix` con modernizers, `crypto/hpke`, `testing/cryptotest`, `simd/archsimd` y `runtime/secret` experimentales, `goroutineleak` como experimento |
| `https://go.dev/doc/go1.27` | release notes 1.27 | obscura | métodos genéricos, `go doc pkg@versión`, `go mod tidy` con bloques consolidados, `SizeSpecializedMalloc`, `goroutineleak` GA, `encoding/json/v2`, `uuid`, `crypto/mldsa`, `httptest.NewTestServer`, `MaxHeaderValueCount`, `synctest.Sleep`, `strings.CutLast`, `slog.DiscardHandler` |
| `GOROOT/api/go1.26.txt` y `api/go1.27.txt` | go1.27.5 | lectura directa (SDK) | **lista exacta** de símbolos nuevos por paquete; base de todas las firmas citadas |
| `GOROOT/src/internal/buildcfg/exp.go` + `src/internal/goexperiment/flags.go` | go1.27.5 y tag `go1.26.0` | lectura directa + raw.githubusercontent | baseline de experimentos: 1.26 `GreenTeaGC: true`; 1.27 `+JSONv2`, `+SizeSpecializedMalloc` |
| `GOROOT/doc/go_spec.html` | go1.27.5 | lectura directa | `[Go 1.27]` en métodos genéricos y en `TypeParameters` |
| `https://raw.githubusercontent.com/golang/go/go1.26.0/src/internal/buildcfg/exp.go` | tag go1.26.0 | curl | confirmación cruzada del default de Green Tea en 1.26 |
| `git ls-remote --tags https://github.com/golang/go` | 2026-12-24 | git | ramas existentes: go1.26.11, go1.26.12, go1.27.0…go1.27.5 |
| `go doc` sobre el toolchain real | go1.27.5 | go doc | firmas verificadas: `os.Root`, `sync.WaitGroup.Go`, `testing.B.Loop`, `slog.DiscardHandler`, `runtime.GOMAXPROCS`, `httptest.NewTestServer`, `json/v2`, `jsontext`, `hpke`, `mldsa`, `uuid.NewV7`, `cryptotest`, `synctest` |
| `go tool fix help` / `go help fix` / `go tool vet help` | go1.27.5 | ejecución | lista real de modernizers (`atomictypes`, `embedlit`, `slicesbackward`, `unsafefuncs`, `waitgroupgo`, `newexpr`…) y de analyzers de vet |
| `https://proxy.golang.org/<módulo>/@latest` | consultado 2026-12-24 | curl | versión + fecha de publicación de ~50 módulos del ecosistema (tabla de salud en `ecosystem-and-pitfalls.md`) |
| `https://api.github.com/repos/<owner>/<repo>` | 2026-12-24 (9 repos, luego rate limit 403) | curl | estado `archived` y `pushed_at` de mux, httprouter, gin, echo, fiber, chi, negroni, alice |

## Fuentes secundarias / de descubrimiento

| Fuente | Fecha | Herramienta | Uso |
|---|---|---|---|
| `https://github.com/avelino/awesome-go` (README, 4 237 líneas / 3 249 entradas) | 2026-12-24 | curl (raw) | **descubrimiento y contraste**, no verdad absoluta. Entradas efectivamente consultadas y citadas: *Routers* (`chi`, `httprouter`, `mux`), *Web Frameworks* (`Echo`, `Fiber`, `Gin`), *ORM* (`GORM`, `SQLBoiler`, `bun`, `ent`), *SQL Query Builders* (`Squirrel`, `sqlc`), *Error Handling* (`go-multierror`), *Logging* (`logrus`, `zap`, `zerolog`), *Mock* (`gomock`, `mockery`, `go-sqlmock`), *Testing Frameworks* (`Testify`, `testcontainers-go`), *Configuration* (`viper`, `koanf`, `godotenv`, `envconfig`), *Caches* (`ristretto`, `go-cache`), *UUID* (`agext/uuid`), *Database Schema Migration* (`goose`, `migrate`, `atlas`), *Code Analysis* (`golangci-lint`), *Standard CLI* (`cobra`, `urfave/cli`), *Libraries for creating HTTP middleware* (`negroni`), *Actual middleware* (`Tollbooth`) |
| `https://github.com/h4ckf0r0day/obscura` (releases) | v0.2.9 | api.github.com | descarga del navegador headless usado para las release notes |

### Hallazgos de curación sobre `awesome-go` (documentados como advertencia)

- `sqlc` aparece enlazado a `github.com/kyleconroy/sqlc`; el repositorio vivo es
  `github.com/sqlc-dev/sqlc` (la herramienta instalada y usada aquí fue v1.32.0).
- `ent` aparece enlazado a `github.com/facebook/ent`; el actual es `github.com/ent/ent`.
- La sección *UUID* lista `agext/uuid`, no la opción mayoritaria; y desde Go 1.27
  existe el paquete estándar `uuid`.
- La sección *Error Handling* sigue listando `go-multierror` sin señalar que
  `errors.Join` (Go 1.20+) cubre el caso.
- `alice` y `httprouter` figuran sin marca de inactividad pese a no tener
  releases desde 2019.

## Verificaciones ejecutadas (no solo documentadas)

| Afirmación | Cómo se verificó |
|---|---|
| Métodos genéricos compilan en 1.27 | programa con `func (b Box) Map[T any]...` compilado con go1.27.5 |
| `new(expr)` funciona | `new(len("hello"))` ejecutado, imprime `5` |
| `encoding/json/v2` importable por defecto | `go run` de un programa que importa `encoding/json/v2` sin flags |
| `json/v2` desaparece con el experimento apagado | `GOEXPERIMENT=nojsonv2 go vet` → `build constraints exclude all Go files` |
| `simd/archsimd` y `runtime/secret` son experimentales | `go doc` → mismo error de build constraints |
| `goroutineleak` es GA | `pprof.Profiles()` lo lista sin ningún flag |
| `httptest.NewTestServer` + `synctest` | test real que corre en 0.00 s con `-race` |
| `os.Root` bloquea path traversal | programa que intenta `../secret.txt` y `/etc/passwd` → `path escapes from parent` |
| `MaxBytesReader` → 413 | test que verifica `*http.MaxBytesError` → `StatusRequestEntityTooLarge` |
| `GOMAXPROCS` cgroup-aware | `go doc runtime.GOMAXPROCS` (sección *Default* y *Updates*) |
| `sqlc` genera `uuid` del stdlib | `sqlc generate` + `go build` con override `import: "uuid"` |
| `sqlc` propaga comentarios al código | inspección de `internal/db/querier.go` generado |
| Connect compila con código generado real | `protoc` + `go build`/`go vet` de la plantilla |
| gRPC + health + reflexión compilan | `go build`/`go vet` de la plantilla |
| `chi/middleware.RealIP` deprecado | `golangci-lint` → `SA1019` con referencia a GHSA |
| `sloglint` kv-only/attr-only incompatibles | `golangci-lint` abortó con mensaje explícito |
| Plantillas limpias | `gofmt -l`, `go vet`, `golangci-lint run` → 0 issues; `govulncheck` → sin vulnerabilidades |
| `json` v1 vs v2 (motor) | benchmark propio, 5 ejecuciones, con y sin `GOEXPERIMENT=nojsonv2` |
| `govulncheck` distingue 3 niveles de alcanzabilidad | salida real sobre un módulo con chi+pgx+cobra+grpc: "affected by 0 / 2 in packages you import / 2 in modules you require" |
| Los 5 paquetes de plantillas están limpios | `gofmt -l`, `go build`, `go vet`, `golangci-lint` → **0 issues** en api, chi, pgx, cli, grpc y connect |
| `sqlc generate` reproducible con los ficheros finales | borrado de `internal/` + regeneración + `go build` OK |
| `make` targets operativos | `fmt-check`, `test`, `race`, `cover`, `build` (binario estático), `fix-check`, `vuln` ejecutados |
| Binario estático | `file bin/app` → `statically linked, stripped` |

## Limitaciones declaradas (sin verificar por ejecución)

1. **`Dockerfile` distroless:** no se construyó (sin podman/docker/buildah en el
   entorno). Revisado contra la documentación de distroless; el requisito
   previo (binario estático) sí se validó.
2. **`compose.yaml` y los manifiestos de Kubernetes** citados en
   `deployment-containers.md`: fragmentos documentados, no aplicados en un
   clúster.
3. **Postgres real:** `sqlc` se ejecutó y el código generado compila, pero no
   se ejecutaron consultas contra una base de datos viva (`sqlc vet` tampoco se
   validó contra un DSN). Las afirmaciones sobre `pgx` provienen de su
   documentación y de la compilación de la plantilla, no de un servidor real.
4. **`testcontainers-go`, `goose`, `atlas`:** versiones y fechas verificadas en
   el proxy; no ejecutados.
5. **CVE concretos:** no se afirma ninguno específico; la herramienta para eso
   es `govulncheck` contra la DB del día. Las referencias GHSA de `chi.RealIP`
   provienen del mensaje de `staticcheck` en v5.5.0.
6. **Benchmarks:** medidos en una VM de 2 vCPU; sirven para comparar entre sí en
   ese entorno, no como cifras absolutas de tu hardware.
7. **`ctx7`:** arrancó con warning de engine; no se usó para ningún dato de esta
   skill.
8. **`make build` en la raíz del módulo de verificación:** falla con "no Go files"
   porque allí las plantillas viven en subpaquetes; se validó dentro de un
   paquete `main`, que es su uso real.
9. **`govulncheck` sobre el módulo con chi+pgx+cobra+grpc:** informa de 2
   vulnerabilidades en paquetes importados y 2 en módulos requeridos que el
   código no llama. No se listan sus IDs aquí a propósito: la DB cambia a diario
   y la salida de tu `govulncheck` del día es la fuente correcta.
