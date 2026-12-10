-- +goose Up
-- Phase 8 Privacy PII Vault & Range-Partitioned Ledger Archive.

CREATE TABLE IF NOT EXISTS pii_vault_records (
    id VARCHAR(64) PRIMARY KEY,
    entity_type VARCHAR(64) NOT NULL,
    entity_id VARCHAR(64) NOT NULL,
    field_name VARCHAR(64) NOT NULL,
    ciphertext TEXT NOT NULL,
    retention_until TIMESTAMPTZ NOT NULL,
    anonymized BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    UNIQUE (entity_type, entity_id, field_name)
);

CREATE INDEX IF NOT EXISTS idx_pii_retention ON pii_vault_records(anonymized, retention_until);

CREATE TABLE IF NOT EXISTS ledger_archive_partitioned (
    id VARCHAR(64) NOT NULL,
    fiscal_year INT NOT NULL,
    account_code VARCHAR(32) NOT NULL,
    amount BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
    PRIMARY KEY (id, fiscal_year)
) PARTITION BY RANGE (fiscal_year);

CREATE TABLE IF NOT EXISTS ledger_archive_2025 PARTITION OF ledger_archive_partitioned
    FOR VALUES FROM (2025) TO (2026);
CREATE TABLE IF NOT EXISTS ledger_archive_2026 PARTITION OF ledger_archive_partitioned
    FOR VALUES FROM (2026) TO (2027);
CREATE TABLE IF NOT EXISTS ledger_archive_2027 PARTITION OF ledger_archive_partitioned
    FOR VALUES FROM (2027) TO (2028);

-- +goose Down
DROP TABLE IF EXISTS ledger_archive_partitioned;
DROP TABLE IF EXISTS pii_vault_records;
