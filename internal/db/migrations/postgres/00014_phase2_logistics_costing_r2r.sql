-- +goose Up
-- Phase 2 Logistics, Costing, R2R Period Lock, and L10N Tax COA additions.

INSERT INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by)
VALUES
    ('5002', '재고감모손실', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
    ('2550', '부가세예수금', 'LIABILITY', 0, 'ACTIVE', 'system', 'system'),
    ('2560', '부가세대급금', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
    ('2200', '예수금', 'LIABILITY', 0, 'ACTIVE', 'system', 'system'),
    ('1350', '선급세금', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
    ('3100', '자본금', 'EQUITY', 0, 'ACTIVE', 'system', 'system')
ON CONFLICT (code) DO NOTHING;

CREATE TABLE IF NOT EXISTS fiscal_periods (
    id VARCHAR(64) PRIMARY KEY,
    company_id VARCHAR(64) NOT NULL DEFAULT 'comp_default',
    fiscal_period VARCHAR(16) NOT NULL, -- YYYY-MM
    status VARCHAR(16) NOT NULL DEFAULT 'OPEN', -- OPEN, CLOSED
    closed_at TIMESTAMPTZ,
    closed_by VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    UNIQUE (company_id, fiscal_period)
);

CREATE INDEX IF NOT EXISTS idx_fiscal_periods_lookup ON fiscal_periods(company_id, fiscal_period);

CREATE TABLE IF NOT EXISTS stock_transfers (
    id VARCHAR(64) PRIMARY KEY,
    item_id VARCHAR(64) NOT NULL,
    from_warehouse_id VARCHAR(64) NOT NULL,
    to_warehouse_id VARCHAR(64) NOT NULL,
    quantity INT NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'IN_TRANSIT', -- IN_TRANSIT, RECEIVED
    received_at TIMESTAMPTZ,
    received_by VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_stock_transfers_item ON stock_transfers(item_id, status);

CREATE TABLE IF NOT EXISTS inventory_cost_layers (
    id VARCHAR(64) PRIMARY KEY,
    item_id VARCHAR(64) NOT NULL,
    warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default',
    unit_cost BIGINT NOT NULL,
    remaining_qty INT NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_cost_layers_fifo ON inventory_cost_layers(item_id, received_at, id);

-- +goose Down
DROP TABLE IF EXISTS inventory_cost_layers;
DROP TABLE IF EXISTS stock_transfers;
DROP TABLE IF EXISTS fiscal_periods;
