# H1-15 · HTTP attacks

Branch `feat/h1-15-http-attacks` in its own worktree, base `189776b` (main after H1-14 and H1-16).

## Specs

- **S1** `docs/BACKLOG.md` H1-15 verbatim:
  **Do:** a test that walks **every** registered route with a session from another company.
  **Acceptance**
  - Someone else's id and a non-existent id give the same response: 404.
  - Revoked or expired session, or one from a disabled or removed user: 401 on the next request.
  - A new route without a case in the test turns it red.
  - 200 concurrent requests from two companies: no mixed response.
  ```bash
  cd go && go test -race -run TestAttacks ./cmd/gps
  ```
- **S2** Route inventory must be enforced from the real router, not a hand-written list: test calls the API `Handler.ServeHTTP` with an unsupported method on a candidate path or better add a small exported/derived inventory (e.g. `api.Routes()` returning the method+pattern pairs the Handler registers, or serve a synthetic pattern and let `mux.Handler(r)` classify); the test must fail when a new `mux.HandleFunc("... /api/...")` line is added to `contracts/go/api/api.go` without a matching case in the test table. Route pattern has placeholders `{id}`; the test substitutes ids of company A and B and a nonexistent id.
- **S3** Every route with a company-B session (or other company id) must never leak or mutate company-A data: for each route pattern in the inventory, with a session of company B and an id belonging to company A (notice/incident id, asset id) the response must equal the response for a non-existent id `2147483647` byte-for-byte (status and body), except routes whose documented behavior differs only by 404 vs 400 for malformed ids (normalize to a valid numeric id for both). `POST /api/v1/session` and `DELETE /api/v1/session` need their own listed case (they carry no id): session, sign-out semantics.
- **S4** Session invalidation is 401 on the very next request on every authenticated GET route (`/api/v1/assets`, `/api/v1/assets/{id}/readings`, `/api/v1/alerts`, `POST /api/v1/alerts/{id}/acknowledge`) in four cases: revoked session (`DELETE /api/v1/session` first), expired session (`expires_at` in the past, set through the database as owner), disabled user (`security.app_user.active = false`), and removed membership (delete from `security.membership`). Check no data body and no mutation (notice still unacked, no access_log growth for the denied request).
- **S5** Concurrency: 200 concurrent requests mixed from two companies (100 each, alternating GET `/api/v1/assets`, GET `/api/v1/alerts`, GET `/api/v1/assets/{id}/readings`) under `-race`, verifying every response belongs to the caller's own company (asset/notice ids/names from the seeded two companies never appear in the other company's response) and all succeed (200). Must run reliably in `TestAttacks` with `-race` in reasonable time (use enough pool connections; keep timeouts sane; do not leak goroutines).
- **S6** Tests live in `contracts/go/cmd/gps/attacks_test.go` `TestAttacks`, against the real `gps api` binary and scratch databases (reuse helpers from `assets_test.go`, `session_test.go`; keep `attacks_test.go` under the 500-line file limit and lint rules). Add 3+ new compiling Go mutants in `contracts/mutants.sh` and update every quoted count (72 → new total) in `contracts/test.sh`, `README.md`, `docs/SECURITY.md`, `docs/TESTING.md`, `docs/ARCHITECTURE.md`; if permissions count changes (126), update those quotes.
- **S7** Docs: `docs/BACKLOG.md` "**Implemented** (date)" note under H1-15 in H1-14 style, `docs/SECURITY.md` (what the attack suite proves, the route inventory enforcement), `docs/TESTING.md`, `docs/ARCHITECTURE.md` if needed; `mise run lint`, `flock -o /tmp/nexara-db-suite.lock bash -c 'mise run test-all'` (must end with `N of N detected` matching the count), `mise run size`. Never edit `mise.toml`, `mise.lock`, `contracts/go/.golangci.yml`, `contracts/quality/`, or applied migrations; no suppression comments; English only. Commit with Conventional Commit on the branch; do not push or open a PR (parent owns delivery and native review). If a route's behavior is wrong (e.g. an id leak), fix the handler only in `contracts/go/api` and document it.

## Tasks

- **T1** · S1, S2 · route inventory from the real router so a new route without a case fails
- **T2** · S3, S4, S5 · cross-company cases, session invalidation matrix, 200 concurrent requests
- **T3** · S6 · `TestAttacks`, 3+ mutants and all count updates
- **T4** · S7 · docs, `mise run lint`, `test-all`, `mise run size`, commit

## Log

- **L1** User: organize remaining Milestone 1 work into separate PRs in dependency order and implement one at a time.
- **L2** BACKLOG H1-15: see S1.
- **L3** Parent delegated to `gentle-ai-worker` (context backstop); parent owns checks, native review, PR, merge.

- **L4** Worker `my970moq-3-6j38` failed with 429 before touching files; parent implemented T1–T4 inline: `Server.routes()`/`Routes()` single route list in `contracts/go/api/api.go`, `attacks_test.go` (`TestAttacks`: case table vs registered routes, same 404 for foreign and unknown ids with no mutation, 401 next request for revoked/expired/disabled/removed-membership sessions, 200 concurrent requests from two companies under -race) and `attacks_routes_test.go` (source regex check so a new route without a case turns red). 3 new Go mutants (72→75), docs.
