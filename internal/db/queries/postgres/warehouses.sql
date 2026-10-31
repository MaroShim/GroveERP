-- name: GetWarehouse :one
SELECT * FROM warehouses
WHERE id = $1 LIMIT 1;

-- name: GetWarehouseByCode :one
SELECT * FROM warehouses
WHERE code = $1 LIMIT 1;

-- name: ListWarehouses :many
SELECT * FROM warehouses
ORDER BY code
LIMIT $1 OFFSET $2;

-- name: CreateWarehouse :one
INSERT INTO warehouses (
    id, code, name, location, status, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;
