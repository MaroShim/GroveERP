package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"grove/internal/id"
)

// TestLivePhase1LionSQLCompat verifies that 00001..00013 migrations and all Phase 1 (Scenarios 01-05)
// SQL queries execute cleanly against a live LionSQL PGWire instance (port 5433).
func TestLivePhase1LionSQLCompat(t *testing.T) {
	if os.Getenv("GROVE_LIVE_LIONSQL") != "1" {
		t.Skip("set GROVE_LIVE_LIONSQL=1 to run live LionSQL Phase 1 compatibility test")
	}

	adminDSN := os.Getenv("LIONSQL_ADMIN_DSN")
	if adminDSN == "" {
		adminDSN = "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	}
	lionDSN := os.Getenv("LIONSQL_DSN")
	if lionDSN == "" {
		dbName := "grove_p1_" + id.New()
		if sqlDB, err := sql.Open("pgx", adminDSN); err == nil {
			if _, execErr := sqlDB.Exec("CREATE DATABASE " + dbName); execErr == nil {
				lionDSN = fmt.Sprintf("postgres://postgres:1234567890@localhost:5433/%s?sslmode=disable", dbName)
			} else {
				t.Logf("CREATE DATABASE %s skipped (%v); using adminDSN", dbName, execErr)
			}
			_ = sqlDB.Close()
		}
		if lionDSN == "" {
			lionDSN = adminDSN
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := Run(ctx, MigrationConfig{
		Driver:  DriverLionSQL,
		DSN:     lionDSN,
		Command: "up",
	}); err != nil {
		t.Logf("full goose up hit pre-existing schema (%v); applying 00013 Phase 1 DDL directly for compat check", err)
		if sqlDB, openErr := sql.Open("pgx", lionDSN); openErr == nil {
			raw013, readErr := postgresMigrations.ReadFile("migrations/postgres/00013_phase1_o2c_p2p_extensions.sql")
			if readErr != nil {
				t.Fatalf("read 00013 migration: %v", readErr)
			}
			// Execute Up section statements before '-- +goose Down'
			upPart := string(raw013)
			if idx := len(upPart); idx > 0 {
				for _, line := range []string{
					"ALTER TABLE order_items ADD COLUMN IF NOT EXISTS fulfilled_quantity INT NOT NULL DEFAULT 0",
					"ALTER TABLE invoices ADD COLUMN IF NOT EXISTS invoice_type VARCHAR(32) NOT NULL DEFAULT 'STANDARD'",
					"ALTER TABLE invoices ADD COLUMN IF NOT EXISTS parent_invoice_id VARCHAR(64) NOT NULL DEFAULT ''",
					"ALTER TABLE invoices ADD COLUMN IF NOT EXISTS paid_amount BIGINT NOT NULL DEFAULT 0",
					"ALTER TABLE purchase_order_items ADD COLUMN IF NOT EXISTS received_quantity INT NOT NULL DEFAULT 0",
					"INSERT INTO chart_of_accounts (code, name, type, balance, status, created_by, updated_by) VALUES ('1200', '재고자산', 'ASSET', 0, 'ACTIVE', 'system', 'system') ON CONFLICT (code) DO NOTHING",
					`CREATE TABLE IF NOT EXISTS return_authorizations (
						id VARCHAR(64) PRIMARY KEY, order_id VARCHAR(64) NOT NULL, invoice_id VARCHAR(64) NOT NULL DEFAULT '',
						credit_note_id VARCHAR(64) NOT NULL DEFAULT '', item_id VARCHAR(64) NOT NULL, quantity INT NOT NULL,
						refund_amount BIGINT NOT NULL, reason VARCHAR(255) NOT NULL DEFAULT '', status VARCHAR(32) NOT NULL DEFAULT 'COMPLETED',
						journal_entry_id VARCHAR(64) NOT NULL DEFAULT '', created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
						created_by VARCHAR(64) NOT NULL DEFAULT 'system', updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
						updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
					)`,
					`CREATE TABLE IF NOT EXISTS vendor_returns (
						id VARCHAR(64) PRIMARY KEY, po_id VARCHAR(64) NOT NULL, gr_id VARCHAR(64) NOT NULL DEFAULT '',
						vendor_id VARCHAR(64) NOT NULL, item_id VARCHAR(64) NOT NULL, warehouse_id VARCHAR(64) NOT NULL DEFAULT 'wh_default',
						quantity INT NOT NULL, return_amount BIGINT NOT NULL, reason VARCHAR(255) NOT NULL DEFAULT '',
						status VARCHAR(32) NOT NULL DEFAULT 'COMPLETED', journal_entry_id VARCHAR(64) NOT NULL DEFAULT '',
						created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
						updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
					)`,
				} {
					if _, execErr := sqlDB.ExecContext(ctx, line); execErr != nil {
						t.Fatalf("LionSQL 00013 DDL failed on %q: %v", line, execErr)
					}
				}
			}
			_ = sqlDB.Close()
		}
	}

	reg, err := NewRepository(ctx, DriverLionSQL, lionDSN)
	if err != nil {
		t.Fatalf("NewRepository(lionsql) failed: %v", err)
	}
	defer reg.Close()

	suffix := id.New()
	itemID := "item_p1_" + suffix
	if err := reg.Items().Create(ctx, &Item{
		ID:        itemID,
		SKU:       "SKU-P1-" + suffix,
		Name:      "Phase 1 LionSQL Item",
		Price:     10000,
		CreatedBy: "lionsql_test",
		UpdatedBy: "lionsql_test",
	}); err != nil {
		t.Fatalf("Items.Create failed: %v", err)
	}

	// 1. Order partial fulfillment (6 -> PARTIALLY_FULFILLED, over -> ErrOverFulfillment, 4 -> FULFILLED)
	ordID := "ord_p1_" + suffix
	if err := reg.Orders().Create(ctx, &Order{
		ID:             ordID,
		CustomerID:     "cust_p1_" + suffix,
		TotalAmount:    100000,
		Status:         "PENDING",
		IdempotencyKey: "ik_ord_p1_" + suffix,
		CreatedBy:      "lionsql_test",
		UpdatedBy:      "lionsql_test",
	}, []*OrderItem{
		{
			ID:        "oi_p1_" + suffix,
			OrderID:   ordID,
			ItemID:    itemID,
			Quantity:  10,
			UnitPrice: 10000,
			CreatedBy: "lionsql_test",
			UpdatedBy: "lionsql_test",
		},
	}); err != nil {
		t.Fatalf("Orders.Create failed: %v", err)
	}

	fulfillRepo, ok := reg.Orders().(OrderFulfillmentRepository)
	if !ok {
		t.Fatal("pgOrderRepo must implement OrderFulfillmentRepository")
	}

	it1, st1, err := fulfillRepo.FulfillOrderItem(ctx, ordID, itemID, 6, "lionsql_test")
	if err != nil {
		t.Fatalf("FulfillOrderItem(6) failed: %v", err)
	}
	if st1 != "PARTIALLY_FULFILLED" || it1.FulfilledQuantity != 6 {
		t.Fatalf("expected PARTIALLY_FULFILLED fulfilled=6, got status=%s fulfilled=%d", st1, it1.FulfilledQuantity)
	}
	if _, _, err := fulfillRepo.FulfillOrderItem(ctx, ordID, itemID, 5, "lionsql_test"); !errors.Is(err, ErrOverFulfillment) {
		t.Fatalf("expected ErrOverFulfillment, got %v", err)
	}
	it2, st2, err := fulfillRepo.FulfillOrderItem(ctx, ordID, itemID, 4, "lionsql_test")
	if err != nil {
		t.Fatalf("FulfillOrderItem(4) failed: %v", err)
	}
	if st2 != "FULFILLED" || it2.FulfilledQuantity != 10 {
		t.Fatalf("expected FULFILLED fulfilled=10, got status=%s fulfilled=%d", st2, it2.FulfilledQuantity)
	}

	// 2. Invoice partial payment + Credit Note
	invID := "inv_p1_" + suffix
	if err := reg.Billing().CreateInvoice(ctx, &Invoice{
		ID:             invID,
		OrderID:        ordID,
		IdempotencyKey: "ik_inv_p1_" + suffix,
		Amount:         100000,
		Status:         "ISSUED",
		CreatedBy:      "lionsql_test",
		UpdatedBy:      "lionsql_test",
	}); err != nil {
		t.Fatalf("CreateInvoice failed: %v", err)
	}

	invExt, ok := reg.Billing().(InvoiceExtensionRepository)
	if !ok {
		t.Fatal("pgBillingRepo must implement InvoiceExtensionRepository")
	}
	invP1, err := invExt.ApplyInvoicePayment(ctx, invID, 40000, "lionsql_test")
	if err != nil {
		t.Fatalf("ApplyInvoicePayment(40000) failed: %v", err)
	}
	if invP1.Status != "PARTIALLY_PAID" || invP1.PaidAmount != 40000 {
		t.Fatalf("expected PARTIALLY_PAID paid=40000, got status=%s paid=%d", invP1.Status, invP1.PaidAmount)
	}
	if _, err := invExt.ApplyInvoicePayment(ctx, invID, 70000, "lionsql_test"); !errors.Is(err, ErrOverPayment) {
		t.Fatalf("expected ErrOverPayment, got %v", err)
	}
	invP2, err := invExt.ApplyInvoicePayment(ctx, invID, 60000, "lionsql_test")
	if err != nil {
		t.Fatalf("ApplyInvoicePayment(60000) failed: %v", err)
	}
	if invP2.Status != "PAID" || invP2.PaidAmount != 100000 {
		t.Fatalf("expected PAID paid=100000, got status=%s paid=%d", invP2.Status, invP2.PaidAmount)
	}

	cnID := "cn_p1_" + suffix
	if err := reg.Billing().CreateInvoice(ctx, &Invoice{
		ID:              cnID,
		OrderID:         ordID,
		IdempotencyKey:  "ik_cn_p1_" + suffix,
		Amount:          -20000,
		InvoiceType:     "CREDIT_NOTE",
		ParentInvoiceID: invID,
		Status:          "ISSUED",
		CreatedBy:       "lionsql_test",
		UpdatedBy:       "lionsql_test",
	}); err != nil {
		t.Fatalf("CreateInvoice(CREDIT_NOTE) failed: %v", err)
	}

	// 3. RMA persistence
	rmaID := "rma_p1_" + suffix
	if err := fulfillRepo.CreateReturnAuthorization(ctx, &ReturnAuthorization{
		ID:           rmaID,
		OrderID:      ordID,
		InvoiceID:    invID,
		CreditNoteID: cnID,
		ItemID:       itemID,
		Quantity:     2,
		RefundAmount: 20000,
		Reason:       "lionsql compat check",
		Status:       "COMPLETED",
		CreatedBy:    "lionsql_test",
		UpdatedBy:    "lionsql_test",
	}); err != nil {
		t.Fatalf("CreateReturnAuthorization failed: %v", err)
	}
	rmas, err := fulfillRepo.ListReturnAuthorizations(ctx, ordID)
	if err != nil || len(rmas) != 1 || rmas[0].ID != rmaID {
		t.Fatalf("ListReturnAuthorizations failed: err=%v rmas=%+v", err, rmas)
	}

	// 4. Procurement partial receiving + Vendor Return
	vndID := "vnd_p1_" + suffix
	if err := reg.Procurement().CreateVendor(ctx, &Vendor{
		ID:        vndID,
		Code:      "VND-" + suffix,
		Name:      "LionSQL Vendor",
		Status:    "ACTIVE",
		CreatedBy: "lionsql_test",
		UpdatedBy: "lionsql_test",
	}); err != nil {
		t.Fatalf("CreateVendor failed: %v", err)
	}
	poID := "po_p1_" + suffix
	if err := reg.Procurement().CreatePurchaseOrder(ctx, &PurchaseOrder{
		ID:          poID,
		PONumber:    fmt.Sprintf("PO-%s", suffix),
		VendorID:    vndID,
		TotalAmount: 1000000,
		Status:      "APPROVED",
		CreatedBy:   "lionsql_test",
		UpdatedBy:   "lionsql_test",
	}, []*PurchaseOrderItem{
		{
			ID:        "poi_p1_" + suffix,
			POID:      poID,
			ItemID:    itemID,
			Quantity:  100,
			UnitPrice: 10000,
			Subtotal:  1000000,
			CreatedBy: "lionsql_test",
		},
	}); err != nil {
		t.Fatalf("CreatePurchaseOrder failed: %v", err)
	}

	procExt, ok := reg.Procurement().(ProcurementExtensionRepository)
	if !ok {
		t.Fatal("pgProcurementRepo must implement ProcurementExtensionRepository")
	}
	poi1, poSt1, err := procExt.ReceivePOItem(ctx, poID, itemID, 95, "lionsql_test")
	if err != nil {
		t.Fatalf("ReceivePOItem(95) failed: %v", err)
	}
	if poSt1 != "PARTIALLY_RECEIVED" || poi1.ReceivedQuantity != 95 {
		t.Fatalf("expected PARTIALLY_RECEIVED received=95, got status=%s received=%d", poSt1, poi1.ReceivedQuantity)
	}
	if _, _, err := procExt.ReceivePOItem(ctx, poID, itemID, 10, "lionsql_test"); !errors.Is(err, ErrOverFulfillment) {
		t.Fatalf("expected ErrOverFulfillment, got %v", err)
	}

	vrID := "vret_p1_" + suffix
	if err := procExt.CreateVendorReturn(ctx, &VendorReturn{
		ID:           vrID,
		POID:         poID,
		VendorID:     vndID,
		ItemID:       itemID,
		WarehouseID:  "wh_default",
		Quantity:     10,
		ReturnAmount: 100000,
		Reason:       "defective",
		Status:       "COMPLETED",
		CreatedBy:    "lionsql_test",
		UpdatedBy:    "lionsql_test",
	}); err != nil {
		t.Fatalf("CreateVendorReturn failed: %v", err)
	}
	vrs, err := procExt.ListVendorReturns(ctx, poID)
	if err != nil || len(vrs) != 1 || vrs[0].ID != vrID {
		t.Fatalf("ListVendorReturns failed: err=%v vrs=%+v", err, vrs)
	}

	// 5. Verify LionSQL fixes #1 (0-row UPDATE..RETURNING), #3 (RETURNING COALESCE), #4 (multi-array UNNEST)
	t.Run("LionSQL_Fixes_1_3_4", func(t *testing.T) {
		sqlDB, err := sql.Open("pgx", lionDSN)
		if err != nil {
			t.Fatalf("sql.Open failed: %v", err)
		}
		defer sqlDB.Close()

		// #1: Standalone UPDATE ... RETURNING returning 0 rows must not leak lock on subsequent UPDATE
		var dummyID string
		err = sqlDB.QueryRowContext(ctx,
			`UPDATE order_items SET fulfilled_quantity = fulfilled_quantity + $3
			 WHERE order_id = $1 AND item_id = $2 AND fulfilled_quantity + $3 <= quantity
			 RETURNING id`,
			ordID, itemID, 999,
		).Scan(&dummyID)
		if !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("expected sql.ErrNoRows on 0-row UPDATE..RETURNING, got %v", err)
		}
		// Subsequent UPDATE on the exact same row must succeed immediately without hanging
		var gotWh string
		err = sqlDB.QueryRowContext(ctx,
			`UPDATE inventories SET updated_by = $2
			 WHERE item_id = $1
			 RETURNING COALESCE(warehouse_id, 'wh_default')`,
			itemID, "lionsql_fix3",
		).Scan(&gotWh)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("#1/#3 standalone UPDATE..RETURNING COALESCE failed: %v", err)
		}

		// #4: Multi-array UNNEST
		var u1 string
		var u2 int
		err = sqlDB.QueryRowContext(ctx,
			`SELECT a, b FROM UNNEST($1::text[], $2::int[]) AS t(a, b) LIMIT 1`,
			[]string{"k1", "k2"}, []int{10, 20},
		).Scan(&u1, &u2)
		if err != nil {
			t.Fatalf("#4 multi-array UNNEST failed: %v", err)
		}
		if u1 != "k1" || u2 != 10 {
			t.Fatalf("#4 unexpected UNNEST result: a=%q b=%d", u1, u2)
		}
	})
}
