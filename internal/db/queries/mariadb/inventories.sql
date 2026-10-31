-- name: GetInventory :one
SELECT * FROM inventories
WHERE item_id = ? LIMIT 1;

-- name: CreateInventory :exec
INSERT INTO inventories (
    item_id, warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
);

-- name: ReserveInventory :execresult
UPDATE inventories
SET reserved_quantity = reserved_quantity + ?,
    updated_by = ?,
    updated_at = CURRENT_TIMESTAMP(6)
WHERE item_id = ?
  AND (quantity - reserved_quantity) >= ?;

-- name: DeductInventory :execresult
UPDATE inventories
SET quantity = quantity - ?,
    reserved_quantity = reserved_quantity - ?,
    updated_by = ?,
    updated_at = CURRENT_TIMESTAMP(6)
WHERE item_id = ?
  AND reserved_quantity >= ?;

-- name: ReleaseInventory :execresult
UPDATE inventories
SET reserved_quantity = reserved_quantity - ?,
    updated_by = ?,
    updated_at = CURRENT_TIMESTAMP(6)
WHERE item_id = ?
  AND reserved_quantity >= ?;

-- name: RestoreInventory :execresult
UPDATE inventories
SET quantity = quantity + ?,
    updated_by = ?,
    updated_at = CURRENT_TIMESTAMP(6)
WHERE item_id = ?;

-- name: RestockInventory :exec
INSERT INTO inventories (
    item_id, warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_by, updated_by
) VALUES (
    ?, ?, ?, 0, 10, ?, ?
)
ON DUPLICATE KEY UPDATE
    quantity = quantity + VALUES(quantity),
    warehouse_id = CASE WHEN VALUES(warehouse_id) <> '' THEN VALUES(warehouse_id) ELSE warehouse_id END,
    updated_by = VALUES(updated_by),
    updated_at = CURRENT_TIMESTAMP(6);
