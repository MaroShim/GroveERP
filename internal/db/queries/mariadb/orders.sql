-- name: CreateOrder :exec
INSERT INTO orders (
    id, customer_id, total_amount, status, idempotency_key, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
);

-- name: GetOrder :one
SELECT * FROM orders
WHERE id = ? LIMIT 1;

-- name: GetOrderByIdempotencyKey :one
SELECT * FROM orders
WHERE idempotency_key = ? LIMIT 1;

-- name: ListOrdersByCustomer :many
SELECT * FROM orders
WHERE customer_id = ?
ORDER BY created_at DESC
LIMIT ? OFFSET ?;

-- name: UpdateOrderStatus :exec
UPDATE orders
SET status = ?,
    updated_by = ?,
    updated_at = CURRENT_TIMESTAMP(6)
WHERE id = ?;

-- name: CreateOrderItem :exec
INSERT INTO order_items (
    id, order_id, item_id, quantity, unit_price, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
);

-- name: ListOrderItems :many
SELECT * FROM order_items
WHERE order_id = ?
ORDER BY id ASC;

-- name: ListOrdersByCursor :many
SELECT * FROM orders
WHERE (sqlc.arg(cursor_id) = '' OR id < sqlc.arg(cursor_id))
ORDER BY id DESC
LIMIT ?;
