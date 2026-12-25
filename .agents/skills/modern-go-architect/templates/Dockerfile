# Dockerfile — imagen distroless para un binario Go estático.
#
# ESTADO DE VALIDACIÓN (honesto): este fichero se revisó contra la documentación
# oficial de distroless, pero NO se construyó en la sesión de esta skill porque
# el entorno no tenía podman, docker ni buildah. Lo que sí se validó: el binario
# que produce el Makefile es "statically linked" y "stripped", requisito para
# que funcione en distroless/static sin libc.
#
# Uso:
#   podman build -t mi-api:$(git describe --tags --always) .
#   docker build -t mi-api:local .
#
# Reglas que este fichero respeta y por qué (ver references/deployment-containers.md):
#   - módulos antes que código: la capa de dependencias se cachea;
#   - CGO_ENABLED=0: binario estático -> distroless/static, y adiós glibc;
#   - distroless/static (no scratch): trae certificados CA y usuario nonroot;
#   - multi-stage: el toolchain de Go (1.5 GB) no llega a la imagen final.

# --- Etapa de build ---------------------------------------------------------
FROM golang:1.27.5 AS build
WORKDIR /src

# Solo los manifiestos primero: si cambias código pero no dependencias,
# Docker reutiliza la capa de `go mod download`.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown

# -trimpath: rutas reproducibles y sin filtrar tu $HOME.
# -buildvcs: incrusta el commit; se puede leer con `go version -m /app`.
# -s -w: sin tabla de símbolos ni DWARF (imagen más pequeña).
ENV CGO_ENABLED=0
ENV GOOS=linux
RUN go build -trimpath -buildvcs=true \
      -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildDate=${BUILD_DATE}" \
      -o /out/app .

# --- Etapa final ------------------------------------------------------------
# distroless/static-debian12 incluye: CA certs, tzdata, /etc/passwd con
# nonroot (uid 65532). NO incluye shell, ni apt, ni busybox.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/app /app

# Usuario no-root explícito: aunque la imagen ya lo define, dejarlo escrito
# evita que un cambio de base lo rompa en silencio.
USER nonroot:nonroot

EXPOSE 8080

# ENTRYPOINT en forma exec (JSON): el proceso es PID 1 y recibe SIGTERM
# directamente. Con forma shell ("/app &") la señal no llega y el apagado
# ordenado deja de funcionar.
ENTRYPOINT ["/app"]
