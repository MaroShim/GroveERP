-- name: GetAccountByUserID :one
SELECT user_id, balance, currency, created_at, updated_at
FROM accounts
WHERE user_id = $1 LIMIT 1;

-- name: CreateAccount :one
INSERT INTO accounts (user_id, balance, currency)
VALUES ($1, $2, $3)
RETURNING user_id, balance, currency, created_at;

-- name: UpdateBalance :one
UPDATE accounts
SET balance = balance + $2,
    updated_at = CURRENT_TIMESTAMP
WHERE user_id = $1 AND (balance + $2) >= 0
RETURNING user_id, balance, currency, updated_at;

-- name: CreateTransaction :one
INSERT INTO transactions (id, user_id, amount, type, status, reference_id)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, user_id, amount, type, status, reference_id, created_at;

-- name: GetTransactionsByUserID :many
SELECT id, user_id, amount, type, status, reference_id, created_at
FROM transactions
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: GetIdempotencyKey :one
SELECT key, user_id, request_hash, response_body, status, created_at, expires_at
FROM idempotency_keys
WHERE key = $1 LIMIT 1;

-- name: CreateIdempotencyKey :one
INSERT INTO idempotency_keys (key, user_id, request_hash, response_body, status, expires_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING key, user_id, status, expires_at;

-- name: UpdateIdempotencyKey :exec
UPDATE idempotency_keys
SET response_body = $2,
    status = $3
WHERE key = $1;
