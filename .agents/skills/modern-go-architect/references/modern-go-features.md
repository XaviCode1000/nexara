# Go moderno (1.24 → 1.27): qué cambió de verdad y cómo migrar

> Todo lo de esta página se comprobó **ejecutando código** con el toolchain
> `go1.27.5` y leyendo `api/go1.26.txt` / `api/go1.27.txt` del propio SDK, más
> las release notes oficiales. Donde algo no se pudo ejecutar, se dice.

## 0. Estado del ecosistema a diciembre de 2026

| Dato | Valor verificado | Cómo se comprobó |
|---|---|---|
| Última estable | `go1.27.5` (publicada 2026-12-04) | `curl https://go.dev/VERSION?m=text` |
| Ramas soportadas | 1.27.x y 1.26.x (1.26.12 es el último parche de esa rama) | `git ls-remote --tags` sobre `golang/go` + política de 2 releases |
| Token de módulo recomendado | `go 1.27` en `go.mod` para proyectos nuevos | consecuencia de que `stdversion` vet + `go mod tidy` cambian comportamiento por versión |

**Regla de política de versiones:** Go soporta las dos últimas releases menores.
Un `go.mod` con `go 1.24` hoy significa que no recibes parches de seguridad del
toolchain al construir. Revisa `go.mod` en cada auditoría.

## 1. Go 1.26 — lo que realmente llegó

### Lenguaje
- **`new(expr)`**: `new` acepta una expresión y devuelve `*T`.
  Verificado compilando `p := new(len("hello"))` → imprime `5`.
  ```go
  type Person struct {
      Name string `json:"name"`
      Age  *int   `json:"age,omitempty"` // nil si se desconoce
  }
  // mal (Go <= 1.25): dos líneas y una variable temporal
  //   age := yearsSince(born); p := Person{Age: &age}
  // bien (Go 1.26+):
  p := Person{Age: new(yearsSince(born))}
  ```
  **Cuándo NO usarlo:** si la expresión tiene efectos secundarios o es larga,
  una variable con nombre comunica mejor la intención. `new(f())` oculta que
  se está llamando a algo.

- **Tipos genéricos autorreferenciales**: se levantó la restricción de que un
  tipo genérico no pudiera referirse a sí mismo en su lista de parámetros.
  ```go
  // Requires Go 1.26+
  type Adder[A Adder[A]] interface{ Add(A) A }
  func algo[A Adder[A]](x, y A) A { return x.Add(y) }
  ```
  Es una técnica de biblioteca (F-bounded polymorphism). En código de negocio
  suele ser una señal de que estás sobreabstrayendo.

### Runtime
- **Green Tea GC activo por defecto.** Confirmado leyendo
  `src/internal/buildcfg/exp.go` del tag `go1.26.0`: `GreenTeaGC: true` en la
  baseline. Se podía desactivar con `GOEXPERIMENT=nogreenteagc` (opt-out
  previsto para desaparecer).
  Qué implica para ti: no hay acción; sí explica cambios de perfil de memoria
  al subir de 1.25 a 1.26. **Vuelve a medir tus benchmarks de GC.**
- **`goroutineleak` como experimento** (`GOEXPERIMENT=goroutineleakprofile`).

### Herramientas
- **`go fix` reescrito**: ahora es el hogar de los *modernizers*, construidos
  sobre el framework de análisis de `go vet`, más un inliner de código fuente
  que aplica directivas `//go:fix inline`.

### Biblioteca
- `crypto/hpke` (RFC 9180, con soporte post-cuántico ML-KEM).
- `testing/cryptotest.SetGlobalRandom(t, seed)` para tests deterministas.
- `log/slog.NewMultiHandler`, `errors.AsType[T]`, `reflect` iteradores.
- `crypto/ecdsa` deja de exponer campos `D`, `X`, `Y` (deprecados).

## 2. Go 1.27 — lo que realmente llegó

### Lenguaje (verificado compilando)
- **Métodos genéricos.** Un método puede declarar sus propios parámetros de tipo.
  La spec lo marca `[Go 1.27]` y compila:
  ```go
  // Requires Go 1.27+
  type Box struct{ v []int }

  func (b Box) Map[T any](f func(int) T) []T {
      out := make([]T, len(b.v))
      for i, x := range b.v { out[i] = f(x) }
      return out
  }
  ```
  **Límites:** los métodos de **interfaces** no pueden declarar parámetros de
  tipo, y un método genérico **no puede implementar** un método de interfaz.
  Esto tiene consecuencia de diseño: si tu abstracción necesita polimorfismo
  en el método, sigue usando funciones genéricas de paquete.
- Claves de literal de struct pueden ser cualquier selector válido
  (`Outer{Inner.Field: 1}`), no solo el nombre del campo de primer nivel.
- Inferencia de tipos en asignación de funciones genéricas generalizada.

### Runtime
- **Asignación con rutinas especializadas por tamaño** (`SizeSpecializedMalloc`,
  activo en la baseline de 1.27): hasta 30 % menos coste en asignaciones < 80 B,
  ~1 % global, +60 KB de binario. Se desactiva con
  `GOEXPERIMENT=nosizespecializedmalloc` (previsto desaparecer en 1.28).
- **Perfil `goroutineleak` GA.** Comprobado: `pprof.Profiles()` sin ningún flag
  lista `allocs, block, goroutine, goroutineleak, heap, mutex, threadcreate`.
  También en `/debug/pprof/goroutineleak`.
- `asynctimerchan` **eliminado**: los canales de `time` son siempre síncronos.

### Herramientas
- `go doc paquete@versión` (verificado: `go doc golang.org/x/sync/errgroup@latest`).
- `go doc -ex` para listar ejemplos ejecutables.
- `go test` ejecuta el check `stdversion` de vet por defecto: te avisa si usas
  un símbolo más nuevo que el `go` de tu `go.mod`.
- `go mod tidy` **consolida bloques `require`** duplicados para módulos con
  `go 1.27+`: como máximo un bloque directo y uno indirecto.
- Nuevos modernizers (`atomictypes`, `embedlit`, `slicesbackward`,
  `unsafefuncs`); `waitgroup` renombrado a `waitgroupgo`; `fmtappendf` eliminado.

### Biblioteca (confirmado en `api/go1.27.txt`)
- `encoding/json/v2` + `encoding/json/jsontext`, **y `encoding/json` pasa a
  usar el motor v2**. Verificado: importar `encoding/json/v2` compila sin
  flags; con `GOEXPERIMENT=nojsonv2` **deja de compilar**
  (`build constraints exclude all Go files`), lo que confirma que la presencia
  del paquete está atada al experimento, activo por defecto.
- `crypto/mldsa` (FIPS 204) + soporte ML-DSA en `crypto/tls` y `crypto/x509`.
- **Paquete estándar `uuid`** (`uuid.NewV4`, `NewV7`, `Parse`, `MustParse`).
  Verificado también que `sqlc` puede apuntar a él (ver
  `postgres-pgx-sqlc.md`).
- `net/http/httptest.NewTestServer(t, handler)`: servidor sobre red en memoria,
  compatible con `testing/synctest`. Verificado con un test real.
- `testing/synctest.Sleep`, `net/http.Server.MaxHeaderValueCount` (default 500),
  `strings.CutLast` / `bytes.CutLast`, `url.URL.Clone`, `math/rand/v2.Rand.N`,
  `hash/maphash.ComparableHasher`, `log/slog.DiscardHandler`.

## 3. Estable vs experimental — tabla que evita desastres en producción

| Feature | Estado dic 2026 | Cómo se activa | ¿Producción? |
|---|---|---|---|
| Métodos genéricos | Estable (1.27) | nada | Sí |
| `new(expr)` | Estable (1.26) | nada | Sí |
| Green Tea GC | Estable, default (1.26) | nada | Sí |
| `encoding/json/v2` | Estable, default (1.27) | nada | Sí, con test de compatibilidad |
| `goroutineleak` pprof | Estable (1.27) | nada | Sí |
| `uuid`, `crypto/mldsa`, `crypto/hpke` | Estable (1.27/1.26) | nada | Sí |
| `httptest.NewTestServer` | Estable (1.27) | nada | Sí (tests) |
| `simd/archsimd` | **Experimental** | `GOEXPERIMENT=simd` | No |
| `runtime/secret` | **Experimental** | `GOEXPERIMENT=runtimesecret` | No |
| `SizeSpecializedMalloc` | Default, opt-out | `GOEXPERIMENT=nosizespecializedmalloc` | Sí (default) |

Comprobación de lo experimental, hecha en el SDK:
```
$ go doc simd/archsimd
doc: package simd/archsimd: build constraints exclude all Go files
$ go doc runtime/secret
doc: package runtime/secret: build constraints exclude all Go files
```

**Regla para agentes:** nunca añadas `GOEXPERIMENT` al `Dockerfile` ni al CI
sin una nota explícita de que es experimental, con fecha de revisión y plan de
salida. Un `GOEXPERIMENT` olvidado es deuda invisible: cambia el comportamiento
del binario y no aparece en `go.mod`.

## 4. Migración segura: orden recomendado

```bash
# 1. Línea base antes de tocar nada
go test ./... -race -count=1 && go vet ./... && govulncheck ./...

# 2. Subir el toolchain, no el lenguaje
go get go@1.27.5 toolchain@go1.27.5

# 3. Ver el diff que proponen los modernizers, sin aplicarlo
go fix -diff ./...

# 4. Aplicar y revisar como si fuera código de otra persona
go fix ./... && git diff

# 5. Subir el `go` del go.mod (activa stdversion y el nuevo go mod tidy)
go mod tidy && go test ./... -race
```

`go fix` toca código real: ejecútalo en una rama, no en `main`, y revisa el
diff. Los modernizers reescriben `sort.Slice` → `slices.Sort`,
`wg.Add(1)/go/wg.Done()` → `wg.Go`, `interface{}` → `any`, etc.

## 5. Anti-patrones de "código moderno"

- **Usar una feature nueva porque existe.** Métodos genéricos en un tipo que
  se usa de una sola forma: ruido. `new(expr)` con una llamada costosa:
  oscurece el coste.
- **Confundir `go 1.27` con "puedo desplegar en Go 1.27".** El `go` de
  `go.mod` es el mínimo del lenguaje; el toolchain que compila puede ser otro.
  Fija ambos en CI.
- **Activar `GOEXPERIMENT` para "ir por delante".** Es I+D, no ingeniería.
- **Migrar a `json/v2` sin probar el contrato de tu API.** v2 rechaza UTF-8
  inválido y nombres duplicados: dos clientes reales se rompen con eso.
