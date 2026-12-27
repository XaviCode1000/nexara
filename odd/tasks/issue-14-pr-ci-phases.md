# issue-14-pr-ci-phases

Feature: Issue #14 · Repository, CI and supply-chain plan in phases · Scope: `.github/**`, `docs/**`, `CONTRIBUTING.md`, `odd/tasks/**` · Date: 2026-12-26

## Specs

- **S1** — User: "vamos a implementar la issue 14"
- **S2** — User: "abre la pr's y las mergeas hasta cerrar la issue"; then "una a una".
- **S3** — Issue #14 Rules for every phase: "Branch from `origin/main` with `mise run start <branch>`, one worktree per phase." · "`mise run test` green before every commit; `mise run test-all` before closing the phase." · "The phase updates its own documentation **in the same PR**. No "docs later" PRs." · "PR title in Conventional Commits; squash merge only (`gh pr merge --squash`)." · "A phase starts only when the previous one is merged, so no stack of unmerged branches." · "Tick the box in the phase table only when the PR is merged, and link the PR number."
- **S4** — P1 acceptance: "Running the three documented commands reproduces all three vectors exactly; no threshold, fixture or script line changes. Median stays `code` 44, `raw` 136."
- **S5** — P2 acceptance: "A PR whose base moved after the last push reports the PR's own numbers, not the base's; the workflow still never blocks on size (only an environment error fails it); `actionlint`/`zizmor` clean if available, otherwise `sh -n` and a YAML parse."
- **S6** — P3 acceptance: "The template renders on a new PR; the issue templates appear in the chooser; every required checkbox maps to something the repository can actually check. The rendered security policy page has no broken link."
- **S7** — P4 acceptance: "Nightly shows two jobs, both green, and exposes a downloadable log; the 17.12 job fails loudly if `mise` cannot install it (no silent skip)."
- **S8** — P5 acceptance: "The next weekly run opens at most one grouped PR per ecosystem, and CI is honest about a proposal that is too young. If adding `npm` turns out to fight `verify.py` in a way that cannot be expressed with `cooldown`, the outcome is to record that in `DECISIONS.md`, not to disable `verify.py`."
- **S9** — S2 closes the tracking issue only after all five phases are merged and ticked: "Tick the box in the phase table only when the PR is merged, and link the PR number."

## Tasks

- **T1** (S1, S3, S4) — P1: re-measure the published calibration and correct what does not reproduce (`odd/tasks/pr-size-budget.md`); PR #17, squash `dfaec07` · inline · see Log
- **T2** (S5) — P2: measure the PR head in `.github/workflows/pr-size.yml`, document CodeQL default setup (`docs/ARCHITECTURE.md` §10) and record it in a DL; PR, merge, tick `P2` · inline · see Log
- **T3** (S6) — P3: `.github/PULL_REQUEST_TEMPLATE.md`, `.github/ISSUE_TEMPLATE/*`, `.github/SECURITY.md`, `CONTRIBUTING.md`; PR, merge, tick `P3` · `gentle-ai-worker` (context backstop) · see Log
- **T4** (S7) — P4: nightly PostgreSQL 17.12 job with artifact upload and `fail-fast: false`, `workflow_dispatch` in `ci.yml`, `docs/TESTING.md`/`docs/VERIFICATION.md`; PR, merge, tick `P4` · `gentle-ai-worker` (context backstop) · see Log
- **T5** (S8) — P5: `.github/dependabot.yml` for `gomod` and `npm` (pnpm lockfiles) grouped weekly with `cooldown`, `CONTRIBUTING.md` note; PR, merge, tick `P5` · inline · see Log
- **T6** (S9) — Tick every box in issue #14 with its PR number and close the issue · parent · see Log

Route: inline, one phase per worktree and PR (issue rule 6 forbids stacking). Skills: `cicd-github-actions-architect` for the workflows, `yq-jaq` for the YAML files, `cognitive-doc-design` for the documents.

## Log

- **L1** — User request verbatim: "vamos a implementar la issue 14"; then "abre la pr's y las mergeas hasta cerrar la issue" and "una a una".
- **L2** — P1 re-measured on `e45bb43` with the merged `contracts/quality/pr_size.py`: the three §8.2 vectors already reproduce (`324/89`, `1,029/385`, `1,089/349`) and #1 already reports `docs` 5,334, so the issue's replacement figures (which came from the pre-L10 measurement) were not applied. Two genuine defects fixed: §3 summary maximum `raw` 1,029 → 1,089, and §8.3 mutants 32 → 41.
- **L3** — P1 merged as `dfaec07` (PR #17, squash, CI suite/title/pr-size/CodeQL green, `mise run test-all` 41/41 detected). P2: `.github/workflows/pr-size.yml` now passes `github.event.pull_request.head.sha` via `env` as `--head` (the checkout under `pull_request` is the merge commit, which includes base changes once `main` moves); CodeQL default setup documented in `docs/ARCHITECTURE.md` §10 (API: `languages: actions, go, javascript-typescript, python`, `schedule: weekly`, SARIF in Security tab); DL-46 records the head rule and the pinning exception; §4 of `odd/tasks/pr-size-budget.md` names both SHAs.
- **L4** — P2 merged as `b4880c0` (PR #20; native review `review-8250411556f72ac8` approved and burned, DL renumbered 46 after PR #18 took DL-45). P3 implemented by `gentle-ai-worker` in worktree `docs/issue-14-p3-entry-points`: `.github/PULL_REQUEST_TEMPLATE.md`, `.github/ISSUE_TEMPLATE/{bug_report.md,feature_request.md,config.yml}`, `.github/SECURITY.md` (absolute blob/main links, private vulnerability reporting enabled), and a 4-line "When to open an issue" section in `CONTRIBUTING.md`. Validation: `yq` parses `config.yml` and both template front matters; every absolute URL in `.github/SECURITY.md` points to a file that exists.
- **L5** — P3 merged as `55b7967` (PR #21; native review `review-fcbddde687abf7ff` approved and burned). P4 implemented by `gentle-ai-worker` in `ci/issue-14-p4-postgres-matrix`: `nightly.yml` matrix 18.7/17.12 with `fail-fast: false`, `mise use conda:postgresql@17.12` for the 17.12 variant (no fallback), `test-all` log uploaded with `actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9` (`# v7.0.2`, SHA verified with `git ls-remote`) retained 7 days under `if: always()`, govulncheck/pnpm audit only on 18.7; `ci.yml` gains `workflow_dispatch`; `docs/TESTING.md` and `docs/VERIFICATION.md` state the CI coverage and that 17.12 is a nightly variant. Stale `32 mutations` comment in `nightly.yml` corrected to 41.
- **L6** — P4 merged as `43f9948` (PR #26; native review `review-fe571b01987b384f` approved and burned, advisories on the missing 17.12 version assertion and the remaining stale "32 mutations" test-step comment). Nightly `workflow_dispatch` run `52184336534` triggered on `main` to verify both jobs and the artifact. P5: `.github/dependabot.yml` gains `gomod` (`/contracts/go`) and `npm` (`/contracts/ui`, `/contracts/supply/lock`) with the same cooldown ladder and grouped weekly PRs; `CONTRIBUTING.md` states that a proposal younger than 7 days waits for `verify.py` instead of becoming an exception.
