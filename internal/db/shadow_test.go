package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

type mockRegistry struct {
	RepositoryRegistry
	items  *mockItemRepo
	invs   *mockInvRepo
	orders *mockOrderRepo
	bill   *mockBillRepo
	closed bool
}

func newMockRegistry() *mockRegistry {
	return &mockRegistry{
		items:  &mockItemRepo{},
		invs:   &mockInvRepo{},
		orders: &mockOrderRepo{},
		bill:   &mockBillRepo{},
	}
}

func (m *mockRegistry) Items() ItemRepository             { return m.items }
func (m *mockRegistry) Inventories() InventoryRepository  { return m.invs }
func (m *mockRegistry) Orders() OrderRepository           { return m.orders }
func (m *mockRegistry) Billing() BillingRepository        { return m.bill }
func (m *mockRegistry) Close() error                      { m.closed = true; return nil }

type mockItemRepo struct {
	ItemRepository
	item *Item
	err  error
}

func (m *mockItemRepo) Get(_ context.Context, _ string) (*Item, error) {
	return m.item, m.err
}

type mockInvRepo struct {
	InventoryRepository
	inv *Inventory
	err error
}

func (m *mockInvRepo) Get(_ context.Context, _ string) (*Inventory, error) {
	return m.inv, m.err
}

func (m *mockInvRepo) ReserveWithTxReturning(_ context.Context, _, _ string, _ int32, _, _ string) (*Inventory, error) {
	return m.inv, m.err
}

func (m *mockInvRepo) ReserveReturning(_ context.Context, _ string, _ int32, _ string) (*Inventory, error) {
	return m.inv, m.err
}

func (m *mockInvRepo) DeductReturning(_ context.Context, _ string, _ int32, _ string) (*Inventory, error) {
	return m.inv, m.err
}

type mockOrderRepo struct {
	OrderRepository
	ord *Order
	err error
}

func (m *mockOrderRepo) CreateWithOutbox(_ context.Context, _ *Order, _ []*OrderItem, _ *OutboxEvent) error {
	return m.err
}

func (m *mockOrderRepo) Get(_ context.Context, _ string) (*Order, error) {
	return m.ord, m.err
}

type mockBillRepo struct {
	BillingRepository
	je  *JournalEntry
	err error
}

func (m *mockBillRepo) CreateJournal(_ context.Context, _ *JournalEntry, _ []*JournalLine) error {
	return m.err
}

func (m *mockBillRepo) GetJournal(_ context.Context, _ string) (*JournalEntry, error) {
	return m.je, m.err
}

func TestNewRepositoryWithShadowFallbackWhenLionSQLUnavailable(t *testing.T) {
	primary := newMockRegistry()
	opener := func(_ context.Context, cfg RepositoryConfig) (RepositoryRegistry, error) {
		if cfg.Driver == DriverPostgres {
			return primary, nil
		}
		return nil, errors.New("connection refused: lionsql offline")
	}

	// 1. Unavailable shadow DB must fall back to primary cleanly without error.
	reg, err := newRepositoryWithShadowUsing(
		context.Background(),
		opener,
		RepositoryConfig{Driver: DriverPostgres, MasterDSN: "postgres://primary"},
		&RepositoryConfig{Driver: DriverLionSQL, MasterDSN: "postgres://lionsql:5433"},
	)
	if err != nil {
		t.Fatalf("expected fallback to primary, got err=%v", err)
	}
	if reg != primary {
		t.Fatal("expected exact primary registry on shadow connect failure")
	}

	// 2. Nil or empty shadow config must fall back to primary cleanly.
	regNil, err := newRepositoryWithShadowUsing(
		context.Background(),
		opener,
		RepositoryConfig{Driver: DriverPostgres, MasterDSN: "postgres://primary"},
		nil,
	)
	if err != nil || regNil != primary {
		t.Fatalf("expected primary fallback on nil shadow config, got reg=%v err=%v", regNil, err)
	}

	// 3. NewShadowRegistry(primary, nil) returns primary directly.
	if got := NewShadowRegistry(primary, nil); got != primary {
		t.Fatal("expected primary when shadow is nil")
	}
}

func TestShadowRegistryDetectsMismatchesAndIgnoresTimestamps(t *testing.T) {
	primary := newMockRegistry()
	shadow := newMockRegistry()

	var mu sync.Mutex
	var mismatches []ShadowMismatch
	reg := NewShadowRegistry(primary, shadow, WithShadowMismatchHandler(func(_ context.Context, m ShadowMismatch) {
		mu.Lock()
		defer mu.Unlock()
		mismatches = append(mismatches, m)
	}))
	defer func() {
		// Double close must be safe ([RULE:DoubleCloseSafety]).
		_ = reg.Close()
		_ = reg.Close()
	}()

	ctx := context.Background()
	t1 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(15 * time.Millisecond)

	// 1. Matching core fields with differing timestamps -> 0 mismatches.
	primary.items.item = &Item{ID: "item_1", SKU: "SKU-1", Name: "Bolt", Price: 500, CreatedAt: t1, UpdatedAt: t1}
	shadow.items.item = &Item{ID: "item_1", SKU: "SKU-1", Name: "Bolt", Price: 500, CreatedAt: t2, UpdatedAt: t2}
	gotItem, err := reg.Items().Get(ctx, "item_1")
	if err != nil || gotItem.ID != "item_1" {
		t.Fatalf("unexpected primary Items.Get result: item=%+v err=%v", gotItem, err)
	}
	if len(mismatches) != 0 {
		t.Fatalf("expected 0 mismatches when only timestamps differ, got %+v", mismatches)
	}

	// 2. Error mismatch (Primary succeeds, Shadow fails with ErrInsufficientStock) -> Primary still succeeds, mismatch logged.
	primary.invs.inv = &Inventory{ItemID: "item_1", WarehouseID: "wh_default", Quantity: 100, ReservedQuantity: 5}
	shadow.invs.inv = nil
	shadow.invs.err = ErrInsufficientStock
	gotInv, err := reg.Inventories().(InventoryReturningRepository).ReserveWithTxReturning(ctx, "item_1", "wh_default", 5, "tx_1", "u1")
	if err != nil || gotInv.ReservedQuantity != 5 {
		t.Fatalf("expected primary to succeed unaffected, got inv=%+v err=%v", gotInv, err)
	}
	if len(mismatches) != 1 || mismatches[0].Operation != "Inventories.ReserveWithTxReturning" || !errors.Is(mismatches[0].ShadowErr, ErrInsufficientStock) {
		t.Fatalf("expected recorded error mismatch, got %+v", mismatches)
	}

	// 3. Field value mismatch (Quantity differs) -> mismatch logged.
	shadow.invs.err = nil
	shadow.invs.inv = &Inventory{ItemID: "item_1", WarehouseID: "wh_default", Quantity: 99, ReservedQuantity: 5}
	_, _ = reg.Inventories().Get(ctx, "item_1")
	if len(mismatches) != 2 || mismatches[1].Operation != "Inventories.Get" {
		t.Fatalf("expected inventory field mismatch, got %+v", mismatches)
	}
}

func TestShadowRegistryAsyncModeDrainsOnClose(t *testing.T) {
	primary := newMockRegistry()
	shadow := newMockRegistry()
	primary.orders.ord = &Order{ID: "ord_1", CustomerID: "cust_1", TotalAmount: 1000, Status: "CONFIRMED"}
	shadow.orders.ord = &Order{ID: "ord_1", CustomerID: "cust_1", TotalAmount: 2000, Status: "CONFIRMED"}

	var mu sync.Mutex
	var mismatches []ShadowMismatch
	reg := NewShadowRegistry(
		primary,
		shadow,
		WithShadowMode(ShadowModeAsync),
		WithShadowQueueSize(16),
		WithShadowMismatchHandler(func(_ context.Context, m ShadowMismatch) {
			mu.Lock()
			defer mu.Unlock()
			mismatches = append(mismatches, m)
		}),
	)

	if _, err := reg.Orders().Get(context.Background(), "ord_1"); err != nil {
		t.Fatalf("Orders.Get failed: %v", err)
	}
	// Close waits for async worker to drain all queued tasks.
	if err := reg.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(mismatches) != 1 || mismatches[0].Operation != "Orders.Get" {
		t.Fatalf("expected 1 drained async mismatch, got %+v", mismatches)
	}
	if !primary.closed || !shadow.closed {
		t.Fatal("expected both primary and shadow registries to be closed")
	}
}

// TestLiveShadowParityPG16VsLionSQL runs real GroveERP CRUD & transactional operations
// through ShadowRegistry (Primary: Native PG 16, Shadow: LionSQL PGWire 5433) and
// logs every result/error mismatch detected between the two engines.
func TestLiveShadowParityPG16VsLionSQL(t *testing.T) {
	if os.Getenv("GROVE_LIVE_SHADOW") != "1" {
		t.Skip("set GROVE_LIVE_SHADOW=1 to run live PG16 vs LionSQL shadow parity test")
	}

	pg16DSN := os.Getenv("PG16_DSN")
	if pg16DSN == "" {
		pg16DSN = "postgres://postgres:1234567890@localhost:5432/grove_db?sslmode=disable"
	}
	lionDSN := os.Getenv("LIONSQL_DSN")
	if lionDSN == "" {
		lionDSN = "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var mu sync.Mutex
	var mismatches []ShadowMismatch
	reg, err := NewRepositoryWithShadow(
		ctx,
		RepositoryConfig{Driver: DriverPostgres, MasterDSN: pg16DSN},
		&RepositoryConfig{Driver: DriverLionSQL, MasterDSN: lionDSN},
		WithShadowMode(ShadowModeSync),
		WithShadowMismatchHandler(func(_ context.Context, m ShadowMismatch) {
			mu.Lock()
			defer mu.Unlock()
			mismatches = append(mismatches, m)
			t.Logf("[MISMATCH] op=%s key=%s primaryErr=%v shadowErr=%v detail=%s",
				m.Operation, m.Key, m.PrimaryErr, m.ShadowErr, m.Detail)
		}),
	)
	if err != nil {
		t.Fatalf("NewRepositoryWithShadow: %v", err)
	}
	defer reg.Close()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemID := "sh_item_" + suffix
	sku := "SH-SKU-" + suffix

	// 1. Item Create, Get, GetBySKU, Update
	if err := reg.Items().Create(ctx, &Item{
		ID: itemID, SKU: sku, Name: "Shadow Bolt", Price: 1500, CreatedBy: "shadow", UpdatedBy: "shadow",
	}); err != nil {
		t.Fatalf("Items.Create: %v", err)
	}
	if _, err := reg.Items().Get(ctx, itemID); err != nil {
		t.Fatalf("Items.Get: %v", err)
	}
	if _, err := reg.Items().GetBySKU(ctx, sku); err != nil {
		t.Fatalf("Items.GetBySKU: %v", err)
	}
	if _, err := reg.Items().Update(ctx, itemID, "Shadow Bolt Pro", 2000, "shadow"); err != nil {
		t.Fatalf("Items.Update: %v", err)
	}

	// 2. Inventory Create, Get, ReserveWithTxReturning, DeductReturning, Release, Restore, Restock, InsufficientStock
	if err := reg.Inventories().Create(ctx, &Inventory{
		ItemID: itemID, WarehouseID: "wh_default", Quantity: 50, ReservedQuantity: 0, SafetyStockThreshold: 5,
		CreatedBy: "shadow", UpdatedBy: "shadow",
	}); err != nil {
		t.Fatalf("Inventories.Create: %v", err)
	}
	if _, err := reg.Inventories().Get(ctx, itemID); err != nil {
		t.Fatalf("Inventories.Get: %v", err)
	}
	invRet := reg.Inventories().(InventoryReturningRepository)
	if _, err := invRet.ReserveWithTxReturning(ctx, itemID, "wh_default", 10, "tx_sh_"+suffix, "shadow"); err != nil {
		t.Fatalf("ReserveWithTxReturning: %v", err)
	}
	if _, err := invRet.DeductReturning(ctx, itemID, 4, "shadow"); err != nil {
		t.Fatalf("DeductReturning: %v", err)
	}
	if err := reg.Inventories().Release(ctx, itemID, 2, "shadow"); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if err := reg.Inventories().Restore(ctx, itemID, 2, "shadow"); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if _, err := reg.Inventories().Restock(ctx, itemID, "wh_default", 5, "shadow"); err != nil {
		t.Fatalf("Restock: %v", err)
	}
	// Expected ErrInsufficientStock on both engines
	_, _ = invRet.ReserveWithTxReturning(ctx, itemID, "wh_default", 99999, "tx_fail_"+suffix, "shadow")

	// 3. Order CreateWithOutbox (single + multi-item), Get, UpdateStatus
	ord1 := "ord_sh1_" + suffix
	if err := reg.Orders().CreateWithOutbox(ctx,
		&Order{ID: ord1, CustomerID: "cust_bench", TotalAmount: 2000, Status: "PENDING", IdempotencyKey: ord1, CreatedBy: "shadow", UpdatedBy: "shadow"},
		[]*OrderItem{{ID: "oi_sh1_" + suffix, OrderID: ord1, ItemID: itemID, Quantity: 1, UnitPrice: 2000, CreatedBy: "shadow", UpdatedBy: "shadow"}},
		&OutboxEvent{ID: "evt_sh1_" + suffix, AggregateType: "order", AggregateID: ord1, EventType: "order.created", Payload: []byte(`{"ok":true}`), Status: "PENDING", CreatedBy: "shadow", UpdatedBy: "shadow"},
	); err != nil {
		t.Fatalf("Orders.CreateWithOutbox (single): %v", err)
	}
	if _, err := reg.Orders().Get(ctx, ord1); err != nil {
		t.Fatalf("Orders.Get: %v", err)
	}
	if err := reg.Orders().UpdateStatus(ctx, ord1, "CONFIRMED", "shadow"); err != nil {
		t.Fatalf("Orders.UpdateStatus: %v", err)
	}

	ordMulti := "ord_shm_" + suffix
	if err := reg.Orders().CreateWithOutbox(ctx,
		&Order{ID: ordMulti, CustomerID: "cust_bench", TotalAmount: 6000, Status: "PENDING", IdempotencyKey: ordMulti, CreatedBy: "shadow", UpdatedBy: "shadow"},
		[]*OrderItem{
			{ID: "oi_shm1_" + suffix, OrderID: ordMulti, ItemID: itemID, Quantity: 1, UnitPrice: 2000, CreatedBy: "shadow", UpdatedBy: "shadow"},
			{ID: "oi_shm2_" + suffix, OrderID: ordMulti, ItemID: itemID, Quantity: 2, UnitPrice: 2000, CreatedBy: "shadow", UpdatedBy: "shadow"},
		},
		&OutboxEvent{ID: "evt_shm_" + suffix, AggregateType: "order", AggregateID: ordMulti, EventType: "order.created", Payload: []byte(`{"multi":true}`), Status: "PENDING", CreatedBy: "shadow", UpdatedBy: "shadow"},
	); err != nil {
		t.Fatalf("Orders.CreateWithOutbox (multi): %v", err)
	}

	// 4. Billing CreateInvoice, GetInvoice, CreateJournal, GetJournal
	invID := "inv_sh_" + suffix
	if err := reg.Billing().CreateInvoice(ctx, &Invoice{
		ID: invID, OrderID: ord1, IdempotencyKey: invID, Amount: 2000, Status: "ISSUED", CreatedBy: "shadow", UpdatedBy: "shadow",
	}); err != nil {
		t.Fatalf("Billing.CreateInvoice: %v", err)
	}
	if _, err := reg.Billing().GetInvoice(ctx, invID); err != nil {
		t.Fatalf("Billing.GetInvoice: %v", err)
	}
	jeID := "je_sh_" + suffix
	if err := reg.Billing().CreateJournal(ctx,
		&JournalEntry{ID: jeID, InvoiceID: invID, Description: "shadow je", TotalAmount: 2000, CreatedBy: "shadow", UpdatedBy: "shadow"},
		[]*JournalLine{
			{ID: "jl_sh1_" + suffix, JournalEntryID: jeID, AccountCode: "1100", AccountName: "AR", DebitAmount: 2000, CreatedBy: "shadow", UpdatedBy: "shadow"},
			{ID: "jl_sh2_" + suffix, JournalEntryID: jeID, AccountCode: "4001", AccountName: "Sales", CreditAmount: 2000, CreatedBy: "shadow", UpdatedBy: "shadow"},
		},
	); err != nil {
		t.Fatalf("Billing.CreateJournal: %v", err)
	}
	if _, err := reg.Billing().GetJournal(ctx, jeID); err != nil {
		t.Fatalf("Billing.GetJournal: %v", err)
	}

	// 5. CreateOrderAtomic (PG16 CTE vs LionSQL CTE)
	ordAtomic := "ord_sha_" + suffix
	if _, err := reg.(AtomicOrderExecutor).CreateOrderAtomic(ctx, AtomicOrderRequest{
		ItemID:         itemID,
		Quantity:       2,
		WarehouseID:    "wh_default",
		InvTxID:        "itx_sha_" + suffix,
		OrderID:        ordAtomic,
		OrderItemID:    "oi_sha_" + suffix,
		CustomerID:     "cust_bench",
		UnitPrice:      2000,
		TotalAmount:    4000,
		IdempotencyKey: ordAtomic,
		OutboxEventID:  "evt_sha_" + suffix,
		InvoiceID:      "inv_sha_" + suffix,
		JournalID:      "je_sha_" + suffix,
		DebitLineID:    "jl_sha1_" + suffix,
		CreditLineID:   "jl_sha2_" + suffix,
		Operator:       "shadow",
	}); err != nil {
		t.Fatalf("CreateOrderAtomic: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	t.Logf("Live Shadow Parity Summary: total mismatches = %d", len(mismatches))
	if len(mismatches) > 0 {
		t.Fatalf("detected %d mismatches between PG 16 and LionSQL", len(mismatches))
	}
}
