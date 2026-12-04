-- name: CreateInvoice :exec
INSERT INTO invoices (
    id, order_id, idempotency_key, amount, status, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
);

-- name: GetInvoice :one
SELECT * FROM invoices
WHERE id = ? LIMIT 1;

-- name: GetInvoiceByIdempotencyKey :one
SELECT * FROM invoices
WHERE idempotency_key = ? LIMIT 1;

-- name: CreateJournalEntry :exec
INSERT INTO journal_entries (
    id, invoice_id, description, total_amount, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?
);

-- name: GetJournalEntry :one
SELECT * FROM journal_entries
WHERE id = ? LIMIT 1;

-- name: CreateJournalLine :exec
INSERT INTO journal_lines (
    id, journal_entry_id, account_code, account_name, debit_amount, credit_amount, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: ListJournalLinesByEntry :many
SELECT * FROM journal_lines
WHERE journal_entry_id = ?
ORDER BY created_at ASC;

-- name: ListJournalEntriesByCursor :many
SELECT * FROM journal_entries
WHERE (sqlc.arg(cursor_id) = '' OR id < sqlc.arg(cursor_id))
ORDER BY id DESC
LIMIT ?;
