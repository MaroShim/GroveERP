-- name: GetVendor :one
SELECT * FROM vendors WHERE id = ? LIMIT 1;

-- name: GetVendorByCode :one
SELECT * FROM vendors WHERE code = ? LIMIT 1;

-- name: ListVendors :many
SELECT * FROM vendors
ORDER BY created_at DESC
LIMIT ? OFFSET ?;

-- name: CountVendors :one
SELECT COUNT(*) FROM vendors;

-- name: CreateVendor :exec
INSERT INTO vendors (id, code, name, contact_email, contact_phone, payment_terms, status, created_by, updated_by)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetPurchaseOrder :one
SELECT * FROM purchase_orders WHERE id = ? LIMIT 1;

-- name: GetPurchaseOrderByNumber :one
SELECT * FROM purchase_orders WHERE po_number = ? LIMIT 1;

-- name: ListPurchaseOrders :many
SELECT * FROM purchase_orders
WHERE (? = '' OR vendor_id = ?)
  AND (? = '' OR status = ?)
ORDER BY created_at DESC
LIMIT ? OFFSET ?;

-- name: CountPurchaseOrders :one
SELECT COUNT(*) FROM purchase_orders
WHERE (? = '' OR vendor_id = ?)
  AND (? = '' OR status = ?);

-- name: CreatePurchaseOrder :exec
INSERT INTO purchase_orders (id, po_number, vendor_id, total_amount, status, created_by, updated_by)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: UpdatePurchaseOrderStatus :exec
UPDATE purchase_orders
SET status = ?, updated_by = ?, updated_at = CURRENT_TIMESTAMP
WHERE id = ?;

-- name: ListPurchaseOrderItems :many
SELECT * FROM purchase_order_items WHERE po_id = ? ORDER BY created_at ASC;

-- name: CreatePurchaseOrderItem :exec
INSERT INTO purchase_order_items (id, po_id, item_id, quantity, unit_price, subtotal, created_by)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: CreateGoodsReceipt :exec
INSERT INTO goods_receipts (id, po_id, warehouse_id, quantity, status, journal_entry_id, received_by)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetGoodsReceipt :one
SELECT * FROM goods_receipts WHERE id = ? LIMIT 1;

-- name: ListGoodsReceipts :many
SELECT * FROM goods_receipts
WHERE (? = '' OR po_id = ?)
ORDER BY received_at DESC
LIMIT ? OFFSET ?;

-- name: CountGoodsReceipts :one
SELECT COUNT(*) FROM goods_receipts
WHERE (? = '' OR po_id = ?);
