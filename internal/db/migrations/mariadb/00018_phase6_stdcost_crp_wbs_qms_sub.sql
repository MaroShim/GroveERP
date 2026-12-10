-- +goose Up
-- Phase 6 Standard Cost Variance, CRP Work Centers, WBS/POC, QMS Quarantine, and Deferred Revenue.

INSERT IGNORE INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by)
VALUES
    ('5010', '매입가격차이(PPV)', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
    ('5015', '원가수량차이', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
    ('1160', '미청구공사', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
    ('5020', '품질폐기손실', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
    ('2300', '선수수익', 'LIABILITY', 0, 'ACTIVE', 'system', 'system');

CREATE TABLE IF NOT EXISTS work_centers (
    id VARCHAR(64) PRIMARY KEY,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(255) NOT NULL,
    schedule_date VARCHAR(16) NOT NULL,
    daily_capacity_mins INT NOT NULL,
    scheduled_mins INT NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    UNIQUE KEY uk_work_center_date (code, schedule_date)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS wbs_projects (
    id VARCHAR(64) PRIMARY KEY,
    code VARCHAR(64) NOT NULL UNIQUE,
    name VARCHAR(255) NOT NULL,
    contract_amount BIGINT NOT NULL,
    estimated_total_cost BIGINT NOT NULL,
    actual_cost BIGINT NOT NULL DEFAULT 0,
    recognized_revenue BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS quality_inspections (
    id VARCHAR(64) PRIMARY KEY,
    inspection_type VARCHAR(16) NOT NULL,
    item_id VARCHAR(64) NOT NULL,
    warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default',
    quantity INT NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'QUARANTINE',
    disposition VARCHAR(32) NOT NULL DEFAULT '',
    journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS subscription_contracts (
    id VARCHAR(64) PRIMARY KEY,
    customer_id VARCHAR(64) NOT NULL,
    total_amount BIGINT NOT NULL,
    total_months INT NOT NULL,
    recognized_months INT NOT NULL DEFAULT 0,
    deferred_balance BIGINT NOT NULL,
    monthly_amount BIGINT NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- +goose Down
DROP TABLE IF EXISTS subscription_contracts;
DROP TABLE IF EXISTS quality_inspections;
DROP TABLE IF EXISTS wbs_projects;
DROP TABLE IF EXISTS work_centers;
