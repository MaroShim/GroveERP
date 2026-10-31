-- name: GetCustomer :one
SELECT * FROM customers
WHERE id = ? LIMIT 1;

-- name: GetCustomerByTaxID :one
SELECT * FROM customers
WHERE tax_id = ? LIMIT 1;

-- name: ListCustomers :many
SELECT * FROM customers
ORDER BY id
LIMIT ? OFFSET ?;

-- name: CreateCustomer :exec
INSERT INTO customers (
    id, name, tax_id, tier, status, credit_limit, outstanding_balance,
    payment_terms, contact_email, contact_phone, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: UpdateCustomer :exec
UPDATE customers
SET name = ?,
    tax_id = ?,
    tier = ?,
    status = ?,
    credit_limit = ?,
    payment_terms = ?,
    contact_email = ?,
    contact_phone = ?,
    updated_by = ?
WHERE id = ?;

-- name: AdjustCustomerBalance :exec
UPDATE customers
SET outstanding_balance = outstanding_balance + ?,
    updated_by = ?
WHERE id = ?;
