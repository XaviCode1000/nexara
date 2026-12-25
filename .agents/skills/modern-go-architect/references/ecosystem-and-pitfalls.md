# Ecosistema y trampas: error común → por qué falla en producción → alternativa moderna

> **Cómo se construyó esta página.** No es un volcado de `awesome-go`: se
> tomaron las entradas relevantes de
> [avelino/awesome-go](https://github.com/avelino/awesome-go) (secciones
> *Routers*, *Web Frameworks*, *ORM*, *SQL Query Builders*, *Error Handling*,
> *Logging*, *Mock*, *Testing Frameworks*, *Configuration*, *Caches*, *UUID*,
> *Database Schema Migration*, *Code Analysis*), se comprobó la **fecha de la
> última release** de cada módulo contra `proxy.golang.org` y se contrastó con
> el comportamiento real de la stdlib de Go 1.26/1.27 en este entorno.
>
> Conclusión de fondo: **las listas de "awesome" envejecen**. `awesome-go`
> todavía enlaza `sqlc` a `kyleconroy/sqlc` (hoy `sqlc-dev/sqlc`) y `ent` a
> `facebook/ent` (hoy `ent/ent`). Ninguna lista es una fuente de verdad sobre
> qué está mantenido: eso se verifica con el proxy de módulos y con las release
> notes oficiales.

## Tabla de salud verificada (proxy.golang.org, 2026-12-24)

| Módulo | Última release | Estado | Veredicto |
|---|---|---|---|
| `github.com/go-chi/chi/v5` | v5.5.0 · 2026-10-14 | activo | recomendado |
| `github.com/labstack/echo/v4` | v4.16.6 · 2026-11-20 | activo | correcto |
| `github.com/gin-gonic/gin` | v1.12.0 · 2026-02-28 | activo | correcto |
| `github.com/gofiber/fiber/v3` | v3.8.0 · 2026-12-14 | activo | solo si aceptas no-`net/http` |
| `github.com/gorilla/mux` | v1.8.1 · **2023-10-18** | mantenimiento | superado por `net/http`/chi |
| `github.com/julienschmidt/httprouter` | v1.3.0 · **2019-09-29** | parado | no usar en proyecto nuevo |
| `github.com/justinas/alice` | v1.2.0 · **2019-11-05** | parado | encadenar middleware son 15 líneas |
| `github.com/jackc/pgx/v5` | v5.13.0 · 2026-11-11 | activo | recomendado |
| `github.com/jmoiron/sqlx` | v1.4.0 · **2024-04-15** | estable/maduro | válido, pero pgx lo cubre |
| `gorm.io/gorm` | v1.31.2 · 2026-06-22 | activo | no para dominio complejo |
| `entgo.io/ent` | v0.14.6 · 2026-03-17 | activo | correcto si querías ent |
| `github.com/Masterminds/squirrel` | v1.5.4 · **2023-03-17** | parado | usa sqlc o SQL explícito |
| `github.com/pkg/errors` | v0.9.1 · **2020-01-14** | obsoleto | `errors.Join`, `%w` (Go 1.20+) |
| `github.com/hashicorp/go-multierror` | v1.1.1 · **2021-03-11** | obsoleto | `errors.Join` |
| `golang.org/x/xerrors` | 2024-09 | deprecado | errores de la stdlib |
| `github.com/sirupsen/logrus` | v1.10.2 · 2026-08-25 | mantenimiento | `log/slog` |
| `go.uber.org/zap` | v1.28.0 · 2026-04-28 | activo | válido vía `slog` handler |
| `github.com/rs/zerolog` | v1.35.1 · 2026-04-20 | activo | válido vía `slog` handler |
| `github.com/golang/mock` | v1.6.0 · **2021-06-11** | archivado | `go.uber.org/mock` v0.6.0 |
| `github.com/vektra/mockery/v2` | v2.53.8 · 2026-10-16 | activo | alternativa a gomock |
| `github.com/stretchr/testify` | v1.12.1 · 2026-08-17 | activo | recomendado |
| `github.com/testcontainers/testcontainers-go` | v0.45.0 · 2026-11-05 | activo | recomendado |
| `github.com/ory/dockertest/v3` | v3.12.0 · 2025-03-12 | activo | alternativa ligera |
| `github.com/google/uuid` | v1.6.0 · **2024-01-23** | congelado de facto | paquete **`uuid` de la stdlib (1.27)** |
| `github.com/satori/go.uuid` | v1.2.0 · **2018-01-03** | abandonado | nunca |
| `github.com/kelseyhightower/envconfig` | v1.4.0 · **2019-05-24** | parado | `os.Getenv` + validación propia |
| `github.com/joho/godotenv` | v1.5.1 · 2023-02-05 | estable | solo para desarrollo local |
| `github.com/spf13/viper` | v1.21.0 · 2025-09-08 | activo | encapsulado, no global |
| `github.com/knadh/koanf/v2` | v2.4.1 · 2026-10-18 | activo | recomendado si quieres config por capas |
| `github.com/pressly/goose/v3` | v3.30.2 · 2026-11-25 | activo | recomendado |
| `github.com/golang-migrate/migrate/v4` | v4.20.1 · 2026-09-09 | activo | válido |
| `ariga.io/atlas` | v1.4.0 · 2026-11-17 | activo | si quieres diff declarativo |
| `github.com/patrickmn/go-cache` | v2.1.0 · **2017-07-22** | abandonado | `sync.Map`/mapa+mutex |
| `github.com/dgraph-io/ristretto/v2` | v2.4.2 · 2026-07-07 | activo | caché con límite de memoria |
| `github.com/ulule/limiter/v3` | v3.11.2 · **2023-05-24** | parado | `golang.org/x/time/rate` |
| `github.com/golangci/golangci-lint` | v2.16.0 · 2026-12-09 | activo | fijado en esta skill |

## Trampas, una por una

### 1. `chi/middleware.RealIP` para "obtener la IP real"
- **Por qué falla en producción:** está **deprecado en chi v5.5.0** con avisos
  de seguridad (GHSA-3fxj-6jh8-hvhx y relacionados). Reescribe `r.RemoteAddr`
  con el valor de `X-Forwarded-For` / `True-Client-IP` **sin comprobar** que la
  petición venga de tu proxy. Cualquiera puede falsificar su IP: se rompen
  rate limits, listas de bloqueo y auditorías.
- **Cómo se detectó aquí:** `golangci-lint` lo marcó como `SA1019` al compilar
  la plantilla, y la plantilla lo eliminó.
- **Alternativa:** ignora `X-Forwarded-For` salvo que la petición llegue de un
  CIDR de proxies propios; en ese caso parsea la cadena de derecha a izquierda y
  quédate con la primera IP no confiable. Log del `RemoteAddr` real, siempre.

### 2. Router abandonado por inercia (`httprouter`, `gorilla/mux`, `alice`)
- **Por qué falla:** `httprouter` no tiene release desde **2019**; `gorilla/mux`
  desde **2023-10** y está en modo mantenimiento; `alice` desde **2019**. No
  recibirán soporte para cambios de la stdlib (por ejemplo, la semántica de
  `ServeMux` con métodos de 1.22+, los nuevos perfiles de pprof o los cambios
  de `net/http` en `MaxHeaderValueCount` de 1.27).
- **Alternativa:** `net/http` ServeMux (patrones `"GET /items/{id}"`) o chi
  v5.5.0. Encadenar middleware son 15 líneas y cero dependencias.

### 3. `pkg/errors` y `go-multierror` en código nuevo
- **Por qué falla:** `pkg/errors` (última release **2020**) y `go-multierror`
  (**2021**) resolvían problemas que la stdlib ya resolvió: `%w`, `errors.Is`,
  `errors.As` (1.13) y `errors.Join` (1.20). Mantenerlos añade una capa de
  wrapping que interactúa mal con `errors.Is` de terceros.
- **Alternativa:** envuelve con `%w`, agrupa con `errors.Join`, define
  centinelas con `errors.New` y tipos de error cuando necesites datos.

### 4. `golang/mock` (archivado) y mocks generados por defecto
- **Por qué falla:** `github.com/golang/mock` está **archivado** (última
  release 2021-06). Además, generar mocks para todo produce tests que verifican
  *llamadas* en lugar de *comportamiento*: refactorizas sin cambiar
  comportamiento y se rompen 30 tests.
- **Alternativa:** fake escrito a mano (10-30 líneas) para la mayoría de casos;
  `go.uber.org/mock` v0.6.0 solo si ya tienes interfaces anchas.

### 5. `logrus` (o cualquier logger) en código nuevo
- **Por qué falla:** logrus sigue recibiendo parches (v1.10.2, 2026-08) pero es
  mantenimiento; y cualquier logger externo te obliga a dos APIs de logging si
  una dependencia usa `slog`.
- **Alternativa:** `log/slog` (stdlib desde 1.21). Si necesitas zap o zerolog
  por su rendimiento, usa sus **handlers de slog** (`slog-zap`, `slog-zerolog`
  aparecen en la sección *Logging* de awesome-go): mantienes una sola API.

### 6. `automaxprocs` en contenedores con Go 1.25+
- **Por qué falla:** ya no hace falta y puede **empeorar** el rendimiento si
  fija un valor por debajo del real. Verificado con `go doc runtime.GOMAXPROCS`:
  el runtime deriva el default de los CPUs lógicos, la máscara de afinidad y la
  cuota de CPU del cgroup, y **lo actualiza periódicamente**; se controla con
  `GODEBUG=containermaxprocs` / `updatemaxprocs` y `runtime.SetDefaultGOMAXPROCS()`.
- **Alternativa:** eliminar la dependencia. Si tu `go.mod` declara `go 1.24` o
  menos, sube el lenguaje y entonces se activa el comportamiento nuevo.

### 7. `GOMEMLIMIT` igual al límite del pod
- **Por qué falla:** `GOMEMLIMIT` es un límite *soft* del heap. Si lo igualas al
  límite del contenedor, el kernel mata el proceso por OOM antes de que el GC
  reaccione: el runtime necesita margen para stacks, cgo y metadata.
- **Alternativa:** `GOMEMLIMIT ≈ 0,8 × límite del pod`, y medir con el perfil
  `heap`.

### 8. `http.Client` sin timeout o `http.DefaultClient` para URLs externas
- **Por qué falla:** el timeout por defecto es **cero** (infinito). Un servidor
  que no responde te deja goroutines colgadas hasta agotar memoria; y el
  `Transport` por defecto es global y compartido, así que una fuga de
  conexiones afecta a todo el proceso.
- **Alternativa:** cliente propio con `Timeout`, `DialContext` con timeout,
  `TLSHandshakeTimeout`, `ResponseHeaderTimeout`, límite de redirects y
  validación de host (SSRF). Ver `security-and-supply-chain.md`.

### 9. `http.Server` sin `ReadHeaderTimeout`
- **Por qué falla:** el valor por defecto de `ReadTimeout`/`ReadHeaderTimeout`
  es 0 = **sin límite**. Slowloris abre miles de conexiones y las mantiene vivas
  con un byte por minuto: el servidor se queda sin descriptores.
- **Alternativa:** `ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`,
  `IdleTimeout` y, en 1.27, `MaxHeaderValueCount` si quieres bajar el default 500.

### 10. `io.ReadAll(r.Body)` sin límite
- **Por qué falla:** un POST de 2 GB se materializa en memoria (o en disco
  temporal) antes de que tu código lo vea. Es un DoS de un solo paquete.
- **Alternativa:** `http.MaxBytesReader(w, r.Body, 1<<20)` y mapear
  `*http.MaxBytesError` a 413. **Verificado en esta sesión:** el primer intento
  devolvía 400 porque el cuerpo de prueba era inválido antes de alcanzar el
  límite; el test correcto usa un JSON válido y grande, y comprueba 413.

### 11. `encoding/json/v2` como "optimización" sin medir
- **Por qué falla:** en Go 1.27 `encoding/json` **ya usa el motor v2** por
  defecto, así que "migrar a v2" no cambia el motor: cambia el **contrato**
  (rechaza UTF-8 inválido y nombres duplicados). Y el motor nuevo no es más
  rápido en todo: medido aquí, `Marshal` empeoró ~46 % (~2 067 → ~3 023 ns/op)
  mientras `Unmarshal` mejoró ~31 % (~9 225 → ~6 398 ns/op).
- **Cómo se detectó:** benchmark propio con `GOEXPERIMENT=nojsonv2` para aislar
  el motor.
- **Alternativa:** mide tu payload. Si dominan las respuestas (marshal), no
  asumas mejora; si dominan las entradas (unmarshal), probablemente ganes. Y
  prueba la compatibilidad del contrato con clientes reales antes de desplegar.

### 12. `google/uuid` en proyectos con Go 1.27
- **Por qué falla:** no "falla", pero es una dependencia innecesaria:
  `github.com/google/uuid` está congelado de facto (última release 2024-01) y
  desde Go 1.27 existe el **paquete estándar `uuid`** (`NewV4`, `NewV7`,
  `Parse`). Además, la entrada *UUID* de awesome-go apunta a `agext/uuid`, que
  no es lo que la mayoría usa: prueba de que las listas no son normativas.
- **Alternativa:** `import "uuid"` (stdlib, 1.27+). **Verificado:** `sqlc`
  puede generar código que lo use — con el override `db_type: "uuid"` →
  `go_type: {import: "uuid", type: "UUID"}`, el código generado importa `uuid`
  de la stdlib y compila sin `google/uuid`.

### 13. `satori/go.uuid`
- **Por qué falla:** última release **2018**; el proyecto está abandonado y
  tenía problemas conocidos de generación de UUID v1. Es una dependencia
  transitiva que conviene cazar.
- **Alternativa:** stdlib `uuid` (1.27+) o `gofrs/uuid/v5` (v5.5.1, 2026-08).

### 14. ORM para todo (`GORM`/`ent` en el núcleo del dominio)
- **Por qué falla:** el esquema es el corazón del negocio y el ORM lo esconde.
  Las consultas problemáticas (N+1, `SELECT *`, falta de índice) no se ven en el
  código, y las migraciones automáticas en producción son un riesgo serio.
- **Alternativa:** `sqlc` (v1.32.0) + `pgx` (v5.13.0): SQL revisable, tipos
  generados, cero reflexión en runtime. ORM solo en CRUD administrativo simple.

### 15. `SELECT *` y `rows.Err()` olvidado
- **Por qué falla:** `SELECT *` acopla tu struct al esquema (una columna nueva
  rompe el `Scan`), y no comprobar `rows.Err()` tras el bucle oculta errores de
  red a mitad de lectura: devuelves datos parciales como si fueran completos.
- **Alternativa:** columnas explícitas siempre; `pgx.CollectRows` (que ya
  propaga el error) o `if err := rows.Err(); err != nil` obligatorio.

### 16. Comparar errores de Postgres con strings
- **Por qué falla:** `strings.Contains(err.Error(), "duplicate key")` depende del
  idioma del servidor y de la versión. En producción, con `lc_messages` distinto
  al de tu máquina, la detección deja de funcionar en silencio.
- **Alternativa:** `errors.As(err, &pgErr)` y `pgErr.Code` (`23505` unicidad,
  `40001` serialización, `23503` FK).

### 17. `sync.Pool` "por si acaso"
- **Por qué falla:** añade complejidad, conserva memoria más tiempo y, si
  olvidas resetear el objeto, produce bugs difíciles. Para objetos pequeños el
  GC es más eficiente.
- **Alternativa:** úsalo solo si `pprof` (perfil `allocs`) demuestra que esa
  asignación domina, y con buffers de vida corta (`[]byte` grandes).

### 18. `time.Sleep` como sincronización en tests
- **Por qué falla:** es la causa nº 1 de tests intermitentes: en CI lento el
  sleep es corto, en local es largo, y el test "a veces" falla.
- **Alternativa:** `testing/synctest` (reloj falso determinista) +
  `httptest.NewTestServer` (red en memoria). **Verificado:** un test de timeout
  de 1 s corre en **0.00 s** reales y pasa con `-race`.

### 19. `golangci-lint` con `latest` y configs heredadas de v1
- **Por qué falla:** el esquema cambió en v2 (`linters-settings` → `linters.settings`,
  `run.skip-*` eliminado, `version: "2"`). Una config v1 en un binario v2 falla
  al arrancar en CI, y `latest` puede romper la build de un día para otro.
- **Alternativa:** fija la versión (`v2.16.0`), usa `golangci-lint config verify`
  y migra con `golangci-lint migrate`.
- **Extra verificado:** en v2.16, `sloglint` con `kv-only: true` **y**
  `attr-only: true` a la vez hace fallar el linter ("Options.KeyValuePairsOnly
  and Options.AttributesOnly are incompatible"). Hay que elegir uno.

### 20. Caches sin límite ni expiración (`patrickmn/go-cache`)
- **Por qué falla:** última release **2017**; y un mapa que crece sin límite es
  un OOM con temporizador. En Go, el GC no te salva de una caché que retiene
  referencias.
- **Alternativa:** mapa + `sync.RWMutex` con TTL y tamaño máximo propio (30
  líneas, testeable) o `ristretto` v2.4.2 si necesitas política de admisión y
  límite por bytes.

### 21. Rate limiting con librería parada (`ulule/limiter` v3.11.2, 2023)
- **Por qué falla:** no recibe mantenimiento y añade un backend (Redis) para algo
  que muchas veces se resuelve en proceso.
- **Alternativa:** `golang.org/x/time/rate` (token bucket, stdlib extendida) para
  límites por instancia; en el borde (ingress/mesh) para límites globales.

### 22. Interfaces grandes "para mockear"
- **Por qué falla:** un `UserRepository` de 14 métodos obliga a cada fake a
  implementar 14 métodos y a cada cambio de firma a tocar 5 ficheros. Es el
  síntoma de haber definido la interfaz en el paquete equivocado.
- **Alternativa:** interfaces pequeñas definidas por el consumidor (1-3 métodos).
  `containedctx` + revisión de PR detectan los casos raros.

### 23. Confiar en una lista `awesome-*` como fuente de verdad
- **Por qué falla:** se demostró en esta misma sesión: enlaces obsoletos
  (`sqlc` → `kyleconroy/sqlc`, `ent` → `facebook/ent`), proyectos con 7 años sin
  release listados junto a otros activos, y entradas que no son la opción
  mayoritaria (`agext/uuid` en la sección *UUID*).
- **Alternativa:** usa la lista para **descubrir**, y verifica salud con
  `proxy.golang.org/<módulo>/@latest` (versión + fecha) y con las release notes
  oficiales de Go. Ese es exactamente el método con el que se construyó esta
  página.

## Cómo reutilizar esta página en una auditoría

1. Genera la lista de dependencias directas:
   ```bash
   go list -m -f '{{if not .Indirect}}{{.Path}} {{.Version}}{{end}}' all
   ```
2. Para cada una, consulta `https://proxy.golang.org/<ruta>/@latest` y compara
   fechas. Más de 3 años sin release = candidata a reemplazo o a "congelada con
   justificación escrita".
3. Cruza con la tabla de salud de arriba: si coincide con una trampa conocida,
   aplica la alternativa indicada.
4. Anota el resultado en el informe de auditoría (ver `audit-checklist.md`).
