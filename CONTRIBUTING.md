# Contributing to Nexara

This file covers day-to-day workflow only. [AGENTS.md](AGENTS.md) governs programming rules and has precedence over this file; [docs/DECISIONS.md](docs/DECISIONS.md) holds the decisions and their status (`Confirmed`, `Recommended`, `Pending`). Do not change a `Confirmed` decision or a pinned version without asking first. All project artifacts are in English; UI copy lives only in `contracts/ui/messages.json` (FR, AR, EN).

## When to open an issue

Open an issue for a bug or unplanned change not yet covered by [docs/BACKLOG.md](docs/BACKLOG.md) or [docs/DECISIONS.md](docs/DECISIONS.md). If a BACKLOG task or a decision already covers the work, skip the issue and open the PR directly, linking `H1-xx` or `DL-xx`.

## Environment setup

Activate the local branch guard once per clone (`git config` is not committed):

```bash
git config core.hooksPath .githooks
git config fetch.prune true
```

Start every task with `mise run start <branch>`: it fetches and creates the worktree `../nexara-wt/<branch>` on a new branch from `origin/main`, leaving the main checkout on `main` and clean. With `core.hooksPath` inside the repo, each worktree runs that branch's hooks; use a user-owned hooks directory if checking out untrusted branches. The ruleset on `main` remains the real enforcement.

## Branches and merge

- **GitHub Flow:** `main` plus short-lived branches `feat/…`, `fix/…`, `chore/…`.
- **Main checkout:** stays on `main` and clean — no commits, pulls or new branches there.
- **One worktree per task:** commit, test and push from the task worktree.
- **One test suite at a time:** suites share the disposable database.
- **Squash merge only:** `gh pr merge --squash`, never `--delete-branch`. One PR becomes one commit on `main`, keeping history linear.
- **Cleanup after merge:** verify the PR is merged and its `headRefOid` equals `git rev-parse HEAD` in the worktree, then `git worktree remove <path>` (no `--force`), delete the local branch, and run `git pull --ff-only` in the main checkout.
- With a single developer, require a PR and green CI but **0 approvals** (you cannot approve your own PR).

## Commits and PR titles

- [Conventional Commits](https://www.conventionalcommits.org): `type(scope): subject`, with `!` allowed before `:` for breaking changes. Allowed types: `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `build`, `ci`, `chore`, `revert`.
- The PR title is the commit message that reaches `main` under squash merge. `.github/workflows/pr-title.yml` validates it on `opened`, `edited`, `synchronize` and `reopened`, so correcting a title re-runs only that check.

## Checks before every change

- `mise run test` before every commit; `mise run test-all` before closing a task. Never run two suites at once: they share a disposable database.
- `mise run size` before opening a PR (DL-44). The budget is per review category, never raw lines: `code` warns at 300 and blocks at 400, `tests` 500/900, `data` 150/300, and their sum (`raw`) 600/1,500. `docs` and lockfiles are reported only and never counted in `raw`. A whole-file deletion counts as one line. If a change is genuinely one unit, apply the `size:exception` label and write one line in the PR body saying why; the gate is local, so the label is a decision, not a bypass. CI's `pr-size` workflow prints the same table in the PR step summary and never blocks on size.
- `suite` (`.github/workflows/ci.yml`) and `title` (`.github/workflows/pr-title.yml`) are the required status checks for `main`.

## Dependencies and the 7-day wait

- Exact versions, lock files, no install scripts, official registries only; the Go core allows zero external dependencies. `contracts/supply/verify.py` enforces the 7-day wait for npm and Go, and `UV_EXCLUDE_NEWER=7 days` applies to Python. DL-40 (**Confirmed**) pins `minimumReleaseAge: 10080` in `contracts/ui/pnpm-workspace.yaml`.
- **While there is a single person, no urgent exception is approved:** `contracts/supply/exceptions.txt` stays empty. An urgent patch skipping the 7 days requires a second person's approval (P-9), re-evaluated before the pilot.
- Dependabot's `cooldown` applies to version updates only; security PRs open immediately (GitHub Docs). They **also wait 7 days before merging** while solo: cooldown is not a merge gate, and one person's review does not replace the second approval.
- If Dependabot proposes a package younger than 7 days, `contracts/supply/verify.py` fails until the package reaches the 7-day mark and the PR waits; it is not an exception.

## Releases, deploys and rollback (DL-41)

- Annotated `vX.Y.Z` tags on `main`. `v0.1.0` is tagged when `demo.sh` passes 3 times, `mise run test-all` passes and CI is green, **all on the same commit**; that release is explicitly **not sellable** (Milestone 1, simulated GPS). Production deploys only from tags, never from `main`.
- `gps version` reports version, commit and build date, injected at build time with `-ldflags -X` (the Go module lives in `contracts/go`, so a root tag does not set its version). Each release keeps its component list (CycloneDX) and hash.
- **Rollback returns to the previous tag without touching the database.** SQL migrations are forward only, expand before contract: add first what the previous binary understands, remove only in a later version. Each migration records in the database whether it is `compatible` or `incompatible` when applied; the binary requires a minimum schema version, tolerates later compatible migrations and refuses to start if the database records a later incompatible one.
- Last resort: restore the daily backup, losing up to 24 h of data that the GPS already erased after ACK. Point-in-time recovery (WAL archiving) is evaluated before the pilot. No down migrations.

## Repository settings to apply manually

Merging these files does **not** change GitHub settings. In the repository settings, apply:

1. **Pull requests → Merge button:** allow squash merging only, default to squash, include the PR title as the commit message, and automatically delete head branches.
2. **Branches → Branch protection rules for `main`:** require a pull request before merging with 0 approvals, require status checks `suite` and `title`, and do not allow bypassing.
3. **Code security → Code scanning:** keep CodeQL **default setup disabled**; `.github/workflows/codeql.yml` is the advanced setup (DL-48).
