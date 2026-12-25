-- queries.sql — annotated queries for sqlc.
-- Long notes live in sqlc.yaml on purpose: sqlc copies the comment
-- preceding each query into the generated method's doc.

-- name: GetItem :one
SELECT id, external_id, name, status, created_at, updated_at
FROM items
WHERE id = $1;

-- name: GetItemByExternalID :one
SELECT id, external_id, name, status, created_at, updated_at
FROM items
WHERE external_id = $1;

-- name: ListItems :many
SELECT id, external_id, name, status, created_at, updated_at
FROM items
WHERE (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status')::text)
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: CreateItem :one
INSERT INTO items (name, status)
VALUES ($1, $2)
RETURNING id, external_id, name, status, created_at, updated_at;

-- name: UpdateItemStatus :execrows
UPDATE items
SET status = $2, updated_at = now()
WHERE id = $1;

-- name: DeleteItem :exec
DELETE FROM items WHERE id = $1;
