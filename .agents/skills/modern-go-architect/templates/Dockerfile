# Dockerfile — distroless image for a static Go binary.
#
# VALIDATION STATUS (honest): this file was reviewed against the official
# distroless documentation, but it was NOT built in this skill's session because
# the environment had no podman, docker or buildah. What was validated: the binary
# produced by the Makefile is "statically linked" and "stripped", a requirement for
# it to work on distroless/static without libc.
#
# Usage:
#   podman build -t my-api:$(git describe --tags --always) .
#   docker build -t my-api:local .
#
# Rules this file follows and why (see references/deployment-containers.md):
#   - modules before code: the dependency layer is cached;
#   - CGO_ENABLED=0: static binary -> distroless/static, goodbye glibc;
#   - distroless/static (not scratch): brings CA certificates and nonroot user;
#   - multi-stage: the Go toolchain (1.5 GB) does not reach the final image.

# --- Build stage ------------------------------------------------------------
FROM golang:1.27.5 AS build
WORKDIR /src

# Only the manifests first: if you change code but not dependencies,
# Docker reuses the `go mod download` layer.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown

# -trimpath: reproducible paths and does not leak your $HOME.
# -buildvcs: embeds the commit; it can be read with `go version -m /app`.
# -s -w: no symbol table or DWARF (smaller image).
ENV CGO_ENABLED=0
ENV GOOS=linux
RUN go build -trimpath -buildvcs=true \
      -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildDate=${BUILD_DATE}" \
      -o /out/app .

# --- Final stage ------------------------------------------------------------
# distroless/static-debian12 includes: CA certs, tzdata, /etc/passwd with
# nonroot (uid 65532). It does NOT include a shell, apt or busybox.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/app /app

# Explicit non-root user: even though the image already defines it, leaving it written
# prevents a base change from breaking it silently.
USER nonroot:nonroot

EXPOSE 8080

# ENTRYPOINT in exec form (JSON): the process is PID 1 and receives SIGTERM
# directly. With shell form ("/app &") the signal does not arrive and orderly
# shutdown stops working.
ENTRYPOINT ["/app"]
