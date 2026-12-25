-- schema.sql — sample schema for sqlc (PostgreSQL).
-- It goes next to sqlc.yaml and queries.sql.
--
-- sqlc reads this file to know column types: it does not generate
-- migrations. Migrations are another tool (golang-migrate, atlas,
-- goose or your versioned .sql files). Keep both aligned or sqlc will generate
-- structs that do not match the real database.

CREATE TABLE IF NOT EXISTS items (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    -- external_id is uuid: with Go 1.27 the standard `uuid` package exists,
    -- so the sqlc.yaml override points to the stdlib and not google/uuid.
    external_id uuid       NOT NULL DEFAULT gen_random_uuid(),
    name       text        NOT NULL,
    status     text        NOT NULL DEFAULT 'pending',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT items_name_unique UNIQUE (name)
);

CREATE INDEX IF NOT EXISTS items_status_created_at_idx ON items (status, created_at DESC);
