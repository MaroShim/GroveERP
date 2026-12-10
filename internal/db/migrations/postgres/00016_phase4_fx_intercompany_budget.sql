-- +goose Up
-- Phase 4 Multi-Currency FX Revaluation, Intercompany Consolidation, and Department Budgeting.

INSERT INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by)
VALUES
    ('7010', '외환차익', 'REVENUE', 0, 'ACTIVE', 'system', 'system'),
    ('6030', '외환차손', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
    ('7015', '외화환산이익', 'REVENUE', 0, 'ACTIVE', 'system', 'system'),
    ('6035', '외화환산손실', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
    ('1150', '관계사채권', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
    ('2150', '관계사채무', 'LIABILITY', 0, 'ACTIVE', 'system', 'system'),
    ('4150', '내부매출', 'REVENUE', 0, 'ACTIVE', 'system', 'system'),
    ('5150', '내부매입', 'EXPENSE', 0, 'ACTIVE', 'system', 'system')
ON CONFLICT (code) DO NOTHING;

CREATE TABLE IF NOT EXISTS fx_rates (
    id VARCHAR(64) PRIMARY KEY,
    from_currency VARCHAR(8) NOT NULL,
    to_currency VARCHAR(8) NOT NULL,
    rate_micros BIGINT NOT NULL, -- 1 USD = 1350 KRW -> 1350000000
    effective_date VARCHAR(16) NOT NULL, -- YYYY-MM-DD
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    UNIQUE (from_currency, to_currency, effective_date)
);

CREATE TABLE IF NOT EXISTS fx_open_items (
    id VARCHAR(64) PRIMARY KEY,
    company_id VARCHAR(64) NOT NULL DEFAULT 'comp_default',
    invoice_id VARCHAR(64) NOT NULL,
    currency VARCHAR(8) NOT NULL,
    foreign_amount BIGINT NOT NULL,
    booking_rate_micros BIGINT NOT NULL,
    booked_base_amount BIGINT NOT NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'OPEN', -- OPEN, SETTLED
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_fx_open_status ON fx_open_items(company_id, status);

CREATE TABLE IF NOT EXISTS intercompany_transactions (
    id VARCHAR(64) PRIMARY KEY,
    seller_company_id VARCHAR(64) NOT NULL,
    buyer_company_id VARCHAR(64) NOT NULL,
    amount BIGINT NOT NULL,
    seller_journal_id VARCHAR(64) NOT NULL DEFAULT '',
    buyer_journal_id VARCHAR(64) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'POSTED',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE TABLE IF NOT EXISTS budgets (
    id VARCHAR(64) PRIMARY KEY,
    department_id VARCHAR(64) NOT NULL,
    account_code VARCHAR(32) NOT NULL,
    fiscal_period VARCHAR(16) NOT NULL,
    allocated_amount BIGINT NOT NULL,
    spent_amount BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    UNIQUE (department_id, account_code, fiscal_period)
);

CREATE INDEX IF NOT EXISTS idx_budgets_lookup ON budgets(department_id, account_code, fiscal_period);

-- +goose Down
DROP TABLE IF EXISTS budgets;
DROP TABLE IF EXISTS intercompany_transactions;
DROP TABLE IF EXISTS fx_open_items;
DROP TABLE IF EXISTS fx_rates;
