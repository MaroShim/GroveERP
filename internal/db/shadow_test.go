package db

import (
	"context"
	"errors"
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
