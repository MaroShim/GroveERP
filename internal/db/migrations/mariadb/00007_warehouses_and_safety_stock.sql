-- +goose Up
-- Warehouses master and safety stock threshold additions
CREATE TABLE IF NOT EXISTS warehouses (
    id VARCHAR(64) PRIMARY KEY,
    code VARCHAR(64) NOT NULL UNIQUE,
    name VARCHAR(255) NOT NULL,
    location VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    INDEX idx_warehouses_status (status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE inventories
    ADD COLUMN warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default',
    ADD COLUMN safety_stock_threshold INT NOT NULL DEFAULT 10;

ALTER TABLE inventory_transactions
    ADD COLUMN warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default';

CREATE INDEX idx_inventories_warehouse ON inventories(warehouse_id);
CREATE INDEX idx_inv_tx_warehouse ON inventory_transactions(warehouse_id);

INSERT IGNORE INTO warehouses (id, code, name, location, status, created_by, updated_by)
VALUES ('wh_default', 'WH-MAIN', 'Main Fulfillment Center', 'Seoul HQ', 'ACTIVE', 'system', 'system');

-- +goose Down
DROP TABLE IF EXISTS warehouses;
ALTER TABLE inventories DROP COLUMN warehouse_id;
ALTER TABLE inventories DROP COLUMN safety_stock_threshold;
ALTER TABLE inventory_transactions DROP COLUMN warehouse_id;
