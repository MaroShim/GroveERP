-- name: CreateSalaryStructure :exec
INSERT INTO salary_structures (
    id, employee_id, base_salary, meal_allowance, transport_allowance, status, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: GetSalaryStructureByEmployee :one
SELECT * FROM salary_structures
WHERE employee_id = ? LIMIT 1;

-- name: ListSalaryStructures :many
SELECT * FROM salary_structures
ORDER BY created_at DESC
LIMIT ? OFFSET ?;

-- name: CountSalaryStructures :one
SELECT COUNT(*) FROM salary_structures;

-- name: ListActiveSalaryStructures :many
SELECT * FROM salary_structures
WHERE status = 'ACTIVE'
ORDER BY created_at ASC;

-- name: CreatePayrollRun :exec
INSERT INTO payroll_runs (
    id, run_number, period_month, total_gross, total_deduction, total_net, status, journal_entry_id, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: GetPayrollRun :one
SELECT * FROM payroll_runs
WHERE id = ? LIMIT 1;

-- name: ListPayrollRuns :many
SELECT * FROM payroll_runs
ORDER BY created_at DESC
LIMIT ? OFFSET ?;

-- name: CountPayrollRuns :one
SELECT COUNT(*) FROM payroll_runs;

-- name: UpdatePayrollRunStatus :exec
UPDATE payroll_runs
SET status = ?, journal_entry_id = ?, updated_by = ?, updated_at = CURRENT_TIMESTAMP
WHERE id = ?;

-- name: CreatePayslip :exec
INSERT INTO payslips (
    id, payroll_run_id, employee_id, base_salary, meal_allowance, transport_allowance, gross_pay,
    national_pension, health_insurance, employment_insurance, income_tax, total_deduction, net_pay, status, created_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: ListPayslipsByRun :many
SELECT * FROM payslips
WHERE payroll_run_id = ?
ORDER BY created_at ASC;

-- name: ListPayslipsByEmployee :many
SELECT * FROM payslips
WHERE employee_id = ?
ORDER BY created_at DESC
LIMIT ? OFFSET ?;

-- name: CountPayslipsByEmployee :one
SELECT COUNT(*) FROM payslips
WHERE employee_id = ?;
