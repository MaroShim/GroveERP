-- +goose Up
-- Decouple cross-domain foreign keys (Product <-> Inventory, Product <-> Order)
-- so each module can run on an independent database instance when deployed as a microservice.

ALTER TABLE inventories DROP FOREIGN KEY fk_inventories_item;
ALTER TABLE order_items DROP FOREIGN KEY fk_order_items_item;
ALTER TABLE inventory_transactions DROP FOREIGN KEY fk_inv_tx_item;

-- +goose Down
ALTER TABLE inventories
    ADD CONSTRAINT fk_inventories_item FOREIGN KEY (item_id) REFERENCES items(id) ON DELETE RESTRICT;
ALTER TABLE order_items
    ADD CONSTRAINT fk_order_items_item FOREIGN KEY (item_id) REFERENCES items(id) ON DELETE RESTRICT;
ALTER TABLE inventory_transactions
    ADD CONSTRAINT fk_inv_tx_item FOREIGN KEY (item_id) REFERENCES items(id) ON DELETE RESTRICT;

