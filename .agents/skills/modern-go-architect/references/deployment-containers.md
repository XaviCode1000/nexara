# Despliegue: binario estático, distroless y contenedores

> **Honestidad sobre validación:** esta sesión **no** tenía runtime de
> contenedores (`podman`, `docker`, `buildah`, `hadolint`: ninguno disponible),
> así que el `Dockerfile` de `templates/` está **revisado contra la documentación
> oficial pero no construido aquí**. Lo que sí se validó ejecutando: el binario
> resultante del `Makefile` es `statically linked` y `stripped`, que es el
> requisito previo para que la imagen funcionen sin libc.

## 1. Build reproducible primero

```bash
CGO_ENABLED=0 go build -trimpath -buildvcs=true \
  -ldflags '-s -w -X main.version=$(VERSION)' -o bin/app .
```

| Flag | Por qué |
|---|---|
| `CGO_ENABLED=0` | binario estático: funciona en `scratch`/`distroless/static` sin glibc |
| `-trimpath` | quita rutas absolutas del binario (reproducibilidad y no filtra tu $HOME) |
| `-buildvcs=true` | incrusta el commit: `go version -m bin/app` te dice qué código corre |
| `-s -w` | elimina símbolos de depuración: binario más pequeño (pero pierdes algunos stacks legibles) |

Comprobado en esta sesión con `file bin/app`:

```
ELF 64-bit LSB executable, x86-64, statically linked, stripped
```

**Cuándo NO usar `CGO_ENABLED=0`:** si necesitas un driver de BD con cgo
(oracle, algunos MSSQL), DNS con `nsswitch` específico, o `os/user` con
directorio corporativo. En ese caso usa una base `debian-slim` con las libs y
asume el coste.

## 2. Dockerfile multi-stage con distroless

```dockerfile
# --- build ---------------------------------------------------------------
FROM golang:1.27.5 AS build
WORKDIR /src

# Copia solo los manifiestos primero: la capa de módulos se cachea aunque
# cambie el código. Este orden ahorra minutos en cada build.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
ENV CGO_ENABLED=0
RUN go build -trimpath -buildvcs=true \
      -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/app .

# --- runtime -------------------------------------------------------------
FROM gcr.io/distroless/static-debian12:nonroot

# distroless/static incluye: certificados raíz, /etc/passwd con nonroot (65532),
# tzdata. NO incluye shell, ni package manager, ni busybox.
COPY --from=build /out/app /app

USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app"]
```

Por qué distroless y no `scratch`:
- `scratch` no trae **certificados CA**: tus llamadas HTTPS salientes fallan
  con `x509: certificate signed by unknown authority` (error clásico y
  desconcertante);
- `distroless/static` trae CA, tzdata y un usuario no-root listo;
- ninguno de los dos trae shell: si alguien entra con RCE, no tiene `sh`.

Por qué no `alpine`: musl vs glibc, y un `apk` disponible para el atacante. Si
compilas estático, no necesitas libc en la imagen.

## 3. Podman vs Docker

Los `Dockerfile` son compatibles; el `Makefile` de esta skill usa
`$(CONTAINER_TOOL)` con default `podman`:

```bash
make image                        # podman build
make image CONTAINER_TOOL=docker  # docker build
```

Diferencias que importan en CI:
- **Podman rootless** no puede hacer `--privileged` ni montar según qué rutas;
  tus tests de integración con testcontainers deben correr donde haya socket.
- **`podman build` acepta `Containerfile`**; usa `Dockerfile` para no romper
  herramientas que lo esperan, o symlink.
- **Compose**: `podman-compose` cubre lo básico; para desarrollo local con
  Postgres, un `compose.yaml` con healthcheck es suficiente.

## 4. `compose.yaml` mínimo para desarrollo

```yaml
services:
  db:
    image: postgres:18-alpine
    environment:
      POSTGRES_PASSWORD: dev
      POSTGRES_DB: app
    ports: ["5432:5432"]
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U postgres -d app"]
      interval: 2s
      timeout: 3s
      retries: 20

  api:
    build: .
    environment:
      DATABASE_URL: postgres://postgres:dev@db:5432/app?sslmode=disable
      GOMEMLIMIT: 400MiB
    ports: ["8080:8080"]
    depends_on:
      db:
        condition: service_healthy   # sin esto, la API arranca antes que la BD
```

`depends_on: condition: service_healthy` es la diferencia entre "funciona en mi
máquina" y "funciona siempre".

## 5. Kubernetes: los campos que evitan incidentes

```yaml
containers:
  - name: api
    image: registry.example.com/api:1.2.3
    env:
      - name: GOMEMLIMIT
        value: "400MiB"          # ~80% del límite del pod
    resources:
      requests: { cpu: 100m, memory: 128Mi }
      limits:   { memory: 512Mi }   # ojo: sin cpu limit, o con uno alto
    readinessProbe:
      httpGet: { path: /readyz, port: 8080 }
      periodSeconds: 5
    livenessProbe:
      httpGet: { path: /healthz, port: 8080 }
      periodSeconds: 10
      failureThreshold: 3
    securityContext:
      runAsNonRoot: true
      runAsUser: 65532
      allowPrivilegeEscalation: false
      readOnlyRootFilesystem: true
      capabilities: { drop: ["ALL"] }
    terminationGracePeriodSeconds: 30   # >= tu ShutdownTimeout
```

Detalles que se olvidan y duelen:
- **`terminationGracePeriodSeconds` debe ser mayor que tu `ShutdownTimeout`**,
  o el orquestador mata el proceso a mitad del drenaje.
- **`readiness` ≠ `liveness`**: readiness comprueba dependencias (BD), liveness
  solo que el proceso responde. Un liveness que consulta la BD reinicia pods en
  cascada cuando la BD tiene un hipo.
- **Sin CPU limit** (o uno generoso): un CPU limit bajo provoca throttling y
  latencias inexplicables; en Go, con `GOMAXPROCS` cgroup-aware, limitar CPU
  por debajo de lo que necesitas es peor que no limitar.
- **`GOMEMLIMIT`** al ~80 % del límite del pod (ver `performance-and-profiling.md`).

## 6. Health endpoints que sirven para algo

```go
// /healthz: liveness. Solo comprueba que el proceso puede responder.
//           NUNCA consulta la BD: si la BD cae, no quieres reiniciar 40 pods.
mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
    w.WriteHeader(http.StatusOK)
})

// /readyz: readiness. Comprueba dependencias con timeout corto.
mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
    ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
    defer cancel()
    if err := pool.Ping(ctx); err != nil {
        http.Error(w, "bd no disponible", http.StatusServiceUnavailable)
        return
    }
    w.WriteHeader(http.StatusOK)
})
```

## 7. Multi-arquitectura (amd64 + arm64)

```bash
podman manifest create api:1.2.3
podman build --platform linux/amd64,linux/arm64 --manifest api:1.2.3 .
podman manifest push api:1.2.3 docker://registry.example.com/api:1.2.3
```

Con Go estático es casi gratis: `GOARCH=arm64 go build`. En Apple Silicon
trabajarás en arm64 y desplegarás en amd64; construye multi-arch y no descubras
el problema en el clúster.

## 8. Checklist de despliegue

- [ ] `CGO_ENABLED=0` + `-trimpath` + `-buildvcs=true`.
- [ ] Imagen distroless/scratch con `USER nonroot`, sin shell.
- [ ] `go.mod`/`go.sum` copiados antes que el código (caché de capas).
- [ ] Versión inyectada por `-ldflags`, nunca `latest` en producción.
- [ ] `/healthz` (liveness) sin dependencias; `/readyz` (readiness) con ellas.
- [ ] `terminationGracePeriodSeconds` > `ShutdownTimeout`.
- [ ] `GOMEMLIMIT` ≈ 80 % del límite de memoria.
- [ ] `securityContext`: no-root, sin escalada, rootfs read-only, capabilities drop ALL.
- [ ] Imagen multi-arch si hay nodos arm64.
- [ ] Escaneo de la imagen en CI (trivy/grype) además de `govulncheck` para el código.
