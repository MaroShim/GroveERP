-- name: GetItem :one
SELECT * FROM items
WHERE id = ? LIMIT 1;

-- name: GetItemBySKU :one
SELECT * FROM items
WHERE sku = ? LIMIT 1;

-- name: ListItems :many
SELECT * FROM items
ORDER BY created_at DESC
LIMIT ? OFFSET ?;

-- name: CreateItem :exec
INSERT INTO items (
    id, sku, name, price, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?
);

-- name: UpdateItem :exec
UPDATE items
SET name = ?,
    price = ?,
    updated_by = ?,
    updated_at = CURRENT_TIMESTAMP(6)
WHERE id = ?;
