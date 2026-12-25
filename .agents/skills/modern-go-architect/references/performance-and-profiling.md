# Rendimiento y perfilado: medir antes de tocar

> Los números de esta página se midieron en este entorno (Linux x86-64,
> **2 vCPU**, Go 1.27.5). En tu máquina cambiarán: la lección no es el número,
> es el método.

## 1. El orden correcto (y el único defendible)

1. **Define el objetivo en unidades de negocio**: p99 < 200 ms, 3 000 rps,
   40 MB de RSS por pod. "Que vaya rápido" no es un objetivo.
2. **Mide la línea base** con un benchmark reproducible o carga real.
3. **Perfila** (`pprof`) para saber *dónde* se va el tiempo.
4. **Cambia una cosa**.
5. **Vuelve a medir** y compara. Si no mejora, revierte.

Cualquier PR de rendimiento sin los pasos 2 y 5 es una hipótesis disfrazada.

## 2. Benchmarks que no mienten

```go
func BenchmarkParse(b *testing.B) {
    b.ReportAllocs()          // sin esto, no ves las asignaciones
    for b.Loop() {            // Go 1.24+: sustituye a for i := 0; i < b.N; i++
        _ = Parse(input)      // b.Loop evita que el compilador optimice la llamada
    }
}
```

- `b.Loop()` (verificado con `go doc testing.B.Loop`) mantiene viva la variable
  del bucle y evita el clásico "el compilador eliminó mi benchmark".
- `-count=5` y compara medianas. Un `-count=1` en una VM compartida no es un dato.
- `-benchmem` siempre. `ns/op` sin `B/op` y `allocs/op` esconde el problema real.
- `benchstat` para comparar dos ejecuciones en lugar de mirar números a ojo.

```bash
go test -run '^$' -bench . -benchmem -count=10 ./... > old.txt
# ...cambio...
go test -run '^$' -bench . -benchmem -count=10 ./... > new.txt
benchstat old.txt new.txt
```

## 3. Caso medido: `encoding/json` v1 vs v2 en Go 1.27

Payload: struct de pedido con 8 líneas (~350 B de JSON). API `encoding/json`
(v1) en ambos casos, variando **solo el motor** con `GOEXPERIMENT=nojsonv2`.

| Operación | Motor antiguo (nojsonv2) | Motor v2 (default) | Diferencia |
|---|---|---|---|
| `Marshal` | ~2 067 ns/op · 432 B · 2 allocs | ~3 023 ns/op · 512 B · 3 allocs | **~46 % más lento** |
| `Unmarshal` | ~9 225 ns/op · 975 B · 25 allocs | ~6 398 ns/op · 650 B · 15 allocs | **~31 % más rápido** |

Mediana de 5 ejecuciones por configuración.

**Conclusiones honestas:**
- La release note dice "marshal at parity, unmarshal significantly faster".
  En **este** payload y **esta** máquina, marshal empeora claramente. No es
  una contradicción: es la prueba de que hay que medir tu caso.
- v2 gana sobre todo en `Unmarshal` (menos allocs), que es lo que hace un
  servidor que recibe JSON.
- Nota metodológica: importar `encoding/json/v2` con `GOEXPERIMENT=nojsonv2`
  **no compila** (`build constraints exclude all Go files`), así que la
  comparación se hizo con la API v1 en ambos lados.

**Qué hacer con esto:** si tu servicio está dominado por *serializar* respuestas
grandes, mide antes y después de subir a 1.27; si está dominado por *parsear*
entradas, lo más probable es que ganes.

## 4. Perfiles disponibles (y para qué sirve cada uno)

`pprof.Profiles()` en 1.27 lista exactamente:
`allocs, block, goroutine, goroutineleak, heap, mutex, threadcreate`.

| Perfil | Responde a | Cuándo mirarlo |
|---|---|---|
| `cpu` | ¿dónde se consume CPU? | latencia alta con CPU al 100 % |
| `heap` (inuse) | ¿qué retiene memoria ahora? | RSS creciente, OOMKilled |
| `allocs` | ¿qué asigna (aunque se libere)? | GC frecuente con heap estable |
| `block` | ¿quién espera en canales/mutex? | throughput bajo con CPU ociosa |
| `mutex` | contención de locks | picos de latencia, colas |
| `goroutine` | ¿cuántas goroutines y dónde están? | fugas, picos de memoria |
| `goroutineleak` | goroutines **imposibles** de desbloquear | tras tests largos o en producción |

### `goroutineleak` (nuevo, GA en 1.27)

Detecta goroutines bloqueadas en una primitiva de concurrencia que ya es
inalcanzable desde cualquier goroutine ejecutable: no *podrán* despertar nunca.

```go
// Requiere Go 1.27+ (GA). En 1.26 exigía GOEXPERIMENT=goroutineleakprofile.
import "runtime/pprof"

func dumpLeaks(path string) error {
    f, err := os.Create(path)
    if err != nil { return err }
    defer f.Close()
    return pprof.Lookup("goroutineleak").WriteTo(f, 0)
}
```

**Límite real:** al basarse en alcanzabilidad, no detecta fugas cuando la
primitiva es alcanzable por una variable global o por una goroutine viva.
No sustituye a un test que verifique el cierre de tus workers.

En tests: `go test -tags=goroutineleak` no existe; usa
`runtime.NumGoroutine()` como aserción aproximada **o** el perfil tras el test.
Para el patrón completo, ver `concurrency-and-reliability.md`.

## 5. Asignaciones: las tres victorias baratas

```go
// MAL: append sin capacidad en un bucle de tamaño conocido
var out []Item
for _, id := range ids { out = append(out, load(id)) }  // 6 reallocs con 1000 ids

// BIEN: preasignar
out := make([]Item, 0, len(ids))

// MAL: concatenación en bucle (O(n²) de copias)
var s string
for _, p := range parts { s += p }

// BIEN: strings.Builder con crecimiento previsto
var b strings.Builder
b.Grow(totalLen)
for _, p := range parts { b.WriteString(p) }
s := b.String()

// MAL: mapa sin tamaño
m := map[string]int{}

// BIEN: si conoces el orden de magnitud
m := make(map[string]int, len(items))
```

Y el cuarto, el que más importa: **evitar el trabajo**, no optimizarlo.
Cachear un cálculo, no serializar lo que nadie lee, no consultar lo que ya
tienes en memoria.

### `sync.Pool`: cuándo sí y cuándo no
- **Sí**: buffers temporales grandes y de vida corta en un hot path (ej.
  `[]byte` de 64 KB para comprimir), donde `pprof` muestra que esa asignación
  domina.
- **No**: objetos pequeños (el GC los maneja mejor), objetos con estado que
  hay que resetear a mano (fuente de bugs), o "por si acaso". Un `Pool` mal
  usado conserva memoria y añade complejidad sin ganancia medible.

## 6. Escape analysis

```bash
go build -gcflags='-m=2' ./... 2>&1 | grep -E "escapes to heap|moved to heap"
```

Si un objeto "escapes", se asigna en el heap y presiona al GC. Causas típicas:
devolver un puntero a una variable local, guardarlo en una interfaz, pasarlo a
una goroutine, o meterlo en un slice de punteros.

**Cuidado con la obsesión:** mover un `struct` de 24 B al stack ahorra
nanosegundos; hacer la API fea para lograrlo cuesta años de mantenimiento.
`fieldalignment` está desactivado a propósito en el `.golangci.yml` de esta
skill: es una optimización que se aplica en hot paths medidos, no en todo el repo.

## 7. Contenedores: `GOMAXPROCS` y `GOMEMLIMIT`

**`GOMAXPROCS` ya no hay que adivinarlo.** Verificado con
`go doc runtime.GOMAXPROCS`: el runtime toma el default de los CPUs lógicos,
la máscara de afinidad y, en Linux, la cuota de CPU del cgroup; y lo
**actualiza periódicamente** si cambia. Se controla con
`GODEBUG=containermaxprocs` y `GODEBUG=updatemaxprocs`, y se puede volver al
default con `runtime.SetDefaultGOMAXPROCS()`.

Consecuencia directa: si tu `go.mod` declara `go 1.25` o superior,
**`uber-go/automaxprocs` es redundante**. Si lo tienes, comprueba que no esté
fijando un valor por debajo del real (penaliza throughput) y considéralo
candidato a eliminación en la auditoría.

**`GOMEMLIMIT`** (Go 1.19+) es un límite *soft* de memoria del heap: el GC
trabaja más para no superarlo, pero no es un OOM-kill garantizado. Regla
práctica en Kubernetes:

```
GOMEMLIMIT = límite del contenedor × 0.8   (deja margen para stacks, cgo, runtime)
```

Nunca lo pongas igual al límite del pod: el proceso morirá por OOM del kernel
antes de que el GC reaccione.

## 8. Checklist de rendimiento antes de un PR

- [ ] Hay un benchmark o una medición de carga reproducible.
- [ ] `-count>=5`, con `-benchmem`, comparado con `benchstat`.
- [ ] El cambio mejora el objetivo declarado, no solo un micro-número.
- [ ] No se ha añadido un `sync.Pool`, caché o goroutine sin perfil que lo justifique.
- [ ] La API pública no empeoró para ganar nanosegundos.
- [ ] El binario no creció de forma injustificada (ojo: +60 KB por
      `SizeSpecializedMalloc` en 1.27 es normal y esperado).
