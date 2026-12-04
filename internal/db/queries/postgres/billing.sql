-- name: CreateInvoice :one
INSERT INTO invoices (
    id, order_id, idempotency_key, amount, status, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;

-- name: GetInvoice :one
SELECT * FROM invoices
WHERE id = $1 LIMIT 1;

-- name: GetInvoiceByIdempotencyKey :one
SELECT * FROM invoices
WHERE idempotency_key = $1 LIMIT 1;

-- name: CreateJournalEntry :one
INSERT INTO journal_entries (
    id, invoice_id, description, total_amount, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6
)
RETURNING *;

-- name: GetJournalEntry :one
SELECT * FROM journal_entries
WHERE id = $1 LIMIT 1;

-- name: CreateJournalLine :one
INSERT INTO journal_lines (
    id, journal_entry_id, account_code, account_name, debit_amount, credit_amount, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8
)
RETURNING *;

-- name: ListJournalLinesByEntry :many
SELECT * FROM journal_lines
WHERE journal_entry_id = $1
ORDER BY created_at ASC;

-- name: ListJournalEntriesByCursor :many
SELECT * FROM journal_entries
WHERE (sqlc.arg(cursor_id)::text = '' OR id < sqlc.arg(cursor_id)::text)
ORDER BY id DESC
LIMIT $1;
