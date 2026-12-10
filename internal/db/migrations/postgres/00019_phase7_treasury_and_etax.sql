-- +goose Up
-- Phase 7 Treasury Bank Reconciliation and External E-Tax Invoice (ASP) Integration.

INSERT INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by)
VALUES ('6040', '지급수수료', 'EXPENSE', 0, 'ACTIVE', 'system', 'system')
ON CONFLICT (code) DO NOTHING;

CREATE TABLE IF NOT EXISTS bank_statement_lines (
    id VARCHAR(64) PRIMARY KEY,
    bank_account VARCHAR(64) NOT NULL,
    tx_date VARCHAR(16) NOT NULL,
    direction VARCHAR(8) NOT NULL, -- IN, OUT
    amount BIGINT NOT NULL,
    fee_amount BIGINT NOT NULL DEFAULT 0,
    reference VARCHAR(128) NOT NULL DEFAULT '',
    match_status VARCHAR(16) NOT NULL DEFAULT 'UNMATCHED', -- UNMATCHED, MATCHED, PARTIAL
    matched_doc_id VARCHAR(64) NOT NULL DEFAULT '',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_bank_stmt_acct ON bank_statement_lines(bank_account, match_status);

CREATE TABLE IF NOT EXISTS e_tax_invoices (
    id VARCHAR(64) PRIMARY KEY,
    invoice_id VARCHAR(64) NOT NULL,
    nts_issue_id VARCHAR(64) NOT NULL DEFAULT '',
    supplier_bno VARCHAR(32) NOT NULL,
    buyer_bno VARCHAR(32) NOT NULL,
    supply_amount BIGINT NOT NULL,
    tax_amount BIGINT NOT NULL,
    reason_code VARCHAR(32) NOT NULL DEFAULT '',
    asp_status VARCHAR(16) NOT NULL DEFAULT 'PENDING', -- PENDING, SENT, FAILED, CONFIRMED
    retry_count INT NOT NULL DEFAULT 0,
    last_error VARCHAR(255) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_etax_status ON e_tax_invoices(asp_status);

-- +goose Down
DROP TABLE IF EXISTS e_tax_invoices;
DROP TABLE IF EXISTS bank_statement_lines;
