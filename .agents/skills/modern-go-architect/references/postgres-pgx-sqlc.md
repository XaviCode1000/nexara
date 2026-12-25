# PostgreSQL: pgx v5 + sqlc (y cuándo un ORM)

> Verificado con `github.com/jackc/pgx/v5 v5.13.0` (2026-11) y `sqlc v1.32.0`.
> Las plantillas de esta skill **compilan y generan código** de verdad; no son
> bocetos.

## 1. Elección de capa de datos

| Opción | Última release | Úsala si | No la uses si |
|---|---|---|---|
| **pgx nativo** (`pgxpool`) | v5.13.0 (2026-11) | COPY, LISTEN/NOTIFY, batch, jsonb/arrays/rangos, control de pooling, máximo rendimiento | necesitas `database/sql` porque el resto del stack lo exige |
| **database/sql + pgx stdlib** | igual | herramientas que piden `*sql.DB` (instrumentación, sqlx, algunos ORMs) | quieres lo último en rendimiento |
| **sqlc** | v1.32.0 (2026-11) | escribes SQL y quieres tipos generados, sin reflexión | consultas dinámicas muy variables (filtros combinatorios) |
| **sqlx** | v1.4.0 (2024-04) | necesitas helpers sobre `database/sql` y ya lo tienes | proyecto nuevo: `pgx.CollectRows` cubre lo mismo |
| **GORM** | v1.31.2 (2026-06) | CRUD administrativo simple, equipo sin SQL | el esquema es el núcleo del negocio: acabarás peleando con el ORM |
| **ent** | v0.14.6 (2026-03) | modelo de grafos, generación de código, team grande | quieres SQL legible y revisable por DBAs |
| **bun** | v1.3.0 (2026-10) | SQL-first con builder y migraciones | ya tienes sqlc |

**Recomendación por defecto para servicios nuevos**: `pgxpool` + `sqlc`.
Razón: el SQL lo lee un DBA, el código lo lee un compilador. Si una consulta
deja de encajar con el esquema, el build falla en vez de fallar en producción.

## 2. Pool: la configuración que evita incidentes

```go
cfg, err := pgxpool.ParseConfig(dsn)
cfg.MaxConns = 10                       // <= max_connections / nº de réplicas
cfg.MinConns = 2
cfg.MaxConnLifetime = time.Hour          // sobrevive a failover
cfg.MaxConnIdleTime = 15 * time.Minute
cfg.HealthCheckPeriod = 30 * time.Second
cfg.ConnConfig.ConnectTimeout = 5 * time.Second

pool, err := pgxpool.NewWithConfig(ctx, cfg)
// NewWithConfig NO conecta: haz Ping explícito para fallar en el arranque,
// no en la primera petición de un usuario.
if err := pool.Ping(ctx); err != nil { return err }
```

Errores clásicos:
- **`MaxConns` por defecto (max(4, GOMAXPROCS)) × réplicas > `max_connections`
  de Postgres** → `too many clients already` bajo carga. Calcula:
  `max_connections × 0.8 / réplicas`.
- **No hacer `Ping` al arrancar** → el pod arranca "sano" y falla al primer request.
- **`MinConns` alto en muchos pods** → cientos de conexiones ociosas consumiendo
  memoria en el servidor.
- **Olvidar `defer pool.Close()`** en procesos con vida corta (CLI, jobs).

## 3. Consultas idiomáticas

```go
// Una fila: QueryRow + Scan (sin Rows, sin cierre manual)
err := pool.QueryRow(ctx, `SELECT id, name FROM items WHERE id = $1`, id).
    Scan(&it.ID, &it.Name)
if errors.Is(err, pgx.ErrNoRows) { return ErrNotFound }   // traduce al dominio

// Muchas filas: CollectRows + RowToStructByName (mapea por tag `db`)
rows, _ := pool.Query(ctx, q, ids)
items, err := pgx.CollectRows(rows, pgx.RowToStructByName[Item])

// Transacción: BeginFunc gestiona rollback ante error, panic o ctx cancelado
err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
    if _, err := tx.Exec(ctx, q1, a); err != nil { return err }
    return tx.Commit(ctx)   // en BeginFunc, Commit se llama explícitamente
})
```

**Nunca** devuelvas `pgx.ErrNoRows` al dominio: es un detalle del driver.
Traduce a `ErrNotFound` y que el handler decida el 404.

**Nunca** hagas `Query` sin consumir y cerrar `rows` (olvidarlo deja la conexión
ocupada hasta el timeout). `rows.Err()` después del bucle es obligatorio.

## 4. Errores de Postgres: SQLSTATE, no strings

```go
var pgErr *pgconn.PgError
if errors.As(err, &pgErr) {
    switch pgErr.Code {
    case "23505":   // unique_violation
        return ErrConflict
    case "23503":   // foreign_key_violation
        return ErrInvalidReference
    case "40001":   // serialization_failure (SERIALIZABLE): reintentar
        return ErrRetry
    }
}
```

Usar `strings.Contains(err.Error(), "duplicate key")` funciona hasta el día que
cambia el idioma del servidor o la versión de Postgres. `pgErr.Code` es el
contrato estable del protocolo.

## 5. sqlc: SQL tipado sin magia

Configuración verificada (`templates/pgx-postgres/sqlc.yaml`, formato `version: "2"`):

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

Consultas anotadas:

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

**Flujo verificado en esta sesión:**

```
$ sqlc generate && go build ./...
SQLC_BUILD_OK
```

Detalles que descubrimos al ejecutarlo, y que ahorran tiempo:
- **Los comentarios se filtran.** sqlc copia el comentario que precede a una
  consulta al doc del método generado. Un bloque de 10 líneas explicativo acabó
  dentro de `Querier`. Deja una línea por consulta; las explicaciones largas van
  en `sqlc.yaml` o en un README.
- **`sqlc` no genera migraciones.** Lee `schema.sql` para conocer tipos. Mantén
  `schema.sql` y tus migraciones alineados o generarás structs que no existen
  en la BD.
- **`uuid` del stdlib funciona.** Con Go 1.27, el override
  `db_type: "uuid"` → `go_type: {import: "uuid", type: "UUID"}` generó
  `import "uuid"` (paquete estándar) y compiló sin añadir `google/uuid`:

```
$ head -12 internal/db/models.go
import ( "time"; "uuid" )
```

Esto elimina la dependencia `github.com/google/uuid` (v1.6.0, 2024-01) en
proyectos con `go 1.27+`.

Comandos útiles:
```bash
sqlc generate      # genera
sqlc vet           # valida que las consultas se pueden explicar (necesita DSN opcional)
sqlc diff          # CI: falla si el código generado no coincide con el SQL
```

## 6. Migraciones

| Herramienta | Última release | Cuándo |
|---|---|---|
| **goose** | v3.30.2 (2026-11) | SQL + Go, embebible en el binario (`//go:embed migrations`), ideal para servicios |
| golang-migrate | v4.20.1 (2026-09) | ya lo tienes; CLI madura y muchos drivers |
| atlas | v1.4.0 (2026-11) | quieres diff declarativo de esquema, lint de migraciones y políticas de equipo |

Reglas que evitan caídas:
1. **Migraciones inmutables**: una aplicada no se edita, se corrige con otra.
2. **Compatibles hacia atrás**: despliega código tolerante a ambos esquemas
   (expand → migrate → contract), no al revés.
3. **Sin `ALTER TABLE ... SET NOT NULL` sobre tablas grandes sin estrategia**:
   bloquea. Usa `NOT VALID` + `VALIDATE CONSTRAINT`.
4. **Índices con `CREATE INDEX CONCURRENTLY`** fuera de transacción.
5. **Migración y código en el mismo PR**, con el rollback documentado.

## 7. N+1: el problema que sí te va a pasar

```go
// MAL: 1 consulta + N consultas (N+1)
for _, o := range orders {
    lines, _ := q.ListLinesByOrderID(ctx, o.ID)   // 100 pedidos -> 101 round-trips
}

// BIEN: una consulta con ANY($1)
lines, _ := q.ListLinesByOrderIDs(ctx, orderIDs)
// o un JOIN que devuelva el agregado y lo agrupe en memoria
```

Detéctalo con `pg_stat_statements` o con un log de queries en desarrollo.
Añade un contador de queries por petición en tests de integración: si sube con
el número de filas, tienes un N+1.

## 8. Checklist de capa de datos

- [ ] `MaxConns` calculado contra `max_connections` real, no por defecto.
- [ ] `Ping` en el arranque y readiness probe que lo comprueba.
- [ ] `context.Context` en **todas** las llamadas; sin `context.Background()` interno.
- [ ] Errores del driver traducidos a errores de dominio (`ErrNotFound`, `ErrConflict`).
- [ ] SQLSTATE (`pgErr.Code`) en lugar de comparar strings.
- [ ] Sin `SELECT *`; columnas explícitas.
- [ ] Sin N+1; sin queries dinámicas concatenadas.
- [ ] Migraciones versionadas, inmutables y compatibles hacia atrás.
- [ ] Tests de integración con Postgres real (testcontainers), no solo mocks.
