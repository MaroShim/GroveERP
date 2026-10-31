-- +goose Up
-- Warehouses master and safety stock threshold additions
CREATE TABLE IF NOT EXISTS warehouses (
    id VARCHAR(64) PRIMARY KEY,
    code VARCHAR(64) NOT NULL UNIQUE,
    name VARCHAR(255) NOT NULL,
    location VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_warehouses_status ON warehouses(status);

ALTER TABLE inventories
    ADD COLUMN IF NOT EXISTS warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default',
    ADD COLUMN IF NOT EXISTS safety_stock_threshold INT NOT NULL DEFAULT 10;

ALTER TABLE inventory_transactions
    ADD COLUMN IF NOT EXISTS warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default';

CREATE INDEX IF NOT EXISTS idx_inventories_warehouse ON inventories(warehouse_id);
CREATE INDEX IF NOT EXISTS idx_inv_tx_warehouse ON inventory_transactions(warehouse_id);

INSERT INTO warehouses (id, code, name, location, status, created_by, updated_by)
VALUES ('wh_default', 'WH-MAIN', 'Main Fulfillment Center', 'Seoul HQ', 'ACTIVE', 'system', 'system')
ON CONFLICT (id) DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS warehouses;
ALTER TABLE inventories DROP COLUMN IF EXISTS warehouse_id;
ALTER TABLE inventories DROP COLUMN IF EXISTS safety_stock_threshold;
ALTER TABLE inventory_transactions DROP COLUMN IF EXISTS warehouse_id;
