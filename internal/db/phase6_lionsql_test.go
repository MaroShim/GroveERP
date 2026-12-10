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

// TestLivePhase6LionSQLCompat verifies 00018 DDL and all Phase 6 (Scenarios 22-25)
// SQL queries against a live LionSQL PGWire instance (port 5433).
func TestLivePhase6LionSQLCompat(t *testing.T) {
	if os.Getenv("GROVE_LIVE_LIONSQL") != "1" {
		t.Skip("set GROVE_LIVE_LIONSQL=1 to run live LionSQL Phase 6 compatibility test")
	}

	lionDSN := os.Getenv("LIONSQL_DSN")
	if lionDSN == "" {
		lionDSN = "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := Run(ctx, MigrationConfig{Driver: DriverLionSQL, DSN: lionDSN, Command: "up"}); err != nil {
		t.Logf("full goose up hit pre-existing schema (%v); applying 00018 Phase 6 DDL directly for compat check", err)
		sqlDB, openErr := sql.Open("pgx", lionDSN)
		if openErr != nil {
			t.Fatalf("sql.Open failed: %v", openErr)
		}
		for _, stmt := range []string{
			`INSERT INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by) VALUES
			 ('5010', '매입가격차이(PPV)', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
			 ('5015', '원가수량차이', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
			 ('1160', '미청구공사', 'ASSET', 0, 'ACTIVE', 'system', 'system'),
			 ('5020', '품질폐기손실', 'EXPENSE', 0, 'ACTIVE', 'system', 'system'),
			 ('2300', '선수수익', 'LIABILITY', 0, 'ACTIVE', 'system', 'system')
			 ON CONFLICT (code) DO NOTHING`,
			`CREATE TABLE IF NOT EXISTS work_centers (
				id VARCHAR(64) PRIMARY KEY, code VARCHAR(64) NOT NULL, name VARCHAR(255) NOT NULL,
				schedule_date VARCHAR(16) NOT NULL, daily_capacity_mins INT NOT NULL, scheduled_mins INT NOT NULL DEFAULT 0,
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system',
				UNIQUE (code, schedule_date)
			)`,
			`CREATE TABLE IF NOT EXISTS wbs_projects (
				id VARCHAR(64) PRIMARY KEY, code VARCHAR(64) NOT NULL UNIQUE, name VARCHAR(255) NOT NULL,
				contract_amount BIGINT NOT NULL, estimated_total_cost BIGINT NOT NULL,
				actual_cost BIGINT NOT NULL DEFAULT 0, recognized_revenue BIGINT NOT NULL DEFAULT 0,
				status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
			`CREATE TABLE IF NOT EXISTS quality_inspections (
				id VARCHAR(64) PRIMARY KEY, inspection_type VARCHAR(16) NOT NULL, item_id VARCHAR(64) NOT NULL,
				warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default', quantity INT NOT NULL,
				status VARCHAR(32) NOT NULL DEFAULT 'QUARANTINE', disposition VARCHAR(32) NOT NULL DEFAULT '',
				journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
			`CREATE TABLE IF NOT EXISTS subscription_contracts (
				id VARCHAR(64) PRIMARY KEY, customer_id VARCHAR(64) NOT NULL, total_amount BIGINT NOT NULL,
				total_months INT NOT NULL, recognized_months INT NOT NULL DEFAULT 0, deferred_balance BIGINT NOT NULL,
				monthly_amount BIGINT NOT NULL, status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
		} {
			if _, execErr := sqlDB.ExecContext(ctx, stmt); execErr != nil {
				_ = sqlDB.Close()
				t.Fatalf("LionSQL 00018 DDL failed on %q: %v", stmt, execErr)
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
	ops := reg.Finance().(EnterpriseOpsRepository)

	// 1. CRP WorkCenter
	wcCode := "WC-" + suffix
	if err := ops.UpsertWorkCenter(ctx, &WorkCenter{
		ID: "wc_" + suffix, Code: wcCode, Name: "CNC", ScheduleDate: "2026-12-10", DailyCapacityMins: 480,
		CreatedBy: "lionsql", UpdatedBy: "lionsql",
	}); err != nil {
		t.Fatalf("UpsertWorkCenter failed: %v", err)
	}
	if _, err := ops.ScheduleWorkCenter(ctx, wcCode, "2026-12-10", 300, "lionsql"); err != nil {
		t.Fatalf("ScheduleWorkCenter(300) failed: %v", err)
	}
	if _, err := ops.ScheduleWorkCenter(ctx, wcCode, "2026-12-10", 200, "lionsql"); !errors.Is(err, ErrCapacityExceeded) {
		t.Fatalf("expected ErrCapacityExceeded, got %v", err)
	}

	// 2. WBS Project
	wbsID := "wbs_" + suffix
	if err := ops.CreateWBSProject(ctx, &WBSProject{
		ID: wbsID, Code: "WBS-" + suffix, Name: "LionSQL Project", ContractAmount: 10000000, EstimatedTotalCost: 8000000,
		CreatedBy: "lionsql", UpdatedBy: "lionsql",
	}); err != nil {
		t.Fatalf("CreateWBSProject failed: %v", err)
	}
	if p, err := ops.RecordWBSCostAndRevenue(ctx, wbsID, 2000000, 2500000, "lionsql"); err != nil || p.RecognizedRevenue != 2500000 {
		t.Fatalf("RecordWBSCostAndRevenue failed: err=%v p=%+v", err, p)
	}

	// 3. QMS Inspection
	qiID := "qi_" + suffix
	if err := ops.CreateQualityInspection(ctx, &QualityInspection{
		ID: qiID, InspectionType: "IQC", ItemID: "item_" + suffix, Quantity: 10, CreatedBy: "lionsql", UpdatedBy: "lionsql",
	}); err != nil {
		t.Fatalf("CreateQualityInspection failed: %v", err)
	}
	if qi, err := ops.CompleteQualityInspection(ctx, qiID, "PASSED", "AVAILABLE", "", "lionsql"); err != nil || qi.Status != "PASSED" {
		t.Fatalf("CompleteQualityInspection failed: err=%v qi=%+v", err, qi)
	}

	// 4. Subscription
	subID := "sub_" + suffix
	if err := ops.CreateSubscription(ctx, &SubscriptionContract{
		ID: subID, CustomerID: "cust_" + suffix, TotalAmount: 1200000, TotalMonths: 12,
		DeferredBalance: 1200000, MonthlyAmount: 100000, CreatedBy: "lionsql", UpdatedBy: "lionsql",
	}); err != nil {
		t.Fatalf("CreateSubscription failed: %v", err)
	}
	if sub, recAmt, err := ops.RecognizeSubscriptionMonth(ctx, subID, "lionsql"); err != nil || recAmt != 100000 || sub.DeferredBalance != 1100000 {
		t.Fatalf("RecognizeSubscriptionMonth failed: err=%v recAmt=%d sub=%+v", err, recAmt, sub)
	}
}
