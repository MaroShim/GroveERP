-- +goose Up
-- Phase 3 Manufacturing (BOM/MRP/WorkOrder/WIP), Fixed Assets, and Lot/FEFO Traceability.

INSERT INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by)
VALUES
    ('1210', '재공품(WIP)', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
    ('1500', '고정자산', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
    ('1510', '감가상각누계액', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
    ('6010', '감가상각비', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
    ('6020', '유형자산처분손실', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
    ('7001', '유형자산처분이익', 'REVENUE', 0, 'ACTIVE', 'system', 'system')
ON CONFLICT (code) DO NOTHING;

CREATE TABLE IF NOT EXISTS bom_headers (
    id VARCHAR(64) PRIMARY KEY,
    product_item_id VARCHAR(64) NOT NULL,
    version VARCHAR(32) NOT NULL DEFAULT 'v1',
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_bom_product ON bom_headers(product_item_id, status);

CREATE TABLE IF NOT EXISTS bom_lines (
    id VARCHAR(64) PRIMARY KEY,
    bom_id VARCHAR(64) NOT NULL,
    component_item_id VARCHAR(64) NOT NULL,
    quantity_per_unit INT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_bom_lines_bom ON bom_lines(bom_id);

CREATE TABLE IF NOT EXISTS work_orders (
    id VARCHAR(64) PRIMARY KEY,
    wo_number VARCHAR(64) NOT NULL UNIQUE,
    product_item_id VARCHAR(64) NOT NULL,
    bom_id VARCHAR(64) NOT NULL DEFAULT '',
    planned_qty INT NOT NULL,
    completed_qty INT NOT NULL DEFAULT 0,
    wip_cost BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'PLANNED', -- PLANNED, IN_PROGRESS, COMPLETED
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_work_orders_status ON work_orders(status);

CREATE TABLE IF NOT EXISTS fixed_assets (
    id VARCHAR(64) PRIMARY KEY,
    asset_code VARCHAR(64) NOT NULL UNIQUE,
    name VARCHAR(255) NOT NULL,
    acquisition_cost BIGINT NOT NULL,
    salvage_value BIGINT NOT NULL DEFAULT 0,
    useful_life_months INT NOT NULL,
    depreciation_method VARCHAR(32) NOT NULL DEFAULT 'STRAIGHT_LINE', -- STRAIGHT_LINE, DECLINING_BALANCE
    accumulated_depreciation BIGINT NOT NULL DEFAULT 0,
    book_value BIGINT NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE', -- ACTIVE, DISPOSED
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_fixed_assets_status ON fixed_assets(status);

CREATE TABLE IF NOT EXISTS inventory_lots (
    id VARCHAR(64) PRIMARY KEY,
    item_id VARCHAR(64) NOT NULL,
    lot_number VARCHAR(64) NOT NULL,
    warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default',
    quantity INT NOT NULL,
    remaining_qty INT NOT NULL,
    expiry_date TIMESTAMPTZ NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    UNIQUE (item_id, lot_number)
);

CREATE INDEX IF NOT EXISTS idx_inv_lots_fefo ON inventory_lots(item_id, expiry_date, id);

CREATE TABLE IF NOT EXISTS lot_allocations (
    id VARCHAR(64) PRIMARY KEY,
    lot_id VARCHAR(64) NOT NULL,
    item_id VARCHAR(64) NOT NULL,
    order_id VARCHAR(64) NOT NULL,
    customer_id VARCHAR(64) NOT NULL,
    quantity INT NOT NULL,
    allocated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_lot_alloc_lot ON lot_allocations(lot_id);
CREATE INDEX IF NOT EXISTS idx_lot_alloc_order ON lot_allocations(order_id);

-- +goose Down
DROP TABLE IF EXISTS lot_allocations;
DROP TABLE IF EXISTS inventory_lots;
DROP TABLE IF EXISTS fixed_assets;
DROP TABLE IF EXISTS work_orders;
DROP TABLE IF EXISTS bom_lines;
DROP TABLE IF EXISTS bom_headers;
