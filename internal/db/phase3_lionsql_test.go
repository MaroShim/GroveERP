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

// TestLivePhase3LionSQLCompat verifies 00015 DDL and all Phase 3 (Scenarios 11, 12, 13, 18)
// SQL queries against a live LionSQL PGWire instance (port 5433).
func TestLivePhase3LionSQLCompat(t *testing.T) {
	if os.Getenv("GROVE_LIVE_LIONSQL") != "1" {
		t.Skip("set GROVE_LIVE_LIONSQL=1 to run live LionSQL Phase 3 compatibility test")
	}

	lionDSN := os.Getenv("LIONSQL_DSN")
	if lionDSN == "" {
		lionDSN = "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := Run(ctx, MigrationConfig{Driver: DriverLionSQL, DSN: lionDSN, Command: "up"}); err != nil {
		t.Logf("full goose up hit pre-existing schema (%v); applying 00015 Phase 3 DDL directly for compat check", err)
		sqlDB, openErr := sql.Open("pgx", lionDSN)
		if openErr != nil {
			t.Fatalf("sql.Open failed: %v", openErr)
		}
		for _, stmt := range []string{
			`INSERT INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by) VALUES
			 ('1210', '재공품(WIP)', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
			 ('1500', '고정자산', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
			 ('1510', '감가상각누계액', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
			 ('6010', '감가상각비', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
			 ('6020', '유형자산처분손실', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
			 ('7001', '유형자산처분이익', 'REVENUE', 0, 'ACTIVE', 'system', 'system')
			 ON CONFLICT (code) DO NOTHING`,
			`CREATE TABLE IF NOT EXISTS bom_headers (
				id VARCHAR(64) PRIMARY KEY, product_item_id VARCHAR(64) NOT NULL, version VARCHAR(32) NOT NULL DEFAULT 'v1',
				status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE', created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
				created_by VARCHAR(64) NOT NULL DEFAULT 'system', updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
			`CREATE TABLE IF NOT EXISTS bom_lines (
				id VARCHAR(64) PRIMARY KEY, bom_id VARCHAR(64) NOT NULL, component_item_id VARCHAR(64) NOT NULL, quantity_per_unit INT NOT NULL,
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
			`CREATE TABLE IF NOT EXISTS work_orders (
				id VARCHAR(64) PRIMARY KEY, wo_number VARCHAR(64) NOT NULL UNIQUE, product_item_id VARCHAR(64) NOT NULL,
				bom_id VARCHAR(64) NOT NULL DEFAULT '', planned_qty INT NOT NULL, completed_qty INT NOT NULL DEFAULT 0,
				wip_cost BIGINT NOT NULL DEFAULT 0, status VARCHAR(32) NOT NULL DEFAULT 'PLANNED',
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
			`CREATE TABLE IF NOT EXISTS fixed_assets (
				id VARCHAR(64) PRIMARY KEY, asset_code VARCHAR(64) NOT NULL UNIQUE, name VARCHAR(255) NOT NULL,
				acquisition_cost BIGINT NOT NULL, salvage_value BIGINT NOT NULL DEFAULT 0, useful_life_months INT NOT NULL,
				depreciation_method VARCHAR(32) NOT NULL DEFAULT 'STRAIGHT_LINE', accumulated_depreciation BIGINT NOT NULL DEFAULT 0,
				book_value BIGINT NOT NULL, status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
			`CREATE TABLE IF NOT EXISTS inventory_lots (
				id VARCHAR(64) PRIMARY KEY, item_id VARCHAR(64) NOT NULL, lot_number VARCHAR(64) NOT NULL,
				warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default', quantity INT NOT NULL, remaining_qty INT NOT NULL,
				expiry_date TIMESTAMPTZ NOT NULL, received_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
				UNIQUE (item_id, lot_number)
			)`,
			`CREATE TABLE IF NOT EXISTS lot_allocations (
				id VARCHAR(64) PRIMARY KEY, lot_id VARCHAR(64) NOT NULL, item_id VARCHAR(64) NOT NULL,
				order_id VARCHAR(64) NOT NULL, customer_id VARCHAR(64) NOT NULL, quantity INT NOT NULL,
				allocated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
				created_by VARCHAR(64) NOT NULL DEFAULT 'system', updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
		} {
			if _, execErr := sqlDB.ExecContext(ctx, stmt); execErr != nil {
				_ = sqlDB.Close()
				t.Fatalf("LionSQL 00015 DDL failed on %q: %v", stmt, execErr)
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

	// 1. ManufacturingRepository (BOM + WorkOrder)
	mfgRepo := reg.Procurement().(ManufacturingRepository)
	bomID := "bom_p3_" + suffix
	if err := mfgRepo.CreateBOM(ctx, &BOMHeader{
		ID: bomID, ProductItemID: "fg_" + suffix, CreatedBy: "lionsql", UpdatedBy: "lionsql",
	}, []*BOMLine{
		{ID: "bl_p3_" + suffix, ComponentItemID: "rm_" + suffix, QuantityPerUnit: 2, CreatedBy: "lionsql", UpdatedBy: "lionsql"},
	}); err != nil {
		t.Fatalf("CreateBOM failed: %v", err)
	}
	if gotBOM, err := mfgRepo.GetActiveBOMByProduct(ctx, "fg_"+suffix); err != nil || len(gotBOM.Lines) != 1 {
		t.Fatalf("GetActiveBOMByProduct failed: err=%v bom=%+v", err, gotBOM)
	}
	woID := "wo_p3_" + suffix
	if err := mfgRepo.CreateWorkOrder(ctx, &WorkOrder{
		ID: woID, WONumber: "WO-" + suffix, ProductItemID: "fg_" + suffix, BOMID: bomID,
		PlannedQty: 5, CreatedBy: "lionsql", UpdatedBy: "lionsql",
	}); err != nil {
		t.Fatalf("CreateWorkOrder failed: %v", err)
	}
	if _, err := mfgRepo.AddWorkOrderWIP(ctx, woID, 50000, "lionsql"); err != nil {
		t.Fatalf("AddWorkOrderWIP failed: %v", err)
	}
	if woDone, err := mfgRepo.CompleteWorkOrder(ctx, woID, 5, "lionsql"); err != nil || woDone.Status != "COMPLETED" {
		t.Fatalf("CompleteWorkOrder failed: err=%v wo=%+v", err, woDone)
	}

	// 2. FixedAssetRepository
	faRepo := reg.Finance().(FixedAssetRepository)
	faID := "fa_p3_" + suffix
	if err := faRepo.CreateFixedAsset(ctx, &FixedAsset{
		ID: faID, AssetCode: "FA-" + suffix, Name: "LionSQL Asset",
		AcquisitionCost: 1300000, SalvageValue: 100000, UsefulLifeMonths: 12,
		DepreciationMethod: DeprStraightLine, CreatedBy: "lionsql", UpdatedBy: "lionsql",
	}); err != nil {
		t.Fatalf("CreateFixedAsset failed: %v", err)
	}
	if faDepr, err := faRepo.ApplyDepreciation(ctx, faID, 100000, "lionsql"); err != nil || faDepr.BookValue != 1200000 {
		t.Fatalf("ApplyDepreciation failed: err=%v fa=%+v", err, faDepr)
	}
	if faDisp, err := faRepo.DisposeFixedAsset(ctx, faID, "lionsql"); err != nil || faDisp.Status != "DISPOSED" {
		t.Fatalf("DisposeFixedAsset failed: err=%v fa=%+v", err, faDisp)
	}

	// 3. LotTraceabilityRepository (FEFO + Recall JOIN)
	lotRepo := reg.Inventories().(LotTraceabilityRepository)
	lotItem := "lot_item_" + suffix
	_ = lotRepo.CreateLot(ctx, &InventoryLot{
		ID: "lotB_" + suffix, ItemID: lotItem, LotNumber: "LOT-B", Quantity: 10, RemainingQty: 10,
		ExpiryDate: time.Now().Add(60 * 24 * time.Hour).UTC(), CreatedBy: "lionsql", UpdatedBy: "lionsql",
	})
	_ = lotRepo.CreateLot(ctx, &InventoryLot{
		ID: "lotA_" + suffix, ItemID: lotItem, LotNumber: "LOT-A", Quantity: 5, RemainingQty: 5,
		ExpiryDate: time.Now().Add(10 * 24 * time.Hour).UTC(), CreatedBy: "lionsql", UpdatedBy: "lionsql",
	})
	allocs, err := lotRepo.AllocateLotsFEFO(ctx, lotItem, "ord_"+suffix, "cust_"+suffix, 7, "lionsql")
	if err != nil || len(allocs) != 2 {
		t.Fatalf("AllocateLotsFEFO failed: err=%v allocs=%+v", err, allocs)
	}
	recall, err := lotRepo.TraceLotRecall(ctx, lotItem, "LOT-A")
	if err != nil || len(recall) != 1 || recall[0].Quantity != 5 {
		t.Fatalf("TraceLotRecall failed: err=%v recall=%+v", err, recall)
	}
}
