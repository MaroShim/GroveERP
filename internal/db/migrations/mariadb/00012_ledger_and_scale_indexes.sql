-- +goose Up
CREATE INDEX idx_orders_created_at ON orders(created_at);
CREATE INDEX idx_journal_entries_created_at ON journal_entries(created_at);
CREATE INDEX idx_journal_lines_account_created ON journal_lines(account_code, created_at);
CREATE INDEX idx_invoices_status_created ON invoices(status, created_at);

-- +goose Down
DROP INDEX idx_invoices_status_created ON invoices;
DROP INDEX idx_journal_lines_account_created ON journal_lines;
DROP INDEX idx_journal_entries_created_at ON journal_entries;
DROP INDEX idx_orders_created_at ON orders;
