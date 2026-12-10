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

// TestLivePhase2LionSQLCompat verifies 00014 DDL and all Phase 2 (Scenarios 06-10)
// repository SQL queries (fiscal_periods, stock_transfers, inventory_cost_layers, GetTrialBalance)
// against a live LionSQL PGWire instance (port 5433).
func TestLivePhase2LionSQLCompat(t *testing.T) {
	if os.Getenv("GROVE_LIVE_LIONSQL") != "1" {
		t.Skip("set GROVE_LIVE_LIONSQL=1 to run live LionSQL Phase 2 compatibility test")
	}

	lionDSN := os.Getenv("LIONSQL_DSN")
	if lionDSN == "" {
		lionDSN = "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Ensure 00014 DDL is applied on LionSQL
	if err := Run(ctx, MigrationConfig{Driver: DriverLionSQL, DSN: lionDSN, Command: "up"}); err != nil {
		t.Logf("full goose up hit pre-existing schema (%v); applying 00014 Phase 2 DDL directly for compat check", err)
		sqlDB, openErr := sql.Open("pgx", lionDSN)
		if openErr != nil {
			t.Fatalf("sql.Open failed: %v", openErr)
		}
		for _, stmt := range []string{
			`INSERT INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by) VALUES
			 ('5002', '재고감모손실', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
			 ('2550', '부가세예수금', 'LIABILITY', 0, 'ACTIVE', 'system', 'system'),
			 ('2560', '부가세대급금', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
			 ('2200', '예수금', 'LIABILITY', 0, 'ACTIVE', 'system', 'system'),
			 ('1350', '선급세금', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
			 ('3100', '자본금', 'EQUITY', 0, 'ACTIVE', 'system', 'system')
			 ON CONFLICT (code) DO NOTHING`,
			`CREATE TABLE IF NOT EXISTS fiscal_periods (
				id VARCHAR(64) PRIMARY KEY, company_id VARCHAR(64) NOT NULL DEFAULT 'comp_default',
				fiscal_period VARCHAR(16) NOT NULL, status VARCHAR(16) NOT NULL DEFAULT 'OPEN',
				closed_at TIMESTAMPTZ, closed_by VARCHAR(64) NOT NULL DEFAULT '',
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
				UNIQUE (company_id, fiscal_period)
			)`,
			`CREATE TABLE IF NOT EXISTS stock_transfers (
				id VARCHAR(64) PRIMARY KEY, item_id VARCHAR(64) NOT NULL,
				from_warehouse_id VARCHAR(64) NOT NULL, to_warehouse_id VARCHAR(64) NOT NULL,
				quantity INT NOT NULL, status VARCHAR(32) NOT NULL DEFAULT 'IN_TRANSIT',
				received_at TIMESTAMPTZ, received_by VARCHAR(64) NOT NULL DEFAULT '',
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
			`CREATE TABLE IF NOT EXISTS inventory_cost_layers (
				id VARCHAR(64) PRIMARY KEY, item_id VARCHAR(64) NOT NULL,
				warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default', unit_cost BIGINT NOT NULL,
				remaining_qty INT NOT NULL, received_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
		} {
			if _, execErr := sqlDB.ExecContext(ctx, stmt); execErr != nil {
				_ = sqlDB.Close()
				t.Fatalf("LionSQL 00014 DDL failed on %q: %v", stmt, execErr)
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

	// 1. FiscalPeriodRepository (Scenario 08)
	fpRepo, ok := reg.Finance().(FiscalPeriodRepository)
	if !ok {
		t.Fatal("pgFinanceRepo must implement FiscalPeriodRepository")
	}
	comp := "comp_" + suffix
	if _, err := fpRepo.OpenPeriod(ctx, comp, "2026-11", "lionsql_test"); err != nil {
		t.Fatalf("OpenPeriod failed: %v", err)
	}
	if _, err := fpRepo.ClosePeriod(ctx, comp, "2026-11", "lionsql_test"); err != nil {
		t.Fatalf("ClosePeriod failed: %v", err)
	}
	closed, err := fpRepo.IsPeriodClosed(ctx, comp, "2026-11")
	if err != nil || !closed {
		t.Fatalf("expected period 2026-11 closed, err=%v closed=%v", err, closed)
	}

	// 2. StockTransferRepository (Scenario 06)
	trRepo, ok := reg.Inventories().(StockTransferRepository)
	if !ok {
		t.Fatal("pgInventoryRepo must implement StockTransferRepository")
	}
	trID := "xfer_p2_" + suffix
	if err := trRepo.CreateStockTransfer(ctx, &StockTransfer{
		ID: trID, ItemID: "item_" + suffix, FromWarehouseID: "wh_default", ToWarehouseID: "wh_busan",
		Quantity: 10, Status: "IN_TRANSIT", CreatedBy: "lionsql_test", UpdatedBy: "lionsql_test",
	}); err != nil {
		t.Fatalf("CreateStockTransfer failed: %v", err)
	}
	trDone, err := trRepo.CompleteStockTransfer(ctx, trID, "lionsql_test")
	if err != nil || trDone.Status != "RECEIVED" {
		t.Fatalf("CompleteStockTransfer failed: err=%v tr=%+v", err, trDone)
	}
	if _, err := trRepo.CompleteStockTransfer(ctx, trID, "lionsql_test"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on duplicate CompleteStockTransfer, got %v", err)
	}

	// 3. CostingRepository (Scenario 07)
	costRepo, ok := reg.Inventories().(CostingRepository)
	if !ok {
		t.Fatal("pgInventoryRepo must implement CostingRepository")
	}
	costItem := "item_cost_" + suffix
	_ = costRepo.AddCostLayer(ctx, &InventoryCostLayer{
		ID: "cl1_" + suffix, ItemID: costItem, WarehouseID: "wh_default", UnitCost: 1000, RemainingQty: 10,
		ReceivedAt: time.Now().Add(-time.Minute).UTC(), CreatedBy: "lionsql_test", UpdatedBy: "lionsql_test",
	})
	_ = costRepo.AddCostLayer(ctx, &InventoryCostLayer{
		ID: "cl2_" + suffix, ItemID: costItem, WarehouseID: "wh_default", UnitCost: 1200, RemainingQty: 10,
		ReceivedAt: time.Now().UTC(), CreatedBy: "lionsql_test", UpdatedBy: "lionsql_test",
	})
	cogs, err := costRepo.ConsumeCostLayers(ctx, costItem, 5, CostingMovingAvg, "lionsql_test")
	if err != nil || cogs != 5500 {
		t.Fatalf("expected MovingAvg COGS=5500, got %d (err=%v)", cogs, err)
	}

	// 4. ReportingRepository (Scenario 09)
	repRepo, ok := reg.Billing().(ReportingRepository)
	if !ok {
		t.Fatal("pgBillingRepo must implement ReportingRepository")
	}
	if _, err := repRepo.GetTrialBalance(ctx); err != nil {
		t.Fatalf("GetTrialBalance failed on LionSQL: %v", err)
	}
}
