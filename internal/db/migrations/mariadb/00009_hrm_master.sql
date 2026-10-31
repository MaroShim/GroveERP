-- +goose Up
-- HRM: Departments, Employees, and Attendance Tracking

CREATE TABLE IF NOT EXISTS departments (
    id VARCHAR(64) PRIMARY KEY,
    code VARCHAR(32) NOT NULL,
    name VARCHAR(255) NOT NULL,
    parent_id VARCHAR(64) NOT NULL DEFAULT '',
    manager_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    UNIQUE KEY uq_departments_code (code),
    INDEX idx_departments_parent (parent_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT IGNORE INTO departments (id, code, name, parent_id, manager_id, created_by, updated_by)
VALUES
    ('dept_tech', 'TECH', '기술연구소', '', '', 'system', 'system'),
    ('dept_sales', 'SALES', '영업본부', '', '', 'system', 'system'),
    ('dept_fin', 'FIN', '재무회계팀', '', '', 'system', 'system'),
    ('dept_hr', 'HR', '인사총무팀', '', '', 'system', 'system');

CREATE TABLE IF NOT EXISTS employees (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL DEFAULT '',
    employee_number VARCHAR(32) NOT NULL,
    name VARCHAR(128) NOT NULL,
    email VARCHAR(128) NOT NULL DEFAULT '',
    phone VARCHAR(64) NOT NULL DEFAULT '',
    department_id VARCHAR(64) NOT NULL DEFAULT '',
    position VARCHAR(64) NOT NULL DEFAULT 'STAFF',
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    hire_date DATE NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    UNIQUE KEY uq_employees_number (employee_number),
    INDEX idx_employees_department (department_id),
    INDEX idx_employees_user (user_id),
    INDEX idx_employees_status (status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT IGNORE INTO employees (id, user_id, employee_number, name, email, department_id, position, status, hire_date, created_by, updated_by)
VALUES
    ('emp_admin', 'usr_admin', 'EMP-2026-001', '시스템관리자', 'admin@grove.io', 'dept_tech', 'LEAD', 'ACTIVE', '2026-01-01', 'system', 'system');

CREATE TABLE IF NOT EXISTS attendances (
    id VARCHAR(64) PRIMARY KEY,
    employee_id VARCHAR(64) NOT NULL,
    work_date DATE NOT NULL,
    check_in VARCHAR(16) NOT NULL DEFAULT '',
    check_out VARCHAR(16) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'PRESENT',
    notes TEXT,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    UNIQUE KEY uq_attendance_emp_date (employee_id, work_date),
    INDEX idx_attendances_emp (employee_id),
    INDEX idx_attendances_date (work_date)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- +goose Down
DROP TABLE IF EXISTS attendances;
DROP TABLE IF EXISTS employees;
DROP TABLE IF EXISTS departments;
