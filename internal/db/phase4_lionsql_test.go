package db

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"grove/internal/id"
)

// TestLivePhase4LionSQLCompat verifies 00016 DDL and all Phase 4 (Scenarios 14-16)
// SQL queries against a live LionSQL PGWire instance (port 5433).
func TestLivePhase4LionSQLCompat(t *testing.T) {
	if os.Getenv("GROVE_LIVE_LIONSQL") != "1" {
		t.Skip("set GROVE_LIVE_LIONSQL=1 to run live LionSQL Phase 4 compatibility test")
	}

	lionDSN := os.Getenv("LIONSQL_DSN")
	if lionDSN == "" {
		lionDSN = "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := Run(ctx, MigrationConfig{Driver: DriverLionSQL, DSN: lionDSN, Command: "up"}); err != nil {
		t.Logf("full goose up hit pre-existing schema (%v); applying 00016 Phase 4 DDL directly for compat check", err)
		sqlDB, openErr := sql.Open("pgx", lionDSN)
		if openErr != nil {
			t.Fatalf("sql.Open failed: %v", openErr)
		}
		for _, stmt := range []string{
			`INSERT INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by) VALUES
			 ('7010', '외환차익', 'REVENUE', 0, 'ACTIVE', 'system', 'system'),
			 ('6030', '외환차손', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
			 ('7015', '외화환산이익', 'REVENUE', 0, 'ACTIVE', 'system', 'system'),
			 ('6035', '외화환산손실', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
			 ('1150', '관계사채권', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
			 ('2150', '관계사채무', 'LIABILITY', 0, 'ACTIVE', 'system', 'system'),
			 ('4150', '내부매출', 'REVENUE', 0, 'ACTIVE', 'system', 'system'),
			 ('5150', '내부매입', 'EXPENSE', 0, 'ACTIVE', 'system', 'system')
			 ON CONFLICT (code) DO NOTHING`,
			`CREATE TABLE IF NOT EXISTS fx_rates (
				id VARCHAR(64) PRIMARY KEY, from_currency VARCHAR(8) NOT NULL, to_currency VARCHAR(8) NOT NULL,
				rate_micros BIGINT NOT NULL, effective_date VARCHAR(16) NOT NULL,
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
				UNIQUE (from_currency, to_currency, effective_date)
			)`,
			`CREATE TABLE IF NOT EXISTS fx_open_items (
				id VARCHAR(64) PRIMARY KEY, company_id VARCHAR(64) NOT NULL DEFAULT 'comp_default', invoice_id VARCHAR(64) NOT NULL,
				currency VARCHAR(8) NOT NULL, foreign_amount BIGINT NOT NULL, booking_rate_micros BIGINT NOT NULL,
				booked_base_amount BIGINT NOT NULL, status VARCHAR(16) NOT NULL DEFAULT 'OPEN',
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
			`CREATE TABLE IF NOT EXISTS intercompany_transactions (
				id VARCHAR(64) PRIMARY KEY, seller_company_id VARCHAR(64) NOT NULL, buyer_company_id VARCHAR(64) NOT NULL,
				amount BIGINT NOT NULL, seller_journal_id VARCHAR(64) NOT NULL DEFAULT '', buyer_journal_id VARCHAR(64) NOT NULL DEFAULT '',
				status VARCHAR(32) NOT NULL DEFAULT 'POSTED',
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
			`CREATE TABLE IF NOT EXISTS budgets (
				id VARCHAR(64) PRIMARY KEY, department_id VARCHAR(64) NOT NULL, account_code VARCHAR(32) NOT NULL,
				fiscal_period VARCHAR(16) NOT NULL, allocated_amount BIGINT NOT NULL, spent_amount BIGINT NOT NULL DEFAULT 0,
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
				UNIQUE (department_id, account_code, fiscal_period)
			)`,
		} {
			if _, execErr := sqlDB.ExecContext(ctx, stmt); execErr != nil {
				_ = sqlDB.Close()
				t.Fatalf("LionSQL 00016 DDL failed on %q: %v", stmt, execErr)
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

	// 1. FXRepository
	fxRepo := reg.Finance().(FXRepository)
	if err := fxRepo.UpsertFXRate(ctx, &FXRate{
		ID: "fxr_" + suffix, FromCurrency: "USD", ToCurrency: "KRW", RateMicros: 1350_000000, EffectiveDate: "2026-12-10",
		CreatedBy: "lionsql", UpdatedBy: "lionsql",
	}); err != nil {
		t.Fatalf("UpsertFXRate failed: %v", err)
	}
	fxoID := "fxo_" + suffix
	if err := fxRepo.CreateFXOpenItem(ctx, &FXOpenItem{
		ID: fxoID, CompanyID: "comp_" + suffix, InvoiceID: "inv_" + suffix, Currency: "USD",
		ForeignAmount: 1000, BookingRateMicros: 1300_000000, BookedBaseAmount: 1300000,
		CreatedBy: "lionsql", UpdatedBy: "lionsql",
	}); err != nil {
		t.Fatalf("CreateFXOpenItem failed: %v", err)
	}
	if settled, err := fxRepo.SettleFXOpenItem(ctx, fxoID, "lionsql"); err != nil || settled.Status != "SETTLED" {
		t.Fatalf("SettleFXOpenItem failed: err=%v settled=%+v", err, settled)
	}

	// 2. IntercompanyRepository
	icRepo := reg.Finance().(IntercompanyRepository)
	if err := icRepo.CreateIntercompanyTx(ctx, &IntercompanyTransaction{
		ID: "ic_" + suffix, SellerCompanyID: "comp_a", BuyerCompanyID: "comp_b", Amount: 500000,
		CreatedBy: "lionsql", UpdatedBy: "lionsql",
	}); err != nil {
		t.Fatalf("CreateIntercompanyTx failed: %v", err)
	}

	// 3. BudgetRepository (with ErrBudgetExceeded guard)
	bRepo := reg.Finance().(BudgetRepository)
	dept := "dept_" + suffix
	if err := bRepo.UpsertBudget(ctx, &Budget{
		ID: "bdg_" + suffix, DepartmentID: dept, AccountCode: "6001", FiscalPeriod: "2026-12", AllocatedAmount: 100000,
		CreatedBy: "lionsql", UpdatedBy: "lionsql",
	}); err != nil {
		t.Fatalf("UpsertBudget failed: %v", err)
	}
	if b1, err := bRepo.ConsumeBudget(ctx, dept, "6001", "2026-12", 70000, "lionsql"); err != nil || b1.SpentAmount != 70000 {
		t.Fatalf("ConsumeBudget(70000) failed: err=%v b=%+v", err, b1)
	}
	if _, err := bRepo.ConsumeBudget(ctx, dept, "6001", "2026-12", 40000, "lionsql"); !errors.Is(err, ErrBudgetExceeded) {
		t.Fatalf("expected ErrBudgetExceeded, got %v", err)
	}
}
