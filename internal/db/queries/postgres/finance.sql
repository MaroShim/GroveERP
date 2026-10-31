-- name: GetAccount :one
SELECT * FROM chart_of_accounts
WHERE code = $1 LIMIT 1;

-- name: ListAccounts :many
SELECT * FROM chart_of_accounts
WHERE ($1::text = '' OR type = $1::text)
ORDER BY code ASC
LIMIT $2 OFFSET $3;

-- name: CountAccounts :one
SELECT COUNT(*) FROM chart_of_accounts
WHERE ($1::text = '' OR type = $1::text);

-- name: CreateAccount :one
INSERT INTO chart_of_accounts (
    code, name, type, balance, status, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;

-- name: AdjustAccountBalance :one
UPDATE chart_of_accounts
SET balance = balance + $2,
    updated_at = CURRENT_TIMESTAMP,
    updated_by = $3
WHERE code = $1
RETURNING *;

-- name: CreatePaymentReceipt :one
INSERT INTO payment_receipts (
    id, customer_id, invoice_id, amount, payment_method, reference, status, journal_entry_id, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
)
RETURNING *;

-- name: GetPaymentReceipt :one
SELECT * FROM payment_receipts
WHERE id = $1 LIMIT 1;

-- name: ListPaymentReceipts :many
SELECT * FROM payment_receipts
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: CreateVendorPayment :one
INSERT INTO vendor_payments (
    id, vendor_id, amount, payment_method, reference, status, journal_entry_id, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
)
RETURNING *;

-- name: GetVendorPayment :one
SELECT * FROM vendor_payments
WHERE id = $1 LIMIT 1;

-- name: ListVendorPayments :many
SELECT * FROM vendor_payments
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: CreateExpenseClaim :one
INSERT INTO expense_claims (
    id, employee_id, account_code, amount, description, status, journal_entry_id, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
)
RETURNING *;

-- name: GetExpenseClaim :one
SELECT * FROM expense_claims
WHERE id = $1 LIMIT 1;

-- name: UpdateExpenseClaimStatus :one
UPDATE expense_claims
SET status = $2,
    journal_entry_id = $3,
    updated_at = CURRENT_TIMESTAMP,
    updated_by = $4
WHERE id = $1
RETURNING *;

-- name: ListExpenseClaims :many
SELECT * FROM expense_claims
WHERE ($1::text = '' OR status = $1::text)
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: CountExpenseClaims :one
SELECT COUNT(*) FROM expense_claims
WHERE ($1::text = '' OR status = $1::text);
