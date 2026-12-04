-- name: CreateInventoryTransaction :one
INSERT INTO inventory_transactions (
    id, item_id, warehouse_id, transaction_type, quantity, balance_after, reference_id, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
)
RETURNING *;

-- name: ListInventoryTransactionsByItem :many
SELECT * FROM inventory_transactions
WHERE item_id = $1
ORDER BY created_at DESC
LIMIT $2;

-- name: ExistsInventoryTransactionByReference :one
SELECT EXISTS (
    SELECT 1 FROM inventory_transactions
    WHERE item_id = $1 AND transaction_type = $2 AND reference_id = $3
);

-- name: ListInventoryTransactionsByItemCursor :many
SELECT * FROM inventory_transactions
WHERE item_id = $1
  AND (sqlc.arg(cursor_id)::text = '' OR id < sqlc.arg(cursor_id)::text)
ORDER BY id DESC
LIMIT $2;
