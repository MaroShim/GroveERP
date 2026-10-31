-- +goose Up
-- Decouple cross-domain foreign keys (Product <-> Inventory, Product <-> Order)
-- so each module can run on an independent database instance when deployed as a microservice.
-- Intra-module foreign keys (order_items -> orders, journal_lines -> journal_entries -> invoices) remain intact.

ALTER TABLE inventories DROP CONSTRAINT IF EXISTS inventories_item_id_fkey;
ALTER TABLE order_items DROP CONSTRAINT IF EXISTS order_items_item_id_fkey;
ALTER TABLE inventory_transactions DROP CONSTRAINT IF EXISTS inventory_transactions_item_id_fkey;

-- +goose Down
ALTER TABLE inventories
    ADD CONSTRAINT inventories_item_id_fkey FOREIGN KEY (item_id) REFERENCES items(id) ON DELETE RESTRICT;
ALTER TABLE order_items
    ADD CONSTRAINT order_items_item_id_fkey FOREIGN KEY (item_id) REFERENCES items(id) ON DELETE RESTRICT;
ALTER TABLE inventory_transactions
    ADD CONSTRAINT inventory_transactions_item_id_fkey FOREIGN KEY (item_id) REFERENCES items(id) ON DELETE RESTRICT;

