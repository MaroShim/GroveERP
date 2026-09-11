-- name: CreateInventoryTransaction :exec
INSERT INTO inventory_transactions (
    id, item_id, transaction_type, quantity, balance_after, reference_id, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: ListInventoryTransactionsByItem :many
SELECT * FROM inventory_transactions
WHERE item_id = ?
ORDER BY created_at DESC
LIMIT ?;
