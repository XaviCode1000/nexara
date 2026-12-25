# Arquitectura e idiomas de Go: decisiones que envejecen bien

## 1. Layout: el mínimo que funciona

```
mi-servicio/
├── cmd/
│   └── api/
│       └── main.go          # solo cablea dependencias y arranca
├── internal/
│   ├── order/               # dominio: tipos, reglas, errores
│   │   ├── order.go
│   │   ├── service.go
│   │   └── store.go         # interfaz definida por el consumidor
│   ├── postgres/            # infraestructura: implementa internal/order.Store
│   ├── httpapi/             # transporte HTTP: handlers, DTOs, mapeo de errores
│   └── platform/            # logger, config, telemetría transversal
├── migrations/
├── go.mod
└── Makefile
```

**Por qué no `pkg/`:** `pkg/` no significa nada para el compilador y anima a
publicar cosas que deberían ser `internal/`. Si algo debe ser importable por
otros módulos, muévelo a su propio módulo con su propio `go.mod`; si no,
`internal/` te protege gratis (el compilador rechaza imports externos).

**Por qué no capas tipo Java** (`controllers/`, `services/`, `repositories/`):
acabas con paquetes que solo contienen *pasamanos*: un handler que llama a un
service que llama a un repository que llama a SQL, con el mismo struct
copiado tres veces. Agrupa por **capacidad de negocio** (`order`, `billing`,
`auth`) y deja que cada paquete tenga su handler, su servicio y su store.

**Error frecuente:** un único paquete `models` con todas las structs. Rompe la
cohesión y crea un nodo de dependencias por el que todo el mundo pasa.

## 2. Interfaces: la regla que casi nadie respeta

> "Accept interfaces, return structs." Y la interfaz se define **donde se usa**,
> no donde se implementa.

```go
// MAL: la implementación impone la interfaz (paquete postgres)
package postgres

type Store interface{ Get(context.Context, int64) (Order, error) }

type PGStore struct{ /* ... */ }
func New() *PGStore { /* ... */ }

// El consumidor ahora depende de postgres solo para declarar su dependencia.
```

```go
// BIEN: el consumidor declara lo mínimo que necesita (paquete order)
package order

type Store interface {
    Get(ctx context.Context, id int64) (Order, error)
}

type Service struct{ store Store }
func NewService(s Store) *Service { return &Service{store: s} }
```

Ventajas concretas: los tests usan un fake de 10 líneas sin mockgen, el
paquete `order` no importa nada de infraestructura, y la interfaz no crece
porque otro consumidor necesite más métodos.

**Cuándo NO usar interfaz:** si solo hay una implementación y ningún test la
sustituye, la interfaz es ceremonia. Empieza con el tipo concreto y extrae la
interfaz cuando aparezca el segundo consumidor o el primer fake.

**Interfaces grandes = deuda.** `interface{ Read, Write, Close, Sync, Stat, Name, ... }`
no es reutilizable: es un tipo concreto disfrazado.

## 3. Genéricos: cuándo sí

**Sí:**
- Contenedores y utilidades de colección (`Set[T]`, `Map[K,V]`, `Result[T]`).
- Funciones que operan sobre `[]T` sin lógica de negocio.
- Eliminar `interface{}` + type assertion en una API interna.

**No:**
- Para "polimorfismo" de comportamiento entre entidades de negocio: ahí
  quieres interfaces (y probablemente ninguna de las dos cosas).
- Cuando el tipo concreto se conoce siempre: `<T>` no aporta nada si solo se
  instancia con un tipo.
- Si el usuario de la API tiene que escribir tres constraints para llamarla.

```go
// BIEN: el consumidor no necesita saber nada de tipos
func Keys[K comparable, V any](m map[K]V) []K { /* ... */ }

// MAL: abstracción que oculta una simple suma
func Sum[T Number](xs []T) T  // úsalo solo si de verdad varías el tipo
```

Con **métodos genéricos** (Go 1.27) recuerda el límite estructural: no
pueden satisfacer un método de interfaz. Si necesitas ambos, el método debe
delegar en una función genérica.

## 4. Errores: valores con contexto, no strings

```go
// MAL 1: sin contexto, imposible de depurar
if err != nil { return err }

// MAL 2: pierde la cadena, errors.Is deja de funcionar
return fmt.Errorf("cargando pedido: %v", err)

// BIEN: envuelve con %w y añade el dato que falta
return fmt.Errorf("cargar pedido %d: %w", id, err)
```

**Cuándo NO envolver:** en el borde del sistema. Un handler HTTP no debe
devolver al cliente `pq: duplicate key value violates unique constraint`.
Ahí se **traduce** a un error de dominio o a un status code; el detalle se
loguea.

```go
var ErrNotFound = errors.New("no encontrado")     // centinela: caso esperado
type ValidationError struct{ Field, Msg string }  // tipo: lleva datos

// El llamador decide con errors.Is (centinelas) o errors.As (tipos).
if errors.Is(err, order.ErrNotFound) { /* 404 */ }
var ve *order.ValidationError
if errors.As(err, &ve) { /* 422 con ve.Field */ }
```

Cuándo usar cada uno: **centinela** si el llamador solo necesita "¿es este
caso?"; **tipo** si necesita datos del fallo. Si hay varios errores
independientes, `errors.Join` (Go 1.20+) en lugar de
`github.com/hashicorp/go-multierror` (última release 2021-03).

**Nunca** `panic` para errores esperados. `panic` es para invariantes rotas
del programador; en un servidor HTTP, `recover` en el borde y a seguir.

## 5. Configuración

```go
// BIEN: struct explícito, validado una vez, inyectado
type Config struct {
    Addr            string
    DatabaseURL     string
    ShutdownTimeout time.Duration
}

func Load() (Config, error) {
    cfg := Config{Addr: envOr("ADDR", ":8080"), /* ... */ }
    if cfg.DatabaseURL == "" {
        return Config{}, errors.New("DATABASE_URL es obligatorio")
    }
    return cfg, nil
}
```

- **Valida al arrancar y falla rápido.** Una config inválida debe matar el
  pod en el arranque, no en la primera petición de un usuario.
- **No uses `init()` para leer entorno**: hace el paquete no testeable y el
  orden de inicialización implícito.
- **12-factor**: variables de entorno en producción, fichero solo en local.
  `godotenv` (última release 2023-02) está bien para desarrollo; no lo metas en
  la imagen de producción.
- Un `viper` global (`viper.GetString` en cualquier sitio) acopla todo el
  programa a una variable global mutable. Si lo usas, encapsúlalo detrás de un
  `Load()` que devuelva un struct.

## 6. `main` delgado y cableado explícito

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
    svc := order.NewService(postgres.NewOrderStore(pool)) // 4. dominio
    srv := httpapi.NewServer(svc, log)                    // 5. transporte
    return srv.Run(ctx)                                   // 6. ciclo de vida
}
```

`func run() error` es el patrón que hace el arranque testeable y elimina los
`os.Exit` esparcidos. Ver `templates/http-server-starter.go` para la versión
completa con señales y `Shutdown`.

## 7. Tabla de decisiones rápidas

| Pregunta | Respuesta corta | Cuándo la alternativa |
|---|---|---|
| ¿Interfaz o struct concreto? | Struct concreto | Interfaz pequeña cuando hay 2+ implementaciones o un fake en tests |
| ¿Genéricos o `interface{}`? | Genéricos | Nunca `interface{}` + assertion en API interna |
| ¿Genéricos o interfaz? | Interfaz para comportamiento, genéricos para datos | — |
| ¿Canal o mutex? | Mutex para estado compartido; canal para transferir propiedad | ver `concurrency-and-reliability.md` |
| ¿`slog` o logger externo? | `slog` (stdlib, cero deps) | zap/zerolog si ya están y necesitas su ecosistema; `slog` tiene handlers para ambos |
| ¿Router propio o framework? | `net/http` ServeMux; chi al crecer | ver `web-frameworks.md` |
| ¿ORM o SQL? | SQL + `sqlc` si el esquema es el negocio | ORM solo en CRUD administrativo simple |
| ¿`pkg/`? | No | Módulo aparte si debe publicarse |
| ¿`init()`? | No | Solo en paquetes que registran un driver (y aun así, documéntalo) |

## 8. Anti-patrones que un revisor senior rechaza

1. `context.Context` guardado en un struct (lo detecta `containedctx`).
2. Logger global mutable (`log.SetOutput` en runtime).
3. Interfaces de 10 métodos "por si acaso".
4. `panic` en librerías.
5. `os.Exit` fuera de `main`.
6. Structs de dominio con tags de JSON *y* de BD *y* de validación en el mismo tipo.
7. Paquete `utils` (o `helpers`, o `common`): nombre que garantiza que crecerá sin control.
8. Retornar `interface{}` desde una API pública.
9. `time.Sleep` como sincronización.
10. Un `TODO` sin issue asociado.
