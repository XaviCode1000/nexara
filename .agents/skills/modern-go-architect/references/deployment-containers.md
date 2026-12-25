# Deployment: static binary, distroless and containers

> **Honesty about validation:** this session **did not** have a container
> runtime (`podman`, `docker`, `buildah`, `hadolint`: none available),
> so the `Dockerfile` in `templates/` is **reviewed against the official
> documentation but not built here**. What was validated by running: the binary
> produced by the `Makefile` is `statically linked` and `stripped`, which is the
> prerequisite for the image to work without libc.

## 1. Reproducible build first

```bash
CGO_ENABLED=0 go build -trimpath -buildvcs=true \
  -ldflags '-s -w -X main.version=$(VERSION)' -o bin/app .
```

| Flag | Why |
|---|---|
| `CGO_ENABLED=0` | static binary: works on `scratch`/`distroless/static` without glibc |
| `-trimpath` | removes absolute paths from the binary (reproducibility and does not leak your $HOME) |
| `-buildvcs=true` | embeds the commit: `go version -m bin/app` tells you what code runs |
| `-s -w` | strips debug symbols: smaller binary (but you lose some readable stacks) |

Checked in this session with `file bin/app`:

```
ELF 64-bit LSB executable, x86-64, statically linked, stripped
```

**When NOT to use `CGO_ENABLED=0`:** if you need a DB driver with cgo
(oracle, some MSSQL), DNS with a specific `nsswitch`, or `os/user` with a
corporate directory. In that case use a `debian-slim` base with the libs and
accept the cost.

## 2. Multi-stage Dockerfile with distroless

```dockerfile
# --- build ---------------------------------------------------------------
FROM golang:1.27.5 AS build
WORKDIR /src

# Copy only the manifests first: the module layer is cached even if
# the code changes. This order saves minutes on every build.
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

# distroless/static includes: root certificates, /etc/passwd with nonroot (65532),
# tzdata. It does NOT include a shell, a package manager or busybox.
COPY --from=build /out/app /app

USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app"]
```

Why distroless and not `scratch`:
- `scratch` does not bring **CA certificates**: your outgoing HTTPS calls fail
  with `x509: certificate signed by unknown authority` (a classic and
  puzzling error);
- `distroless/static` brings CA, tzdata and a ready non-root user;
- neither brings a shell: if someone gets in via RCE, they have no `sh`.

Why not `alpine`: musl vs glibc, and an `apk` available to the attacker. If
you compile statically, you do not need libc in the image.

## 3. Podman vs Docker

The `Dockerfile`s are compatible; this skill's `Makefile` uses
`$(CONTAINER_TOOL)` with default `podman`:

```bash
make image                        # podman build
make image CONTAINER_TOOL=docker  # docker build
```

Differences that matter in CI:
- **Rootless Podman** cannot do `--privileged` or mount certain paths;
  your integration tests with testcontainers must run where there is a socket.
- **`podman build` accepts `Containerfile`**; use `Dockerfile` so as not to break
  tools that expect it, or symlink.
- **Compose**: `podman-compose` covers the basics; for local development with
  Postgres, a `compose.yaml` with a healthcheck is enough.

## 4. Minimal `compose.yaml` for development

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
        condition: service_healthy   # without this, the API starts before the DB
```

`depends_on: condition: service_healthy` is the difference between "works on my
machine" and "always works".

## 5. Kubernetes: the fields that prevent incidents

```yaml
containers:
  - name: api
    image: registry.example.com/api:1.2.3
    env:
      - name: GOMEMLIMIT
        value: "400MiB"          # ~80% of the pod limit
    resources:
      requests: { cpu: 100m, memory: 128Mi }
      limits:   { memory: 512Mi }   # note: no cpu limit, or a high one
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
    terminationGracePeriodSeconds: 30   # >= your ShutdownTimeout
```

Details that are forgotten and hurt:
- **`terminationGracePeriodSeconds` must be greater than your `ShutdownTimeout`**,
  or the orchestrator kills the process mid-drain.
- **`readiness` ≠ `liveness`**: readiness checks dependencies (DB), liveness
  only that the process responds. A liveness that queries the DB restarts pods in
  cascade when the DB hiccups.
- **No CPU limit** (or a generous one): a low CPU limit causes throttling and
  inexplicable latencies; in Go, with cgroup-aware `GOMAXPROCS`, limiting CPU
  below what you need is worse than not limiting.
- **`GOMEMLIMIT`** at ~80% of the pod limit (see `performance-and-profiling.md`).

## 6. Health endpoints that serve a purpose

```go
// /healthz: liveness. Only checks that the process can respond.
//           NEVER queries the DB: if the DB goes down, you do not want to restart 40 pods.
mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
    w.WriteHeader(http.StatusOK)
})

// /readyz: readiness. Checks dependencies with a short timeout.
mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
    ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
    defer cancel()
    if err := pool.Ping(ctx); err != nil {
        http.Error(w, "db unavailable", http.StatusServiceUnavailable)
        return
    }
    w.WriteHeader(http.StatusOK)
})
```

## 7. Multi-architecture (amd64 + arm64)

```bash
podman manifest create api:1.2.3
podman build --platform linux/amd64,linux/arm64 --manifest api:1.2.3 .
podman manifest push api:1.2.3 docker://registry.example.com/api:1.2.3
```

With static Go it is almost free: `GOARCH=arm64 go build`. On Apple Silicon
you will work on arm64 and deploy on amd64; build multi-arch and do not discover
the problem in the cluster.

## 8. Deployment checklist

- [ ] `CGO_ENABLED=0` + `-trimpath` + `-buildvcs=true`.
- [ ] distroless/scratch image with `USER nonroot`, no shell.
- [ ] `go.mod`/`go.sum` copied before the code (layer cache).
- [ ] Version injected by `-ldflags`, never `latest` in production.
- [ ] `/healthz` (liveness) without dependencies; `/readyz` (readiness) with them.
- [ ] `terminationGracePeriodSeconds` > `ShutdownTimeout`.
- [ ] `GOMEMLIMIT` ≈ 80% of the memory limit.
- [ ] `securityContext`: non-root, no escalation, read-only rootfs, capabilities drop ALL.
- [ ] Multi-arch image if there are arm64 nodes.
- [ ] Image scanning in CI (trivy/grype) in addition to `govulncheck` for the code.
