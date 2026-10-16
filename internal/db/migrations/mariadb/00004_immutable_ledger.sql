-- +goose Up
-- MariaDB triggers enforcing ledger immutability (WORM: Write Once, Read Many).
-- Any UPDATE or DELETE against journal_entries or journal_lines raises SQLSTATE 45000.

-- +goose StatementBegin
CREATE TRIGGER trg_journal_entries_no_update
BEFORE UPDATE ON journal_entries
FOR EACH ROW
BEGIN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'ledger immutability violation: UPDATE prohibited on journal_entries';
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER trg_journal_entries_no_delete
BEFORE DELETE ON journal_entries
FOR EACH ROW
BEGIN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'ledger immutability violation: DELETE prohibited on journal_entries';
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER trg_journal_lines_no_update
BEFORE UPDATE ON journal_lines
FOR EACH ROW
BEGIN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'ledger immutability violation: UPDATE prohibited on journal_lines';
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER trg_journal_lines_no_delete
BEFORE DELETE ON journal_lines
FOR EACH ROW
BEGIN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'ledger immutability violation: DELETE prohibited on journal_lines';
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER IF EXISTS trg_journal_lines_no_delete;
DROP TRIGGER IF EXISTS trg_journal_lines_no_update;
DROP TRIGGER IF EXISTS trg_journal_entries_no_delete;
DROP TRIGGER IF EXISTS trg_journal_entries_no_update;
