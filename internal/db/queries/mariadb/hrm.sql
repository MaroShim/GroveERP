-- name: GetDepartment :one
SELECT * FROM departments
WHERE id = ? LIMIT 1;

-- name: GetDepartmentByCode :one
SELECT * FROM departments
WHERE code = ? LIMIT 1;

-- name: ListDepartments :many
SELECT * FROM departments
ORDER BY code ASC
LIMIT ? OFFSET ?;

-- name: CountDepartments :one
SELECT COUNT(*) FROM departments;

-- name: CreateDepartment :exec
INSERT INTO departments (
    id, code, name, parent_id, manager_id, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?
);

-- name: GetEmployee :one
SELECT * FROM employees
WHERE id = ? LIMIT 1;

-- name: GetEmployeeByNumber :one
SELECT * FROM employees
WHERE employee_number = ? LIMIT 1;

-- name: GetEmployeeByUserID :one
SELECT * FROM employees
WHERE user_id = ? LIMIT 1;

-- name: ListEmployees :many
SELECT * FROM employees
WHERE (? = '' OR department_id = ?)
  AND (? = '' OR status = ?)
ORDER BY employee_number ASC
LIMIT ? OFFSET ?;

-- name: CountEmployees :one
SELECT COUNT(*) FROM employees
WHERE (? = '' OR department_id = ?)
  AND (? = '' OR status = ?);

-- name: CreateEmployee :exec
INSERT INTO employees (
    id, user_id, employee_number, name, email, phone, department_id, position, status, hire_date, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: UpdateEmployeeStatus :exec
UPDATE employees
SET status = ?,
    updated_by = ?
WHERE id = ?;

-- name: RecordAttendance :exec
INSERT INTO attendances (
    id, employee_id, work_date, check_in, check_out, status, notes, created_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?
)
ON DUPLICATE KEY UPDATE
check_in = CASE WHEN VALUES(check_in) != '' THEN VALUES(check_in) ELSE check_in END,
check_out = CASE WHEN VALUES(check_out) != '' THEN VALUES(check_out) ELSE check_out END,
status = VALUES(status),
notes = VALUES(notes);

-- name: ListAttendances :many
SELECT * FROM attendances
WHERE (? = '' OR employee_id = ?)
  AND (? = '' OR work_date = ?)
ORDER BY work_date DESC, created_at DESC
LIMIT ? OFFSET ?;

-- name: CountAttendances :one
SELECT COUNT(*) FROM attendances
WHERE (? = '' OR employee_id = ?)
  AND (? = '' OR work_date = ?);
