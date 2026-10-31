-- +goose Up
-- HRM: Departments, Employees, and Attendance Tracking

CREATE TABLE IF NOT EXISTS departments (
    id VARCHAR(64) PRIMARY KEY,
    code VARCHAR(32) UNIQUE NOT NULL,
    name VARCHAR(255) NOT NULL,
    parent_id VARCHAR(64) NOT NULL DEFAULT '',
    manager_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_departments_code ON departments(code);
CREATE INDEX IF NOT EXISTS idx_departments_parent ON departments(parent_id);

INSERT INTO departments (id, code, name, parent_id, manager_id, created_by, updated_by)
VALUES
    ('dept_tech', 'TECH', '기술연구소', '', '', 'system', 'system'),
    ('dept_sales', 'SALES', '영업본부', '', '', 'system', 'system'),
    ('dept_fin', 'FIN', '재무회계팀', '', '', 'system', 'system'),
    ('dept_hr', 'HR', '인사총무팀', '', '', 'system', 'system')
ON CONFLICT (code) DO NOTHING;

CREATE TABLE IF NOT EXISTS employees (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL DEFAULT '',
    employee_number VARCHAR(32) UNIQUE NOT NULL,
    name VARCHAR(128) NOT NULL,
    email VARCHAR(128) NOT NULL DEFAULT '',
    phone VARCHAR(64) NOT NULL DEFAULT '',
    department_id VARCHAR(64) NOT NULL DEFAULT '',
    position VARCHAR(64) NOT NULL DEFAULT 'STAFF',
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE', -- ACTIVE, ON_LEAVE, RESIGNED
    hire_date DATE NOT NULL DEFAULT CURRENT_DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

CREATE INDEX IF NOT EXISTS idx_employees_number ON employees(employee_number);
CREATE INDEX IF NOT EXISTS idx_employees_department ON employees(department_id);
CREATE INDEX IF NOT EXISTS idx_employees_user ON employees(user_id);
CREATE INDEX IF NOT EXISTS idx_employees_status ON employees(status);

INSERT INTO employees (id, user_id, employee_number, name, email, department_id, position, status, hire_date, created_by, updated_by)
VALUES
    ('emp_admin', 'usr_admin', 'EMP-2026-001', '시스템관리자', 'admin@grove.io', 'dept_tech', 'LEAD', 'ACTIVE', '2026-01-01', 'system', 'system')
ON CONFLICT (employee_number) DO NOTHING;

CREATE TABLE IF NOT EXISTS attendances (
    id VARCHAR(64) PRIMARY KEY,
    employee_id VARCHAR(64) NOT NULL,
    work_date DATE NOT NULL,
    check_in VARCHAR(16) NOT NULL DEFAULT '',
    check_out VARCHAR(16) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'PRESENT', -- PRESENT, LATE, REMOTE, LEAVE
    notes TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    CONSTRAINT uq_attendance_emp_date UNIQUE (employee_id, work_date)
);

CREATE INDEX IF NOT EXISTS idx_attendances_emp ON attendances(employee_id);
CREATE INDEX IF NOT EXISTS idx_attendances_date ON attendances(work_date);

-- +goose Down
DROP TABLE IF EXISTS attendances;
DROP TABLE IF EXISTS employees;
DROP TABLE IF EXISTS departments;
