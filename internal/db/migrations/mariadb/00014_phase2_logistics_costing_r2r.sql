-- +goose Up
-- Phase 2 Logistics, Costing, R2R Period Lock, and L10N Tax COA additions.

INSERT IGNORE INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by)
VALUES
    ('5002', '재고감모손실', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
    ('2550', '부가세예수금', 'LIABILITY', 0, 'ACTIVE', 'system', 'system'),
    ('2560', '부가세대급금', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
    ('2200', '예수금', 'LIABILITY', 0, 'ACTIVE', 'system', 'system'),
    ('1350', '선급세금', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
    ('3100', '자본금', 'EQUITY', 0, 'ACTIVE', 'system', 'system');

CREATE TABLE IF NOT EXISTS fiscal_periods (
    id VARCHAR(64) PRIMARY KEY,
    company_id VARCHAR(64) NOT NULL DEFAULT 'comp_default',
    fiscal_period VARCHAR(16) NOT NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'OPEN',
    closed_at TIMESTAMP NULL,
    closed_by VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    UNIQUE KEY uk_fiscal_periods (company_id, fiscal_period),
    INDEX idx_fiscal_periods_lookup (company_id, fiscal_period)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS stock_transfers (
    id VARCHAR(64) PRIMARY KEY,
    item_id VARCHAR(64) NOT NULL,
    from_warehouse_id VARCHAR(64) NOT NULL,
    to_warehouse_id VARCHAR(64) NOT NULL,
    quantity INT NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'IN_TRANSIT',
    received_at TIMESTAMP NULL,
    received_by VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    INDEX idx_stock_transfers_item (item_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS inventory_cost_layers (
    id VARCHAR(64) PRIMARY KEY,
    item_id VARCHAR(64) NOT NULL,
    warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default',
    unit_cost BIGINT NOT NULL,
    remaining_qty INT NOT NULL,
    received_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    INDEX idx_cost_layers_fifo (item_id, received_at, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- +goose Down
DROP TABLE IF EXISTS inventory_cost_layers;
DROP TABLE IF EXISTS stock_transfers;
DROP TABLE IF EXISTS fiscal_periods;
