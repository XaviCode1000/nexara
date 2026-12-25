# Seguridad y cadena de suministro

> Cada afirmación técnica de esta página está respaldada por una ejecución real
> en Go 1.27.5 o por una herramienta concreta. Los CVE y avisos concretos se
> consultan con `govulncheck`, no de memoria.

## 1. Path traversal: `os.Root`, no concatenación

```go
// MAL: parece inofensivo y no lo es
path := filepath.Join(uploadDir, r.URL.Query().Get("name")) // "..%2F..%2Fetc%2Fpasswd"
data, err := os.ReadFile(path)

// MAL también: Clean no protege contra symlinks ni carreras
if !strings.HasPrefix(filepath.Clean(path), uploadDir) { /* ... */ }

// BIEN (Go 1.24+): os.Root confina todas las operaciones al directorio
root, err := os.OpenRoot(uploadDir)
if err != nil { return err }
defer root.Close()

data, err := root.ReadFile(name)   // cualquier intento de escape falla
```

**Comprobado ejecutando** (`/tmp/rootdemo`, Go 1.27.5):

```
public.txt  -> "ok\n" err=<nil>
../secret   -> blocked=true err=openat ../secret.txt: path escapes from parent
/etc/passwd -> blocked=true err=openat /etc/passwd: path escapes from parent
errors.Is(err, fs.ErrNotExist)? false
```

Dos consecuencias prácticas:
- El error de escape **no** es `fs.ErrNotExist`: no lo mapees a 404 sin mirar,
  porque un 404 silencioso esconde un intento de ataque. Registra y responde 400.
- `os.Root` no sigue symlinks hacia fuera del árbol. Si necesitas symlinks
  internos, verifica el comportamiento en tu versión exacta y cúbrelo con test.

**Límite honesto:** `os.Root` protege las operaciones hechas **a través de él**.
Un `os.ReadFile` con la ruta original sigue siendo vulnerable. Y como cualquier
API nueva, ha recibido correcciones en parches: mantén el toolchain en la última
revisión y ejecuta `govulncheck` en CI.

## 2. SQL injection: parametrización o nada

```go
// MAL: concatenación (y además rompe el plan cache de Postgres)
q := "SELECT * FROM items WHERE name = '" + name + "'"

// BIEN: parámetros posicionales
row := pool.QueryRow(ctx, `SELECT id, name FROM items WHERE name = $1`, name)

// BIEN con sqlc: la concatenación es imposible por construcción
item, err := q.GetItemByName(ctx, name)
```

Reglas:
- Un `fmt.Sprintf` que construye SQL es un bug, aunque el valor venga de dentro.
- Los identificadores (nombre de tabla/columna) **no** se pueden parametrizar:
  si son dinámicos, valídalos contra una lista blanca cerrada.
- `ORDER BY` dinámico: mismo problema, misma solución (lista blanca).

## 3. SSRF y clientes HTTP

```go
// MAL: sin timeout, sigue redirects a cualquier sitio, incluido 169.254.169.254
resp, err := http.Get(userProvidedURL)

// BIEN: cliente propio, con límites y política de redirects
var safeClient = &http.Client{
    Timeout: 10 * time.Second,
    Transport: &http.Transport{
        DialContext: (&net.Dialer{
            Timeout:   5 * time.Second,
            KeepAlive: 30 * time.Second,
        }).DialContext,
        TLSHandshakeTimeout:   5 * time.Second,
        ResponseHeaderTimeout: 5 * time.Second,
        MaxIdleConnsPerHost:   16,
    },
    CheckRedirect: func(req *http.Request, via []*http.Request) error {
        if len(via) >= 3 { return errors.New("demasiados redirects") }
        if !isAllowedHost(req.URL.Host) { return fmt.Errorf("host no permitido: %s", req.URL.Host) }
        return nil
    },
}
```

Defensas mínimas contra SSRF:
- lista blanca de hosts/esquemas, no lista negra;
- bloquear IPs privadas, loopback, link-local y `169.254.169.254` (metadata cloud);
- resolver DNS y validar la IP **después** de resolver (evita DNS rebinding
  parcial), o usar un `DialContext` propio que valide la IP conectada;
- límite de tamaño con `io.LimitReader`.

**Nunca** `http.DefaultClient` para URLs que venga de fuera: no tiene timeout y
su `Transport` es global y compartido.

## 4. `http.Server`: los cuatro timeouts que salvan el servicio

```go
srv := &http.Server{
    Addr:              ":8080",
    Handler:           mux,
    ReadHeaderTimeout: 5 * time.Second,   // anti-Slowloris: el default (0) es INFINITO
    ReadTimeout:       15 * time.Second,
    WriteTimeout:      15 * time.Second,
    IdleTimeout:       60 * time.Second,
    MaxHeaderBytes:    1 << 20,
    MaxHeaderValueCount: 200,             // Go 1.27: default 500
    ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
}
```

- `ReadHeaderTimeout` es el más importante: sin él, un atacante abre miles de
  conexiones y las mantiene vivas mandando un byte por minuto.
- `WriteTimeout` debe ser mayor que tu handler más lento, o cortarás respuestas
  legítimas. Si sirves streaming/SSE, gestiónalo por contexto, no con este campo.
- `MaxBytesReader` en cada endpoint que lea cuerpo:

```go
r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
// el handler detecta *http.MaxBytesError y responde 413
```

**Comprobado en el starter:** el test `TestCreateItemRejectsHugeBody` verifica
que un cuerpo grande devuelve 413 y no 400 ni 500.

## 5. Plantillas: `html/template` siempre que haya HTML

```go
// MAL: XSS garantizado con datos de usuario
fmt.Fprintf(w, "<h1>Hola %s</h1>", r.URL.Query().Get("name"))

// BIEN: escapado contextual automático
tmpl.Execute(w, struct{ Name string }{r.URL.Query().Get("name")}) // html/template
```

- `text/template` **no escapa**: úsalo solo para texto plano, SQL generado,
  correos en texto o configuración. Si el destino es HTML/JS/CSS/URL, `html/template`.
- Si de verdad necesitas `template.HTML`, es una decisión consciente que debe
  ir con sanitización previa y comentario explicando por qué.

## 6. TLS moderno

- `crypto/tls` en Go 1.27 negocia híbridos post-cuánticos por defecto en muchos
  clientes; y ya existen **ML-DSA** (`tls.MLDSA44/65/87`) para firmas
  post-cuánticas. Si tu compliance lo pide, se configura en `tls.Config`.
- **No** fijes `MinVersion` por debajo de TLS 1.2. En 1.27, TLS 1.0/1.1 están
  fuera del camino moderno.
- **No** uses `InsecureSkipVerify: true` "temporalmente". Ni en tests contra
  servicios reales: para eso, `httptest.NewTLSServer` y su `.Client()`.
- Cipher suites: deja los defaults. Elegirlos a mano es cómo se acaba en
  RC4 en 2026.

## 7. Secretos

- Nunca en el repositorio, ni en `docker-compose.yml`, ni en un `const`.
- Nunca en un log: revisa tus `slog` para no volcar structs completos de config.
  `slog.LogValuer` permite redactar campos sensibles de forma centralizada.
- Nunca en la línea de comandos (visible en `ps`): usa fichero o variable de entorno.
- `runtime/secret` existe como **experimento** (`GOEXPERIMENT=runtimesecret`)
  para borrar secretos de la memoria de forma fiable. Comprobado que está
  tras build constraints: **no** lo uses en producción todavía.

## 8. Cadena de suministro

```bash
github.com/tu-org/tu-proyecto  # 1. ¿qué tengo?
go list -m -u all                # actualizaciones disponibles
go mod verify                    # integridad de go.sum
govulncheck ./...                # vulnerabilidades ALCANZABLES por tu código
```

Por qué `govulncheck` y no un escáner de dependencias genérico: analiza
**reachability**; una CVE en una función que nunca llamas no es tu problema, y
eso reduce el ruido a lo accionable.

**Aprende a leer su salida, distinguen tres niveles** (salida real de esta
sesión sobre un módulo con chi + pgx + cobra + grpc, `govulncheck v1.11.0`,
DB del 2026-12-16):

```
=== Symbol Results ===
No vulnerabilities found.

Your code is affected by 0 vulnerabilities.
This scan also found 2 vulnerabilities in packages you import and 2
vulnerabilities in modules you require, but your code doesn't appear to call
these vulnerabilities.
```

| Nivel | Significado | Acción |
|---|---|---|
| *affected by* | tu código **llama** a la función vulnerable | **crítico**: actualiza ya |
| *in packages you import* | el paquete está importado; la función vulnerable no se llama | planificar actualización |
| *in modules you require* | dependencia transitiva sin llamada | vigilar, no bloquea el release |

Sobre el starter sin dependencias externas, la salida fue directamente
`No vulnerabilities found`. Un CI que solo mire el código de salida de
`govulncheck` falla en el primer nivel; uno que exija "0 en los tres niveles"
te obliga a actualizar dependencias que no usas.

Buenas prácticas:
- **Fija versiones** de herramientas en CI (`@v2.16.0`, no `@latest`).
- **`go.sum` siempre versionado.** Sin él, la reproducibilidad es un deseo.
- **Compila reproducible**: `-trimpath -buildvcs` y `CGO_ENABLED=0` cuando puedas.
  El binario del starter salió `statically linked` y `stripped` con el `Makefile`.
- **Imagen mínima**: distroless o scratch, usuario no-root, sin shell. Ver
  `deployment-containers.md`.
- **Revisa las dependencias nuevas**: una dependencia de 40 MB para formatear
  un `time.Duration` es deuda. Mide `go mod graph | wc -l` antes y después.

## 9. Revisión de seguridad en 10 puntos (para un PR)

- [ ] Toda entrada externa validada por tipo, rango y tamaño.
- [ ] Toda ruta de fichero pasa por `os.Root` (o lista blanca estricta).
- [ ] Todo SQL parametrizado; identificadores dinámicos en lista blanca.
- [ ] Todo cliente HTTP con timeout y política de redirects.
- [ ] Servidor con `ReadHeaderTimeout`/`ReadTimeout`/`WriteTimeout`.
- [ ] Cuerpos limitados con `http.MaxBytesReader`.
- [ ] HTML con `html/template`; nada de `template.HTML` sin sanear.
- [ ] Sin `InsecureSkipVerify`, sin secretos en logs, sin credenciales en código.
- [ ] `govulncheck` limpio y `go.sum` actualizado.
- [ ] `gosec` habilitado en `.golangci.yml` (esta skill lo activa, con G104/G115
      excluidos por solaparse con `errcheck` y por ruido en IDs).
