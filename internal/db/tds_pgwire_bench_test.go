package db

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"grove/internal/id"
)

func TestLivePGWireVsTDS(t *testing.T) {
	if os.Getenv("GROVE_LIVE_BENCH") != "1" {
		t.Skip("set GROVE_LIVE_BENCH=1 to run live LionSQL PGWire vs TDS benchmark")
	}

	pgDSN := os.Getenv("LIONSQL_DSN")
	if pgDSN == "" {
		pgDSN = "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	}
	tdsDSN := os.Getenv("LIONSQL_TDS_DSN")
	if tdsDSN == "" {
		tdsDSN = "sqlserver://sa:1234567890@localhost:1433?database=grove_db&encrypt=disable"
	}

	ctx := context.Background()

	// Ensure 00005-00008 schema tables exist (skipping 00004 PG trigger syntax if unsupported)
	pool, err := pgxpool.New(ctx, pgDSN)
	if err != nil {
		t.Fatalf("pgxpool connect: %v", err)
	}
	for _, f := range []string{
		"00005_decouple_cross_domain_fks.sql",
		"00006_customers_and_credit.sql",
		"00007_warehouses_and_safety_stock.sql",
		"00008_finance_and_coa.sql",
		"00009_hrm_master.sql",
		"00010_procurement_master.sql",
		"00011_payroll_master.sql",
	} {
		raw, err := os.ReadFile(filepath.Join("migrations/postgres", f))
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		sqlStr := string(raw)
		if idx := strings.Index(sqlStr, "-- +goose Down"); idx != -1 {
			sqlStr = sqlStr[:idx]
		}
		sqlStr = strings.ReplaceAll(sqlStr, "-- +goose Up", "")
		sqlStr = strings.ReplaceAll(sqlStr, "-- +goose StatementBegin", "")
		sqlStr = strings.ReplaceAll(sqlStr, "-- +goose StatementEnd", "")
		for _, stmt := range strings.Split(sqlStr, ";") {
			stmt = strings.TrimSpace(stmt)
			if stmt == "" {
				continue
			}
			_, _ = pool.Exec(ctx, stmt)
		}
	}
	pool.Close()

	if err := RunTDSProcedures(ctx, tdsDSN); err != nil {
		t.Fatalf("RunTDSProcedures: %v", err)
	}

	pgReg, err := NewRepository(ctx, DriverLionSQL, pgDSN)
	if err != nil {
		t.Fatalf("NewRepository PGWire: %v", err)
	}
	defer pgReg.Close()

	tdsReg, err := NewRepository(ctx, DriverLionSQLTDS, tdsDSN)
	if err != nil {
		t.Fatalf("NewRepository TDS: %v", err)
	}
	defer tdsReg.Close()

	// Seed warehouse, customer, and 100 SKUs
	_ = pgReg.Warehouses().Create(ctx, &Warehouse{
		ID: "wh_default", Code: "WH-MAIN", Name: "Main Warehouse", Location: "Seoul", Status: "ACTIVE",
		CreatedBy: "bench", UpdatedBy: "bench",
	})
	_ = pgReg.Customers().Create(ctx, &Customer{
		ID: "cust_bench", Name: "Bench Corp", TaxID: "123-45-67890", Tier: "ENTERPRISE", Status: "ACTIVE",
		CreditLimit: 1000000000000, OutstandingBalance: 0, PaymentTerms: "NET30",
		ContactEmail: "bench@grove.io", ContactPhone: "02-1234-5678", CreatedBy: "bench", UpdatedBy: "bench",
	})
	if cur, err := pgReg.Customers().Get(ctx, "cust_bench"); err == nil && cur.OutstandingBalance != 0 {
		_, _ = pgReg.Customers().AdjustBalance(ctx, "cust_bench", -cur.OutstandingBalance, "bench")
	}
	if _, err := pgReg.Customers().AdjustBalance(ctx, "cust_bench", 100, "bench"); err != nil {
		t.Logf("[diag] PG AdjustBalance err: %v", err)
	}
	if _, err := tdsReg.Customers().AdjustBalance(ctx, "cust_bench", 100, "bench"); err != nil {
		t.Logf("[diag] TDS AdjustBalance err: %v", err)
	}
	for i := 0; i < 100; i++ {
		itemID := fmt.Sprintf("bench_item_%03d", i)
		_ = pgReg.Items().Create(ctx, &Item{
			ID: itemID, SKU: fmt.Sprintf("BENCH-SKU-%03d", i), Name: fmt.Sprintf("Bench Item %03d", i), Price: 10000,
			CreatedBy: "bench", UpdatedBy: "bench",
		})
		_ = pgReg.Inventories().Create(ctx, &Inventory{
			ItemID: itemID, WarehouseID: "wh_default", Quantity: 10000000, ReservedQuantity: 0, SafetyStockThreshold: 10,
			CreatedBy: "bench", UpdatedBy: "bench",
		})
	}

	type benchStats struct {
		name    string
		ops     int64
		errs    int64
		tps     float64
		p50     time.Duration
		p95     time.Duration
		p99     time.Duration
		elapsed time.Duration
	}

	runBench := func(name string, workers int, dur time.Duration, fn func(wid, iter int) error) benchStats {
		var okCount, errCount atomic.Int64
		latCh := make(chan time.Duration, 200000)
		stop := make(chan struct{})
		time.AfterFunc(dur, func() { close(stop) })

		start := time.Now()
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(wid int) {
				defer wg.Done()
				iter := 0
				for {
					select {
					case <-stop:
						return
					default:
					}
					t0 := time.Now()
					err := fn(wid, iter)
					lat := time.Since(t0)
					iter++
					if err != nil {
						errCount.Add(1)
					} else {
						okCount.Add(1)
						select {
						case latCh <- lat:
						default:
						}
					}
				}
			}(w)
		}
		wg.Wait()
		elapsed := time.Since(start)
		close(latCh)

		var lats []time.Duration
		for l := range latCh {
			lats = append(lats, l)
		}
		sort.Slice(lats, func(i, j int) bool { return lats[i] < lats[j] })
		pct := func(p float64) time.Duration {
			if len(lats) == 0 {
				return 0
			}
			return lats[int(float64(len(lats)-1)*p)]
		}
		ops := okCount.Load()
		s := benchStats{
			name: name, ops: ops, errs: errCount.Load(),
			tps: float64(ops) / elapsed.Seconds(),
			p50: pct(0.50), p95: pct(0.95), p99: pct(0.99), elapsed: elapsed,
		}
		t.Logf("%-40s | %7d ops | %3d err | %8.1f TPS | P50: %7v | P95: %7v | P99: %7v",
			s.name, s.ops, s.errs, s.tps, s.p50.Round(10*time.Microsecond), s.p95.Round(10*time.Microsecond), s.p99.Round(10*time.Microsecond))
		return s
	}

	const workers = 50
	const dur = 5 * time.Second

	pgInvRet := pgReg.Inventories().(InventoryReturningRepository)
	tdsInvRet := tdsReg.Inventories().(InventoryReturningRepository)

	runBench("PGWire (5433) ReserveWithTxReturning", workers, dur, func(wid, iter int) error {
		itemID := fmt.Sprintf("bench_item_%03d", (wid+iter)%100)
		_, err := pgInvRet.ReserveWithTxReturning(ctx, itemID, "wh_default", 1, id.NewWithPrefix("tx_"), "bench")
		return err
	})
	runBench("TDS (1433)    sp_ReserveInventory", workers, dur, func(wid, iter int) error {
		itemID := fmt.Sprintf("bench_item_%03d", (wid+iter)%100)
		_, err := tdsInvRet.ReserveWithTxReturning(ctx, itemID, "wh_default", 1, id.NewWithPrefix("tx_"), "bench")
		return err
	})

	runBench("PGWire (5433) CreateWithOutbox", workers, dur, func(wid, iter int) error {
		oid := id.NewWithPrefix("ord_")
		itemID := fmt.Sprintf("bench_item_%03d", (wid+iter)%100)
		order := &Order{ID: oid, CustomerID: "cust_bench", TotalAmount: 10000, Status: "CONFIRMED", IdempotencyKey: oid, CreatedBy: "bench", UpdatedBy: "bench"}
		items := []*OrderItem{{ID: id.NewWithPrefix("oi_"), OrderID: oid, ItemID: itemID, Quantity: 1, UnitPrice: 10000, CreatedBy: "bench", UpdatedBy: "bench"}}
		outbox := &OutboxEvent{ID: id.NewWithPrefix("evt_"), AggregateType: "order", AggregateID: oid, EventType: "order.created", Payload: []byte(`{"order_id":"` + oid + `"}`), Status: "PENDING", CreatedBy: "bench", UpdatedBy: "bench"}
		return pgReg.Orders().CreateWithOutbox(ctx, order, items, outbox)
	})
	runBench("TDS (1433)    sp_CreateOrderWithOutbox", workers, dur, func(wid, iter int) error {
		oid := id.NewWithPrefix("ord_")
		itemID := fmt.Sprintf("bench_item_%03d", (wid+iter)%100)
		order := &Order{ID: oid, CustomerID: "cust_bench", TotalAmount: 10000, Status: "CONFIRMED", IdempotencyKey: oid, CreatedBy: "bench", UpdatedBy: "bench"}
		items := []*OrderItem{{ID: id.NewWithPrefix("oi_"), OrderID: oid, ItemID: itemID, Quantity: 1, UnitPrice: 10000, CreatedBy: "bench", UpdatedBy: "bench"}}
		outbox := &OutboxEvent{ID: id.NewWithPrefix("evt_"), AggregateType: "order", AggregateID: oid, EventType: "order.created", Payload: []byte(`{"order_id":"` + oid + `"}`), Status: "PENDING", CreatedBy: "bench", UpdatedBy: "bench"}
		return tdsReg.Orders().CreateWithOutbox(ctx, order, items, outbox)
	})

	runBench("PGWire (5433) AdjustBalance", workers, dur, func(wid, iter int) error {
		_, err := pgReg.Customers().AdjustBalance(ctx, "cust_bench", 100, "bench")
		return err
	})
	runBench("TDS (1433)    sp_AdjustCustomerBalance", workers, dur, func(wid, iter int) error {
		_, err := tdsReg.Customers().AdjustBalance(ctx, "cust_bench", 100, "bench")
		return err
	})
}

func TestDiagLionSQL(t *testing.T) {
	if os.Getenv("GROVE_LIVE_DIAG") != "1" {
		t.Skip("set GROVE_LIVE_DIAG=1")
	}
	pgDSN := "postgres://postgres:1234567890@localhost:5433/grove_e2e?sslmode=disable"
	tdsDSN := "sqlserver://sa:1234567890@localhost:1433?database=grove_e2e&encrypt=disable"
	ctx := context.Background()

	adminPool, err := pgxpool.New(ctx, "postgres://postgres:1234567890@localhost:5433/postgres?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = adminPool.Exec(ctx, "CREATE DATABASE grove_e2e")
	adminPool.Close()

	pool, err := pgxpool.New(ctx, pgDSN)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{
		"00001_init_schema.sql",
		"00002_ledger_and_transactions.sql",
		"00003_outbox_partial_index.sql",
		"00005_decouple_cross_domain_fks.sql",
		"00006_customers_and_credit.sql",
		"00007_warehouses_and_safety_stock.sql",
		"00008_finance_and_coa.sql",
		"00009_hrm_master.sql",
		"00010_procurement_master.sql",
		"00011_payroll_master.sql",
	} {
		raw, err := os.ReadFile(filepath.Join("migrations/postgres", f))
		if err != nil {
			t.Fatal(err)
		}
		sqlStr := string(raw)
		if idx := strings.Index(sqlStr, "-- +goose Down"); idx != -1 {
			sqlStr = sqlStr[:idx]
		}
		sqlStr = strings.ReplaceAll(sqlStr, "-- +goose Up", "")
		sqlStr = strings.ReplaceAll(sqlStr, "-- +goose StatementBegin", "")
		sqlStr = strings.ReplaceAll(sqlStr, "-- +goose StatementEnd", "")
		for _, stmt := range strings.Split(sqlStr, ";") {
			stmt = strings.TrimSpace(stmt)
			if stmt == "" {
				continue
			}
			if _, err := pool.Exec(ctx, stmt); err != nil {
				msg := err.Error()
				if !strings.Contains(msg, "already exists") && !strings.Contains(msg, "duplicate") {
					t.Logf("[schema %s] %v", f, err)
				}
			}
		}
	}
	pool.Close()

	if err := RunTDSProcedures(ctx, tdsDSN); err != nil {
		t.Fatalf("RunTDSProcedures: %v", err)
	}

	pgReg, err := NewRepository(ctx, DriverLionSQL, pgDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer pgReg.Close()
	tdsReg, err := NewRepository(ctx, DriverLionSQLTDS, tdsDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer tdsReg.Close()

	err = pgReg.Customers().Create(ctx, &Customer{
		ID: "cust_bench", Name: "Bench Corp", TaxID: "123-45-67890", Tier: "ENTERPRISE", Status: "ACTIVE",
		CreditLimit: 1000000000000, OutstandingBalance: 0, PaymentTerms: "NET30",
		ContactEmail: "bench@grove.io", ContactPhone: "02-1234-5678", CreatedBy: "bench", UpdatedBy: "bench",
	})
	t.Logf("Create cust_bench: %v", err)

	if _, err := pgReg.Customers().AdjustBalance(ctx, "cust_bench", 100, "bench"); err != nil {
		t.Logf("PG AdjustBalance err: %v", err)
	} else {
		t.Log("PG AdjustBalance OK")
	}
	if _, err := tdsReg.Customers().AdjustBalance(ctx, "cust_bench", 100, "bench"); err != nil {
		t.Logf("TDS AdjustBalance err: %v", err)
	} else {
		t.Log("TDS AdjustBalance OK")
	}
}

func TestLiveE2E_PGWireVsTDS(t *testing.T) {
	if os.Getenv("GROVE_LIVE_E2E") != "1" {
		t.Skip("set GROVE_LIVE_E2E=1 to run full E2E ERP comparison benchmark")
	}

	pgDSN := "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	tdsDSN := "sqlserver://sa:1234567890@localhost:1433?database=grove_db&encrypt=disable"
	ctx := context.Background()

	if err := RunTDSProcedures(ctx, tdsDSN); err != nil {
		t.Fatalf("RunTDSProcedures: %v", err)
	}

	pgReg, err := NewRepository(ctx, DriverLionSQL, pgDSN)
	if err != nil {
		t.Fatalf("PGWire connect: %v", err)
	}
	defer pgReg.Close()

	tdsReg, err := NewRepository(ctx, DriverLionSQLTDS, tdsDSN)
	if err != nil {
		t.Fatalf("TDS connect: %v", err)
	}
	defer tdsReg.Close()

	// Seed 100 benchmark SKUs (idempotent)
	for i := 0; i < 100; i++ {
		itemID := fmt.Sprintf("bench_item_%03d", i)
		_ = pgReg.Items().Create(ctx, &Item{
			ID: itemID, SKU: fmt.Sprintf("BENCH-SKU-%03d", i), Name: fmt.Sprintf("Bench Item %03d", i), Price: 10000,
			CreatedBy: "bench", UpdatedBy: "bench",
		})
		_ = pgReg.Inventories().Create(ctx, &Inventory{
			ItemID: itemID, WarehouseID: "wh_default", Quantity: 10000000, ReservedQuantity: 0, SafetyStockThreshold: 10,
			CreatedBy: "bench", UpdatedBy: "bench",
		})
	}

	runE2E := func(label string, reg RepositoryRegistry, workers int, dur time.Duration) {
		uow := reg.(UnitOfWorkProvider).UnitOfWork()
		var okCount, errCount atomic.Int64
		var sampleErr atomic.Value
		latCh := make(chan time.Duration, 200000)

		stop := make(chan struct{})
		time.AfterFunc(dur, func() { close(stop) })

		start := time.Now()
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(wid int) {
				defer wg.Done()
				iter := 0
				for {
					select {
					case <-stop:
						return
					default:
					}
					t0 := time.Now()
					err := uow.Execute(ctx, func(tx Tx) error {
						itemID := fmt.Sprintf("bench_item_%03d", (wid+iter)%100)
						oid := id.NewWithPrefix("ord_")
						invID := id.NewWithPrefix("inv_")
						jeID := id.NewWithPrefix("je_")

						// Step 1: Reserve Stock (via UnitOfWork Tx)
						if err := tx.Inventories().Reserve(ctx, itemID, 1, "bench"); err != nil {
							return err
						}

						// Step 2: Create Order + OrderItems + OutboxEvent
						order := &Order{
							ID: oid, CustomerID: "cust_bench", TotalAmount: 10000, Status: "CONFIRMED",
							IdempotencyKey: oid, CreatedBy: "bench", UpdatedBy: "bench",
						}
						items := []*OrderItem{{
							ID: id.NewWithPrefix("oi_"), OrderID: oid, ItemID: itemID,
							Quantity: 1, UnitPrice: 10000, CreatedBy: "bench", UpdatedBy: "bench",
						}}
						outbox := &OutboxEvent{
							ID: id.NewWithPrefix("evt_"), AggregateType: "order", AggregateID: oid,
							EventType: "order.created", Payload: []byte(`{"order_id":"` + oid + `"}`),
							Status: "PENDING", CreatedBy: "bench", UpdatedBy: "bench",
						}
						if err := tx.Orders().CreateWithOutbox(ctx, order, items, outbox); err != nil {
							return err
						}

						// Step 3: Create Billing Invoice
						if err := tx.Billing().CreateInvoice(ctx, &Invoice{
							ID: invID, OrderID: oid, IdempotencyKey: "inv_" + oid,
							Amount: 10000, Status: "ISSUED", CreatedBy: "bench", UpdatedBy: "bench",
						}); err != nil {
							return err
						}

						// Step 4: Create Balanced Double-Entry Journal (Dr. 1100 AR / Cr. 4001 Sales)
						je := &JournalEntry{
							ID: jeID, InvoiceID: invID, Description: "E2E Sales Order " + oid,
							TotalAmount: 10000, CreatedBy: "bench", UpdatedBy: "bench",
						}
						lines := []*JournalLine{
							{
								ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID,
								AccountCode: "1100", AccountName: "Accounts Receivable",
								DebitAmount: 10000, CreditAmount: 0, CreatedBy: "bench", UpdatedBy: "bench",
							},
							{
								ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID,
								AccountCode: "4001", AccountName: "Product Sales",
								DebitAmount: 0, CreditAmount: 10000, CreatedBy: "bench", UpdatedBy: "bench",
							},
						}
						return tx.Billing().CreateJournal(ctx, je, lines)
					})
					lat := time.Since(t0)
					iter++
					if err != nil {
						errCount.Add(1)
						sampleErr.CompareAndSwap(nil, err.Error())
					} else {
						okCount.Add(1)
						select {
						case latCh <- lat:
						default:
						}
					}
				}
			}(w)
		}
		wg.Wait()
		elapsed := time.Since(start)
		close(latCh)

		var lats []time.Duration
		for l := range latCh {
			lats = append(lats, l)
		}
		sort.Slice(lats, func(i, j int) bool { return lats[i] < lats[j] })
		pct := func(p float64) time.Duration {
			if len(lats) == 0 {
				return 0
			}
			return lats[int(float64(len(lats)-1)*p)]
		}
		ops := okCount.Load()
		tps := float64(ops) / elapsed.Seconds()
		t.Logf("%-28s | %6d E2E tx | %4d err | %7.1f TPS | P50: %7v | P95: %7v | P99: %7v",
			label, ops, errCount.Load(), tps,
			pct(0.50).Round(10*time.Microsecond), pct(0.95).Round(10*time.Microsecond), pct(0.99).Round(10*time.Microsecond))
		if s := sampleErr.Load(); s != nil {
			t.Logf("  [sample error] %v", s)
		}
	}

	const workers = 50
	const dur = 5 * time.Second
	runE2E("PGWire (5433) 4-Step UOW", pgReg, workers, dur)
	runE2E("TDS (1433) 4-Step UOW + Retry", tdsReg, workers, dur)

	// Single-CTE (PGWire) & Single-SP (TDS) Fast-Paths
	runAtomicE2EBench := func(label string, exec AtomicOrderExecutor) {
		var okCnt, errCnt atomic.Int64
		var sampleErr atomic.Value
		latCh := make(chan time.Duration, 200000)
		stopCh := make(chan struct{})
		time.AfterFunc(dur, func() { close(stopCh) })

		start := time.Now()
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(wid int) {
				defer wg.Done()
				iter := 0
				for {
					select {
					case <-stopCh:
						return
					default:
					}
					itemID := fmt.Sprintf("bench_item_%03d", (wid+iter)%100)
					oid := id.NewWithPrefix("ord_")
					invID := id.NewWithPrefix("inv_")
					jeID := id.NewWithPrefix("je_")

					t0 := time.Now()
					_, err := exec.CreateOrderAtomic(ctx, AtomicOrderRequest{
						ItemID:         itemID,
						Quantity:       1,
						WarehouseID:    "wh_default",
						InvTxID:        id.NewWithPrefix("itx_"),
						OrderID:        oid,
						OrderItemID:    id.NewWithPrefix("oi_"),
						CustomerID:     "cust_bench",
						UnitPrice:      10000,
						TotalAmount:    10000,
						IdempotencyKey: oid,
						OutboxEventID:  id.NewWithPrefix("evt_"),
						OutboxPayload:  []byte(`{"order_id":"` + oid + `"}`),
						InvoiceID:      invID,
						JournalID:      jeID,
						DebitLineID:    id.NewWithPrefix("jl_"),
						CreditLineID:   id.NewWithPrefix("jl_"),
						Operator:       "bench",
					})
					lat := time.Since(t0)
					iter++
					if err != nil {
						errCnt.Add(1)
						sampleErr.CompareAndSwap(nil, err.Error())
					} else {
						okCnt.Add(1)
						select {
						case latCh <- lat:
						default:
						}
					}
				}
			}(w)
		}
		wg.Wait()
		elapsed := time.Since(start)
		close(latCh)

		var lats []time.Duration
		for l := range latCh {
			lats = append(lats, l)
		}
		sort.Slice(lats, func(i, j int) bool { return lats[i] < lats[j] })
		pct := func(p float64) time.Duration {
			if len(lats) == 0 {
				return 0
			}
			return lats[int(float64(len(lats)-1)*p)]
		}
		okN := okCnt.Load()
		t.Logf("%-28s | %6d E2E tx | %4d err | %7.1f TPS | P50: %7v | P95: %7v | P99: %7v",
			label, okN, errCnt.Load(), float64(okN)/elapsed.Seconds(),
			pct(0.50).Round(10*time.Microsecond), pct(0.95).Round(10*time.Microsecond), pct(0.99).Round(10*time.Microsecond))
		if s := sampleErr.Load(); s != nil {
			t.Logf("  [sample error] %v", s)
		}
	}

	runAtomicE2EBench("PGWire (5433) Single-CTE", pgReg.(AtomicOrderExecutor))
	runAtomicE2EBench("TDS (1433) Single-SP Atomic", tdsReg.(AtomicOrderExecutor))
}

func TestDiagPGWireUpdateReturning(t *testing.T) {
	if os.Getenv("GROVE_DIAG_RETURNING") != "1" {
		t.Skip("set GROVE_DIAG_RETURNING=1")
	}
	pgDSN := "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	ctx := context.Background()

	pool, err := pgxpool.New(ctx, pgDSN)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	var qty, resQty int32
	if err := pool.QueryRow(ctx, `SELECT quantity, reserved_quantity FROM inventories WHERE item_id = 'bench_item_000'`).Scan(&qty, &resQty); err != nil {
		t.Fatalf("pre-check select: %v", err)
	}
	t.Logf("[pre-check] bench_item_000: quantity=%d reserved=%d", qty, resQty)

	const updSQL = `UPDATE inventories
SET reserved_quantity = reserved_quantity + $2,
    updated_by = $3,
    updated_at = CURRENT_TIMESTAMP
WHERE item_id = $1
  AND (quantity - reserved_quantity) >= $2
RETURNING item_id, warehouse_id, quantity, reserved_quantity`

	// Case 1: Autocommit UPDATE ... RETURNING
	var outID, outWH string
	var outQ, outR int32
	err = pool.QueryRow(ctx, updSQL, "bench_item_000", int32(1), "diag").Scan(&outID, &outWH, &outQ, &outR)
	t.Logf("[Case 1: autocommit UPDATE ... RETURNING] err=%v row=(%s, %s, q=%d, r=%d)", err, outID, outWH, outQ, outR)

	// Case 2: Explicit BEGIN ... UPDATE ... RETURNING ... COMMIT
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	defer tx.Rollback(ctx)

	var txID, txWH string
	var txQ, txR int32
	err = tx.QueryRow(ctx, updSQL, "bench_item_000", int32(1), "diag_tx").Scan(&txID, &txWH, &txQ, &txR)
	t.Logf("[Case 2: explicit tx UPDATE ... RETURNING] err=%v row=(%s, %s, q=%d, r=%d)", err, txID, txWH, txQ, txR)
	if err == nil {
		_ = tx.Commit(ctx)
	}

	// Post-check
	var postQ, postR int32
	_ = pool.QueryRow(ctx, `SELECT quantity, reserved_quantity FROM inventories WHERE item_id = 'bench_item_000'`).Scan(&postQ, &postR)
	t.Logf("[post-check] bench_item_000: quantity=%d reserved=%d", postQ, postR)
}

func TestLive3WayCompare(t *testing.T) {
	if os.Getenv("GROVE_LIVE_3WAY") != "1" {
		t.Skip("set GROVE_LIVE_3WAY=1 to run 3-way comparison (PG16 vs LionSQL PGWire vs LionSQL TDS)")
	}

	pg16DSN := os.Getenv("PG16_DSN")
	if pg16DSN == "" {
		pg16DSN = "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable"
	}
	lionPGDSN := "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	lionTDSDSN := "sqlserver://sa:1234567890@localhost:1433?database=grove_db&encrypt=disable"
	ctx := context.Background()

	if err := RunTDSProcedures(ctx, lionTDSDSN); err != nil {
		t.Fatalf("RunTDSProcedures: %v", err)
	}

	pg16Reg, err := NewRepository(ctx, DriverPostgres, pg16DSN)
	if err != nil {
		t.Fatalf("PG16 connect: %v", err)
	}
	defer pg16Reg.Close()

	lionPGReg, err := NewRepository(ctx, DriverLionSQL, lionPGDSN)
	if err != nil {
		t.Fatalf("LionSQL PGWire connect: %v", err)
	}
	defer lionPGReg.Close()

	lionTDSReg, err := NewRepository(ctx, DriverLionSQLTDS, lionTDSDSN)
	if err != nil {
		t.Fatalf("LionSQL TDS connect: %v", err)
	}
	defer lionTDSReg.Close()

	// Seed identical 100 SKUs and default warehouse on both engines (idempotent)
	for _, reg := range []RepositoryRegistry{pg16Reg, lionPGReg} {
		_ = reg.Warehouses().Create(ctx, &Warehouse{
			ID: "wh_default", Code: "WH-MAIN", Name: "Main Warehouse", Location: "Seoul", Status: "ACTIVE",
			CreatedBy: "bench", UpdatedBy: "bench",
		})
		_ = reg.Customers().Create(ctx, &Customer{
			ID: "cust_bench", Name: "Bench Corp", TaxID: "123-45-67890", Tier: "ENTERPRISE", Status: "ACTIVE",
			CreditLimit: 1000000000000, OutstandingBalance: 0, PaymentTerms: "NET30",
			ContactEmail: "bench@grove.io", ContactPhone: "02-1234-5678", CreatedBy: "bench", UpdatedBy: "bench",
		})
		for i := 0; i < 100; i++ {
			itemID := fmt.Sprintf("bench_item_%03d", i)
			_ = reg.Items().Create(ctx, &Item{
				ID: itemID, SKU: fmt.Sprintf("BENCH-SKU-%03d", i), Name: fmt.Sprintf("Bench Item %03d", i), Price: 10000,
				CreatedBy: "bench", UpdatedBy: "bench",
			})
			_ = reg.Inventories().Create(ctx, &Inventory{
				ItemID: itemID, WarehouseID: "wh_default", Quantity: 10000000, ReservedQuantity: 0, SafetyStockThreshold: 10,
				CreatedBy: "bench", UpdatedBy: "bench",
			})
		}
	}

	runBench := func(label string, workers int, dur time.Duration, fn func(wid, iter int) error) {
		var okCount, errCount atomic.Int64
		var sampleErr atomic.Value
		latCh := make(chan time.Duration, 300000)
		stop := make(chan struct{})
		time.AfterFunc(dur, func() { close(stop) })

		start := time.Now()
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(wid int) {
				defer wg.Done()
				iter := 0
				for {
					select {
					case <-stop:
						return
					default:
					}
					t0 := time.Now()
					err := fn(wid, iter)
					lat := time.Since(t0)
					iter++
					if err != nil {
						errCount.Add(1)
						sampleErr.CompareAndSwap(nil, err.Error())
					} else {
						okCount.Add(1)
						select {
						case latCh <- lat:
						default:
						}
					}
				}
			}(w)
		}
		wg.Wait()
		elapsed := time.Since(start)
		close(latCh)

		var lats []time.Duration
		for l := range latCh {
			lats = append(lats, l)
		}
		sort.Slice(lats, func(i, j int) bool { return lats[i] < lats[j] })
		pct := func(p float64) time.Duration {
			if len(lats) == 0 {
				return 0
			}
			return lats[int(float64(len(lats)-1)*p)]
		}
		ops := okCount.Load()
		t.Logf("%-42s | %6d ops | %4d err | %8.1f TPS | P50: %7v | P95: %7v | P99: %7v",
			label, ops, errCount.Load(), float64(ops)/elapsed.Seconds(),
			pct(0.50).Round(10*time.Microsecond), pct(0.95).Round(10*time.Microsecond), pct(0.99).Round(10*time.Microsecond))
		if s := sampleErr.Load(); s != nil {
			t.Logf("  [sample error] %v", s)
		}
	}

	const workers = 50
	const dur = 5 * time.Second

	// 1. ReserveWithTxReturning
	for _, target := range []struct {
		name string
		reg  RepositoryRegistry
	}{
		{"[Reserve] PG 16 (5432)", pg16Reg},
		{"[Reserve] LionSQL PGWire (5433)", lionPGReg},
		{"[Reserve] LionSQL TDS (1433)", lionTDSReg},
	} {
		invRet := target.reg.Inventories().(InventoryReturningRepository)
		runBench(target.name, workers, dur, func(wid, iter int) error {
			itemID := fmt.Sprintf("bench_item_%03d", (wid+iter)%100)
			_, err := invRet.ReserveWithTxReturning(ctx, itemID, "wh_default", 1, id.NewWithPrefix("tx_"), "bench")
			return err
		})
	}

	// 2. CreateWithOutbox
	for _, target := range []struct {
		name string
		reg  RepositoryRegistry
	}{
		{"[Order+Outbox] PG 16 (5432)", pg16Reg},
		{"[Order+Outbox] LionSQL PGWire (5433)", lionPGReg},
		{"[Order+Outbox] LionSQL TDS (1433)", lionTDSReg},
	} {
		ordRepo := target.reg.Orders()
		runBench(target.name, workers, dur, func(wid, iter int) error {
			oid := id.NewWithPrefix("ord_")
			itemID := fmt.Sprintf("bench_item_%03d", (wid+iter)%100)
			order := &Order{ID: oid, CustomerID: "cust_bench", TotalAmount: 10000, Status: "CONFIRMED", IdempotencyKey: oid, CreatedBy: "bench", UpdatedBy: "bench"}
			items := []*OrderItem{{ID: id.NewWithPrefix("oi_"), OrderID: oid, ItemID: itemID, Quantity: 1, UnitPrice: 10000, CreatedBy: "bench", UpdatedBy: "bench"}}
			outbox := &OutboxEvent{ID: id.NewWithPrefix("evt_"), AggregateType: "order", AggregateID: oid, EventType: "order.created", Payload: []byte(`{"order_id":"` + oid + `"}`), Status: "PENDING", CreatedBy: "bench", UpdatedBy: "bench"}
			return ordRepo.CreateWithOutbox(ctx, order, items, outbox)
		})
	}

	// 3. Full 4-Step ACID E2E (UnitOfWork vs Single-SP)
	for _, target := range []struct {
		name string
		reg  RepositoryRegistry
	}{
		{"[E2E 4-Step UOW] PG 16 (5432)", pg16Reg},
		{"[E2E 4-Step UOW] LionSQL PGWire (5433)", lionPGReg},
		{"[E2E 4-Step UOW] LionSQL TDS (1433)", lionTDSReg},
	} {
		uow := target.reg.(UnitOfWorkProvider).UnitOfWork()
		runBench(target.name, workers, dur, func(wid, iter int) error {
			return uow.Execute(ctx, func(tx Tx) error {
				itemID := fmt.Sprintf("bench_item_%03d", (wid+iter)%100)
				oid := id.NewWithPrefix("ord_")
				invID := id.NewWithPrefix("inv_")
				jeID := id.NewWithPrefix("je_")

				if err := tx.Inventories().Reserve(ctx, itemID, 1, "bench"); err != nil {
					return err
				}
				order := &Order{ID: oid, CustomerID: "cust_bench", TotalAmount: 10000, Status: "CONFIRMED", IdempotencyKey: oid, CreatedBy: "bench", UpdatedBy: "bench"}
				items := []*OrderItem{{ID: id.NewWithPrefix("oi_"), OrderID: oid, ItemID: itemID, Quantity: 1, UnitPrice: 10000, CreatedBy: "bench", UpdatedBy: "bench"}}
				outbox := &OutboxEvent{ID: id.NewWithPrefix("evt_"), AggregateType: "order", AggregateID: oid, EventType: "order.created", Payload: []byte(`{"order_id":"` + oid + `"}`), Status: "PENDING", CreatedBy: "bench", UpdatedBy: "bench"}
				if err := tx.Orders().CreateWithOutbox(ctx, order, items, outbox); err != nil {
					return err
				}
				if err := tx.Billing().CreateInvoice(ctx, &Invoice{ID: invID, OrderID: oid, IdempotencyKey: "inv_" + oid, Amount: 10000, Status: "ISSUED", CreatedBy: "bench", UpdatedBy: "bench"}); err != nil {
					return err
				}
				je := &JournalEntry{ID: jeID, InvoiceID: invID, Description: "E2E " + oid, TotalAmount: 10000, CreatedBy: "bench", UpdatedBy: "bench"}
				lines := []*JournalLine{
					{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1100", AccountName: "Accounts Receivable", DebitAmount: 10000, CreditAmount: 0, CreatedBy: "bench", UpdatedBy: "bench"},
					{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "4001", AccountName: "Product Sales", DebitAmount: 0, CreditAmount: 10000, CreatedBy: "bench", UpdatedBy: "bench"},
				}
				return tx.Billing().CreateJournal(ctx, je, lines)
			})
		})
	}

	tdsDirect := lionTDSReg.(*tdsRegistry)
	runBench("[E2E Single-SP] LionSQL TDS (1433)", workers, dur, func(wid, iter int) error {
		itemID := fmt.Sprintf("bench_item_%03d", (wid+iter)%100)
		oid := id.NewWithPrefix("ord_")
		_, err := tdsDirect.CreateOrderAtomicTDS(ctx, AtomicOrderTDSRequest{
			ItemID: itemID, Quantity: 1, WarehouseID: "wh_default", InvTxID: id.NewWithPrefix("itx_"),
			OrderID: oid, OrderItemID: id.NewWithPrefix("oi_"), CustomerID: "cust_bench",
			UnitPrice: 10000, TotalAmount: 10000, IdempotencyKey: oid,
			OutboxEventID: id.NewWithPrefix("evt_"), OutboxPayload: []byte(`{"order_id":"` + oid + `"}`),
			InvoiceID: id.NewWithPrefix("inv_"), JournalID: id.NewWithPrefix("je_"),
			DebitLineID: id.NewWithPrefix("jl_"), CreditLineID: id.NewWithPrefix("jl_"), Operator: "bench",
		})
		return err
	})
}

func TestDiagTDSBottleneck(t *testing.T) {
	if os.Getenv("GROVE_DIAG_TDS") != "1" {
		t.Skip("set GROVE_DIAG_TDS=1 to run TDS bottleneck isolation diagnostics")
	}

	pgDSN := "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	tdsDSN := "sqlserver://sa:1234567890@localhost:1433?database=grove_db&encrypt=disable"
	ctx := context.Background()

	pgReg, err := NewRepository(ctx, DriverLionSQL, pgDSN)
	if err != nil {
		t.Fatalf("PGWire connect: %v", err)
	}
	defer pgReg.Close()

	tdsReg, err := NewRepository(ctx, DriverLionSQLTDS, tdsDSN)
	if err != nil {
		t.Fatalf("TDS connect: %v", err)
	}
	defer tdsReg.Close()

	pgPool := pgReg.(*postgresRegistry).router.masterPool
	tdsDB := tdsReg.(*tdsRegistry).db

	runProbe := func(label string, workers int, dur time.Duration, fn func(wid, iter int) error) {
		var okCount, errCount atomic.Int64
		var sampleErr atomic.Value
		latCh := make(chan time.Duration, 300000)
		stop := make(chan struct{})
		time.AfterFunc(dur, func() { close(stop) })

		start := time.Now()
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(wid int) {
				defer wg.Done()
				iter := 0
				for {
					select {
					case <-stop:
						return
					default:
					}
					t0 := time.Now()
					err := fn(wid, iter)
					lat := time.Since(t0)
					iter++
					if err != nil {
						errCount.Add(1)
						sampleErr.CompareAndSwap(nil, err.Error())
					} else {
						okCount.Add(1)
						select {
						case latCh <- lat:
						default:
						}
					}
				}
			}(w)
		}
		wg.Wait()
		elapsed := time.Since(start)
		close(latCh)

		var lats []time.Duration
		for l := range latCh {
			lats = append(lats, l)
		}
		sort.Slice(lats, func(i, j int) bool { return lats[i] < lats[j] })
		pct := func(p float64) time.Duration {
			if len(lats) == 0 {
				return 0
			}
			return lats[int(float64(len(lats)-1)*p)]
		}
		ops := okCount.Load()
		t.Logf("%-44s | %6d ops | %3d err | %8.1f TPS | P50: %7v | P95: %7v | P99: %7v",
			label, ops, errCount.Load(), float64(ops)/elapsed.Seconds(),
			pct(0.50).Round(10*time.Microsecond), pct(0.95).Round(10*time.Microsecond), pct(0.99).Round(10*time.Microsecond))
		if s := sampleErr.Load(); s != nil {
			t.Logf("  [sample error] %v", s)
		}
	}

	const dur = 2 * time.Second

	// 1. No-op SELECT 1: 1-worker vs 50-worker
	runProbe("[1W]  PGWire  SELECT 1 (Simple)", 1, dur, func(wid, iter int) error {
		var n int
		return pgPool.QueryRow(ctx, "SELECT 1").Scan(&n)
	})
	runProbe("[50W] PGWire  SELECT 1 (Simple)", 50, dur, func(wid, iter int) error {
		var n int
		return pgPool.QueryRow(ctx, "SELECT 1").Scan(&n)
	})
	runProbe("[1W]  TDS     SELECT 1 (SQL Batch)", 1, dur, func(wid, iter int) error {
		var n int
		return tdsDB.QueryRowContext(ctx, "SELECT 1").Scan(&n)
	})
	runProbe("[50W] TDS     SELECT 1 (SQL Batch)", 50, dur, func(wid, iter int) error {
		var n int
		return tdsDB.QueryRowContext(ctx, "SELECT 1").Scan(&n)
	})

	// 2. Parameterized RPC SELECT @p1: 1-worker vs 50-worker
	runProbe("[1W]  TDS     SELECT @p1 (RPC)", 1, dur, func(wid, iter int) error {
		var n int
		return tdsDB.QueryRowContext(ctx, "SELECT @p1", 1).Scan(&n)
	})
	runProbe("[50W] TDS     SELECT @p1 (RPC)", 50, dur, func(wid, iter int) error {
		var n int
		return tdsDB.QueryRowContext(ctx, "SELECT @p1", 1).Scan(&n)
	})

	// 3. Native SP RPC (sp_CreateOrderWithOutbox): 1-worker vs 50-worker
	runProbe("[1W]  TDS     sp_CreateOrderWithOutbox", 1, dur, func(wid, iter int) error {
		oid := id.NewWithPrefix("ord_")
		return tdsReg.Orders().CreateWithOutbox(ctx,
			&Order{ID: oid, CustomerID: "cust_bench", TotalAmount: 10000, Status: "CONFIRMED", IdempotencyKey: oid, CreatedBy: "diag", UpdatedBy: "diag"},
			[]*OrderItem{{ID: id.NewWithPrefix("oi_"), OrderID: oid, ItemID: "bench_item_000", Quantity: 1, UnitPrice: 10000, CreatedBy: "diag", UpdatedBy: "diag"}},
			&OutboxEvent{ID: id.NewWithPrefix("evt_"), AggregateType: "order", AggregateID: oid, EventType: "order.created", Payload: []byte(`{"order_id":"` + oid + `"}`), Status: "PENDING", CreatedBy: "diag", UpdatedBy: "diag"},
		)
	})
	runProbe("[50W] TDS     sp_CreateOrderWithOutbox", 50, dur, func(wid, iter int) error {
		oid := id.NewWithPrefix("ord_")
		return tdsReg.Orders().CreateWithOutbox(ctx,
			&Order{ID: oid, CustomerID: "cust_bench", TotalAmount: 10000, Status: "CONFIRMED", IdempotencyKey: oid, CreatedBy: "diag", UpdatedBy: "diag"},
			[]*OrderItem{{ID: id.NewWithPrefix("oi_"), OrderID: oid, ItemID: "bench_item_000", Quantity: 1, UnitPrice: 10000, CreatedBy: "diag", UpdatedBy: "diag"}},
			&OutboxEvent{ID: id.NewWithPrefix("evt_"), AggregateType: "order", AggregateID: oid, EventType: "order.created", Payload: []byte(`{"order_id":"` + oid + `"}`), Status: "PENDING", CreatedBy: "diag", UpdatedBy: "diag"},
		)
	})

	// 4. Reserve: 1W SP vs 50W SP vs 50W Writable CTE (same SQL as PGWire)
	tdsInvRet := tdsReg.Inventories().(InventoryReturningRepository)
	runProbe("[1W]  TDS     sp_ReserveInventory", 1, dur, func(wid, iter int) error {
		itemID := fmt.Sprintf("bench_item_%03d", (wid+iter)%100)
		_, err := tdsInvRet.ReserveWithTxReturning(ctx, itemID, "wh_default", 1, id.NewWithPrefix("tx_"), "diag")
		return err
	})
	runProbe("[50W] TDS     sp_ReserveInventory", 50, dur, func(wid, iter int) error {
		itemID := fmt.Sprintf("bench_item_%03d", (wid+iter)%100)
		_, err := tdsInvRet.ReserveWithTxReturning(ctx, itemID, "wh_default", 1, id.NewWithPrefix("tx_"), "diag")
		return err
	})

	const tdsCTESQL = `
		WITH upd_inv AS (
			UPDATE inventories
			SET reserved_quantity = reserved_quantity + @p2,
			    updated_by = @p3,
			    updated_at = CURRENT_TIMESTAMP
			WHERE item_id = @p1
			  AND (quantity - reserved_quantity) >= @p2
			RETURNING item_id, warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_at, created_by, updated_at, updated_by
		), ins_tx AS (
			INSERT INTO inventory_transactions (
				id, item_id, warehouse_id, transaction_type, quantity, balance_after, reference_id, created_by, updated_by
			)
			SELECT @p4, item_id, @p5, 'RESERVE', @p2, (quantity - reserved_quantity), @p3, @p3, @p3
			FROM upd_inv
		)
		SELECT item_id, COALESCE(warehouse_id, 'wh_default') AS warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_at, created_by, updated_at, updated_by
		FROM upd_inv`
	runProbe("[50W] TDS     Writable CTE (same as PGWire)", 50, dur, func(wid, iter int) error {
		itemID := fmt.Sprintf("bench_item_%03d", (wid+iter)%100)
		var inv Inventory
		return tdsDB.QueryRowContext(ctx, tdsCTESQL, itemID, int32(1), "diag", id.NewWithPrefix("tx_"), "wh_default").Scan(
			&inv.ItemID, &inv.WarehouseID, &inv.Quantity, &inv.ReservedQuantity,
			&inv.SafetyStockThreshold, &inv.CreatedAt, &inv.CreatedBy, &inv.UpdatedAt, &inv.UpdatedBy,
		)
	})
}
