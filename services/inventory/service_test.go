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

func (m *mockInventoryRepo) Restock(ctx context.Context, itemID, warehouseID string, qty int32, updatedBy string) (*db.Inventory, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.data[itemID]
	if !ok {
		inv = &db.Inventory{
			ItemID:               itemID,
			WarehouseID:          warehouseID,
			Quantity:             qty,
			ReservedQuantity:     0,
			AvailableQuantity:    qty,
			SafetyStockThreshold: 10,
			CreatedAt:            time.Now(),
			CreatedBy:            updatedBy,
			UpdatedAt:            time.Now(),
			UpdatedBy:            updatedBy,
		}
		m.data[itemID] = inv
		return inv, nil
	}
	inv.Quantity += qty
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	if warehouseID != "" {
		inv.WarehouseID = warehouseID
	}
	return inv, nil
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

type mockWarehouseRepo struct {
	mu     sync.Mutex
	data   map[string]*db.Warehouse
	byCode map[string]*db.Warehouse
}

func newMockWarehouseRepo() *mockWarehouseRepo {
	return &mockWarehouseRepo{
		data:   make(map[string]*db.Warehouse),
		byCode: make(map[string]*db.Warehouse),
	}
}

func (m *mockWarehouseRepo) Get(ctx context.Context, id string) (*db.Warehouse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.data[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	return w, nil
}

func (m *mockWarehouseRepo) GetByCode(ctx context.Context, code string) (*db.Warehouse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.byCode[code]
	if !ok {
		return nil, db.ErrNotFound
	}
	return w, nil
}

func (m *mockWarehouseRepo) List(ctx context.Context, limit, offset int32) ([]*db.Warehouse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	res := make([]*db.Warehouse, 0, len(m.data))
	for _, w := range m.data {
		res = append(res, w)
	}
	return res, nil
}

func (m *mockWarehouseRepo) Create(ctx context.Context, w *db.Warehouse) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.byCode[w.Code]; exists {
		return db.ErrDuplicateKey
	}
	m.data[w.ID] = w
	m.byCode[w.Code] = w
	return nil
}

func TestInventoryService_Restock_And_LowStock(t *testing.T) {
	ctx := context.Background()
	repo := newMockInventoryRepo()
	txRepo := &memTxRepo{}
	svc := NewService(repo, WithTransactionRepo(txRepo))

	// Initial setup: quantity 15, safety threshold 10
	_ = repo.Create(ctx, &db.Inventory{
		ItemID:               "item_restock_test",
		WarehouseID:          "wh_default",
		Quantity:             15,
		ReservedQuantity:     0,
		AvailableQuantity:    15,
		SafetyStockThreshold: 10,
	})

	// Reserve 6, then Deduct 6 -> Available 9 <= 10 -> Low stock triggered!
	_, err := svc.ReserveStock(ctx, &inventoryv1.ReserveStockRequest{
		ItemId:   "item_restock_test",
		Quantity: 6,
		Operator: "tester",
	})
	if err != nil {
		t.Fatalf("reserve failed: %v", err)
	}

	deductRes, err := svc.DeductStock(ctx, &inventoryv1.DeductStockRequest{
		ItemId:   "item_restock_test",
		Quantity: 6,
		OrderId:  "ord_low_1",
		Operator: "tester",
	})
	if err != nil || !deductRes.Success {
		t.Fatalf("deduct failed: %v", err)
	}
	if !deductRes.LowStockTriggered {
		t.Errorf("expected low_stock_triggered true when available 9 <= safety stock 10")
	}

	// Verify GetInventory reports is_low_stock = true
	getRes, err := svc.GetInventory(ctx, &inventoryv1.GetInventoryRequest{ItemId: "item_restock_test"})
	if err != nil || getRes.Inventory == nil {
		t.Fatalf("get inventory failed: %v", err)
	}
	if !getRes.Inventory.IsLowStock {
		t.Errorf("expected IsLowStock true in proto inventory")
	}

	// Restock +50 units
	restockRes, err := svc.Restock(ctx, &inventoryv1.RestockRequest{
		ItemId:      "item_restock_test",
		Quantity:    50,
		WarehouseId: "wh_default",
		Operator:    "tester",
	})
	if err != nil || !restockRes.Success {
		t.Fatalf("restock failed: %v", err)
	}
	if restockRes.Inventory.Quantity != 59 {
		t.Errorf("expected quantity 59 after restock, got %d", restockRes.Inventory.Quantity)
	}
	if restockRes.Inventory.IsLowStock {
		t.Errorf("expected IsLowStock false after restock")
	}
}

func TestInventoryService_Warehouse_CRUD(t *testing.T) {
	ctx := context.Background()
	repo := newMockInventoryRepo()
	whRepo := newMockWarehouseRepo()
	svc := NewService(repo, WithWarehouseRepo(whRepo))

	// Create warehouse
	created, err := svc.CreateWarehouse(ctx, &inventoryv1.CreateWarehouseRequest{
		Code:      "WH-BUSAN-01",
		Name:      "Busan Port Terminal",
		Location:  "Busan Central",
		CreatedBy: "admin",
	})
	if err != nil || created.Warehouse == nil {
		t.Fatalf("failed to create warehouse: %v", err)
	}
	if created.Warehouse.Code != "WH-BUSAN-01" {
		t.Errorf("expected code WH-BUSAN-01, got %s", created.Warehouse.Code)
	}

	// List warehouses
	list, err := svc.ListWarehouses(ctx, &inventoryv1.ListWarehousesRequest{Limit: 10})
	if err != nil || len(list.Warehouses) != 1 {
		t.Fatalf("expected 1 warehouse, got %d (err: %v)", len(list.GetWarehouses()), err)
	}
}

func TestInventoryService_TransferStock(t *testing.T) {
	ctx := context.Background()
	repo := newMockInventoryRepo()
	txRepo := &memTxRepo{}
	svc := NewService(repo, WithTransactionRepo(txRepo))

	// Initial inventory at wh_default
	_ = repo.Create(ctx, &db.Inventory{
		ItemID:            "item_xfer",
		WarehouseID:       "wh_default",
		Quantity:          100,
		AvailableQuantity: 100,
	})

	// 1. Invalid transfer: insufficient stock
	_, err := svc.TransferStock(ctx, &inventoryv1.TransferStockRequest{
		ItemId:          "item_xfer",
		Quantity:        200,
		FromWarehouseId: "wh_default",
		ToWarehouseId:   "wh_busan",
	})
	if err == nil {
		t.Fatal("expected error for insufficient stock on transfer")
	}

	// 2. Same warehouse transfer
	_, err = svc.TransferStock(ctx, &inventoryv1.TransferStockRequest{
		ItemId:          "item_xfer",
		Quantity:        20,
		FromWarehouseId: "wh_default",
		ToWarehouseId:   "wh_default",
	})
	if err == nil {
		t.Fatal("expected error for same warehouse transfer")
	}

	// 3. Valid transfer of 30 units from wh_default to wh_busan
	res, err := svc.TransferStock(ctx, &inventoryv1.TransferStockRequest{
		ItemId:          "item_xfer",
		Quantity:        30,
		FromWarehouseId: "wh_default",
		ToWarehouseId:   "wh_busan",
		Operator:        "admin",
	})
	if err != nil || !res.Success {
		t.Fatalf("transfer failed: %v", err)
	}

	// Verify warehouse location updated
	inv, err := repo.Get(ctx, "item_xfer")
	if err != nil {
		t.Fatalf("get inventory failed: %v", err)
	}
	if inv.WarehouseID != "wh_busan" {
		t.Errorf("expected warehouse_id wh_busan, got %s", inv.WarehouseID)
	}

	// Verify transactions logged
	txRepo.mu.Lock()
	defer txRepo.mu.Unlock()
	if len(txRepo.txs) != 2 {
		t.Errorf("expected 2 transaction logs, got %d", len(txRepo.txs))
	}
}
