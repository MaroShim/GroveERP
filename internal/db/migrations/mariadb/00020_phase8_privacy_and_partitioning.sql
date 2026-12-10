-- +goose Up
-- Phase 8 Privacy PII Vault & Range-Partitioned Ledger Archive.

CREATE TABLE IF NOT EXISTS pii_vault_records (
    id VARCHAR(64) PRIMARY KEY,
    entity_type VARCHAR(64) NOT NULL,
    entity_id VARCHAR(64) NOT NULL,
    field_name VARCHAR(64) NOT NULL,
    ciphertext TEXT NOT NULL,
    retention_until TIMESTAMP NOT NULL,
    anonymized BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    UNIQUE KEY uk_pii_entity_field (entity_type, entity_id, field_name),
    INDEX idx_pii_retention (anonymized, retention_until)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS ledger_archive_partitioned (
    id VARCHAR(64) NOT NULL,
    fiscal_year INT NOT NULL,
    account_code VARCHAR(32) NOT NULL,
    amount BIGINT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    PRIMARY KEY (id, fiscal_year)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
PARTITION BY RANGE (fiscal_year) (
    PARTITION p2025 VALUES LESS THAN (2026),
    PARTITION p2026 VALUES LESS THAN (2027),
    PARTITION p2027 VALUES LESS THAN (2028)
);

-- +goose Down
DROP TABLE IF EXISTS ledger_archive_partitioned;
DROP TABLE IF EXISTS pii_vault_records;
