# h1-16-mockup-browsers

Feature: H1-16 Mockup in real browsers (Arabic bidi) · Scope: `contracts/ui/**`, `docs/DECISIONS.md`, `evidencias/**`, `odd/tasks/**` · Date: 2026-12-28

## Specs

- **S1** — `docs/BACKLOG.md` §H1-16 verbatim:
  **Do:** open [mockup.html](../contracts/ui/mockup.html) in Arabic in Chrome, Firefox and Safari. **It is the first thing in the interface:** it decides whether `<bdi>` or Unicode controls are used.
  **Acceptance**
  - "2–8 °C", "-18.4 °C", times and plates read well in all three. A screenshot of each in `evidencias/`.
  - The result is written in [DECISIONS.md](DECISIONS.md).
  ```bash
  xdg-open ui/mockup.html      # visual check; in Safari a Mac or an iPhone is needed
  ```
- **S2** — `AGENTS.md` Worktrees: "The main checkout stays on `main` and clean: no commits, pulls or new branches there." · "One worktree per task: `mise run start <branch>` creates `../nexara-wt/<branch>` from `origin/main`."
- **S3** — `AGENTS.md` A task is done when: "Its check and `mise run test-all` pass." · "The documentation matches the code." · "The summary states what changed, what was not tested and what was left out."
- **S4** — `AGENTS.md` Forbidden (never): "Weakening, skipping or deleting a test to make it pass. If the test is wrong, say so and wait." · "Writing 'tested' without having run it. Provide the command and output." · "Changing a pinned version or a **Confirmed** decision without asking."
- **S5** — `AGENTS.md` Language: "The entire project must be in English: documentation, comments, tests, names, configuration and messages."

## Tasks

- **T1** · S1 · done: 6 Arabic views captured at 1280×720 in Chrome 159.0.8154.112 and Zen 1.28b (Gecko) with `<bdi>` default mode; `evidencias/2026-12-28/h1-16/` (12 PNG + `captures.log`).
- **T2** · S1 · done: `docs/DECISIONS.md` DL-50 (keep `<bdi>`; Chrome and Gecko tested, stock Firefox and Safari pending); `docs/QUESTIONS.md`, `docs/ARCHITECTURE.md` and `docs/BACKLOG.md` H1-16 updated.
- **T3** · S1-S5 · branch commit `docs/h1-16-mockup-browsers`, verify `mise run lint`, `mise run test-all` under flock, `mise run size`; report what could not be tested and why

## Log

- **L1** — Split agreed with session `01a2b9f5-f6fc-77cc-99b8-4de03013914d`: A takes H1-13 → H1-14 → H1-15 → H1-20; B takes H1-16 → H1-17 → H1-18 → H1-19. DB-backed commands wrapped in `flock /tmp/nexara-db-suite.lock bash -c '<command>'`.
- **L2** — Evidence gap: this Linux host has Chrome 159 and Zen 1.28b (Firefox-based Gecko) but no stock Firefox and no Safari (needs a Mac or iPhone); WebKitGTK/Epiphany automation crashes. Human decision: "Cerrar con evidencia parcial" (close H1-16 with honest partial evidence in DECISIONS.md, Safari and stock Firefox pending in QUESTIONS.md).
