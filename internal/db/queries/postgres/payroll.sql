-- name: CreateSalaryStructure :one
INSERT INTO salary_structures (
    id, employee_id, base_salary, meal_allowance, transport_allowance, status, created_at, created_by, updated_at, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
) RETURNING *;

-- name: GetSalaryStructureByEmployee :one
SELECT * FROM salary_structures
WHERE employee_id = $1;

-- name: ListSalaryStructures :many
SELECT * FROM salary_structures
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: CountSalaryStructures :one
SELECT COUNT(*) FROM salary_structures;

-- name: ListActiveSalaryStructures :many
SELECT * FROM salary_structures
WHERE status = 'ACTIVE'
ORDER BY created_at ASC;

-- name: CreatePayrollRun :one
INSERT INTO payroll_runs (
    id, run_number, period_month, total_gross, total_deduction, total_net, status, journal_entry_id, created_at, created_by, updated_at, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
) RETURNING *;

-- name: GetPayrollRun :one
SELECT * FROM payroll_runs
WHERE id = $1;

-- name: ListPayrollRuns :many
SELECT * FROM payroll_runs
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: CountPayrollRuns :one
SELECT COUNT(*) FROM payroll_runs;

-- name: UpdatePayrollRunStatus :exec
UPDATE payroll_runs
SET status = $2, journal_entry_id = $3, updated_by = $4, updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: CreatePayslip :one
INSERT INTO payslips (
    id, payroll_run_id, employee_id, base_salary, meal_allowance, transport_allowance, gross_pay,
    national_pension, health_insurance, employment_insurance, income_tax, total_deduction, net_pay, status, created_at, created_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16
) RETURNING *;

-- name: ListPayslipsByRun :many
SELECT * FROM payslips
WHERE payroll_run_id = $1
ORDER BY created_at ASC;

-- name: ListPayslipsByEmployee :many
SELECT * FROM payslips
WHERE employee_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: CountPayslipsByEmployee :one
SELECT COUNT(*) FROM payslips
WHERE employee_id = $1;
