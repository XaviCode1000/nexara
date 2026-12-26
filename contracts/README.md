# Contracts

Code that fixes how the system must behave, with its tests. The product grows inside here (DL-32). Install and usage: [README](../README.md). How to test a single part: [TESTING](../docs/TESTING.md).

| Folder | Contents |
|---|---|
| `go/` | Dependency-free core: ports, TCP ingest, 8E decoder, freshness and rules |
| `go/cmd/` | `gps`: the product binary. `simulator`: simulated GPS devices that reproduce outage, sensor error, resends, pings and temperature excursions |
| `go/internal/simgps/` | The simulated Codec 8 Extended device shared by `simulator` and the acceptance tests |
| `go/pg/` | PostgreSQL adapter and acceptance tests with a simulated GPS |
| `sql/` | [migrations/](sql/migrations): numbered SQL migrations applied by `gps migrate` (permissions, session, log, telemetry and raw data retirement). Migrations are compatible by default; one that breaks older binaries declares `-- compatibility: incompatible` in its SQL. [test_permissions.py](sql/test_permissions.py): 67 tests |
| `json/` | JSON v1 contract: schema, example and validation |
| `ui/` | FR/AR/EN texts, live map JSON and mockup. Edit `mockup.src.html`; `mockup.html` is generated |
| `supply/` | Age and hash check. `lock/` is the reviewed set of UI dependency versions |
| `test.sh`, `mutants.sh` | The test suite and the 32 deliberate mutations |

mise shortcuts from the root: `mise run test`, `mise run test-all`, `mise run quick`, `mise run mockup`, `mise run db` and `mise run db-stop`. `mise.toml` pins the stack and exports `PG_BIN`, `PG_DSN`, `PG_CTL` and `UV_EXCLUDE_NEWER`.

**Mockup captures** (optional, needs [Obscura](https://github.com/h4ckf0r0day/obscura)): `node --experimental-websocket ui/capture.mjs output/`, with `OBSCURA` set. They use Unicode controls because Obscura ignores `<bdi>`; that is why some long lines overflow the edge.
