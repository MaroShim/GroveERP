-- name: CreateOrder :one
INSERT INTO orders (
    id, customer_id, total_amount, status, idempotency_key, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;

-- name: GetOrder :one
SELECT * FROM orders
WHERE id = $1 LIMIT 1;

-- name: GetOrderByIdempotencyKey :one
SELECT * FROM orders
WHERE idempotency_key = $1 LIMIT 1;

-- name: ListOrdersByCustomer :many
SELECT * FROM orders
WHERE customer_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: UpdateOrderStatus :one
UPDATE orders
SET status = $2,
    updated_by = $3,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING *;

-- name: CreateOrderItem :one
INSERT INTO order_items (
    id, order_id, item_id, quantity, unit_price, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;

-- name: ListOrderItems :many
SELECT * FROM order_items
WHERE order_id = $1
ORDER BY id ASC;

-- name: ListOrdersByCursor :many
SELECT * FROM orders
WHERE (sqlc.arg(cursor_id)::text = '' OR id < sqlc.arg(cursor_id)::text)
ORDER BY id DESC
LIMIT $1;
