# Concurrencia y fiabilidad: ciclo de vida antes que velocidad

> El 90 % de los incidentes de concurrencia en Go no son condiciones de carrera
> exóticas: son goroutines sin dueño, contexts que no se propagan y cierres sin
> orden. Esta página ataca eso.

## 1. Reglas que no se negocian

1. **Toda goroutine tiene un dueño y una forma de terminar.** Si no puedes
   escribir en una frase cuándo termina, no la lances.
2. **`context.Context` es el primer parámetro**, nunca un campo de struct
   (`containedctx` lo detecta), nunca `context.TODO()` en código que ya tiene uno.
3. **Quien crea el canal, lo cierra.** Nadie más.
4. **El emisor cierra; el receptor no.** Cerrar en el receptor es un panic en
   potencia esperando su turno.
5. **Sin `time.Sleep` como sincronización.** Es la causa nº 1 de tests
   inestables y de bugs que "desaparecen" en producción.

## 2. `errgroup`: el patrón por defecto para N tareas

```go
import "golang.org/x/sync/errgroup"

func (s *Service) LoadAll(ctx context.Context, ids []int64) ([]Order, error) {
    g, ctx := errgroup.WithContext(ctx)      // ctx se cancela al primer error
    g.SetLimit(8)                            // backpressure: máximo 8 en vuelo

    results := make([]Order, len(ids))
    for i, id := range ids {
        g.Go(func() error {
            o, err := s.store.Get(ctx, id)
            if err != nil {
                return fmt.Errorf("pedido %d: %w", id, err)
            }
            results[i] = o                   // cada goroutine escribe su índice: sin locks
            return nil
        })
    }
    if err := g.Wait(); err != nil {
        return nil, err
    }
    return results, nil
}
```

Por qué esto y no un `sync.WaitGroup` a mano:
- propaga el primer error y **cancela** el resto;
- `SetLimit` evita lanzar 10 000 goroutines contra la base de datos;
- escribir por índice evita el mutex y las carreras.

**Trampa:** `g.Go` con variables de bucle capturadas. Desde Go 1.22 cada
iteración tiene su propia variable, así que `for _, id := range ids` es seguro
—pero si tu `go.mod` declara `go 1.21` o anterior, **no lo es**. `copyloopvar`
actúa como red de seguridad.

### `WaitGroup.Go` (Go 1.25+)
Cuando no necesitas propagar errores ni límite:

```go
var wg sync.WaitGroup
for _, id := range ids {
    wg.Go(func() { process(id) })   // añade + lanza + Done en una llamada
}
wg.Wait()
```
Frontalmente más simple y elimina el clásico `wg.Add(1)` olvidado (que
`go vet`'s `waitgroup` detecta, y `go fix` moderniza a esta forma).

**Cuándo NO usar `errgroup`:** si las tareas deben seguir tras un fallo
(recopilar resultados parciales), usa un `WaitGroup` y acumula errores con
`errors.Join`.

## 3. Canales vs `sync` — la tabla que resuelve discusiones

| Situación | Herramienta | Por qué |
|---|---|---|
| Contador, flag, estado compartido simple | `sync/atomic` | 1 instrucción, sin bloqueo |
| Mapa cacheado con muchas lecturas | `sync.RWMutex` o `sync.Map` (solo si el patrón encaja) | `Map` es para claves estables y mucha lectura |
| Proteger un struct de negocio | `sync.Mutex` | simple, predecible, fácil de razonar |
| Pasar datos entre etapas (pipeline) | canales | el canal **es** la interfaz entre etapas |
| Notificar un evento a varios | `close(canal)` + broadcast | cierre = señal de "terminado" |
| Distribuir trabajo a N workers | canal + `errgroup.SetLimit` | backpressure natural |
| Esperar a que terminen N tareas | `WaitGroup` / `errgroup` | es exactamente su trabajo |
| Deduplicar peticiones concurrentes idénticas | `singleflight` | colapsa N llamadas en 1 |

**Regla:** usa canales para **transferir propiedad** de datos; usa mutex para
**compartir estado**. Un `Mutex` que protege un struct es más fácil de revisar
que un canal con dos goroutines y un `select` de cuatro ramas.

```go
// MAL: canal usado como mutex (más lento, más código, más frágil)
mu := make(chan struct{}, 1)
mu <- struct{}{}
counter++
<-mu

// BIEN
var mu sync.Mutex
mu.Lock(); counter++; mu.Unlock()

// AÚN MEJOR si solo incrementas
var counter atomic.Int64
counter.Add(1)
```

## 4. Cierre ordenado: el patrón completo

```go
func (s *Worker) Run(ctx context.Context) error {
    g, ctx := errgroup.WithContext(ctx)
    g.Go(func() error { return s.consume(ctx) })
    g.Go(func() error { return s.flushPeriodically(ctx, 5*time.Second) })
    return g.Wait()   // vuelve cuando ctx se cancela o algo falla
}

func (s *Worker) consume(ctx context.Context) error {
    for {
        select {
        case <-ctx.Done():
            return ctx.Err()          // cancelación normal, no error de negocio
        case msg, ok := <-s.in:
            if !ok { return nil }     // canal cerrado: fin normal
            if err := s.handle(ctx, msg); err != nil { return err }
        }
    }
}
```

Nota sobre `ctx.Err()` en el retorno: si el llamador distingue "cancelado" de
"fallo", no lo envuelvas con `%w` en un error de negocio; y no lo trates como
alarma en los logs (`errors.Is(err, context.Canceled)`).

**Nunca** hagas `defer cancel()` sin usar el ctx resultante, ni crees un
`context.WithTimeout` dentro de un bucle sin cancelarlo (`fatcontext` lo detecta:
es una fuga de memoria silenciosa).

## 5. Fugando goroutines: cómo se detecta en 1.27

Tres niveles, de menos a más caro:

```go
// 1. En tests: cuenta de goroutines (aproximado, pero barato)
before := runtime.NumGoroutine()
runThing(t)
time.Sleep(50 * time.Millisecond)      // margen para que terminen
if after := runtime.NumGoroutine(); after > before {
    t.Fatalf("fuga: %d -> %d goroutines", before, after)
}

// 2. El perfil goroutineleak (GA en 1.27): detecta las imposibles de desbloquear
f, _ := os.Create("leak.pprof")
defer f.Close()
_ = pprof.Lookup("goroutineleak").WriteTo(f, 0)

// 3. uber-go/goleak en TestMain: falla el test si quedan goroutines
```

**Límite honesto del perfil `goroutineleak`:** se basa en alcanzabilidad. Si la
primitiva que bloquea la goroutine es alcanzable desde una global o desde una
goroutine viva, no la reporta. Y al revés: un worker deliberadamente dormido
puede aparecer si nada lo referencia.

## 6. `singleflight`: la caché de peticiones en vuelo

```go
import "golang.org/x/sync/singleflight"

type Cache struct {
    sf   singleflight.Group
    store Store
}

func (c *Cache) Get(ctx context.Context, id int64) (Order, error) {
    v, err, _ := c.sf.Do(strconv.FormatInt(id, 10), func() (any, error) {
        return c.store.Get(ctx, id)
    })
    if err != nil { return Order{}, err }
    return v.(Order), nil
}
```

Colapsa 500 peticiones simultáneas del mismo recurso en 1 consulta a la BD.
**Trampa:** si la función devuelve error, **todos** los que esperaban reciben el
mismo error; y si el primero tenía un ctx cancelado, el resultado compartido
puede ser un `context.Canceled` que no corresponde a los demás. Úsalo para
lecturas idempotentes y de corta duración.

## 7. Detección de carreras: no es opcional

```bash
go test -race ./...              # en local y en CI, siempre
go test -race -count=5 ./...     # más probabilidad de pillar la intermitente
```

`-race` cuesta ~10× CPU y 5-10× memoria: por eso no se usa en producción,
pero **sí** en todos los tests de un servicio concurrente. Un servicio con
goroutines y sin `-race` en CI es un servicio sin tests de concurrencia.

## 8. Checklist de revisión de concurrencia

- [ ] Cada `go func()` tiene dueño y condición de salida.
- [ ] No hay `go func()` sin `ctx` o con `context.Background()` dentro de un handler.
- [ ] Los canales los cierra el emisor; los receptores nunca.
- [ ] `select` con `<-ctx.Done()` en todos los bucles de larga vida.
- [ ] Paralelismo acotado (`SetLimit`, semáforo, pool) en todo lo que toca red o disco.
- [ ] `-race` verde, y `go test -race` está en el `Makefile`/CI.
- [ ] Sin `time.Sleep` como sincronización; en tests, `synctest` o canales de señal.
- [ ] Las goroutines de fondo se esperan antes de cerrar el proceso (`Shutdown` + `Wait`).
