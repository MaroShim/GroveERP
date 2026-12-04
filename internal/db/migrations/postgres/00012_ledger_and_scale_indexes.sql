-- +goose Up
CREATE INDEX IF NOT EXISTS idx_orders_created_at ON orders(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_journal_entries_created_at ON journal_entries(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_journal_lines_account_created ON journal_lines(account_code, created_at);
CREATE INDEX IF NOT EXISTS idx_invoices_status_created ON invoices(status, created_at);

-- +goose Down
DROP INDEX IF EXISTS idx_invoices_status_created;
DROP INDEX IF EXISTS idx_journal_lines_account_created;
DROP INDEX IF EXISTS idx_journal_entries_created_at;
DROP INDEX IF EXISTS idx_orders_created_at;
