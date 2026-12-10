-- +goose Up
-- Phase 1 O2C & P2P extensions: partial fulfillment, credit notes, partial invoice payments,
-- partial PO receiving, RMA, vendor returns, and Inventory COA account (1200).

ALTER TABLE order_items
    ADD COLUMN fulfilled_quantity INT NOT NULL DEFAULT 0;

ALTER TABLE invoices
    ADD COLUMN invoice_type VARCHAR(32) NOT NULL DEFAULT 'STANDARD',
    ADD COLUMN parent_invoice_id VARCHAR(64) NOT NULL DEFAULT '',
    ADD COLUMN paid_amount BIGINT NOT NULL DEFAULT 0;

ALTER TABLE purchase_order_items
    ADD COLUMN received_quantity INT NOT NULL DEFAULT 0;

INSERT IGNORE INTO chart_of_accounts (code, name, account_type, balance, status, created_by, updated_by)
VALUES ('1200', '재고자산', 'ASSET', 0, 'ACTIVE', 'system', 'system');

CREATE TABLE IF NOT EXISTS return_authorizations (
    id VARCHAR(64) PRIMARY KEY,
    order_id VARCHAR(64) NOT NULL,
    invoice_id VARCHAR(64) NOT NULL DEFAULT '',
    credit_note_id VARCHAR(64) NOT NULL DEFAULT '',
    item_id VARCHAR(64) NOT NULL,
    quantity INT NOT NULL,
    refund_amount BIGINT NOT NULL,
    reason VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'COMPLETED',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    INDEX idx_rma_order (order_id),
    INDEX idx_rma_item (item_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS vendor_returns (
    id VARCHAR(64) PRIMARY KEY,
    po_id VARCHAR(64) NOT NULL,
    gr_id VARCHAR(64) NOT NULL DEFAULT '',
    vendor_id VARCHAR(64) NOT NULL,
    item_id VARCHAR(64) NOT NULL,
    warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default',
    quantity INT NOT NULL,
    return_amount BIGINT NOT NULL,
    reason VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'COMPLETED',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    INDEX idx_vendor_returns_po (po_id),
    INDEX idx_vendor_returns_vendor (vendor_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- +goose Down
DROP TABLE IF EXISTS vendor_returns;
DROP TABLE IF EXISTS return_authorizations;
ALTER TABLE purchase_order_items DROP COLUMN received_quantity;
ALTER TABLE invoices DROP COLUMN paid_amount;
ALTER TABLE invoices DROP COLUMN parent_invoice_id;
ALTER TABLE invoices DROP COLUMN invoice_type;
ALTER TABLE order_items DROP COLUMN fulfilled_quantity;
