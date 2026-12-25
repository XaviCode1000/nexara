# PostgreSQL: pgx v5 + sqlc (and when an ORM)

> Verified with `github.com/jackc/pgx/v5 v5.13.0` (2026-11) and `sqlc v1.32.0`.
> This skill's templates **really compile and generate code**; they are not
> sketches.

## 1. Choosing the data layer

| Option | Latest release | Use it if | Do not use it if |
|---|---|---|---|
| **Native pgx** (`pgxpool`) | v5.13.0 (2026-11) | COPY, LISTEN/NOTIFY, batch, jsonb/arrays/ranges, pooling control, maximum performance | you need `database/sql` because the rest of the stack demands it |
| **database/sql + pgx stdlib** | same | tools that ask for `*sql.DB` (instrumentation, sqlx, some ORMs) | you want the last word in performance |
| **sqlc** | v1.32.0 (2026-11) | you write SQL and want generated types, without reflection | highly variable dynamic queries (combinatorial filters) |
| **sqlx** | v1.4.0 (2024-04) | you need helpers over `database/sql` and already have it | new project: `pgx.CollectRows` covers the same |
| **GORM** | v1.31.2 (2026-06) | simple administrative CRUD, team without SQL | the schema is the business core: you will end up fighting the ORM |
| **ent** | v0.14.6 (2026-03) | graph model, code generation, large team | you want readable SQL reviewable by DBAs |
| **bun** | v1.3.0 (2026-10) | SQL-first with builder and migrations | you already have sqlc |

**Default recommendation for new services**: `pgxpool` + `sqlc`.
Reason: SQL is read by a DBA, code is read by a compiler. If a query
stops matching the schema, the build fails instead of failing in production.

## 2. Pool: the configuration that prevents incidents

```go
cfg, err := pgxpool.ParseConfig(dsn)
cfg.MaxConns = 10                       // <= max_connections / number of replicas
cfg.MinConns = 2
cfg.MaxConnLifetime = time.Hour          // survives a failover
cfg.MaxConnIdleTime = 15 * time.Minute
cfg.HealthCheckPeriod = 30 * time.Second
cfg.ConnConfig.ConnectTimeout = 5 * time.Second

pool, err := pgxpool.NewWithConfig(ctx, cfg)
// NewWithConfig does NOT connect: do an explicit Ping to fail at startup,
// not on a user's first request.
if err := pool.Ping(ctx); err != nil { return err }
```

Classic mistakes:
- **Default `MaxConns` (max(4, GOMAXPROCS)) × replicas > Postgres
  `max_connections`** → `too many clients already` under load. Compute:
  `max_connections × 0.8 / replicas`.
- **Not doing `Ping` at startup** → the pod starts "healthy" and fails on the first request.
- **High `MinConns` in many pods** → hundreds of idle connections consuming
  server memory.
- **Forgetting `defer pool.Close()`** in short-lived processes (CLI, jobs).

## 3. Idiomatic queries

```go
// One row: QueryRow + Scan (no Rows, no manual close)
err := pool.QueryRow(ctx, `SELECT id, name FROM items WHERE id = $1`, id).
    Scan(&it.ID, &it.Name)
if errors.Is(err, pgx.ErrNoRows) { return ErrNotFound }   // translate to the domain

// Many rows: CollectRows + RowToStructByName (maps by `db` tag)
rows, _ := pool.Query(ctx, q, ids)
items, err := pgx.CollectRows(rows, pgx.RowToStructByName[Item])

// Transaction: BeginFunc manages rollback on error, panic or canceled ctx
err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
    if _, err := tx.Exec(ctx, q1, a); err != nil { return err }
    return tx.Commit(ctx)   // in BeginFunc, Commit is called explicitly
})
```

**Never** return `pgx.ErrNoRows` to the domain: it is a driver detail.
Translate it to `ErrNotFound` and let the handler decide the 404.

**Never** run `Query` without consuming and closing `rows` (forgetting it leaves the connection
busy until timeout). `rows.Err()` after the loop is mandatory.

## 4. Postgres errors: SQLSTATE, not strings

```go
var pgErr *pgconn.PgError
if errors.As(err, &pgErr) {
    switch pgErr.Code {
    case "23505":   // unique_violation
        return ErrConflict
    case "23503":   // foreign_key_violation
        return ErrInvalidReference
    case "40001":   // serialization_failure (SERIALIZABLE): retry
        return ErrRetry
    }
}
```

Using `strings.Contains(err.Error(), "duplicate key")` works until the day the
server language or the Postgres version changes. `pgErr.Code` is the stable
contract of the protocol.

## 5. sqlc: typed SQL without magic

Verified configuration (`templates/pgx-postgres/sqlc.yaml`, format `version: "2"`):

```yaml
version: "2"
sql:
  - engine: "postgresql"
    schema: "schema.sql"
    queries: "queries.sql"
    gen:
      go:
        package: "db"
        out: "internal/db"
        sql_package: "pgx/v5"
        emit_json_tags: true
        emit_pointers_for_null_types: true
        emit_empty_slices: true
        emit_interface: true
```

Annotated queries:

```sql
-- name: GetItem :one
SELECT id, external_id, name, status, created_at, updated_at
FROM items WHERE id = $1;

-- name: ListItems :many
SELECT id, external_id, name, status, created_at, updated_at
FROM items
WHERE (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status')::text)
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;
```

**Flow verified in this session:**

```
$ sqlc generate && go build ./...
SQLC_BUILD_OK
```

Details we discovered by running it, and that save time:
- **Comments leak.** sqlc copies the comment preceding a
  query into the generated method's doc. A 10-line explanatory block ended up
  inside `Querier`. Leave one line per query; long explanations go
  in `sqlc.yaml` or a README.
- **`sqlc` does not generate migrations.** It reads `schema.sql` to know types. Keep
  `schema.sql` and your migrations aligned or you will generate structs that do not exist
  in the DB.
- **stdlib `uuid` works.** With Go 1.27, the override
  `db_type: "uuid"` → `go_type: {import: "uuid", type: "UUID"}` generated
  `import "uuid"` (standard package) and compiled without adding `google/uuid`:

```
$ head -12 internal/db/models.go
import ( "time"; "uuid" )
```

This removes the `github.com/google/uuid` dependency (v1.6.0, 2024-01) in
projects with `go 1.27+`.

Useful commands:
```bash
sqlc generate      # generates
sqlc vet           # validates that queries can be explained (optional DSN needed)
sqlc diff          # CI: fails if generated code does not match the SQL
```

## 6. Migrations

| Tool | Latest release | When |
|---|---|---|
| **goose** | v3.30.2 (2026-11) | SQL + Go, embeddable in the binary (`//go:embed migrations`), ideal for services |
| golang-migrate | v4.20.1 (2026-09) | you already have it; mature CLI and many drivers |
| atlas | v1.4.0 (2026-11) | you want declarative schema diff, migration lint and team policies |

Rules that prevent outages:
1. **Immutable migrations**: an applied one is not edited, it is fixed with another.
2. **Backward compatible**: deploy code tolerant of both schemas
   (expand → migrate → contract), not the other way around.
3. **No `ALTER TABLE ... SET NOT NULL` on large tables without a strategy**:
   it blocks. Use `NOT VALID` + `VALIDATE CONSTRAINT`.
4. **Indexes with `CREATE INDEX CONCURRENTLY`** outside a transaction.
5. **Migration and code in the same PR**, with rollback documented.

## 7. N+1: the problem that really will happen to you

```go
// WRONG: 1 query + N queries (N+1)
for _, o := range orders {
    lines, _ := q.ListLinesByOrderID(ctx, o.ID)   // 100 orders -> 101 round-trips
}

// RIGHT: one query with ANY($1)
lines, _ := q.ListLinesByOrderIDs(ctx, orderIDs)
// or a JOIN returning the aggregate and grouping it in memory
```

Detect it with `pg_stat_statements` or with a query log in development.
Add a query counter per request in integration tests: if it grows with
the number of rows, you have an N+1.

## 8. Data layer checklist

- [ ] `MaxConns` computed against real `max_connections`, not by default.
- [ ] `Ping` at startup and a readiness probe that checks it.
- [ ] `context.Context` in **all** calls; no internal `context.Background()`.
- [ ] Driver errors translated to domain errors (`ErrNotFound`, `ErrConflict`).
- [ ] SQLSTATE (`pgErr.Code`) instead of comparing strings.
- [ ] No `SELECT *`; explicit columns.
- [ ] No N+1; no concatenated dynamic queries.
- [ ] Versioned, immutable, backward-compatible migrations.
- [ ] Integration tests with real Postgres (testcontainers), not only mocks.
