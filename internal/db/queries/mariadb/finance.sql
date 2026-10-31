-- name: GetAccount :one
SELECT * FROM chart_of_accounts
WHERE code = ? LIMIT 1;

-- name: ListAccounts :many
SELECT * FROM chart_of_accounts
WHERE (? = '' OR type = ?)
ORDER BY code ASC
LIMIT ? OFFSET ?;

-- name: CountAccounts :one
SELECT COUNT(*) FROM chart_of_accounts
WHERE (? = '' OR type = ?);

-- name: CreateAccount :exec
INSERT INTO chart_of_accounts (
    code, name, type, balance, status, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
);

-- name: AdjustAccountBalance :exec
UPDATE chart_of_accounts
SET balance = balance + ?,
    updated_by = ?
WHERE code = ?;

-- name: CreatePaymentReceipt :exec
INSERT INTO payment_receipts (
    id, customer_id, invoice_id, amount, payment_method, reference, status, journal_entry_id, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: GetPaymentReceipt :one
SELECT * FROM payment_receipts
WHERE id = ? LIMIT 1;

-- name: ListPaymentReceipts :many
SELECT * FROM payment_receipts
ORDER BY created_at DESC
LIMIT ? OFFSET ?;

-- name: CreateVendorPayment :exec
INSERT INTO vendor_payments (
    id, vendor_id, amount, payment_method, reference, status, journal_entry_id, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: GetVendorPayment :one
SELECT * FROM vendor_payments
WHERE id = ? LIMIT 1;

-- name: ListVendorPayments :many
SELECT * FROM vendor_payments
ORDER BY created_at DESC
LIMIT ? OFFSET ?;

-- name: CreateExpenseClaim :exec
INSERT INTO expense_claims (
    id, employee_id, account_code, amount, description, status, journal_entry_id, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: GetExpenseClaim :one
SELECT * FROM expense_claims
WHERE id = ? LIMIT 1;

-- name: UpdateExpenseClaimStatus :exec
UPDATE expense_claims
SET status = ?,
    journal_entry_id = ?,
    updated_by = ?
WHERE id = ?;

-- name: ListExpenseClaims :many
SELECT * FROM expense_claims
WHERE (? = '' OR status = ?)
ORDER BY created_at DESC
LIMIT ? OFFSET ?;

-- name: CountExpenseClaims :one
SELECT COUNT(*) FROM expense_claims
WHERE (? = '' OR status = ?);
