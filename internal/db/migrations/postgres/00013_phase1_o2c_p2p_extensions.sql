-- +goose Up
-- Phase 1 O2C & P2P extensions: partial fulfillment, credit notes, partial invoice payments,
-- partial PO receiving, RMA, vendor returns, and Inventory COA account (1200).

ALTER TABLE order_items
    ADD COLUMN IF NOT EXISTS fulfilled_quantity INT NOT NULL DEFAULT 0;

ALTER TABLE invoices
    ADD COLUMN IF NOT EXISTS invoice_type VARCHAR(32) NOT NULL DEFAULT 'STANDARD',
    ADD COLUMN IF NOT EXISTS parent_invoice_id VARCHAR(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS paid_amount BIGINT NOT NULL DEFAULT 0;

ALTER TABLE purchase_order_items
    ADD COLUMN IF NOT EXISTS received_quantity INT NOT NULL DEFAULT 0;

INSERT INTO chart_of_accounts (code, name, account_type, balance, status, created_by, updated_by)
VALUES ('1200', '재고자산', 'ASSET', 0, 'ACTIVE', 'system', 'system')
ON CONFLICT (code) DO NOTHING;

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
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_rma_order ON return_authorizations(order_id);
CREATE INDEX IF NOT EXISTS idx_rma_item ON return_authorizations(item_id);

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
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_vendor_returns_po ON vendor_returns(po_id);
CREATE INDEX IF NOT EXISTS idx_vendor_returns_vendor ON vendor_returns(vendor_id);

-- +goose Down
DROP TABLE IF EXISTS vendor_returns;
DROP TABLE IF EXISTS return_authorizations;
ALTER TABLE purchase_order_items DROP COLUMN IF EXISTS received_quantity;
ALTER TABLE invoices DROP COLUMN IF EXISTS paid_amount;
ALTER TABLE invoices DROP COLUMN IF EXISTS parent_invoice_id;
ALTER TABLE invoices DROP COLUMN IF EXISTS invoice_type;
ALTER TABLE order_items DROP COLUMN IF EXISTS fulfilled_quantity;
