-- +goose Up
-- Finance: Chart of Accounts, Payment Receipts (AR), Vendor Payments (AP), Expense Claims

CREATE TABLE IF NOT EXISTS chart_of_accounts (
    code VARCHAR(32) PRIMARY KEY,
    name VARCHAR(255) NOT NULL,
    type VARCHAR(32) NOT NULL, -- ASSET, LIABILITY, EQUITY, REVENUE, EXPENSE
    balance BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_coa_type ON chart_of_accounts(type);
CREATE INDEX IF NOT EXISTS idx_coa_status ON chart_of_accounts(status);

INSERT INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by)
VALUES
    ('1001', '보통예금', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
    ('1100', '외상매출금', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
    ('2100', '외상매입금', 'LIABILITY', 0, 'ACTIVE', 'system', 'system'),
    ('4001', '상품매출', 'REVENUE', 0, 'ACTIVE', 'system', 'system'),
    ('5001', '매출원가', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
    ('6001', '여비교통비', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
    ('6002', '복리후생비', 'EXPENSE', 0, 'ACTIVE', 'system', 'system')
ON CONFLICT (code) DO NOTHING;

CREATE TABLE IF NOT EXISTS payment_receipts (
    id VARCHAR(64) PRIMARY KEY,
    customer_id VARCHAR(64) NOT NULL,
    invoice_id VARCHAR(64) NOT NULL DEFAULT '',
    amount BIGINT NOT NULL,
    payment_method VARCHAR(32) NOT NULL DEFAULT 'BANK_TRANSFER',
    reference VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'POSTED',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_payment_receipts_customer ON payment_receipts(customer_id);
CREATE INDEX IF NOT EXISTS idx_payment_receipts_created ON payment_receipts(created_at);

CREATE TABLE IF NOT EXISTS vendor_payments (
    id VARCHAR(64) PRIMARY KEY,
    vendor_id VARCHAR(64) NOT NULL,
    amount BIGINT NOT NULL,
    payment_method VARCHAR(32) NOT NULL DEFAULT 'BANK_TRANSFER',
    reference VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'POSTED',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_vendor_payments_vendor ON vendor_payments(vendor_id);
CREATE INDEX IF NOT EXISTS idx_vendor_payments_created ON vendor_payments(created_at);

CREATE TABLE IF NOT EXISTS expense_claims (
    id VARCHAR(64) PRIMARY KEY,
    employee_id VARCHAR(64) NOT NULL,
    account_code VARCHAR(32) NOT NULL,
    amount BIGINT NOT NULL,
    description VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_expense_claims_emp ON expense_claims(employee_id);
CREATE INDEX IF NOT EXISTS idx_expense_claims_status ON expense_claims(status);

ALTER TABLE journal_entries DROP CONSTRAINT IF EXISTS journal_entries_invoice_id_fkey;
ALTER TABLE journal_entries ALTER COLUMN invoice_id SET DEFAULT '';

-- +goose Down
DROP TABLE IF EXISTS expense_claims;
DROP TABLE IF EXISTS vendor_payments;
DROP TABLE IF EXISTS payment_receipts;
DROP TABLE IF EXISTS chart_of_accounts;
