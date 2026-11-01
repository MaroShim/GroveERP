-- name: GetVendor :one
SELECT * FROM vendors WHERE id = $1;

-- name: GetVendorByCode :one
SELECT * FROM vendors WHERE code = $1;

-- name: ListVendors :many
SELECT * FROM vendors
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: CountVendors :one
SELECT COUNT(*) FROM vendors;

-- name: CreateVendor :one
INSERT INTO vendors (id, code, name, contact_email, contact_phone, payment_terms, status, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetPurchaseOrder :one
SELECT * FROM purchase_orders WHERE id = $1;

-- name: GetPurchaseOrderByNumber :one
SELECT * FROM purchase_orders WHERE po_number = $1;

-- name: ListPurchaseOrders :many
SELECT * FROM purchase_orders
WHERE (CAST($1 AS VARCHAR) = '' OR vendor_id = $1)
  AND (CAST($2 AS VARCHAR) = '' OR status = $2)
ORDER BY created_at DESC
LIMIT $3 OFFSET $4;

-- name: CountPurchaseOrders :one
SELECT COUNT(*) FROM purchase_orders
WHERE (CAST($1 AS VARCHAR) = '' OR vendor_id = $1)
  AND (CAST($2 AS VARCHAR) = '' OR status = $2);

-- name: CreatePurchaseOrder :one
INSERT INTO purchase_orders (id, po_number, vendor_id, total_amount, status, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: UpdatePurchaseOrderStatus :one
UPDATE purchase_orders
SET status = $2, updated_by = $3, updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING *;

-- name: ListPurchaseOrderItems :many
SELECT * FROM purchase_order_items WHERE po_id = $1 ORDER BY created_at ASC;

-- name: CreatePurchaseOrderItem :one
INSERT INTO purchase_order_items (id, po_id, item_id, quantity, unit_price, subtotal, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: CreateGoodsReceipt :one
INSERT INTO goods_receipts (id, po_id, warehouse_id, quantity, status, journal_entry_id, received_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetGoodsReceipt :one
SELECT * FROM goods_receipts WHERE id = $1;

-- name: ListGoodsReceipts :many
SELECT * FROM goods_receipts
WHERE (CAST($1 AS VARCHAR) = '' OR po_id = $1)
ORDER BY received_at DESC
LIMIT $2 OFFSET $3;

-- name: CountGoodsReceipts :one
SELECT COUNT(*) FROM goods_receipts
WHERE (CAST($1 AS VARCHAR) = '' OR po_id = $1);
