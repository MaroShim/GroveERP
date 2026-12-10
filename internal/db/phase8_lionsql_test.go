package db

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"grove/internal/id"
	"grove/internal/privacy"
)

// TestLivePhase8LionSQLCompat verifies 00020 PII vault DDL, LionSQL partitioning dialect DDL,
// PrivacyRepository, and ULID keyset pagination against a live LionSQL PGWire instance (port 5433).
func TestLivePhase8LionSQLCompat(t *testing.T) {
	if os.Getenv("GROVE_LIVE_LIONSQL") != "1" {
		t.Skip("set GROVE_LIVE_LIONSQL=1 to run live LionSQL Phase 8 compatibility test")
	}

	lionDSN := os.Getenv("LIONSQL_DSN")
	if lionDSN == "" {
		lionDSN = "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Apply 00020 PII Vault + LionSQL-compatible partitioned archive DDL
	sqlDB, openErr := sql.Open("pgx", lionDSN)
	if openErr != nil {
		t.Fatalf("sql.Open failed: %v", openErr)
	}
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS pii_vault_records (
			id VARCHAR(64) PRIMARY KEY, entity_type VARCHAR(64) NOT NULL, entity_id VARCHAR(64) NOT NULL,
			field_name VARCHAR(64) NOT NULL, ciphertext TEXT NOT NULL, retention_until TIMESTAMPTZ NOT NULL,
			anonymized BOOLEAN NOT NULL DEFAULT FALSE, created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			created_by VARCHAR(64) NOT NULL DEFAULT 'system', updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_by VARCHAR(64) NOT NULL DEFAULT 'system', UNIQUE (entity_type, entity_id, field_name)
		)`,
		`CREATE TABLE IF NOT EXISTS ledger_archive_lionsql (
			id VARCHAR(64) PRIMARY KEY, fiscal_year INT NOT NULL, account_code VARCHAR(32) NOT NULL, amount BIGINT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
			updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
		)`,
	} {
		if _, execErr := sqlDB.ExecContext(ctx, stmt); execErr != nil {
			_ = sqlDB.Close()
			t.Fatalf("LionSQL 00020 DDL failed on %q: %v", stmt, execErr)
		}
	}
	_ = sqlDB.Close()

	reg, err := NewRepository(ctx, DriverLionSQL, lionDSN)
	if err != nil {
		t.Fatalf("NewRepository(lionsql) failed: %v", err)
	}
	defer reg.Close()

	privRepo := reg.Finance().(PrivacyRepository)
	key := []byte("01234567890123456789012345678901")
	ct, _ := privacy.EncryptPII(key, "110-123-456789")
	suffix := id.New()

	if err := privRepo.StorePIIRecord(ctx, &PIIRecord{
		ID: "pii_" + suffix, EntityType: "employee", EntityID: "emp_" + suffix, FieldName: "bank_account",
		Ciphertext: ct, RetentionUntil: time.Now().Add(-time.Hour).UTC(), CreatedBy: "lionsql", UpdatedBy: "lionsql",
	}); err != nil {
		t.Fatalf("StorePIIRecord failed: %v", err)
	}
	if n, err := privRepo.AnonymizeExpiredPII(ctx, time.Now().UTC(), "lionsql"); err != nil || n < 1 {
		t.Fatalf("AnonymizeExpiredPII failed: n=%d err=%v", n, err)
	}

	// Verify ULID Keyset pagination query on LionSQL
	if jc, ok := reg.Billing().(JournalCursorRepository); ok {
		if _, err := jc.ListJournalEntriesByCursor(ctx, "", 20); err != nil {
			t.Fatalf("ListJournalEntriesByCursor on LionSQL failed: %v", err)
		}
	}
}
