-- +goose Up
-- Payroll: Salary Structures, Payroll Runs, Payslips

CREATE TABLE IF NOT EXISTS salary_structures (
    id VARCHAR(64) PRIMARY KEY,
    employee_id VARCHAR(64) UNIQUE NOT NULL,
    base_salary BIGINT NOT NULL DEFAULT 0,
    meal_allowance BIGINT NOT NULL DEFAULT 0,
    transport_allowance BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE INDEX idx_salary_structures_emp ON salary_structures(employee_id);
CREATE INDEX idx_salary_structures_status ON salary_structures(status);

CREATE TABLE IF NOT EXISTS payroll_runs (
    id VARCHAR(64) PRIMARY KEY,
    run_number VARCHAR(32) UNIQUE NOT NULL,
    period_month VARCHAR(16) NOT NULL,
    total_gross BIGINT NOT NULL DEFAULT 0,
    total_deduction BIGINT NOT NULL DEFAULT 0,
    total_net BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'DRAFT',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE INDEX idx_payroll_runs_month ON payroll_runs(period_month);
CREATE INDEX idx_payroll_runs_status ON payroll_runs(status);

CREATE TABLE IF NOT EXISTS payslips (
    id VARCHAR(64) PRIMARY KEY,
    payroll_run_id VARCHAR(64) NOT NULL,
    employee_id VARCHAR(64) NOT NULL,
    base_salary BIGINT NOT NULL DEFAULT 0,
    meal_allowance BIGINT NOT NULL DEFAULT 0,
    transport_allowance BIGINT NOT NULL DEFAULT 0,
    gross_pay BIGINT NOT NULL DEFAULT 0,
    national_pension BIGINT NOT NULL DEFAULT 0,
    health_insurance BIGINT NOT NULL DEFAULT 0,
    employment_insurance BIGINT NOT NULL DEFAULT 0,
    income_tax BIGINT NOT NULL DEFAULT 0,
    total_deduction BIGINT NOT NULL DEFAULT 0,
    net_pay BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'DRAFT',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE INDEX idx_payslips_run ON payslips(payroll_run_id);
CREATE INDEX idx_payslips_emp ON payslips(employee_id);

-- +goose Down
DROP TABLE IF EXISTS payslips;
DROP TABLE IF EXISTS payroll_runs;
DROP TABLE IF EXISTS salary_structures;
