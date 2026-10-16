-- name: GetInventory :one
SELECT * FROM inventories
WHERE item_id = $1 LIMIT 1;

-- name: CreateInventory :one
INSERT INTO inventories (
    item_id, quantity, reserved_quantity, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5
)
RETURNING *;

-- name: ReserveInventory :one
UPDATE inventories
SET reserved_quantity = reserved_quantity + $2,
    updated_by = $3,
    updated_at = CURRENT_TIMESTAMP
WHERE item_id = $1
  AND (quantity - reserved_quantity) >= $2
RETURNING *;

-- name: DeductInventory :one
UPDATE inventories
SET quantity = quantity - $2,
    reserved_quantity = reserved_quantity - $2,
    updated_by = $3,
    updated_at = CURRENT_TIMESTAMP
WHERE item_id = $1
  AND reserved_quantity >= $2
RETURNING *;

-- name: ReleaseInventory :one
UPDATE inventories
SET reserved_quantity = reserved_quantity - $2,
    updated_by = $3,
    updated_at = CURRENT_TIMESTAMP
WHERE item_id = $1
  AND reserved_quantity >= $2
RETURNING *;

-- name: RestoreInventory :one
UPDATE inventories
SET quantity = quantity + $2,
    updated_by = $3,
    updated_at = CURRENT_TIMESTAMP
WHERE item_id = $1
RETURNING *;
