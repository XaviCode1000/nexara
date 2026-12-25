# nexara-repo-ci-cd

Folder structure, public GitHub repository `nexara` and a CI/CD base to start programming in the next session.
Feature: nexara-repo-ci-cd · Scope: Milestone 1 preparation (no product code) · Date: 2026-12-24

## Specs

- **S1** — "now let's prepare the folder structure of our project"
- **S2** — "then open a public github repository for our project that we are going to call nexara"
- **S3** — "set up our ci/cd base so that in the next session we can start with the code"

## Tasks

- **T1** (S1) — folder skeleton for H1-02..H1-20 (`contracts/go/cmd/gps`, `contracts/go/internal/simgps`, `contracts/sql/migrations`, `contracts/web`, `odd/tasks`) · inline · commit `ceadc4f`
- **T2** (S3) — CI/CD base in `.github/` (`workflows/ci.yml`, `workflows/nightly.yml`, `dependabot.yml`): actions pinned by verified SHA, least privileges, `concurrency`, `timeout-minutes`; validated with actionlint/zizmor or noted debt · delegated `gentle-ai-worker` · same commit `ceadc4f`
- **T3** (S2) — first commit, public repository `XaviCode1000/nexara` with `gh`, push of `main` and green CI · inline · commit `ceadc4f`

## Log

- **L1** — "now let's prepare the folder structure of our project and then open a public github repository for our project that we are going to call nexara and set up our ci/cd base so that in the next session we can start with the code"
- **L2** — The GitHub repository name is `nexara`; the Engram namespace remains `gps-telemetria` so as not to hide already stored memory.
- **L3** — Evidence: commit `ceadc4f` (133 files) pushed to `https://github.com/XaviCode1000/nexara` (public, `main` branch); CI run `51672812023`: conclusion success, job `suite` 1m 25s; worker validated actionlint v1.7.12 and zizmor 1.33.1 --pedantic with no findings and verified SHAs via git ls-remote.
