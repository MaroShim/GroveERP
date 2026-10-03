-- name: GetUser :one
SELECT * FROM users
WHERE id = $1 LIMIT 1;

-- name: CreateUser :one
INSERT INTO users (id, email, name)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetCredentialsByEmail :one
SELECT u.id, u.email, u.name, u.role, c.password_hash
FROM users u
JOIN user_credentials c ON u.id = c.user_id
WHERE u.email = $1 LIMIT 1;

-- name: CreateUserCredentials :exec
INSERT INTO user_credentials (user_id, password_hash)
VALUES ($1, $2);

-- name: GetUserByProvider :one
SELECT u.id, u.email, u.name
FROM users u
JOIN user_auth_providers p ON u.id = p.user_id
WHERE p.provider_name = $1 AND p.provider_user_id = $2 LIMIT 1;

-- name: CreateAuthProvider :exec
INSERT INTO user_auth_providers (id, user_id, provider_name, provider_user_id)
VALUES ($1, $2, $3, $4);

-- name: UpdatePassword :exec
UPDATE user_credentials
SET password_hash = $2, updated_at = CURRENT_TIMESTAMP
WHERE user_id = $1;

-- name: GetCredentialsByUserID :one
SELECT u.id, u.email, u.name, u.role, c.password_hash
FROM users u
JOIN user_credentials c ON u.id = c.user_id
WHERE u.id = $1 LIMIT 1;

-- name: CreatePayment :one
INSERT INTO payments (id, user_id, amount, request_id, status)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;
-- name: UpdateUser :exec
UPDATE users
SET name = $2, email = $3, updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: SetUserVerified :exec
UPDATE users
SET is_verified = $2, updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: CreateUserToken :exec
INSERT INTO user_tokens (id, user_id, token_type, token_hash, expires_at)
VALUES ($1, $2, $3, $4, $5);

-- name: GetTokenByHash :one
SELECT * FROM user_tokens
WHERE token_hash = $1 LIMIT 1;

-- name: DeleteToken :exec
DELETE FROM user_tokens
WHERE id = $1;

-- name: GetWalletBalance :one
SELECT balance FROM user_wallets
WHERE user_id = $1;

-- name: UpdateWalletBalance :exec
UPDATE user_wallets
SET balance = balance + $2, updated_at = CURRENT_TIMESTAMP
WHERE user_id = $1;

-- name: CreateWalletTransaction :exec
INSERT INTO wallet_transactions (id, user_id, amount, transaction_type, request_id)
VALUES ($1, $2, $3, $4, $5);

-- name: CreateWallet :exec
INSERT INTO user_wallets (user_id, balance)
VALUES ($1, $2);

-- name: ListStoreItems :many
SELECT * FROM store_items
ORDER BY created_at DESC;

-- name: CreateStoreItem :one
INSERT INTO store_items (id, name, description, price, stock)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetStoreItem :one
SELECT * FROM store_items
WHERE id = $1 LIMIT 1;

-- name: UpdateStoreItemStock :exec
UPDATE store_items
SET stock = stock + $2, updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: CreateOrder :one
INSERT INTO store_orders (id, user_id, item_id, price, quantity)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: ListOrders :many
SELECT o.id, o.price, o.quantity, o.created_at, i.name as item_name, i.description as item_description
FROM store_orders o
JOIN store_items i ON o.item_id = i.id
WHERE o.user_id = $1
ORDER BY o.created_at DESC;

-- name: CreateExchangeOrder :one
INSERT INTO exchange_orders (
    id, user_id, symbol, quantity, price, side, status, created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8
) RETURNING *;

-- name: UpdateExchangeOrderStatus :exec
UPDATE exchange_orders
SET status = $2, quantity = $3
WHERE id = $1;

-- name: CreateExchangeTrade :one
INSERT INTO exchange_trades (
    id, symbol, price, quantity, buyer_id, seller_id, buy_order_id, sell_order_id, created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
) RETURNING *;

-- name: GetExchangeOrder :one
SELECT * FROM exchange_orders WHERE id = $1;

