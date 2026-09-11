-- name: GetItem :one
SELECT * FROM items
WHERE id = $1 LIMIT 1;

-- name: GetItemBySKU :one
SELECT * FROM items
WHERE sku = $1 LIMIT 1;

-- name: ListItems :many
SELECT * FROM items
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: CreateItem :one
INSERT INTO items (
    id, sku, name, price, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6
)
RETURNING *;

-- name: UpdateItem :one
UPDATE items
SET name = $2,
    price = $3,
    updated_by = $4,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING *;
