-- schema.sql — esquema de ejemplo para sqlc (PostgreSQL).
-- Va junto a sqlc.yaml y queries.sql.
--
-- sqlc lee este fichero para conocer los tipos de columnas: no genera
-- migraciones. Las migraciones son otra herramienta (golang-migrate, atlas,
-- goose o tus .sql versionados). Mantén ambos alineados o sqlc generará
-- structs que no coinciden con la base de datos real.

CREATE TABLE IF NOT EXISTS items (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    -- external_id es uuid: con Go 1.27 existe el paquete estándar `uuid`,
    -- así que el override de sqlc.yaml apunta al stdlib y no a google/uuid.
    external_id uuid       NOT NULL DEFAULT gen_random_uuid(),
    name       text        NOT NULL,
    status     text        NOT NULL DEFAULT 'pending',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT items_name_unique UNIQUE (name)
);

CREATE INDEX IF NOT EXISTS items_status_created_at_idx ON items (status, created_at DESC);
