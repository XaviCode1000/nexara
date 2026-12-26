# quality-gate

Feature: quality gate and debt remediation (PR A `chore/quality-debt`, PR B `chore/quality-gate`) · Scope: golangci-lint, quality limits, AGENTS/docs/DECISIONS · Date: 2026-12-25

## Specs

- **S1** — "Sí, implementalo ahora."
- **S2** — "Mi recomendación profesional es aprobar el plan del agente, resolver los cinco bloqueantes como propone y cerrar tres decisiones para que no queden abiertas."
- **S3** — "**Excluir `contracts/sql/migrations` del límite de tamaño, no de la lista de archivos.** Una migración ya aplicada no se puede editar (DL-33/AGENTS). Si una migración futura supera las 500 líneas, el agente no tiene salida legítima: no puede partirla ni editarla. El script tendría un fallo que exige romper una regla."
- **S4** — "Las migraciones nuevas se parten **al escribirlas**, en migraciones consecutivas y compatibles hacia adelante. Eso queda en `docs/DECISIONS.md` como regla de autoría, no como check."
- **S5** — "Nada de allowlist: una lista de excepciones mantenida por el dueño es otro archivo que revisar y otro mecanismo que explicar. Si algún día hace falta, el dueño edita el script."
- **S6** — "`0001_schema.sql` (273 líneas) sigue pasando, pero la exención se aplica desde ahora para que no dependa de que siga por debajo de 500."
- **S7** — `contracts/quality/check_limits.py` with the exact code in L1 (stdlib only; `MAX_LINES = 500`; `SUFFIXES = {".go", ".py", ".js", ".mjs", ".ts", ".tsx", ".sql"}`; `SKIP_DIRS = {"node_modules", "__pycache__", "evidencias"}`; `SIZE_EXEMPT = ("contracts", "sql", "migrations")`; `os.walk` pruning, no `resolve()` per file, validated root; messages `FAIL quality limits: root is not a directory: {root}`, `{rel}: {len(lines)} lines (limit {MAX_LINES}). Split by responsibility; do not create utils, helpers or part2 files.`, `{rel}:{number}: suppression comment: {line.strip()[:80]}\n  Remove it and fix the finding; if the rule is wrong, ask the owner.`, `FAIL quality limits: {len(findings)} problem(s). Fix the code, not the limits.`, `quality limits: OK`).
- **S8** — Test fixtures in `scripts/test_hooks.sh` exactly as in L1: clean fixture passes (`ok quality limits: clean fixture passes`), bad fixtures blocked with `big.go: 501 lines`, `suppressed.go:3: suppression comment` and `2 problem(s)` (`ok quality limits: 2 fixtures blocked`); failure messages `FAIL quality limits: clean fixture failed:`, `FAIL quality limits: bad fixtures were not blocked`, `FAIL quality limits: unexpected output:`.
- **S9** — `contracts/test.sh` adds `step "golangci-lint" sh -c 'cd go && golangci-lint run ./...'` and `step "quality limits" python3 quality/check_limits.py`; "Y añade `golangci-lint` y `python3` al preflight y al comentario de cabecera. Si `test.sh` ya usa otra invocación de Python (`uv run`), usa la misma, pero el script es solo stdlib."
- **S10** — PR A: "**PR A — deuda, sin gate.** Rama `chore/quality-debt`. Ejecuta primero el report-only en local (con el `golangci-lint` 2.16.0 que ya está instalado; comprueba `--version`) para listar todo. Incluye:
  - Partir la función de `migrate.go` (81 líneas con comentarios ignorados, sigue violando `funlen`).
  - Partir `acceptance_test.go` por escenario. Si hay helpers compartidos, el archivo se llama por lo que configura (p. ej. `acceptance_env_test.go`), no `helpers_test.go`.
  - Cualquier `.py`, `.js` o `.sql` que salga por encima de 500 en el report-only.
  - No tocar `migrate_test.go` (486 líneas) más de lo necesario; tests nuevos para lo extraído, en archivo propio si hace falta.
  - Verifica `mise run test` y `mise run test-all` (32/32). Sin cambios de comportamiento."
- **S11** — PR B: "**PR B — gate.** Rama `chore/quality-gate`, ya verde porque la deuda está corregida:
  1. `golangci-lint = "2.16.0"` dentro del `[tools]` existente de `mise.toml`; `mise install && mise lock -p linux-x64`; `mise which golangci-lint` debe apuntar al del proyecto.
  2. `contracts/go/.golangci.yml` validado con `config verify`.
  3. `contracts/quality/check_limits.py`, pasos en `test.sh`, tarea `mise run lint` (misma pareja de comandos, con comentario “keep in sync with contracts/test.sh”; `test.sh` sigue siendo la autoridad y funciona con `mise exec -- ./test.sh`).
  4. Fixtures en `scripts/test_hooks.sh`; actualiza la descripción de la tarea `test-hooks` en `mise.toml`.
  5. `AGENTS.md`: reglas anti-bypass, `mise run lint` en Commands, y `contracts/go/.golangci.yml` + `contracts/quality/` como reglas del dueño. Añade también la prohibición de partir archivos/ funciones solo para satisfacer un tope en `utils`, `helpers`, `misc` o `part2`.
  6. Docs: `docs/TESTING.md` (prerrequisitos y tabla de pasos), `README.md` si lista tareas, `AGENTS.md`.
  7. **Decisión en `docs/DECISIONS.md`** (siguiente DL): herramienta y versión fijadas, umbrales, exclusión de tests de `funlen`/`gocognit`/`nestif`, exención de tamaño para migraciones aplicadas, prohibición de suppressions, enforcement en `test.sh`/CI, y lista de diferidos con su disparador de reevaluación. Estado `Confirmed` cuando lo aceptes tú.
  8. Cuerpo del PR: qué evita escribir `golangci-lint`, quién lo mantiene upstream, qué deuda se movió al PR A y qué queda diferido."
- **S12** — Two PRs preferred: "**Secuencia recomendada: dos PRs** ... Si prefieres un solo PR, hazlo con dos commits separados (deuda, luego gate), pero la revisión de ~1.000 líneas mezcladas con configuración es peor."
- **S13** — Deferred tools and triggers as quoted in L1 (jscpd, Biome, Ruff, Squawk, gitleaks, govulncheck, SonarQube/Codacy/Qodana).

## Tasks

- **T1** (S1-S2, S10) — PR A debt: report-only golangci-lint 2.16.0, split `migrate.go`, split `acceptance_test.go` by scenario, fix report findings without behavior change, focused tests · gentle-ai-worker · commit b458033
- **T2** (S10) — PR A verification: `mise run test`, `mise run test-all` (32/32), commit, push, PR A, checks green · parent · commit b458033
- **T3** (S1-S9, S11) — PR B gate: pin golangci-lint + `mise.lock`, `.golangci.yml`, `quality/check_limits.py`, `test.sh`, `mise run lint`, `test_hooks.sh` fixtures, AGENTS.md, docs, DECISIONS DL-43 · gentle-ai-worker · commit pending
- **T4** (S11-S13) — PR B verification: `mise run test`, `mise run test-all` (32/32), commit, push, PR B, checks green · parent · commit pending

Route: PR A debt and PR B gate are dependent sequential work units; context backstop delegates implementation to gentle-ai-worker. Skills for workers: `mise` (`/home/xavi/.agents/skills/mise/SKILL.md`), `yq-jaq` (`/home/xavi/.agents/skills/yq-jaq/SKILL.md`), `modern-go-architect` (`/home/xavi/Proyectos/nexara/.agents/skills/modern-go-architect/SKILL.md`), `go-testing` (`/home/xavi/.agents/skills/go-testing/SKILL.md`), `cognitive-doc-design` (`/home/xavi/.agents/skills/cognitive-doc-design/SKILL.md`).

## Log

- **L1** — User request verbatim:

````text
Sí, implementalo ahora. Con el producto sin empezar, el coste de arreglar la deuda es mínimo, y el gate queda como norma desde el primer commit. Mi recomendación profesional es aprobar el plan del agente, resolver los cinco bloqueantes como propone y cerrar tres decisiones para que no queden abiertas.

No ejecuté nada: los conteos de líneas, versiones y nombres de archivo son los que verificó el agente.

## 1. Decisión sobre `.sql` y migraciones

**Excluir `contracts/sql/migrations` del límite de tamaño, no de la lista de archivos.** Una migración ya aplicada no se puede editar (DL-33/AGENTS). Si una migración futura supera las 500 líneas, el agente no tiene salida legítima: no puede partirla ni editarla. El script tendría un fallo que exige romper una regla.

- Las migraciones nuevas se parten **al escribirlas**, en migraciones consecutivas y compatibles hacia adelante. Eso queda en `docs/DECISIONS.md` como regla de autoría, no como check.
- Nada de allowlist: una lista de excepciones mantenida por el dueño es otro archivo que revisar y otro mecanismo que explicar. Si algún día hace falta, el dueño edita el script.
- `0001_schema.sql` (273 líneas) sigue pasando, pero la exención se aplica desde ahora para que no dependa de que siga por debajo de 500.

## 2. Código corregido para los bloqueantes

### `contracts/quality/check_limits.py`

Corrige el recorrido: `os.walk` podando directorios al entrar, sin `resolve()` por archivo, con raíz validada. Incluye la exención de tamaño para migraciones.

```python
#!/usr/bin/env python3
"""File-size and suppression gate. Standard library only.

Usage: check_limits.py [ROOT]
ROOT defaults to the repository root (two levels above this file).
Applied migrations are immutable, so contracts/sql/migrations is exempt from
the size limit only; suppression comments are still checked.
"""
import os
import re
import sys
from pathlib import Path

MAX_LINES = 500
SUFFIXES = {".go", ".py", ".js", ".mjs", ".ts", ".tsx", ".sql"}
SKIP_DIRS = {"node_modules", "__pycache__", "evidencias"}
SIZE_EXEMPT = ("contracts", "sql", "migrations")
SUPPRESSION = re.compile(
    r"//\s*nolint|//\s*lint:ignore|#\s*noqa|#\s*ruff:|#\s*type:\s*ignore"
    r"|eslint-disable|biome-ignore|@ts-ignore|@ts-expect-error"
)
SELF = Path(__file__).resolve()


def candidates(root):
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames[:] = [
            d for d in dirnames
            if not d.startswith(".") and d not in SKIP_DIRS
        ]
        for filename in filenames:
            path = Path(dirpath, filename)
            if path.suffix in SUFFIXES and path != SELF:
                yield path


def main():
    root = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else SELF.parents[2]
    if not root.is_dir():
        print(f"FAIL quality limits: root is not a directory: {root}")
        return 2

    findings = []
    for path in sorted(candidates(root), key=str):
        rel = path.relative_to(root)
        lines = path.read_text(encoding="utf-8", errors="replace").splitlines()
        if len(lines) > MAX_LINES and rel.parts[:3] != SIZE_EXEMPT:
            findings.append(
                f"{rel.as_posix()}: {len(lines)} lines (limit {MAX_LINES}). "
                "Split by responsibility; do not create utils, helpers or part2 files."
            )
        for number, line in enumerate(lines, 1):
            if SUPPRESSION.search(line):
                findings.append(
                    f"{rel.as_posix()}:{number}: suppression comment: {line.strip()[:80]}\n"
                    "  Remove it and fix the finding; if the rule is wrong, ask the owner."
                )

    if findings:
        print("\n".join(findings))
        print(f"\nFAIL quality limits: {len(findings)} problem(s). Fix the code, not the limits.")
        return 1
    print("quality limits: OK")
    return 0


if __name__ == "__main__":
    sys.exit(main())
```

### Prueba en `scripts/test_hooks.sh`

Tres fixtures dentro de `$T`, ruta absoluta a `"$A"`, comprobación del contenido exacto y de un fixture limpio que debe pasar. Si el script falta, el caso limpio falla y el caso malo no encuentra la salida esperada; no hay falso positivo.

```bash
mkdir -p "$T/bad" "$T/good"
{ printf 'package x\n'; seq 500 | sed 's|^|// |'; } > "$T/bad/big.go"
printf 'package x\n\nvar _ = 1 //nolint:unused\n' > "$T/bad/suppressed.go"
printf 'package x\n\nconst ok = 1\n' > "$T/good/ok.go"

if out=$(python3 "$A/contracts/quality/check_limits.py" "$T/good" 2>&1); then
  echo "ok quality limits: clean fixture passes"
else
  echo "FAIL quality limits: clean fixture failed:"; printf '%s\n' "$out"
fi

if out=$(python3 "$A/contracts/quality/check_limits.py" "$T/bad" 2>&1); then
  echo "FAIL quality limits: bad fixtures were not blocked"
else
  if printf '%s\n' "$out" | grep -Fq 'big.go: 501 lines' \
     && printf '%s\n' "$out" | grep -Fq 'suppressed.go:3: suppression comment' \
     && printf '%s\n' "$out" | grep -Fq '2 problem(s)'; then
    echo "ok quality limits: 2 fixtures blocked"
  else
    echo "FAIL quality limits: unexpected output:"; printf '%s\n' "$out"
  fi
fi
```

### `contracts/test.sh`

```bash
step "golangci-lint" sh -c 'cd go && golangci-lint run ./...'
step "quality limits" python3 quality/check_limits.py
```

Y añade `golangci-lint` y `python3` al preflight y al comentario de cabecera. Si `test.sh` ya usa otra invocación de Python (`uv run`), usa la misma, pero el script es solo stdlib.

## 3. Secuencia recomendada: dos PRs

Con 0 aprobaciones, el dueño revisa a mano. Dos PRs focalizan la revisión y te dan un punto de reversión limpio:

**PR A — deuda, sin gate.** Rama `chore/quality-debt`. Ejecuta primero el report-only en local (con el `golangci-lint` 2.16.0 que ya está instalado; comprueba `--version`) para listar todo. Incluye:
- Partir la función de `migrate.go` (81 líneas con comentarios ignorados, sigue violando `funlen`).
- Partir `acceptance_test.go` por escenario. Si hay helpers compartidos, el archivo se llama por lo que configura (p. ej. `acceptance_env_test.go`), no `helpers_test.go`.
- Cualquier `.py`, `.js` o `.sql` que salga por encima de 500 en el report-only.
- No tocar `migrate_test.go` (486 líneas) más de lo necesario; tests nuevos para lo extraído, en archivo propio si hace falta.
- Verifica `mise run test` y `mise run test-all` (32/32). Sin cambios de comportamiento.

**PR B — gate.** Rama `chore/quality-gate`, ya verde porque la deuda está corregida:
1. `golangci-lint = "2.16.0"` dentro del `[tools]` existente de `mise.toml`; `mise install && mise lock -p linux-x64`; `mise which golangci-lint` debe apuntar al del proyecto.
2. `contracts/go/.golangci.yml` validado con `config verify`.
3. `contracts/quality/check_limits.py`, pasos en `test.sh`, tarea `mise run lint` (misma pareja de comandos, con comentario “keep in sync with contracts/test.sh”; `test.sh` sigue siendo la autoridad y funciona con `mise exec -- ./test.sh`).
4. Fixtures en `scripts/test_hooks.sh`; actualiza la descripción de la tarea `test-hooks` en `mise.toml`.
5. `AGENTS.md`: reglas anti-bypass, `mise run lint` en Commands, y `contracts/go/.golangci.yml` + `contracts/quality/` como reglas del dueño. Añade también la prohibición de partir archivos/ funciones solo para satisfacer un tope en `utils`, `helpers`, `misc` o `part2`.
6. Docs: `docs/TESTING.md` (prerrequisitos y tabla de pasos), `README.md` si lista tareas, `AGENTS.md`.
7. **Decisión en `docs/DECISIONS.md`** (siguiente DL): herramienta y versión fijadas, umbrales, exclusión de tests de `funlen`/`gocognit`/`nestif`, exención de tamaño para migraciones aplicadas, prohibición de suppressions, enforcement en `test.sh`/CI, y lista de diferidos con su disparador de reevaluación. Estado `Confirmed` cuando lo aceptes tú.
8. Cuerpo del PR: qué evita escribir `golangci-lint`, quién lo mantiene upstream, qué deuda se movió al PR A y qué queda diferido.

Si prefieres un solo PR, hazlo con dos commits separados (deuda, luego gate), pero la revisión de ~1.000 líneas mezcladas con configuración es peor.

## 4. Lo que queda diferido y cuándo volver

| Herramienta | Disparador |
|---|---|
| jscpd | Cuando crezca la UI/TS (H1-04) o el código pase de ~10k líneas; con `--baseline-from-ref origin/main --fail-on-new-clones` y `fetch-depth: 0` |
| Biome | Al empezar React/TS (H1-04) |
| Ruff | Cuando Python crezca o haya `pyproject.toml` |
| Squawk | Cuando haya varias migraciones nuevas; verificar registro de mise, directiva `-- compatibility:` y los 7 días |
| gitleaks | Solo si faltan secret scanning/push protection en Settings, o si quieres reglas propias o historial |
| govulncheck | Ya está en `nightly.yml`; no duplicar |
| SonarQube/Codacy/Qodana | No mientras el proyecto sea de una persona y el gate local + CI cubra lo necesario |

Con esto el proyecto queda con una base sólida de verdad: un solo linter con reglas explícitas, un límite de tamaño y supresiones comprobado en el check obligatorio, deuda cero al arrancar, reglas escritas para los agentes y la decisión registrada para que no se reabra en cada tarea.
````
- **L2** — Decisions and evidence before implementation: current `origin/main` is `1369977`; worktree `../nexara-wt/chore/quality-debt` created from `origin/main`; golangci-lint 2.16.0 is installed globally (released 2026-12-09, 16 days before 2026-12-25, passes 7-day wait); `golangci-lint` is absent from project `mise.toml`/`mise.lock`; modern-go-architect skill path is `/home/xavi/Proyectos/nexara/.agents/skills/modern-go-architect/SKILL.md`; receipt-driven development is on (global).
- **L3** — PR A implementation evidence: report-only `golangci-lint` 2.16.0 with the v2 config over `contracts/go` reported 46 issues (41 errcheck, 4 gocognit, 1 staticcheck ST1001); after the refactor it reports `0 issues.` and `gofmt -l .` is empty, with no suppressions. `migrate` split into `prepareMigrator`/`checkApplied`/`applyPending` (plus `TestCheckApplied` in `migrate_applied_test.go`), `Handle` split into `readImei`/`lookupDevice`/`serveFrames`/`saveFrame`, `Store.save` split into `deviceCadence`/`saveRecord`/`savePosition`/`saveMeasurement`/`linkMeasurement` with named `contracts` import, `Rule.Merge` split into `findOverlap`/`mergeEpisode`, and errcheck discards added; no SQL, behavior or assertions changed. `acceptance_test.go` (512 lines) split into `acceptance_env_test.go` (216), `acceptance_late_data_test.go` (137), `acceptance_database_failures_test.go` (109), `acceptance_protocol_test.go` (49), `acceptance_catchup_test.go` (33); the 12 original test names remain identical. `mutants.sh` target strings updated for the refactor (`return false // silence...`; `contracts.Valid` with replacement `if linked < 0 {` to keep the mutated package compiling); count stays 32. Verification: `mise run test` exit 0 (67/67 permissions, core/ingestion OK, hooks OK); `mise run test-all` exit 0 (races OK, `32 of 32 detected`). Parent reviewed diff: only refactors and explicit error discards.
- **L4** — PR A merged by the owner: PR #9 squash `b458033de0b5c7e8f36a68dda54d45986f357a54` on `origin/main`; worktree `../nexara-wt/chore/quality-debt` removed, local branch deleted, main fast-forwarded. H1-04 session notified with the merged SHA for its rebase (it adds DL-free 0002 migration, 83 tests, 40 breakages, and re-applies its store/schema/acceptance changes on PR A's split). RDD assess for PR A returned `reviewDue: true` (nativeRisk high, `contracts/mutants.sh` shell_process); lineage `review-358993bdd02b5597` remains in `reviewing`/collect, blocked by `provider-unavailable` 429 from `custom.tokenrouter/deepseek/deepseek-v4.1-flash-1214-free` after group and single-slot attempts; `automatic_retry: false`; no reviewer artifacts submitted.
- **L5** — PR B implementation evidence: `mise.toml` pins `golangci-lint = "2.16.0"` in `[tools]` and adds `mise run lint` (keep in sync with `contracts/test.sh`); `mise.lock` regenerated with `mise lock -p linux-x64` (golangci-lint 2.16.0, aqua backend, linux-x64 checksum/attestation); `contracts/go/.golangci.yml` v2 config; `contracts/quality/check_limits.py` stdlib gate (500-line limit, `.go/.py/.js/.mjs/.ts/.tsx/.sql`, hidden/node_modules/__pycache__/evidencias skipped, `contracts/sql/migrations` size-exempt only, suppression patterns); `contracts/test.sh` header/preflight plus `golangci-lint` and `quality limits` steps after `go mod verify`; `scripts/test_hooks.sh` clean/bad fixtures; `AGENTS.md` commands, owner rules and anti-bypass/splitting prohibitions; `docs/TESTING.md`/`README.md` updated (counts 67/32 preserved); `docs/DECISIONS.md` DL-43 Confirmed. Verification: `mise install --locked` exit 0; `golangci-lint config verify` exit 0; `mise run lint` exit 0 (`0 issues.`, `quality limits: OK`); `sh scripts/test_hooks.sh` exit 0 (`ok quality limits: clean fixture passes`, `ok quality limits: 2 fixtures blocked`); `mise run test` exit 0 with new steps OK (67/67 permissions, hooks OK); `mise run test-all` exit 0 (races OK, `32 of 32 detected`).
