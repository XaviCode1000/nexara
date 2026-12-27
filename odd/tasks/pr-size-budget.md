# pr-size-budget

Feature: PR size budget by review category · Scope: review-quality gate for pull requests, no product code · Date: 2026-12-26 · Branch: `arena/9cfbdfc6-nexara`

**Status: implemented and verified.** The owner approved the category budgets and confirmed DL-44 on 26-12-2026; T1–T7 are done (see Tasks). Evidence is in the Log: 29 new assertions in `scripts/test_hooks.sh` (43 checks total, 14 pre-existing), the three historical vectors reproduced through the script, the informational CI workflow, the advisory review fixes, and the change measured with its own gate.

## Specs

- **S1** — "si una segunda pasada utiliza algunos repositorios importantes o parecidos al nuestro que estan https://github.com/avelino/awesome-go"
- **S2** — "Te quiero informar que utilizo y trabajo con mi agente que utiliza Gentle-ai, por eso me interesa lo de controlar el tamaño de 400 lineas, porque me facilita a mi y a mi agentes hacer reviews y tener mejor control creo que eso es una buena politica para cualquier repositorio y un proyecto serio, y estoy dispuesto a modificar mis reglas y decisiones en caso que el cambio que vamos a implementar realmente es beneficioso para nuestro proyecto."
- **S3** — "Asi que una tercera ronda bien investigada en profundidad nos viene bien antes de tomar las decisiones finales."
- **S4** — "- presupuesto por categoría
- Antes de continuar vamos a hacer un informe detallado de lo que vamos a modificar y implementar con su propia explicación y guardame este informe en el workspace para que lo revise"
- **S5** — "- Los umbrales tal cual"
- **S6** — "- DL-44 CONFIRMED"
- **S7** — "ok arma el workflow y anadimos el paso que falta"

## 1. What is adopted, in one page

1. The policy exists (S2): **one PR is one self-contained change**, measured before the PR is opened.
2. The metric is **budgets per review category** (S4), **not** the raw 400-line cap of `gentle-ai`. Reason: §2 and §3 — a raw cap measures diff noise as much as review load.
3. The measurement is computed from **git**, in the worktree, by `mise run size` (new task) and `contracts/quality/pr_size.py` (new script, stdlib only, same family as `check_limits.py`).
4. Thresholds live as constants in the script. **No allowlist file**, same rule as DL-43.
5. One escape hatch: the `size:exception` label, plus one line in the PR body saying why.
6. It is **not** part of `contracts/test.sh` and **not** a required check; CI's `.github/workflows/pr-size.yml` reports the table informationally in the PR step summary (S7), and the required check stays deferred (§9).

What this file is **not**: a blocking CI check, a replacement for `check_limits.py` (different axis: that one caps a file, this one caps a change), or a rule that splits tests from the code they prove.

## 2. Why the raw 400 is the wrong metric

### 2.1 Where the number comes from

| Source | What it actually says | How to read it |
|---|---|---|
| Cisco / SmartBear (2006): 2,500 reviews, 3.2 M LOC, 50 developers, 10 months | Review **fewer than 200–400 LOC per session**; defect density is highest below 200 and "almost zero after 400"; no review above 250 lines produced more than 37 defects per kLOC; slower than 500 LOC/hour; sessions under 60–90 minutes | It is a limit on **one review session**, not on the size of a change |
| Google, `eng-practices/review/developer/small-cls` | "100 lines is usually a reasonable size for a CL, and 1000 lines is usually too large"; the **number of files** counts too; "the CL should **include related test code**"; deleting a whole file counts as about **one line**; a change from a trusted automatic refactoring tool may be larger | More precise than a single number, and two of its rules are load-bearing here |
| Popular restatements | "200–400 LOC yields 70–90% of defects" — **the strings 70–90% do not appear in the Cisco case study**, which measures density and rate, not recall. The "under 200 lines" rule attributed to Google **is not in their guide** | Cite the primaries, not the blogs |
| 2026 preprints on AI review (arXiv 2603.26130 SWE-PRBench; arXiv 2606.15689) | Frontier models detect 15–31% of human-flagged issues on the diff alone and degrade with more context; "diff size is the dominant predictor", F1 0.657 below 10 lines vs 0.043 above 150 | Preprints: directional, but it points the same way as the human data |

### 2.2 Three failure modes, each measured in this repository

| Failure | Measured example | Consequence |
|---|---|---|
| **Tests dominate the diff** | PR #6: 723 of 1,175 total lines are tests (62%). PR #9: 644 of 1,242 (52%) | A raw cap pushes authors to **split tests from their code**, which Google explicitly forbids: the unit of review is the behaviour, with its test |
| **A whole-file deletion counts in full** | PR #9 measures **1,745** total lines and **1,242** with Google's rule (one deleted file counted as 1 line) | 511 lines of the "problem" were a file nobody reads line by line |
| **Mechanical noise counts in full** | PR #6 renames `contracts/sql/schema.sql` → `contracts/sql/migrations/0001_schema.sql`; lockfile churn appears in #5 and #10 | Renames, locks and generated files inflate the number without adding a single minute of review |

And the policy's own author is the best counter-example: `gentle-ai` defines 400 and merges **34 of its last 100 merged PRs above 400** (median 245, p90 1,842, max 9,281 — measured with GraphQL). Its trusted policy is `dormant`; only the check that runs **from the pull request's own workflow file** blocks, which is the editable one. A number that its author does not keep is a signal, not a gate.

## 3. Calibration on this repository (measured, not estimated)

Method: per-file `additions+deletions` for each of the 11 PRs on their squash commits, classified by basename, with a whole-file deletion counted as 1 line. `raw` is the review load (code + tests + data). Cross-checked against `git diff --numstat` on the same commit pairs, which reproduces the numbers exactly and does not paginate like the GitHub files API.

| PR | raw | code | tests | data | docs | noise |
|---|---:|---:|---:|---:|---:|---:|
| #1 initial scaffold | 3,959 | 2,159 | 1,009 | 791 | 5,334 | 316 |
| #2 gps binary | 208 | 73 | 129 | 6 | 13 | 0 |
| #3 docs | 0 | 0 | 0 | 0 | 42 | 0 |
| #4 docs | 0 | 0 | 0 | 0 | 42 | 0 |
| #5 branch hygiene | 93 | 8 | 77 | 8 | 12 | 10 |
| **#6 migrations** | **1,089** | **349** | **723** | 17 | 86 | 0 |
| #7 docs | 0 | 0 | 0 | 0 | 40 | 0 |
| #8 docs + hook | 70 | 15 | 51 | 4 | 21 | 0 |
| **#9 lint debt** | **1,029** | **385** | **644** | 0 | 213 | 0 |
| #10 golangci + limits | 179 | 74 | 64 | 41 | 31 | 11 |
| **#11 db closure** | **324** | **89** | **129** | **106** | 64 | 0 |

Over the 10 product PRs (everything except #1): **code median 44, maximum 385**; `raw` (review load) median 136, maximum 1,089.

| Policy | PRs it would block | PRs it would warn | Verdict |
|---|---|---|---|
| Raw 400, hard (the `gentle-ai` rule) | #6, #9 — both test-dominated | #1 | Rejected: punishes the two PRs whose *logic* was 349 and 385 lines, i.e. inside the Cisco band |
| **Budgets by category (§5)** | **none** | **#6, #9** | Adopted: it flags exactly the two changes that were hard to review, and blocks nothing legitimate |
| Budgets + raw block at 1,500 | none | #6, #9 | #1 would still need `size:exception`, which is what the label is for |

The honest conclusion: over the 10 product PRs, with these thresholds **the gate would not have blocked a single real PR**, and it would have flagged two; only the initial scaffold #1 exceeds the `raw` block. That is the intent — a guardrail for the future (an agent dumping 2,000 lines in one PR), not a tax on work that was already done well.

## 4. The metric, exactly

- **Range:** `git diff <base>...HEAD`, where `<base>` defaults to `origin/main` (three dots: merge base, which is what a PR shows). In the CI workflow, `--base` is `github.event.pull_request.base.sha` and `--head` is `github.event.pull_request.head.sha` — the PR head, never the merge commit (DL-46).
- **Per-file numbers:** `git diff --numstat -M50%` (the 50% similarity threshold matches GitHub's rename detection).
- **Classification:** by **basename**, first match wins. Directory prefixes never decide the category (`contracts/sql/test_permissions.py` is a test, not code).

| Order | Category | Rule |
|---|---|---|
| 1 | `noise` | `evidencias/**`; lockfiles (`mise.lock`, `pnpm-lock.yaml`, `go.sum`, `package-lock.json`, `Cargo.lock`, `uv.lock`, `composer.lock`, `*.lock`); binaries (`-` in numstat) |
| 2 | `tests` | `testdata/` in the path (root or nested); `*_test.go`, `*_test.py`, `*_test.mjs`, `*_test.js`; basename starting with `test_` (`test_permissions.py`, `test_hooks.sh`) |
| 3 | `docs` | `*.md` |
| 4 | `data` | `*.sql`, `*.json`, `*.yml`, `*.yaml`, `*.toml` |
| 5 | `code` | `*.go`, `*.py`, `*.sh`, `*.mjs`, `*.js`, `*.ts`, `*.tsx` |
| 6 | `noise` | everything else |

- **Whole-file deletion:** counted as **1 line** (Google's rule). Detected with `git diff --name-status` (`D`), not guessed from numstat.
- **Renames:** classified by the **new** path, after normalising git's notation (`dir/{old => new}/file`); every brace group git emits is collapsed, so a nested directory and filename rename still resolves to its new path. Without this normalisation a renamed `.sql` falls into `noise`: measured on #6, `data` reads 6 instead of 17.
- **`raw`** is the review load: `code` + `tests` + `data`. `docs` and `noise` are reported only and never counted in `raw`, so a docs-only or lockfile-only PR reports `raw 0` and cannot warn or block.
- **Data hint:** a pure-`.sql` `data` finding prints the migration hint (DL-43); a pure non-SQL one prints the configuration hint; a mixed diff prints a combined hint naming both. The hint is chosen from the composition of the `data` category, never from a single SQL line anywhere in the diff.
- **Binary files:** counted as files with zero lines in `noise`; the `noise` figure is lines, never a binary count.

## 5. Budgets

| Category | Warn | Block | Why this number |
|---|---:|---:|---|
| `code` | **300** | **400** | The lines a reviewer reads closely. Observed maximum here: 385, and the first complete single unit measured (script + fixtures + documents) was 255, so 300 warns on what deserves a second look and not on a normal unit; 400 is the ceiling of the study |
| `tests` | 500 | 900 | Tests travel with their code and are cheaper per line. Observed: 723 and 644 |
| `data` | 150 | 300 | DDL is read once but must be reviewed line by line; our real migrations are 11 and 106 lines. A small budget signals "split this migration **at write time**", which DL-43/AGENTS already require; non-SQL data gets the configuration hint instead |
| `docs` | — | — | Reported, never capped: a long document is not a review risk |
| `noise` | — | — | Reported, never capped |
| `raw` | 600 | 1,500 | `code` + `tests` + `data`: safety net for the monster review load, not an operating budget. `docs` and `noise` never count toward it |

**Exception:** `size:exception` label (plus one line in the PR body saying why the change cannot be split). It downgrades a block to a warning; it never changes the numbers. With one person, the owner is the only one who can apply it, which is the point.

**What the gate deliberately does not do:** it does not block a merge by itself (no ruleset change), it does not look at the number of files (Google's second criterion is left out on purpose: it would fire on this repository's early PRs for no benefit), and it does not read the GitHub API at all.

## 6. Files to change

| Path | Action | Why | Est. size |
|---|---|---|---|
| `contracts/quality/pr_size.py` | **new** | The metric: stdlib only, git-based, prints the category table, exit 0/1/2 | ~170 lines `code` |
| `mise.toml` | add `[tasks.size]` | One command for the owner and the agent; same invocation in local and CI | ~3 lines |
| `scripts/test_hooks.sh` | add fixtures | Every quality script here has fixtures; the PR adds 29 assertions (9 original + 10 review fixes + 9 first advisory round + 1 second round) covering clean, warn, block, exception flag and env, deletion, rename across directories, docs/noise, tests, data hints (pure and mixed), raw, boundary, root testdata, flag conflicts, `--json` structure, CLI errors, missing base, git environment errors and binary-only changes | ~200 lines `tests` |
| `.github/workflows/pr-size.yml` | **new** | Informational workflow (S7): prints the table in the PR step summary, read-only, never blocks on size; runs the base commit's script copy when it exists | ~68 lines `data` |
| `AGENTS.md` | 2 edits | Rule under `## Worktrees and merge`; row in `## Commands`; one line in `## Forbidden` | ~5 lines `docs` |
| `CONTRIBUTING.md` | 1 edit | Bullet in `## Checks before every change` | ~2 lines `docs` |
| `docs/DECISIONS.md` | **DL-44** row | The decision, its discarded options and its trigger, in the same shape as DL-43 | 1 row |
| `docs/TESTING.md` | 1 row | `mise run size` in the "Run a single part" table | ~1 line |
| `README.md` | 1 row | The task in the `mise tasks` table | ~1 line |
| `odd/tasks/pr-size-budget.md` | this file | The plan and its evidence | — |

**Text added to `AGENTS.md`** (applied, DL-44):

> One PR is one self-contained change (DL-44). Run `mise run size` before opening it: `code` warns at 300 lines and blocks at 400, `tests` 500/900, `data` 150/300, and their sum (`raw`) 600/1,500; `docs` and lockfiles are reported only and never counted in `raw`. CI's `pr-size` workflow prints the same table in the PR step summary and never blocks on size. Never split a test from the code it proves; if the change is genuinely one unit, label the PR `size:exception` and say why in one line.

**DL-44, status `Confirmed, tested`** — recorded in `docs/DECISIONS.md`; updated for `raw` = code + tests + data, the corrected calibration (`code` max 385) and the informational CI workflow.

## 7. Script interface

```
python3 contracts/quality/pr_size.py [--base REF] [--head REF] [--exception] [--json] [--quiet]

  --base REF     merge base to compare against (default: origin/main)
  --head REF     revision to measure (default: HEAD); the acceptance vectors of §8 use it
  --exception    treat blocks as warnings (the label, locally)
  --json         machine output (not with --quiet)
  --quiet        only the summary line (not with --json)

SIZE_EXCEPTION=1 in the environment is the same as --exception.

Exit codes:  0 ok or warn · 1 block · 2 environment error (no git, no such base, not a
repository) or an empty range with uncommitted work — the gate measures commits, so a
false OK is refused instead of granted.
```

Output (real numbers from PR #11, used as an acceptance vector):

```
pr size: range fcc76de8363aa649c6fab81dd6b956f96dc7981a...caaa6282dc9a (16 files)
  code      89   (warn 300, block 400)
  tests    129   (warn 500, block 900)
  data     106   (warn 150, block 300)
  docs      64   (reported only)
  noise      0   (reported only)
  raw      324   (warn 600, block 1500)
pr size: OK
```

Messages, verbatim:

- `WARN pr size: code 349 over the 300 warning line. This is the part a reviewer reads closely; split by behaviour, not by file.`
- `FAIL pr size: data 431 over the 300 block line. Split the migration at write time into consecutive forward-compatible migrations (DL-43). If the change is one unit, add the size:exception label and one line in the PR body saying why.`
- `FAIL pr size: code 431 over the 400 block line. Never separate a test from the code it proves. If the change is one unit, add the size:exception label and one line in the PR body saying why.`
- `FAIL pr size: no merge base with origin/main. Run git fetch origin main.`

## 8. Acceptance tests

1. **Fixtures** in `scripts/test_hooks.sh`, in an isolated temporary repository: a clean change passes; a change over the warning line warns and exits 0; a change over the block line fails and exits 1; the same with `--exception` exits 0; a whole-file deletion of 300 lines counts as 1; a renamed `.sql` across directories and filename changes lands in `data`, not in `noise`; uncommitted work with an empty range exits 2 instead of reporting OK; `--quiet` reports the number of warnings instead of a bare OK; `docs` and lockfiles are reported only and never counted in `raw`; `tests` warn at 500; `data` blocks at 300 with the migration hint; non-SQL `data` warns with the configuration hint and no migration advice; `raw` warns when code + tests exceed 600; exactly 400 code lines warn without blocking; root `testdata/` counts as tests; `--json --quiet` is rejected; mixed SQL + config `data` prints the combined hint; `--json` emits the documented structure and values; unknown argument, missing option value and missing base ref exit 2; a git environment error keeps git's own diagnostic; a binary-only change is counted as a file without a "nothing to measure" message; and `SIZE_EXCEPTION=1` acts as `--exception`.
2. **Reproduce history** — the three measured vectors, with `git diff` on the commit pairs (`python3 contracts/quality/pr_size.py --base <base> --head <head>` from the repository root):

| PR | base | head | expected `raw / code / tests / data / docs / noise` |
|---|---|---|---|
| #11 | `fcc76de8363aa649c6fab81dd6b956f96dc7981a` | `caaa6282dc9a0a3395348e4d9d00f4a8a97c28c1` | 324 / 89 / 129 / 106 / 64 / 0 |
| #9 | `13699772fcc3d70f9f679cd3b9380aed99832ef2` | `fc7123c4bde9318a7626272430cd022dac7dc7c1` | 1,029 / 385 / 644 / 0 / 213 / 0 |
| #6 | `2057b1e0fb25305359e656bb991204717f625612` | `d560614a9bf408445e968dc20e53855cbf580686` | 1,089 / 349 / 723 / 17 / 86 / 0 |

   #6 is the rename vector: without the normalisation of §4 it reports `data 6 / noise 11` instead of `data 17 / noise 0`.
3. `mise run test` and `mise run test-all` green (the 41 mutants included), since `test.sh` gains nothing but `test_hooks.sh` gains fixtures.
4. **Dogfooding:** `mise run size` on the PR that implements this must not block. The first round reported zero warnings; the later advisory rounds report two warnings at `code` 310 and `raw` 630, recorded in §8 rather than trimmed away.

**Result, 26-12-2026 (updated after the second advisory round):** the PR adds 29 assertions to `scripts/test_hooks.sh` (43 checks total, 14 pre-existing) and the three vectors of §8.2 reproduce exactly through the script. After the second advisory round this PR measures `code` **310** (WARN), `tests` 245, `data` 75, `raw` **630** (WARN), `docs` and `noise` reported only → `pr size: OK with warnings`, nothing blocked. The lines were not trimmed to pass: the advisory rounds added the mixed-data hint, the git error diagnostic, workflow hardening and new fixtures, and the warnings are the intended signal of a grown change; the blocks (400/1,500) remain far away. `mise run test` and `mise run test-all` are recorded in L15.

The dogfooding is recorded as it happened, including the correction: with the warning line at 250 the gate warned **on itself**, by five lines, measuring `code` **255**, `tests` 87, `data` 4, `docs` 240, `raw` 586. The script was **not** trimmed to fit — making a number pass by cutting lines is the anti-pattern the rule forbids — and the datapoint did its job: a complete single unit of work (one script, nine assertions, five documents) landed at 255, between the historical 87 and the next real value of 349. The owner raised the warning line to **300**, so this same change now reports `pr size: OK` and the warning is reserved for changes of 301 lines and above. The block stays at 400.

## 9. Sequence and what stays deferred

**One PR**, branch `arena/9cfbdfc6-nexara`: script, `mise` task, fixtures, workflow, documents and DL-44. Two PRs would be the very anti-pattern this decision bans (a gate separated from its test). Measured before the review fixes: `code` **255**, `tests` 87, `data` 4, `docs` 240, `raw` 586. The workflow (S7) added with the review fixes is `.github/workflows/pr-size.yml`: `pull_request` on opened/synchronize/reopened/labeled/unlabeled, read-only permissions, `fetch-depth: 0`, applies `size:exception` from the PR labels, writes the table to the step summary and fails only on an environment error (exit 2), never on a size block. It runs the base commit's copy of the script when it exists, falling back to the PR copy only for the PR that introduces it, so a PR cannot change the code that measures it.

| Deferred | Trigger to revisit |
|---|---|
| Required status check in the ruleset | a second contributor, or one `code` block that was correct |
| Per-category labels (`size/code`, `size/tests`) | never, unless a second contributor asks for them |
| Measuring with the GitHub API | never: git reproduces the numbers exactly and does not paginate |

Running the check inside `contracts/test.sh` is **rejected**: the suite deliberately does not fetch a base ref (`persist-credentials: false`, single commit), so it would either bill a full history fetch on every run or measure the wrong range.

## 10. Decisions taken, and what is still open

Closed on 26-12-2026: the thresholds of §5 are confirmed (S5); the label is `size:exception`; DL-44 is `Confirmed, tested`; and the `code` warning line was raised from 250 to **300** after the first dogfooding datapoint (255), which was the one threshold the data disagreed with. The block stays at 400.

Still open, and none of it blocks the merge:

1. **When the gate becomes a required check.** The informational workflow of §9 now shows the table in the PR step summary; becoming a required check waits for the trigger in §9.
2. **The branch.** The work sits on the Arena session branch `arena/9cfbdfc6-nexara` and goes to `main` from there; a `chore/pr-size-budget` branch would be a rename of the same commit series.

## Tasks

- **T1** (S4) — `odd/tasks/pr-size-budget.md`: plan, evidence, calibration and acceptance vectors; finalised in a follow-up commit of the same PR · parent · `318285a`
- **T2** (S2, S4) — `contracts/quality/pr_size.py`, `[tasks.size]` in `mise.toml`, fixtures in `scripts/test_hooks.sh` · parent · `318285a`
- **T3** (S2, S4) — documents and decision: `AGENTS.md`, `CONTRIBUTING.md`, `docs/TESTING.md`, `README.md`, `docs/DECISIONS.md` (DL-44) · parent · `318285a`
- **T4** (S4) — verification: fixtures, the three historical vectors of §8, `mise run test`, `mise run test-all`, `mise run size` on this PR, push and PR · parent · `318285a`
- **T5** (S7) — review fixes (`raw` = code + tests + data, data hints, root `testdata/`, flag conflict, corrected calibration vectors) and informational `.github/workflows/pr-size.yml`; 10 new fixtures and the suite run · parent · see Log
- **T6** (S7) — advisory review fixes: mixed data hint, git error diagnostic, dead guard and positional booleans, category docstring, binary-only files, fixtures for `--json`, CLI errors and git environment; R2-F deliberately skipped; 9 new assertions (42 checks total) · parent · see Log
- **T7** (S7) — second advisory round: rename normaliser loop, `run_git`/`resolve` refactor, empty-range git call inside the error guard, named constants with comments, binary/noise docs, workflow runs the base script copy, `SIZE_EXCEPTION` fixture; R1-A hardened; 1 new assertion (43 checks total) · parent · see Log

Route: inline. One coupled change with a single edit surface (a script, its fixtures and the documents that describe it); delegating it would split the acceptance vector from the code that must reproduce it. Skills: `cognitive-doc-design` for the documents, `mise` for the task and the lock.

## Log

- **L1** — User request verbatim: S4 above. Before it: S1 (second round through `awesome-go`), S2 (why the 400-line policy matters: agent-assisted review), S3 (third, deeper round before deciding).
- **L2** — `gentle-ai` mechanics verified from its own files: `pr-check.yml` enforces 400 inline (with the `size:exception` label) while running from the pull request's workflow file; `pr-size-policy.yml` runs from `main` under `pull_request_target` with a `sparse-checkout` of two files and is `dormant`; `check-pr-size.cjs` (187 lines) validates a frozen policy schema and an activation snapshot.
- **L3** — Measured on `gentle-ai` with GraphQL over the last 100 merged PRs: median 245, p90 1,842, max 9,281, 34 above 400, 19 above 1,000, 29 below 100. The list endpoint returns `null` for `additions`/`deletions`, so the figures come from `pullRequests` in a single query.
- **L4** — Measured on this repository: the 11-PR table of §3. Two traps found while measuring, both now in the design: the files API paginates at 30 and undercounted PR #1 by 25% (8,760 vs 11,620), and git's rename notation put a renamed `.sql` in `noise` (PR #6: `data` 6 instead of 17). `git diff --numstat` on the recorded commit pairs reproduces the API numbers exactly for #6, #9 and #11.
- **L5** — Sources read: `smartbear.com/learn/code-review/best-practices-for-peer-code-review`, the Cisco case study PDF (`static0.smartbear.co/.../code-review-cisco-case-study.pdf`), `google.github.io/eng-practices/review/developer/small-cls.html` (verbatim quotes of §2.1), arXiv 2603.26130 and arXiv 2606.15689 (preprints, labelled as such). The "70–90% of defects" figure was **not** found in the Cisco study.
- **L6** — First turn: no workflow added, no ruleset changed, no script written, nothing committed; the only file created was this one.
- **L7** — Owner's decisions: S5 (thresholds as proposed in §5) and S6 (DL-44 `Confirmed`). The label stays `size:exception`.
- **L8** — Implemented: `contracts/quality/pr_size.py` (~210 lines, stdlib only), `[tasks.size]` in `mise.toml`, nine assertions in `scripts/test_hooks.sh`, and the documents of §6 with DL-44 recorded as `Confirmed, tested`. Two defects were found while implementing and fixed: an empty range reported `pr size: OK` while the work was still uncommitted (a false green; it now exits 2), and a renamed `.sql` fell into `noise` until git's rename notation was normalised to the new path (measured on the #6 vector: `data` 6 instead of 17).
- **L9** — Verified here: the script reproduces #11 (`386/87/129/106/64/0`), #9 (`1,234/377/644/0/213/0`) and #6 (`1,175/349/723/17/86/0`) exactly; `sh scripts/test_hooks.sh` passes its 14 pre-existing checks and the 9 new ones (23 in total); this change measures `code` 255, `tests` 87, `data` 4, `docs` 240, `raw` 586. **Not run here:** `mise run test` and `mise run test-all` — this environment has no `mise`, `go`, `psql`, `pnpm` or `uv`, so neither the suite nor the 32 mutants can run. Both must pass before the merge. *(Corrected in L10: the recorded #11 and #9 vectors did not reproduce; the real values are 388/89 and 1,242/385 total lines.)*
- **L10** — Review of PR #12 found three defects: (1) `raw` summed `docs` and `noise`, so lockfile-only or docs-only PRs could block on `raw` while the documents called them reported-only; (2) the recorded #11/#9 vectors and the self-measurement did not reproduce (2 and 8 lines off; `code` maximum was 385, not 377); (3) every non-SQL `data` file got the migration hint, which misfired on `config.json`/`messages.json`/workflow YAML. Minors: root `testdata/` was missed, `SIZE_EXCEPTION` and `--json --quiet` were undocumented/ambiguous. Owner asked for the fixes and the deferred informational workflow (S7). Fixed: `raw` is now code + tests + data; SQL data prints the migration hint and other data a configuration hint; the three vectors re-measured; root `testdata/` matches; `--json` and `--quiet` are mutually exclusive and `SIZE_EXCEPTION` is documented; `.github/workflows/pr-size.yml` added.
- **L11** — Verification after the review fixes: `mise run test` green (11 of 11 steps); `mise run test-all` green (13 of 13 steps, `32 of 32 detected` mutants, data races ok); the 33 checks of `scripts/test_hooks.sh` pass; the three vectors reproduce (`324/89`, `1,029/385`, `1,089/349`); `mise run size` on this PR reports `code` 275, `tests` 159, `data` 66, `raw` 500 → OK with zero warnings; workflow YAML parsed with `yq`, `sh -n` and `py_compile` pass. `actionlint` and `zizmor` are not installed here (not run). Commits: `65713be` (fix + fixtures), `b537cf4` (informational workflow), `ca5e288` (docs), plus this log in the docs follow-up.
- **L12** — Native review (lineage `review-724a396a4a6a2076`, model `custom.amd/Qwen4-35B-A3B`) approved with 9 informational advisories. Applied before merge: R2-A (mixed `data` hint chosen from SQL/non-SQL composition; mixed fixture), R2-B (`resolve()` distinguishes a missing ref from a git failure and keeps git's stderr; fixture outside a repo), R2-C (removed the unreachable `counts` guard; `render()` takes `failed`/`exception` as keyword-only), R2-D (corrected `category()` docstring), R2-E (reconciled fixture counts: 42 checks total, 28 new); R3-001 (`--json` structure fixture); R3-002 (unknown flag and missing value exit-2 fixtures); R3-003 (binary-only files are counted; no "nothing to measure"). R2-F (prose thresholds duplicated in four documents) skipped by design: a test grepping prose is brittle and the DL row already records the authority; a threshold change updates the docs as part of the decision. Verification recorded in L13.
- **L13** — Verification after the advisory fixes: `mise run test` green (11 of 11 steps) and `mise run test-all` green (13 of 13 steps, `41 of 41 detected` mutants, data races ok); `scripts/test_hooks.sh` passes its 42 checks; the three vectors still reproduce (`324/89`, `1,029/385`, `1,089/349`); `mise run size` reports `code` 301 (WARN), `tests` 238, `data` 66, `raw` 605 (WARN), `docs` 242 reported only → OK with warnings, nothing blocked; `sh -n` and `py_compile` pass. Commit `2485a80` (code + fixtures) plus this docs commit.
- **L14** — Second native review (lineage `review-1578d262b041b193`, model `custom.amd/Qwen4-35B-A3B`) approved with 8 informational advisories, applied before merge: R1-A (the workflow now runs the base commit's copy of `pr_size.py` when it exists, falling back to the PR copy only for the PR that introduces it); R2-A (rename normaliser collapses every brace group; fixture renames `.sql` across directories and filename); R2-B (binary files documented as files with zero `noise` lines, comment clarified); R2-C (empty-range `git status` inside the error guard); R2-D (`run_git` shared by `git` and `resolve`); R2-E (named `RENAME_SIMILARITY` and `TESTDATA` constants with comments); R2-F (comment next to `BUDGETS` names the four documents to update together); R3-ENV-SIZE-EXCEPTION (fixture proves `SIZE_EXCEPTION=1`). Commit `21863c1` plus this docs commit.
- **L15** — Verification after the second advisory round: `mise run test` green (11 of 11 steps) and `mise run test-all` green (13 of 13 steps, `41 of 41 detected` mutants, data races ok); `scripts/test_hooks.sh` passes its 43 checks; the three vectors still reproduce (`324/89`, `1,029/385`, `1,089/349`); `mise run size` reports `code` 310 (WARN), `tests` 245, `data` 75, `raw` 630 (WARN), `docs` 245 reported only → OK with warnings, nothing blocked; workflow YAML parsed with `yq`, `sh -n` and `py_compile` pass. Commit `21863c1` (code, fixtures and workflow) plus this docs commit.
- **L16** — Issue #14, phase P1: every figure of §3 and §8.2 re-measured with the merged `contracts/quality/pr_size.py` on the squash commits of `main`. The three vectors already reproduce (`324/89`, `1,029/385`, `1,089/349`) and #1 already reports `docs` 5,334, so the planned row corrections and the change to DL-44's 385 were **not** applied: those published values were right, and the replacement figures in the issue came from the pre-L10 measurement. Two real defects were fixed: the §3 summary line said maximum `raw` 1,029 while #6 in the same table is 1,089, and §8.3 cited 32 mutants where `contracts/test.sh` enforces 41. The command that reproduces each §8.2 row is now written out. Verification: `mise run test` green (11 of 11 steps).
