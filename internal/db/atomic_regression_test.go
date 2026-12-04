package db

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"grove/internal/id"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/microsoft/go-mssqldb"
)

// TestLiveAtomicOrderAndUnnestRegression verifies against live LionSQL PGWire (5433) and TDS (1433):
//  1. PGWire Single-CTE CreateOrderAtomic: success, insufficient-stock atomicity (0 orphan rows), duplicate idempotency.
//  2. PGWire CreateWithOutbox multi-item UNNEST CTE: persists order + N order_items + outbox in 1 roundtrip.
//  3. TDS sp_CreateOrderAtomic: re-bootstrapped SP with BEGIN TRANSACTION / UPDATE-last executes and rolls back cleanly.
func TestLiveAtomicOrderAndUnnestRegression(t *testing.T) {
	if os.Getenv("GROVE_LIVE_REGRESSION") != "1" {
		t.Skip("set GROVE_LIVE_REGRESSION=1 to run live LionSQL PGWire/TDS regression tests")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pgDSN := os.Getenv("LIONSQL_DSN")
	if pgDSN == "" {
		pgDSN = "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	}
	tdsDSN := os.Getenv("LIONSQL_TDS_DSN")
	if tdsDSN == "" {
		tdsDSN = "sqlserver://sa:1234567890@localhost:1433?database=grove_db&encrypt=disable"
	}

	pool, err := pgxpool.New(ctx, pgDSN)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	sqlDB, err := sql.Open("sqlserver", tdsDSN)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqlDB.Close()

	// Re-apply latest LionSQL SPs from 001_core_procedures.sql before testing.
	if err := BootstrapTDSProceduresWithDB(ctx, sqlDB); err != nil {
		t.Fatalf("BootstrapTDSProceduresWithDB: %v", err)
	}

	pgReg := NewPostgresRegistry(pool)
	tdsReg := &tdsRegistry{db: sqlDB}
	pgAtomic := pgReg.(AtomicOrderExecutor)
	var tdsAtomic AtomicOrderExecutor = tdsReg

	// Ensure a deterministic test item exists with sufficient stock.
	testItemID := "item_reg_" + id.New()
	_, err = pool.Exec(ctx, `
		INSERT INTO items (id, sku, name, price, created_by, updated_by)
		VALUES ($1, $1, 'Regression Item', 1000, 'reg', 'reg')
		ON CONFLICT (id) DO NOTHING
	`, testItemID)
	if err != nil {
		t.Fatalf("seed item: %v", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO inventories (item_id, warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_by, updated_by)
		VALUES ($1, 'wh_default', 100, 0, 5, 'reg', 'reg')
	`, testItemID)
	if err != nil {
		t.Fatalf("seed inventory: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM inventories WHERE item_id = $1`, testItemID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM items WHERE id = $1`, testItemID)
	}()

	t.Run("PGWire_SingleCTE_Success_And_Atomicity", func(t *testing.T) {
		oid := id.NewWithPrefix("ord_")
		invID := id.NewWithPrefix("inv_")
		jeID := id.NewWithPrefix("je_")
		dlID := id.NewWithPrefix("jl_")
		clID := id.NewWithPrefix("jl_")
		itxID := id.NewWithPrefix("itx_")
		oiID := id.NewWithPrefix("oi_")
		evtID := id.NewWithPrefix("evt_")

		inv, err := pgAtomic.CreateOrderAtomic(ctx, AtomicOrderRequest{
			ItemID:         testItemID,
			Quantity:       2,
			WarehouseID:    "wh_default",
			InvTxID:        itxID,
			OrderID:        oid,
			OrderItemID:    oiID,
			CustomerID:     "cust_reg",
			UnitPrice:      1000,
			TotalAmount:    2000,
			IdempotencyKey: oid,
			OutboxEventID:  evtID,
			InvoiceID:      invID,
			JournalID:      jeID,
			DebitLineID:    dlID,
			CreditLineID:   clID,
			Operator:       "reg",
		})
		if err != nil {
			t.Fatalf("PGWire CreateOrderAtomic failed: %v", err)
		}
		if inv.ReservedQuantity != 2 || inv.AvailableQuantity != 98 {
			t.Fatalf("unexpected inventory state: %+v", inv)
		}

		// Duplicate idempotency key must map to ErrDuplicateKey.
		_, dupErr := pgAtomic.CreateOrderAtomic(ctx, AtomicOrderRequest{
			ItemID:         testItemID,
			Quantity:       1,
			WarehouseID:    "wh_default",
			InvTxID:        id.NewWithPrefix("itx_"),
			OrderID:        id.NewWithPrefix("ord_"),
			OrderItemID:    id.NewWithPrefix("oi_"),
			CustomerID:     "cust_reg",
			UnitPrice:      1000,
			TotalAmount:    1000,
			IdempotencyKey: oid, // duplicate!
			OutboxEventID:  id.NewWithPrefix("evt_"),
			InvoiceID:      id.NewWithPrefix("inv_"),
			JournalID:      id.NewWithPrefix("je_"),
			DebitLineID:    id.NewWithPrefix("jl_"),
			CreditLineID:   id.NewWithPrefix("jl_"),
			Operator:       "reg",
		})
		if !errors.Is(dupErr, ErrDuplicateKey) {
			t.Fatalf("expected ErrDuplicateKey on duplicate idempotency key, got %v", dupErr)
		}

		// Insufficient stock must return ErrInsufficientStock and insert ZERO orphan rows.
		failOID := id.NewWithPrefix("ord_")
		_, insErr := pgAtomic.CreateOrderAtomic(ctx, AtomicOrderRequest{
			ItemID:         testItemID,
			Quantity:       99999,
			WarehouseID:    "wh_default",
			InvTxID:        id.NewWithPrefix("itx_"),
			OrderID:        failOID,
			OrderItemID:    id.NewWithPrefix("oi_"),
			CustomerID:     "cust_reg",
			UnitPrice:      1000,
			TotalAmount:    99999000,
			IdempotencyKey: failOID,
			OutboxEventID:  id.NewWithPrefix("evt_"),
			InvoiceID:      id.NewWithPrefix("inv_"),
			JournalID:      id.NewWithPrefix("je_"),
			DebitLineID:    id.NewWithPrefix("jl_"),
			CreditLineID:   id.NewWithPrefix("jl_"),
			Operator:       "reg",
		})
		if !errors.Is(insErr, ErrInsufficientStock) {
			t.Fatalf("expected ErrInsufficientStock, got %v", insErr)
		}
		var orphanCnt int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM orders WHERE id = $1`, failOID).Scan(&orphanCnt); err != nil {
			t.Fatalf("count orphan orders: %v", err)
		}
		if orphanCnt != 0 {
			t.Fatalf("expected 0 orphan orders on insufficient stock, got %d", orphanCnt)
		}
	})

	t.Run("PGWire_MultiItem_UNNEST_CreateWithOutbox", func(t *testing.T) {
		oid := id.NewWithPrefix("ord_")
		order := &Order{
			ID:             oid,
			CustomerID:     "cust_reg",
			TotalAmount:    6000,
			Status:         "CONFIRMED",
			IdempotencyKey: oid,
			CreatedBy:      "reg",
			UpdatedBy:      "reg",
		}
		items := []*OrderItem{
			{ID: id.NewWithPrefix("oi_"), ItemID: testItemID, Quantity: 1, UnitPrice: 1000, CreatedBy: "reg", UpdatedBy: "reg"},
			{ID: id.NewWithPrefix("oi_"), ItemID: testItemID, Quantity: 2, UnitPrice: 1500, CreatedBy: "reg", UpdatedBy: "reg"},
			{ID: id.NewWithPrefix("oi_"), ItemID: testItemID, Quantity: 1, UnitPrice: 2000, CreatedBy: "reg", UpdatedBy: "reg"},
		}
		outbox := &OutboxEvent{
			ID:            id.NewWithPrefix("evt_"),
			AggregateType: "order",
			AggregateID:   oid,
			EventType:     "order.created",
			Payload:       []byte(`{"order_id":"` + oid + `"}`),
			Status:        "PENDING",
			CreatedBy:     "reg",
			UpdatedBy:     "reg",
		}
		if err := pgReg.Orders().CreateWithOutbox(ctx, order, items, outbox); err != nil {
			t.Fatalf("PGWire multi-item CreateWithOutbox failed: %v", err)
		}

		var itemCnt int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM order_items WHERE order_id = $1`, oid).Scan(&itemCnt); err != nil {
			t.Fatalf("count order_items: %v", err)
		}
		if itemCnt != 3 {
			t.Fatalf("expected 3 order_items persisted via UNNEST CTE, got %d", itemCnt)
		}
	})

	t.Run("TDS_sp_CreateOrderAtomic_Rollback_On_InsufficientStock", func(t *testing.T) {
		oid := id.NewWithPrefix("ord_")
		inv, err := tdsAtomic.CreateOrderAtomic(ctx, AtomicOrderRequest{
			ItemID:         testItemID,
			Quantity:       3,
			WarehouseID:    "wh_default",
			InvTxID:        id.NewWithPrefix("itx_"),
			OrderID:        oid,
			OrderItemID:    id.NewWithPrefix("oi_"),
			CustomerID:     "cust_reg",
			UnitPrice:      1000,
			TotalAmount:    3000,
			IdempotencyKey: oid,
			OutboxEventID:  id.NewWithPrefix("evt_"),
			InvoiceID:      id.NewWithPrefix("inv_"),
			JournalID:      id.NewWithPrefix("je_"),
			DebitLineID:    id.NewWithPrefix("jl_"),
			CreditLineID:   id.NewWithPrefix("jl_"),
			Operator:       "reg",
		})
		if err != nil {
			t.Fatalf("TDS CreateOrderAtomic failed: %v", err)
		}
		if inv.ReservedQuantity != 5 {
			t.Fatalf("expected reserved_quantity 5 (2+3), got %d", inv.ReservedQuantity)
		}

		// Insufficient stock must roll back preceding INSERTs inside BEGIN TRANSACTION.
		failOID := id.NewWithPrefix("ord_")
		_, insErr := tdsAtomic.CreateOrderAtomic(ctx, AtomicOrderRequest{
			ItemID:         testItemID,
			Quantity:       99999,
			WarehouseID:    "wh_default",
			InvTxID:        id.NewWithPrefix("itx_"),
			OrderID:        failOID,
			OrderItemID:    id.NewWithPrefix("oi_"),
			CustomerID:     "cust_reg",
			UnitPrice:      1000,
			TotalAmount:    99999000,
			IdempotencyKey: failOID,
			OutboxEventID:  id.NewWithPrefix("evt_"),
			InvoiceID:      id.NewWithPrefix("inv_"),
			JournalID:      id.NewWithPrefix("je_"),
			DebitLineID:    id.NewWithPrefix("jl_"),
			CreditLineID:   id.NewWithPrefix("jl_"),
			Operator:       "reg",
		})
		if !errors.Is(insErr, ErrInsufficientStock) {
			t.Fatalf("expected ErrInsufficientStock, got %v", insErr)
		}
		var orphanCnt int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM orders WHERE id = $1`, failOID).Scan(&orphanCnt); err != nil {
			t.Fatalf("count orphan orders: %v", err)
		}
		if orphanCnt != 0 {
			t.Fatalf("expected 0 orphan orders on TDS SP rollback, got %d", orphanCnt)
		}
	})
}
