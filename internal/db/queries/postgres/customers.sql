-- name: GetCustomer :one
SELECT * FROM customers
WHERE id = $1 LIMIT 1;

-- name: GetCustomerByTaxID :one
SELECT * FROM customers
WHERE tax_id = $1 LIMIT 1;

-- name: ListCustomers :many
SELECT * FROM customers
ORDER BY id
LIMIT $1 OFFSET $2;

-- name: CreateCustomer :one
INSERT INTO customers (
    id, name, tax_id, tier, status, credit_limit, outstanding_balance,
    payment_terms, contact_email, contact_phone, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
)
RETURNING *;

-- name: UpdateCustomer :one
UPDATE customers
SET name = $2,
    tax_id = $3,
    tier = $4,
    status = $5,
    credit_limit = $6,
    payment_terms = $7,
    contact_email = $8,
    contact_phone = $9,
    updated_by = $10,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING *;

-- name: AdjustCustomerBalance :one
UPDATE customers
SET outstanding_balance = outstanding_balance + $2,
    updated_by = $3,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING *;
