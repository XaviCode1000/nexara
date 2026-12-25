# governance

Repository governance PR: contribution rules, release/tag/rollback decision, PR title check and dependency cooldown alignment.
Feature: governance · Scope: Milestone 1 preparation (no product code) · Date: 2026-12-25 · Branch: `chore/governance`

## Specs

- **S1** — "Mi sugerencia: arma el PR, con tres correcciones antes."
- **S2** — "**1. DL-24 no está Confirmada.** En `DECISIONS.md` figura como `Recommended, tested`. Los 7 días siguen rigiendo, y **DL-40**, que sí está Confirmada, fija `minimumReleaseAge: 10080`. Cita esa."
- **S3** — "**2. Los PRs de seguridad de Actions no los filtra `verify.py`,** que solo revisa npm y Go. Además, fusionarlos el mismo día contradice la regla de esperar 7 días sin segunda persona. Sugiero que también esperen y actualizar el comentario de `dependabot.yml`, que hoy dice lo contrario. *Por qué:* con una sola persona, tu revisión no sustituye la segunda aprobación. Como no hay nada desplegado, esperar cuesta poco; se reevalúa antes del piloto."
- **S4** — "**3. La marca de «incompatible» debe guardarse en la base de datos** al aplicar la migración. *Por qué:* el binario anterior se compiló antes de que esa migración existiera, así que no puede saberlo de otra forma."
- **S5** — DL-41: "**Decision:** Annotated `vX.Y.Z` tags on `main`. `v0.1.0` when `demo.sh` passes 3 times, `mise run test-all` passes and CI is green, all on the same commit; not sellable. Production deploys only from tags; `gps version` reports version, commit and build date. Rollback returns to the previous tag without touching the database. Migrations expand before they contract. The binary requires a minimum schema version, tolerates later compatible migrations and refuses to start if the database records a later incompatible one. Last resort: restore the daily backup (up to 24 h of acknowledged data lost). PITR is evaluated before the pilot. **Status:** Recommended, not tested · **Discarded:** tagging after hardware tests; down migrations · **What would change it:** first pilot deployment · **Reversible:** Easy"
- **S6** — "**Título del PR:** pásalo al script mediante una variable de entorno, nunca con `${{ … }}` dentro de `run:`, porque permitiría inyectar comandos."
- **S7** — "**Ajustes de GitHub:** el squash con título del PR y los checks obligatorios no quedan activados por fusionar archivos. Anótalos en la descripción del PR y aplícalos a mano."
- **S8** — "Si me dices «confirmo DL-41», el estado pasa a `Confirmed, not tested`." (No confirmado en este turno: DL-41 queda `Recommended, not tested`.)

## Tasks

- **T1** (S1-S5, S8) — `odd/tasks/governance.md`, `docs/DECISIONS.md` (DL-41), `docs/ARCHITECTURE.md` (CI and urgent patch), `CONTRIBUTING.md`, `.github/dependabot.yml`, `contracts/supply/exceptions.txt` · inline · commit `03fe450`
- **T2** (S1, S6) — `.github/workflows/pr-title.yml` validating Conventional Commits via env var · inline · commit `03fe450`
- **T3** (S7) — branch `chore/governance`, commit `03fe450`, push and PR #1 with manual GitHub settings in the description · inline · commit `03fe450`
- **T4** (S1-S8) — verification: `mise run test`, YAML parse, title regex cases, no `${{` in `run:`, PR checks `suite` and `title` green · inline · done

Route: inline (one coupled governance change; no independent units with disjoint edit surfaces). Test-first exception: documentation and workflow YAML have no existing runnable RED harness; proportionate functional checks are run instead.

## Log

- **L1** — "Mi sugerencia: arma el PR, con tres correcciones antes." (with corrections 1-3, DL-41 text and two PR cautions above).
- **L2** — Verified: `docs/DECISIONS.md` DL-24 is `Recommended, tested`; DL-40 is `Confirmed` and pins `minimumReleaseAge: 10080`. `contracts/supply/verify.py` checks npm and Go only (`WAIT = 7 days`, ignores `#` lines in `exceptions.txt`). GitHub Docs confirm Dependabot `cooldown` applies to version updates only, not security updates, so the 7-day wait for security PRs is enforced at merge time.
- **L3** — DL-41 status stays `Recommended, not tested`: the user has not said "confirmo DL-41".
- **L4** — Evidence: commit `03fe450` (7 files, +113/-7), PR #1 `https://github.com/XaviCode1000/nexara/pull/1`. `mise run test`: all blocks OK (JSON, 583/583 texts, 107 packages, 67/67 permissions, core and ingestion). YAML parse OK; 4 valid / 4 invalid PR title cases OK; no `${{` in `run:`. PR checks: `suite` pass (1m4s), `title` pass (3s). Test-first exception: docs and workflow YAML have no existing runnable RED harness.
