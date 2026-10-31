-- name: GetDepartment :one
SELECT * FROM departments
WHERE id = $1 LIMIT 1;

-- name: GetDepartmentByCode :one
SELECT * FROM departments
WHERE code = $1 LIMIT 1;

-- name: ListDepartments :many
SELECT * FROM departments
ORDER BY code ASC
LIMIT $1 OFFSET $2;

-- name: CountDepartments :one
SELECT COUNT(*) FROM departments;

-- name: CreateDepartment :one
INSERT INTO departments (
    id, code, name, parent_id, manager_id, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
)
RETURNING *;

-- name: GetEmployee :one
SELECT * FROM employees
WHERE id = $1 LIMIT 1;

-- name: GetEmployeeByNumber :one
SELECT * FROM employees
WHERE employee_number = $1 LIMIT 1;

-- name: GetEmployeeByUserID :one
SELECT * FROM employees
WHERE user_id = $1 LIMIT 1;

-- name: ListEmployees :many
SELECT * FROM employees
WHERE ($1::text = '' OR department_id = $1::text)
  AND ($2::text = '' OR status = $2::text)
ORDER BY employee_number ASC
LIMIT $3 OFFSET $4;

-- name: CountEmployees :one
SELECT COUNT(*) FROM employees
WHERE ($1::text = '' OR department_id = $1::text)
  AND ($2::text = '' OR status = $2::text);

-- name: CreateEmployee :one
INSERT INTO employees (
    id, user_id, employee_number, name, email, phone, department_id, position, status, hire_date, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
)
RETURNING *;

-- name: UpdateEmployeeStatus :one
UPDATE employees
SET status = $2,
    updated_at = CURRENT_TIMESTAMP,
    updated_by = $3
WHERE id = $1
RETURNING *;

-- name: RecordAttendance :one
INSERT INTO attendances (
    id, employee_id, work_date, check_in, check_out, status, notes, created_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8
)
ON CONFLICT (employee_id, work_date) DO UPDATE
SET check_in = CASE WHEN EXCLUDED.check_in != '' THEN EXCLUDED.check_in ELSE attendances.check_in END,
    check_out = CASE WHEN EXCLUDED.check_out != '' THEN EXCLUDED.check_out ELSE attendances.check_out END,
    status = EXCLUDED.status,
    notes = EXCLUDED.notes
RETURNING *;

-- name: ListAttendances :many
SELECT * FROM attendances
WHERE ($1::text = '' OR employee_id = $1::text)
  AND ($2::date IS NULL OR work_date = $2::date)
ORDER BY work_date DESC, created_at DESC
LIMIT $3 OFFSET $4;

-- name: CountAttendances :one
SELECT COUNT(*) FROM attendances
WHERE ($1::text = '' OR employee_id = $1::text)
  AND ($2::date IS NULL OR work_date = $2::date);
