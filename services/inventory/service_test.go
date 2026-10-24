package inventory

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/redis/rueidis"
	"grove/internal/cache"
	"grove/internal/db"
	inventoryv1 "grove/kitex_gen/inventory/v1"
)

type mockInventoryRepo struct {
	mu   sync.Mutex
	data map[string]*db.Inventory
}

func newMockInventoryRepo() *mockInventoryRepo {
	return &mockInventoryRepo{data: make(map[string]*db.Inventory)}
}

func (m *mockInventoryRepo) Get(ctx context.Context, itemID string) (*db.Inventory, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.data[itemID]
	if !ok {
		return nil, db.ErrNotFound
	}
	return inv, nil
}

func (m *mockInventoryRepo) Create(ctx context.Context, inv *db.Inventory) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[inv.ItemID] = inv
	return nil
}

func (m *mockInventoryRepo) Reserve(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.data[itemID]
	if !ok {
		return db.ErrNotFound
	}
	if inv.AvailableQuantity < qty {
		return db.ErrInsufficientStock
	}
	inv.ReservedQuantity += qty
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	return nil
}

func (m *mockInventoryRepo) Deduct(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.data[itemID]
	if !ok {
		return db.ErrNotFound
	}
	inv.Quantity -= qty
	inv.ReservedQuantity -= qty
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	return nil
}

func (m *mockInventoryRepo) Release(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.data[itemID]
	if !ok {
		return db.ErrNotFound
	}
	inv.ReservedQuantity -= qty
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	return nil
}

func (m *mockInventoryRepo) Restore(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.data[itemID]
	if !ok {
		return db.ErrNotFound
	}
	inv.Quantity += qty
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	return nil
}

func (m *mockInventoryRepo) List(_ context.Context, limit int32) ([]*db.Inventory, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]*db.Inventory, 0, len(m.data))
	for _, inv := range m.data {
		result = append(result, inv)
		if int32(len(result)) >= limit {
			break
		}
	}
	return result, nil
}

type mockInvCache struct {
	mu   sync.Mutex
	data map[string]any
}

func newMockInvCache() *mockInvCache {
	return &mockInvCache{data: make(map[string]any)}
}

func (m *mockInvCache) Get(ctx context.Context, key string, dest any) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	val, ok := m.data[key]
	if !ok {
		return false, nil
	}
	if inv, ok := val.(*inventoryv1.Inventory); ok {
		if target, ok := dest.(*inventoryv1.Inventory); ok {
			*target = *inv
			return true, nil
		}
	}
	return false, nil
}

func (m *mockInvCache) Set(ctx context.Context, key string, val any, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = val
	return nil
}

func (m *mockInvCache) Delete(ctx context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func (m *mockInvCache) GetOrCompute(ctx context.Context, key string, dest any, ttl time.Duration, computeFn func(ctx context.Context) (any, error)) error {
	found, err := m.Get(ctx, key, dest)
	if err == nil && found {
		return nil
	}
	res, err := computeFn(ctx)
	if err != nil {
		return err
	}
	_ = m.Set(ctx, key, res, ttl)
	bytes, _ := sonic.Marshal(res)
	return sonic.Unmarshal(bytes, dest)
}

func (m *mockInvCache) Stats() cache.Metrics {
	return cache.Metrics{}
}

func (m *mockInvCache) RawClient() rueidis.Client { return nil }
func (m *mockInvCache) Close()                    {}

func TestInventoryService_WithMockCache(t *testing.T) {
	ctx := context.Background()
	repo := newMockInventoryRepo()
	c := newMockInvCache()

	_ = repo.Create(ctx, &db.Inventory{
		ItemID:            "item_cached_1",
		Quantity:          100,
		ReservedQuantity:  0,
		AvailableQuantity: 100,
	})

	svc := NewService(repo, WithCache(c))

	// 1. First GetInventory -> populates cache
	res1, err := svc.GetInventory(ctx, &inventoryv1.GetInventoryRequest{ItemId: "item_cached_1"})
	if err != nil || res1.Inventory.Quantity != 100 {
		t.Fatalf("failed initial get inventory: %v, %+v", err, res1)
	}

	// Verify cache is populated
	var cachedInv inventoryv1.Inventory
	found, _ := c.Get(ctx, "inventory:item_cached_1", &cachedInv)
	if !found || cachedInv.Quantity != 100 {
		t.Fatalf("expected inventory to be cached, got found=%v, inv=%+v", found, cachedInv)
	}

	// 2. Delete from DB repo to prove subsequent Get is served 100% from L1 cache
	delete(repo.data, "item_cached_1")

	res2, err := svc.GetInventory(ctx, &inventoryv1.GetInventoryRequest{ItemId: "item_cached_1"})
	if err != nil || res2.Inventory.Quantity != 100 {
		t.Fatalf("expected L1 cache hit for inventory: %v, %+v", err, res2)
	}
}

func TestInventoryService_LiveDB(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	repo, err := db.NewRepository(ctx, db.DriverPostgres, "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable")
	if err != nil {
		t.Skipf("skipping live db test: %v", err)
		return
	}
	defer repo.Close()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemID := "item_inv_" + suffix

	if err := repo.Items().Create(ctx, &db.Item{
		ID:        itemID,
		SKU:       "SKU-INV-" + suffix,
		Name:      "Inventory Test Item",
		Price:     10000,
		CreatedBy: "tester",
		UpdatedBy: "tester",
	}); err != nil {
		t.Fatalf("failed to create base item: %v", err)
	}

	if err := repo.Inventories().Create(ctx, &db.Inventory{
		ItemID:           itemID,
		Quantity:         50,
		ReservedQuantity: 0,
		CreatedBy:        "tester",
		UpdatedBy:        "tester",
	}); err != nil {
		t.Fatalf("failed to create base inventory: %v", err)
	}

	svc := NewService(repo.Inventories())

	getRes, err := svc.GetInventory(ctx, &inventoryv1.GetInventoryRequest{ItemId: itemID})
	if err != nil {
		t.Fatalf("failed to get inventory: %v", err)
	}
	if getRes.Inventory.Quantity != 50 || getRes.Inventory.AvailableQuantity != 50 {
		t.Errorf("expected 50 qty and avail, got %+v", getRes.Inventory)
	}
}

func TestInventoryService_RestoreStock(t *testing.T) {
	ctx := context.Background()
	repo := newMockInventoryRepo()
	txRepo := &memTxRepo{}
	svc := NewService(repo, WithTransactionRepo(txRepo))

	_ = repo.Create(ctx, &db.Inventory{
		ItemID:            "item_restore_test",
		Quantity:          100,
		ReservedQuantity:  0,
		AvailableQuantity: 100,
	})

	// Reserve 10
	resvRes, err := svc.ReserveStock(ctx, &inventoryv1.ReserveStockRequest{
		ItemId:   "item_restore_test",
		Quantity: 10,
		Operator: "tester",
	})
	if err != nil || !resvRes.Success {
		t.Fatalf("failed to reserve: %v", err)
	}

	// Deduct 10
	deductRes, err := svc.DeductStock(ctx, &inventoryv1.DeductStockRequest{
		ItemId:   "item_restore_test",
		Quantity: 10,
		OrderId:  "ord_restore_1",
		Operator: "tester",
	})
	if err != nil || !deductRes.Success {
		t.Fatalf("failed to deduct: %v", err)
	}

	inv, _ := repo.Get(ctx, "item_restore_test")
	if inv.Quantity != 90 || inv.AvailableQuantity != 90 {
		t.Fatalf("expected 90 after deduction, got %d", inv.Quantity)
	}

	// Restore 10 (Saga compensation)
	restoreRes, err := svc.RestoreStock(ctx, &inventoryv1.RestoreStockRequest{
		ItemId:   "item_restore_test",
		Quantity: 10,
		OrderId:  "ord_restore_1",
		Operator: "tester",
	})
	if err != nil || !restoreRes.Success {
		t.Fatalf("failed to restore stock: %v", err)
	}

	inv, _ = repo.Get(ctx, "item_restore_test")
	if inv.Quantity != 100 || inv.AvailableQuantity != 100 {
		t.Errorf("expected 100 after restoration, got %d (available: %d)", inv.Quantity, inv.AvailableQuantity)
	}
}
