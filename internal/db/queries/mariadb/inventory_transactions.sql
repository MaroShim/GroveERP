-- name: CreateInventoryTransaction :exec
INSERT INTO inventory_transactions (
    id, item_id, warehouse_id, transaction_type, quantity, balance_after, reference_id, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: ListInventoryTransactionsByItem :many
SELECT * FROM inventory_transactions
WHERE item_id = ?
ORDER BY created_at DESC
LIMIT ?;

-- name: ExistsInventoryTransactionByReference :one
SELECT EXISTS (
    SELECT 1 FROM inventory_transactions
    WHERE item_id = ? AND transaction_type = ? AND reference_id = ?
);

-- name: ListInventoryTransactionsByItemCursor :many
SELECT * FROM inventory_transactions
WHERE item_id = ?
  AND (sqlc.arg(cursor_id) = '' OR id < sqlc.arg(cursor_id))
ORDER BY id DESC
LIMIT ?;
