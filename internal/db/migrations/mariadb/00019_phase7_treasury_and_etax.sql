-- +goose Up
-- Phase 7 Treasury Bank Reconciliation and External E-Tax Invoice (ASP) Integration.

INSERT IGNORE INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by)
VALUES ('6040', '지급수수료', 'EXPENSE', 0, 'ACTIVE', 'system', 'system');

CREATE TABLE IF NOT EXISTS bank_statement_lines (
    id VARCHAR(64) PRIMARY KEY,
    bank_account VARCHAR(64) NOT NULL,
    tx_date VARCHAR(16) NOT NULL,
    direction VARCHAR(8) NOT NULL,
    amount BIGINT NOT NULL,
    fee_amount BIGINT NOT NULL DEFAULT 0,
    reference VARCHAR(128) NOT NULL DEFAULT '',
    match_status VARCHAR(16) NOT NULL DEFAULT 'UNMATCHED',
    matched_doc_id VARCHAR(64) NOT NULL DEFAULT '',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    INDEX idx_bank_stmt_acct (bank_account, match_status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS e_tax_invoices (
    id VARCHAR(64) PRIMARY KEY,
    invoice_id VARCHAR(64) NOT NULL,
    nts_issue_id VARCHAR(64) NOT NULL DEFAULT '',
    supplier_bno VARCHAR(32) NOT NULL,
    buyer_bno VARCHAR(32) NOT NULL,
    supply_amount BIGINT NOT NULL,
    tax_amount BIGINT NOT NULL,
    reason_code VARCHAR(32) NOT NULL DEFAULT '',
    asp_status VARCHAR(16) NOT NULL DEFAULT 'PENDING',
    retry_count INT NOT NULL DEFAULT 0,
    last_error VARCHAR(255) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    INDEX idx_etax_status (asp_status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- +goose Down
DROP TABLE IF EXISTS e_tax_invoices;
DROP TABLE IF EXISTS bank_statement_lines;
