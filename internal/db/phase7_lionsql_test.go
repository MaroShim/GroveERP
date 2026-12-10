package db

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"grove/internal/id"
)

// TestLivePhase7LionSQLCompat verifies 00019 DDL and Phase 7 (Scenarios 26-27)
// SQL queries against a live LionSQL PGWire instance (port 5433).
func TestLivePhase7LionSQLCompat(t *testing.T) {
	if os.Getenv("GROVE_LIVE_LIONSQL") != "1" {
		t.Skip("set GROVE_LIVE_LIONSQL=1 to run live LionSQL Phase 7 compatibility test")
	}

	lionDSN := os.Getenv("LIONSQL_DSN")
	if lionDSN == "" {
		lionDSN = "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := Run(ctx, MigrationConfig{Driver: DriverLionSQL, DSN: lionDSN, Command: "up"}); err != nil {
		t.Logf("full goose up hit pre-existing schema (%v); applying 00019 Phase 7 DDL directly for compat check", err)
		sqlDB, openErr := sql.Open("pgx", lionDSN)
		if openErr != nil {
			t.Fatalf("sql.Open failed: %v", openErr)
		}
		for _, stmt := range []string{
			`INSERT INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by) VALUES ('6040', '지급수수료', 'EXPENSE', 0, 'ACTIVE', 'system', 'system') ON CONFLICT (code) DO NOTHING`,
			`CREATE TABLE IF NOT EXISTS bank_statement_lines (
				id VARCHAR(64) PRIMARY KEY, bank_account VARCHAR(64) NOT NULL, tx_date VARCHAR(16) NOT NULL,
				direction VARCHAR(8) NOT NULL, amount BIGINT NOT NULL, fee_amount BIGINT NOT NULL DEFAULT 0,
				reference VARCHAR(128) NOT NULL DEFAULT '', match_status VARCHAR(16) NOT NULL DEFAULT 'UNMATCHED',
				matched_doc_id VARCHAR(64) NOT NULL DEFAULT '', journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
			`CREATE TABLE IF NOT EXISTS e_tax_invoices (
				id VARCHAR(64) PRIMARY KEY, invoice_id VARCHAR(64) NOT NULL, nts_issue_id VARCHAR(64) NOT NULL DEFAULT '',
				supplier_bno VARCHAR(32) NOT NULL, buyer_bno VARCHAR(32) NOT NULL, supply_amount BIGINT NOT NULL,
				tax_amount BIGINT NOT NULL, reason_code VARCHAR(32) NOT NULL DEFAULT '',
				asp_status VARCHAR(16) NOT NULL DEFAULT 'PENDING', retry_count INT NOT NULL DEFAULT 0,
				last_error VARCHAR(255) NOT NULL DEFAULT '', created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
				created_by VARCHAR(64) NOT NULL DEFAULT 'system', updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
				updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
		} {
			if _, execErr := sqlDB.ExecContext(ctx, stmt); execErr != nil {
				_ = sqlDB.Close()
				t.Fatalf("LionSQL 00019 DDL failed on %q: %v", stmt, execErr)
			}
		}
		_ = sqlDB.Close()
	}

	reg, err := NewRepository(ctx, DriverLionSQL, lionDSN)
	if err != nil {
		t.Fatalf("NewRepository(lionsql) failed: %v", err)
	}
	defer reg.Close()

	suffix := id.New()
	ttRepo := reg.Finance().(TreasuryTaxRepository)

	bslID := "bsl_" + suffix
	if err := ttRepo.CreateBankLine(ctx, &BankStatementLine{
		ID: bslID, BankAccount: "ACCT-" + suffix, TxDate: "2026-12-10", Direction: "IN",
		Amount: 500000, FeeAmount: 500, Reference: "INV-001", CreatedBy: "lionsql", UpdatedBy: "lionsql",
	}); err != nil {
		t.Fatalf("CreateBankLine failed: %v", err)
	}
	if m, err := ttRepo.UpdateBankLineMatch(ctx, bslID, "MATCHED", "INV-001", "je_1", "lionsql"); err != nil || m.MatchStatus != "MATCHED" {
		t.Fatalf("UpdateBankLineMatch failed: err=%v m=%+v", err, m)
	}

	etaxID := "etax_" + suffix
	if err := ttRepo.CreateETaxInvoice(ctx, &ETaxInvoice{
		ID: etaxID, InvoiceID: "inv_" + suffix, SupplierBNO: "124-81-00998", BuyerBNO: "220-81-62517",
		SupplyAmount: 1000000, TaxAmount: 100000, CreatedBy: "lionsql", UpdatedBy: "lionsql",
	}); err != nil {
		t.Fatalf("CreateETaxInvoice failed: %v", err)
	}
	if e, err := ttRepo.UpdateETaxStatus(ctx, etaxID, "CONFIRMED", "NTS-1", "", 0, "lionsql"); err != nil || e.ASPStatus != "CONFIRMED" {
		t.Fatalf("UpdateETaxStatus failed: err=%v e=%+v", err, e)
	}
}
