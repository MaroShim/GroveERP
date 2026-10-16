-- +goose Up
-- PostgreSQL triggers enforcing ledger immutability (WORM: Write Once, Read Many).
-- Any UPDATE or DELETE statement against journal_entries or journal_lines is rejected.

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION prevent_ledger_modification()
RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'ledger immutability violation: % operations are strictly prohibited on %', TG_OP, TG_TABLE_NAME;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS trg_journal_entries_immutable ON journal_entries;
CREATE TRIGGER trg_journal_entries_immutable
BEFORE UPDATE OR DELETE ON journal_entries
FOR EACH ROW EXECUTE FUNCTION prevent_ledger_modification();

DROP TRIGGER IF EXISTS trg_journal_lines_immutable ON journal_lines;
CREATE TRIGGER trg_journal_lines_immutable
BEFORE UPDATE OR DELETE ON journal_lines
FOR EACH ROW EXECUTE FUNCTION prevent_ledger_modification();

-- +goose Down
DROP TRIGGER IF EXISTS trg_journal_lines_immutable ON journal_lines;
DROP TRIGGER IF EXISTS trg_journal_entries_immutable ON journal_entries;
-- +goose StatementBegin
DROP FUNCTION IF EXISTS prevent_ledger_modification();
-- +goose StatementEnd
