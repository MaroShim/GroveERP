-- +goose Up
-- Korean Labor Standards Act: Annual Leave, Overtime/Night/Holiday Logs, and Severance Settlements.

CREATE TABLE IF NOT EXISTS leave_balances (
    id VARCHAR(64) PRIMARY KEY,
    employee_id VARCHAR(64) NOT NULL,
    fiscal_year INT NOT NULL,
    accrued_days DOUBLE NOT NULL DEFAULT 0,
    used_days DOUBLE NOT NULL DEFAULT 0,
    remaining_days DOUBLE NOT NULL DEFAULT 0,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    UNIQUE KEY uq_leave_balance_emp_year (employee_id, fiscal_year),
    INDEX idx_leave_balances_emp_year (employee_id, fiscal_year)
);

CREATE TABLE IF NOT EXISTS leave_requests (
    id VARCHAR(64) PRIMARY KEY,
    employee_id VARCHAR(64) NOT NULL,
    fiscal_year INT NOT NULL,
    leave_type VARCHAR(32) NOT NULL DEFAULT 'FULL_DAY',
    start_date VARCHAR(16) NOT NULL,
    end_date VARCHAR(16) NOT NULL,
    days DOUBLE NOT NULL,
    reason TEXT NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING',
    approved_by VARCHAR(64) NOT NULL DEFAULT '',
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    INDEX idx_leave_requests_emp_status (employee_id, status)
);

CREATE TABLE IF NOT EXISTS overtime_logs (
    id VARCHAR(64) PRIMARY KEY,
    employee_id VARCHAR(64) NOT NULL,
    work_date VARCHAR(16) NOT NULL,
    period_month VARCHAR(16) NOT NULL,
    overtime_minutes INT NOT NULL DEFAULT 0,
    night_minutes INT NOT NULL DEFAULT 0,
    holiday_minutes INT NOT NULL DEFAULT 0,
    holiday_over_8h_minutes INT NOT NULL DEFAULT 0,
    weekly_total_minutes INT NOT NULL DEFAULT 0,
    weekly_52h_exceeded BOOLEAN NOT NULL DEFAULT FALSE,
    computed_pay BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'PENDING',
    approved_by VARCHAR(64) NOT NULL DEFAULT '',
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    INDEX idx_overtime_logs_emp_month (employee_id, period_month, status)
);

CREATE TABLE IF NOT EXISTS severance_settlements (
    id VARCHAR(64) PRIMARY KEY,
    employee_id VARCHAR(64) UNIQUE NOT NULL,
    hire_date VARCHAR(16) NOT NULL,
    retire_date VARCHAR(16) NOT NULL,
    service_days INT NOT NULL,
    daily_average_wage BIGINT NOT NULL,
    applied_daily_wage BIGINT NOT NULL,
    gross_severance BIGINT NOT NULL,
    income_tax BIGINT NOT NULL,
    local_income_tax BIGINT NOT NULL,
    net_severance BIGINT NOT NULL,
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'SETTLED',
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    INDEX idx_severance_emp (employee_id)
);

-- +goose Down
DROP TABLE IF EXISTS severance_settlements;
DROP TABLE IF EXISTS overtime_logs;
DROP TABLE IF EXISTS leave_requests;
DROP TABLE IF EXISTS leave_balances;
