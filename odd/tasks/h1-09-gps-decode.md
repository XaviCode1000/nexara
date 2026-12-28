# H1-09 · `gps decode` loop

## Specs

- **S1** (L1) BACKLOG H1-09: the decoder daemon that drains the packet queue, in `docs/BACKLOG.md` §H1-09.
- **S2** Do: the loop that calls `Store.ProcessNext`.
- **S3** Killing it midway loses or repeats no records.
- **S4** With the database down it waits and continues; it does not burn CPU for nothing.
- **S5** It exposes the lag: pending packets and age of the oldest one.
- **S6** Check: `cd go && go test -run 'TestDecode|TestMultipleDecoders' ./cmd/gps ./pg`.
- **S7** DL-32: one `gps` binary, configuration only from environment (`GPS_DB_INGEST`, already required). DL-41: the command runs the startup schema check. Decoding stays with the `app_ingest` role (no new role, no grant).
- **S8** AGENTS.md: core Go is standard library only; tests must fail if the change is removed (mutant list and count updated); docs match the code.

## Tasks

- **T1** · S2–S6 · inline `contracts/go/cmd/gps/decode.go`, `main.go` dispatch, `decode_test.go` `TestDecode`
- **T2** · S5–S8 · docs, 3 mutants, counts, `mise run lint` / `test-all` / `size`

## Log

- **L1** User: «The user asked (in Spanish) to organize the remaining Milestone 1 work (H1-07 … H1-20, everything not yet merged to `main`) into separate, well-organized PRs in dependency order, and then to implement them one at a time.»
- **L2** BACKLOG H1-09 verbatim (lines 142-151): "**Do:** the loop that calls `Store.ProcessNext`. **Acceptance** Killing it midway loses or repeats no records. With the database down it waits and continues; it does not burn CPU for nothing. It exposes the lag: pending packets and age of the oldest one. `cd go && go test -run 'TestDecode|TestMultipleDecoders' ./cmd/gps ./pg`"
- **L3** Decisions: lag line on stdout `decode_lag pending=N oldest_age_s=N` at startup and every idle turn, measured with the database clock; idle wait 2 s, database-down wait 5 s; `gps decode` uses `GPS_DB_INGEST` (`app_ingest`) so `ProcessNext` keeps working with the existing grants.
- **L4** Implemented inline: `contracts/go/cmd/gps/decode.go`, `main.go` dispatch, `decode_test.go` TestDecode (3 subtests), 3 mutants (53 total), docs BACKLOG/ARCHITECTURE. RED observed with the binary unimplemented; GREEN observed. Amended into one commit.
