# nexara-repo-ci-cd

Estructura de carpetas, repositorio público `nexara` en GitHub y base CI/CD para empezar a programar en la próxima sesión.
Feature: nexara-repo-ci-cd · Ámbito: preparación del Hito 1 (sin código de producto) · Fecha: 2026-12-24

## Specs

- **S1** — «ahora vamos a preparar la estructura de carpetas de nuestro proyecto»
- **S2** — «luego abrir un repositorio en github publico para nuestro proyecto que vamos a llamar nexara»
- **S3** — «configurar nustra base ci/cd asi en la proxima sesion podemos empezar con el codigo»

## Tasks

- **T1** (S1) — esqueleto de carpetas para H1-02..H1-20 (`contratos/go/cmd/gps`, `contratos/go/internal/simgps`, `contratos/sql/migraciones`, `contratos/web`, `odd/tasks`) · inline · commit `ceadc4f`
- **T2** (S3) — base CI/CD en `.github/` (`workflows/ci.yml`, `workflows/nightly.yml`, `dependabot.yml`): acciones fijadas por SHA verificado, permisos mínimos, `concurrency`, `timeout-minutes`; validada con actionlint/zizmor o deuda anotada · delegado `gentle-ai-worker` · mismo commit `ceadc4f`
- **T3** (S2) — primer commit, repositorio público `XaviCode1000/nexara` con `gh`, push de `main` y CI en verde · inline · commit `ceadc4f`

## Log

- **L1** — «ahora vamos a preparar la estructura de carpetas de nuestro proyecto y luego abrir un repositorio en github publico para nuestro proyecto que vamos a llamar nexara y configurar nustra base ci/cd asi en la proxima sesion podemos empezar con el codigo»
- **L2** — El nombre del repositorio GitHub es `nexara`; el namespace de Engram sigue siendo `gps-telemetria` para no ocultar la memoria ya guardada.
- **L3** — Evidencia: commit `ceadc4f` (133 archivos) empujado a `https://github.com/XaviCode1000/nexara` (público, rama `main`); CI run `51672812023`: conclusion success, job `batería` 1m 25s; worker validó actionlint v1.7.12 y zizmor 1.33.1 --pedantic sin hallazgos y verificó SHAs por git ls-remote.
