# Auditoría de un repositorio Go existente sin romper producción

> Objetivo: pasar de "no sé qué hay aquí" a un informe accionable, ordenado por
> riesgo, sin tocar comportamiento en el primer paso.

## Fase 0 — Reconocimiento (solo lectura, 15 min)

```bash
# ¿Qué versión de lenguaje y de toolchain exige?
head -20 go.mod
go version

# ¿Qué dependencias directas, y cuántas en total?
go list -m -f '{{if not .Indirect}}{{.Path}} {{.Version}}{{end}}' all | sort
go mod graph | wc -l

# ¿Cuánto código, y dónde está el grueso?
find . -name '*.go' -not -name '*_test.go' | xargs wc -l | tail -1
find . -name '*.go' | sed 's|/[^/]*$||' | sort | uniq -c | sort -rn | head -15

# ¿Hay señales de peligro evidentes?
grep -rn "http.DefaultClient\|InsecureSkipVerify\|SELECT \*\|fmt.Sprintf(\"SELECT" --include='*.go' . | head -20
grep -rn "time.Sleep" --include='*_test.go' . | wc -l
grep -rn "os.Exit" --include='*.go' . | grep -v "cmd/" | head
grep -rln "context.Background()" --include='*.go' . | head
```

Salida esperada de esta fase: versión de Go, número de dependencias directas,
paquetes más grandes, y una lista de "sospechosos" que se confirma o descarta
en la fase 1.

## Fase 1 — Línea base: qué está roto **hoy**

Ejecuta todo antes de cambiar una línea. Guarda la salida; es tu "antes".

```bash
go build ./... 2>&1 | tee /tmp/audit-build.txt
go vet ./... 2>&1 | tee /tmp/audit-vet.txt
go test ./... -count=1 2>&1 | tee /tmp/audit-test.txt
go test ./... -race -count=1 2>&1 | tee /tmp/audit-race.txt    # el que más veces falla
govulncheck ./... 2>&1 | tee /tmp/audit-vuln.txt
golangci-lint run ./... 2>&1 | tee /tmp/audit-lint.txt
```

Interpretación rápida:

| Síntoma | Significado | Prioridad |
|---|---|---|
| `go build` falla | el repo no compila con el toolchain actual | bloqueante |
| `go vet` con `lostcancel` | `cancel()` sin llamar: fuga de recursos | alta |
| `go vet` con `waitgroup` | `wg.Add` mal colocado | alta |
| `-race` con carreras | bug real, reproducible | crítica |
| `govulncheck`: *affected by* > 0 | CVE **llamada** desde tu código | crítica |
| `govulncheck`: solo *in packages/modules* | dependencia vulnerable no invocada | media (planificar) |
| `staticcheck` SA1019 | uso de API deprecada (ej. `chi.RealIP`) | media |
| `errcheck` en masa | errores silenciados | media |
| tests inexistentes en `internal/` | cambio sin red de seguridad | **alta antes de tocar nada** |

Si no hay tests, el primer entregable de la auditoría **no es un refactor**: es
una red de seguridad mínima (tests de caracterización de los 3-5 flujos
principales) que permita refactorizar sin miedo.

## Fase 2 — Orden de cambios por riesgo (de menor a mayor)

### Nivel 0 — Sin cambio de comportamiento, cero riesgo
1. `gofmt`/`gofmt -l -w .` y `goimports`.
2. Añadir `.golangci.yml` con la config de esta skill y **no arreglar nada
   todavía**: solo medir el ruido real.
3. Añadir `Makefile` con `check`/`ci` (ver plantilla) y ejecutar en local.
4. Añadir `govulncheck` al CI.
5. Documentar en un `.md` los hallazgos de la fase 1.

### Nivel 1 — Cambios mecánicos, verificables por compilador
6. `go fix ./...` en una rama, revisando el diff (modernizers).
7. Sustituir APIs deprecadas por su equivalente (`staticcheck` SA1019).
8. Eliminar dependencias muertas: `go mod tidy` y comprobar con
   `go list -m all` que no reaparecen.
9. `-trimpath`/`-buildvcs` en el build.

### Nivel 2 — Cambios localizados con test
10. Timeouts en `http.Client` y `http.Server` (los que falten).
11. `http.MaxBytesReader` en endpoints que leen cuerpo.
12. Contexto: propagar `ctx` en vez de `context.Background()` interno.
13. Errores: `%v` → `%w` donde se perdió la cadena; centinelas donde se comparan
    strings.
14. Logging: pasar a `log/slog` solo si ya hay que tocar esos ficheros.

### Nivel 3 — Cambios estructurales (necesitan equipo)
15. Introducir interfaces del consumidor y fakes en lugar de mocks generados.
16. Mover paquetes a `cmd/` + `internal/` (coordinar imports).
17. Cambiar de ORM a `sqlc`/pgx (por módulo, no de golpe).
18. Subir el `go` de `go.mod` y activar el nuevo comportamiento
    (`GOMAXPROCS` cgroup-aware, `stdversion`, `go mod tidy` consolidado).

**Regla de oro:** cada nivel es un PR independiente. Un PR que mezcla "arreglar
timeouts" con "reestructurar paquetes" no se puede revisar ni revertir.

## Fase 3 — Riesgos específicos de Go (checklist de inspección)

Busca y confirma/descarta uno por uno. Cada línea es un grep concreto.

### Concurrencia
- [ ] `go func()` sin `ctx` ni condición de salida clara.
      `grep -rn "go func" --include='*.go' .`
- [ ] `sync.WaitGroup` con `Add` dentro de la goroutine (carrera con `Wait`).
- [ ] Canales cerrados por el receptor.
- [ ] `select` sin `<-ctx.Done()` en bucles de fondo.
- [ ] `context.WithTimeout` dentro de un bucle sin `cancel()` (`fatcontext`).
- [ ] Paralelismo sin límite en llamadas a red/BD (`errgroup.SetLimit`).

### Errores y recursos
- [ ] `defer resp.Body.Close()` tras cada `http.Client` (y antes de leer errores).
- [ ] `rows.Close()` y `rows.Err()` en cada consulta manual.
- [ ] `defer cancel()` tras cada `WithContext`/`WithTimeout`.
- [ ] `os.Open`/`os.Create` con `defer Close()`.

### Seguridad
- [ ] `http.DefaultClient` en producción → timeouts ausentes.
- [ ] `InsecureSkipVerify: true` → MITM.
- [ ] rutas construidas con `filepath.Join(dir, input)` → path traversal
      (usar `os.Root`).
- [ ] SQL concatenado → inyección.
- [ ] `text/template` renderizando HTML → XSS.
- [ ] CORS con `Access-Control-Allow-Origin: *` + credenciales.
- [ ] `/debug/pprof` expuesto en el puerto público.
- [ ] Secretos en repo, en logs o en variables de entorno impresas.

### Configuración y arranque
- [ ] Config leída con `init()` o variable global mutable.
- [ ] Validación de config ausente (arranca con valores vacíos).
- [ ] `os.Exit` fuera de `main` (imposibilita `defer`s).
- [ ] Sin graceful shutdown (`Shutdown`/`GracefulStop`).
- [ ] Sin health/readiness endpoints, o liveness que consulta la BD.

### Dependencias
- [ ] Alguna de las "trampas" de `ecosystem-and-pitfalls.md`
      (`pkg/errors`, `golang/mock`, `satori/go.uuid`, `patrickmn/go-cache`,
      `gorilla/mux`, `httprouter`, `automaxprocs` con `go >= 1.25`).
- [ ] Dependencias sin release en > 3 años.
- [ ] `go.sum` desactualizado o ausente.

## Fase 4 — Informe de auditoría (plantilla)

```markdown
# Auditoría Go — <repo> — <fecha>

## Entorno
- Go del repo: <go.mod> · Toolchain usado: <go version>
- Dependencias directas: N · Total módulos: M

## Línea base
- build: OK/FALLA (detalle)
- vet: N avisos (top 3)
- tests: N paquetes, cobertura X %, -race OK/FALLA
- govulncheck: N vulnerabilidades alcanzables (IDs)
- golangci-lint: N issues (por linter)

## Riesgos por severidad
| # | Riesgo | Evidencia | Impacto | Acción | Nivel |
|---|--------|-----------|---------|--------|-------|
| 1 | Sin ReadHeaderTimeout | main.go:42 | DoS Slowloris | añadir timeout | 2 |
| 2 | pkg/errors | go.mod | mantenimiento nulo | migrar a %w | 1 |

## Trampas del ecosistema detectadas
- (de ecosystem-and-pitfalls.md) ...

## Propuesta por fases
- PR 1 (nivel 0): ...
- PR 2 (nivel 1): ...

## Lo que NO se tocó y por qué
- (justificación explícita, con riesgos asumidos)
```

La sección "lo que NO se tocó" es la que distingue un informe honesto de una
lista de deseos.

## Fase 5 — Verificación posterior

```bash
go build ./... && go vet ./... && go test ./... -race && govulncheck ./... && golangci-lint run
```

Y compara con la línea base: si el número de issues subió, el cambio introdujo
regresiones. Si bajó pero el comportamiento cambió, no es una mejora: es un
cambio funcional disfrazado.
