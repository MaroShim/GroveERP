-- name: GetInventory :one
SELECT * FROM inventories
WHERE item_id = $1 LIMIT 1;

-- name: CreateInventory :one
INSERT INTO inventories (
    item_id, warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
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

-- name: RestockInventory :one
INSERT INTO inventories (
    item_id, warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_by, updated_by
) VALUES (
    $1, $2, $3, 0, 10, $4, $4
)
ON CONFLICT (item_id) DO UPDATE
SET quantity = inventories.quantity + EXCLUDED.quantity,
    warehouse_id = CASE WHEN EXCLUDED.warehouse_id <> '' THEN EXCLUDED.warehouse_id ELSE inventories.warehouse_id END,
    updated_by = EXCLUDED.updated_by,
    updated_at = CURRENT_TIMESTAMP
RETURNING *;
