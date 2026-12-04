package db

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"grove/internal/id"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TestLiveRealisticERP3WayCompare benchmarks a realistic production-like ERP mix:
//   - 5,000 SKUs (low hot-row contention vs 100-SKU stress test)
//   - 80% Read (Inventories.GetByItemID) / 20% Write (ReserveWithTxReturning or E2E Order)
//   - 50 concurrent workers, 5s per workload
//   - 3-way comparison: Native PG 16 vs LionSQL PGWire (5433) vs LionSQL TDS (1433)
//
// Run: PG16_DSN="..." GROVE_LIVE_REALISTIC=1 go test -v -count=1 ./internal/db -run TestLiveRealisticERP3WayCompare
func TestLiveRealisticERP3WayCompare(t *testing.T) {
	if os.Getenv("GROVE_LIVE_REALISTIC") != "1" {
		t.Skip("set GROVE_LIVE_REALISTIC=1 to run realistic 5,000-SKU 80/20 3-way benchmark")
	}

	pg16DSN := os.Getenv("PG16_DSN")
	if pg16DSN == "" {
		pg16DSN = "postgres://postgres:1234567890@localhost:5432/grove_db?sslmode=disable"
	}
	lionPGDSN := os.Getenv("LIONSQL_DSN")
	if lionPGDSN == "" {
		lionPGDSN = "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	}
	lionTDSDSN := os.Getenv("LIONSQL_TDS_DSN")
	if lionTDSDSN == "" {
		lionTDSDSN = "sqlserver://sa:1234567890@localhost:1433?database=grove_db&encrypt=disable"
	}

	ctx := context.Background()

	if err := RunTDSProcedures(ctx, lionTDSDSN); err != nil {
		t.Fatalf("RunTDSProcedures: %v", err)
	}

	pg16Reg, err := NewRepository(ctx, DriverPostgres, pg16DSN)
	if err != nil {
		t.Fatalf("PG 16 connect (%s): %v", pg16DSN, err)
	}
	defer pg16Reg.Close()

	lionPGReg, err := NewRepository(ctx, DriverLionSQL, lionPGDSN)
	if err != nil {
		t.Fatalf("LionSQL PGWire connect (%s): %v", lionPGDSN, err)
	}
	defer lionPGReg.Close()

	lionTDSReg, err := NewRepository(ctx, DriverLionSQLTDS, lionTDSDSN)
	if err != nil {
		t.Fatalf("LionSQL TDS connect (%s): %v", lionTDSDSN, err)
	}
	defer lionTDSReg.Close()

	const skuCount = 5000
	seedRealisticSKUs(t, ctx, pg16DSN, skuCount)
	seedRealisticSKUs(t, ctx, lionPGDSN, skuCount)

	runBench := func(label string, workers int, dur time.Duration, fn func(wid, iter int) error) {
		var okCount, errCount atomic.Int64
		var sampleErr atomic.Value
		latCh := make(chan time.Duration, 400000)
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

	// Workload 1: 80% Read (GetByItemID) + 20% Write (ReserveWithTxReturning) across 5,000 SKUs
	for _, target := range []struct {
		name string
		reg  RepositoryRegistry
	}{
		{"[5K-80/20 Reserve] Native PG 16", pg16Reg},
		{"[5K-80/20 Reserve] LionSQL PGWire (5433)", lionPGReg},
		{"[5K-80/20 Reserve] LionSQL TDS (1433)", lionTDSReg},
	} {
		invRepo := target.reg.Inventories()
		invRet := invRepo.(InventoryReturningRepository)
		runBench(target.name, workers, dur, func(wid, iter int) error {
			sku := fmt.Sprintf("real_item_%04d", (wid*97+iter)%skuCount)
			if iter%5 != 0 { // 80% Read
				_, err := invRepo.Get(ctx, sku)
				return err
			}
			_, err := invRet.ReserveWithTxReturning(ctx, sku, "wh_default", 1, id.NewWithPrefix("tx_"), "real_bench")
			return err
		})
	}

	// Workload 2: 80% Read (GetByItemID) + 20% E2E Order across 5,000 SKUs
	for _, target := range []struct {
		name string
		reg  RepositoryRegistry
	}{
		{"[5K-80/20 E2E]     Native PG 16 (4-Step)", pg16Reg},
		{"[5K-80/20 E2E]     LionSQL PGWire (4-Step)", lionPGReg},
	} {
		invRepo := target.reg.Inventories()
		uow := target.reg.(UnitOfWorkProvider).UnitOfWork()
		runBench(target.name, workers, dur, func(wid, iter int) error {
			sku := fmt.Sprintf("real_item_%04d", (wid*97+iter)%skuCount)
			if iter%5 != 0 { // 80% Read
				_, err := invRepo.Get(ctx, sku)
				return err
			}
			oid := id.NewWithPrefix("ord_")
			invID := id.NewWithPrefix("inv_")
			jeID := id.NewWithPrefix("je_")
			return uow.Execute(ctx, func(tx Tx) error {
				if err := tx.Inventories().Reserve(ctx, sku, 1, "real_bench"); err != nil {
					return err
				}
				order := &Order{ID: oid, CustomerID: "cust_bench", TotalAmount: 10000, Status: "CONFIRMED", IdempotencyKey: oid, CreatedBy: "real_bench", UpdatedBy: "real_bench"}
				items := []*OrderItem{{ID: id.NewWithPrefix("oi_"), OrderID: oid, ItemID: sku, Quantity: 1, UnitPrice: 10000, CreatedBy: "real_bench", UpdatedBy: "real_bench"}}
				outbox := &OutboxEvent{ID: id.NewWithPrefix("evt_"), AggregateType: "order", AggregateID: oid, EventType: "order.created", Payload: []byte(`{"order_id":"` + oid + `"}`), Status: "PENDING", CreatedBy: "real_bench", UpdatedBy: "real_bench"}
				if err := tx.Orders().CreateWithOutbox(ctx, order, items, outbox); err != nil {
					return err
				}
				if err := tx.Billing().CreateInvoice(ctx, &Invoice{ID: invID, OrderID: oid, IdempotencyKey: invID, Amount: 10000, Status: "ISSUED", CreatedBy: "real_bench", UpdatedBy: "real_bench"}); err != nil {
					return err
				}
				return tx.Billing().CreateJournal(ctx,
					&JournalEntry{ID: jeID, InvoiceID: invID, Description: oid, TotalAmount: 10000, CreatedBy: "real_bench", UpdatedBy: "real_bench"},
					[]*JournalLine{
						{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1100", AccountName: "Accounts Receivable", DebitAmount: 10000, CreatedBy: "real_bench", UpdatedBy: "real_bench"},
						{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "4001", AccountName: "Product Sales", CreditAmount: 10000, CreatedBy: "real_bench", UpdatedBy: "real_bench"},
					},
				)
			})
		})
	}

	tdsInvRepo := lionTDSReg.Inventories()
	tdsExec := lionTDSReg.(AtomicOrderExecutor)
	runBench("[5K-80/20 E2E]     LionSQL TDS (Single-SP)", workers, dur, func(wid, iter int) error {
		sku := fmt.Sprintf("real_item_%04d", (wid*97+iter)%skuCount)
		if iter%5 != 0 { // 80% Read
			_, err := tdsInvRepo.Get(ctx, sku)
			return err
		}
		oid := id.NewWithPrefix("ord_")
		return func() error {
			_, err := tdsExec.CreateOrderAtomic(ctx, AtomicOrderRequest{
				ItemID:         sku,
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
				InvoiceID:      id.NewWithPrefix("inv_"),
				JournalID:      id.NewWithPrefix("je_"),
				DebitLineID:    id.NewWithPrefix("jl_"),
				CreditLineID:   id.NewWithPrefix("jl_"),
				Operator:       "real_bench",
			})
			return err
		}()
	})
}

func seedRealisticSKUs(t *testing.T, ctx context.Context, dsn string, count int) {
	t.Helper()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("seed connect (%s): %v", dsn, err)
	}
	defer pool.Close()

	_, _ = pool.Exec(ctx, `INSERT INTO warehouses (id, code, name, location, status, created_by, updated_by) VALUES ('wh_default', 'WH-MAIN', 'Main Warehouse', 'Seoul', 'ACTIVE', 'bench', 'bench') ON CONFLICT (id) DO NOTHING`)
	_, _ = pool.Exec(ctx, `INSERT INTO customers (id, name, tax_id, tier, status, credit_limit, payment_terms, contact_email, contact_phone, created_by, updated_by) VALUES ('cust_bench', 'Bench Corp', '123-45-67890', 'ENTERPRISE', 'ACTIVE', 1000000000000, 'NET30', 'bench@grove.io', '02-1234-5678', 'bench', 'bench') ON CONFLICT (id) DO NOTHING`)

	const chunk = 500
	for start := 0; start < count; start += chunk {
		end := start + chunk
		if end > count {
			end = count
		}
		var itemVals, invVals strings.Builder
		for i := start; i < end; i++ {
			if i > start {
				itemVals.WriteByte(',')
				invVals.WriteByte(',')
			}
			fmt.Fprintf(&itemVals, "('real_item_%04d','REAL-SKU-%04d','Realistic Item %04d',10000,'bench','bench')", i, i, i)
			fmt.Fprintf(&invVals, "('real_item_%04d','wh_default',10000000,0,10,'bench','bench')", i)
		}
		if _, err := pool.Exec(ctx, "INSERT INTO items (id, sku, name, price, created_by, updated_by) VALUES "+itemVals.String()+" ON CONFLICT (id) DO NOTHING"); err != nil {
			t.Fatalf("batch seed items (%s): %v", dsn, err)
		}
		if _, err := pool.Exec(ctx, "INSERT INTO inventories (item_id, warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_by, updated_by) VALUES "+invVals.String()+" ON CONFLICT (item_id) DO NOTHING"); err != nil {
			t.Fatalf("batch seed inventories (%s): %v", dsn, err)
		}
	}
}
