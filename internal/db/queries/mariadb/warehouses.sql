-- name: GetWarehouse :one
SELECT * FROM warehouses
WHERE id = ? LIMIT 1;

-- name: GetWarehouseByCode :one
SELECT * FROM warehouses
WHERE code = ? LIMIT 1;

-- name: ListWarehouses :many
SELECT * FROM warehouses
ORDER BY code
LIMIT ? OFFSET ?;

-- name: CreateWarehouse :exec
INSERT INTO warehouses (
    id, code, name, location, status, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
);
