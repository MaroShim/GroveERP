-- +goose Up
-- Finance: Chart of Accounts, Payment Receipts (AR), Vendor Payments (AP), Expense Claims

CREATE TABLE IF NOT EXISTS chart_of_accounts (
    code VARCHAR(32) PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    type VARCHAR(32) NOT NULL,
    balance BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    INDEX idx_coa_type (type),
    INDEX idx_coa_status (status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT IGNORE INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by)
VALUES
    ('1001', '보통예금', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
    ('1100', '외상매출금', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
    ('2100', '외상매입금', 'LIABILITY', 0, 'ACTIVE', 'system', 'system'),
    ('4001', '상품매출', 'REVENUE', 0, 'ACTIVE', 'system', 'system'),
    ('5001', '매출원가', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
    ('6001', '여비교통비', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
    ('6002', '복리후생비', 'EXPENSE', 0, 'ACTIVE', 'system', 'system');

CREATE TABLE IF NOT EXISTS payment_receipts (
    id VARCHAR(64) PRIMARY KEY,
    customer_id VARCHAR(64) NOT NULL,
    invoice_id VARCHAR(64) NOT NULL DEFAULT '',
    amount BIGINT NOT NULL,
    payment_method VARCHAR(32) NOT NULL DEFAULT 'BANK_TRANSFER',
    reference VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'POSTED',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    INDEX idx_payment_receipts_customer (customer_id),
    INDEX idx_payment_receipts_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS vendor_payments (
    id VARCHAR(64) PRIMARY KEY,
    vendor_id VARCHAR(64) NOT NULL,
    amount BIGINT NOT NULL,
    payment_method VARCHAR(32) NOT NULL DEFAULT 'BANK_TRANSFER',
    reference VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'POSTED',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    INDEX idx_vendor_payments_vendor (vendor_id),
    INDEX idx_vendor_payments_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS expense_claims (
    id VARCHAR(64) PRIMARY KEY,
    employee_id VARCHAR(64) NOT NULL,
    account_code VARCHAR(32) NOT NULL,
    amount BIGINT NOT NULL,
    description VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    INDEX idx_expense_claims_emp (employee_id),
    INDEX idx_expense_claims_status (status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE journal_entries DROP FOREIGN KEY fk_journal_invoice;
ALTER TABLE journal_entries MODIFY COLUMN invoice_id VARCHAR(64) NOT NULL DEFAULT '';

-- +goose Down
DROP TABLE IF EXISTS expense_claims;
DROP TABLE IF EXISTS vendor_payments;
DROP TABLE IF EXISTS payment_receipts;
DROP TABLE IF EXISTS chart_of_accounts;
