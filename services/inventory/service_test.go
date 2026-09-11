package inventory

import (
	"context"
	"fmt"
	"testing"
	"time"

	"grove/internal/cache"
	"grove/internal/db"
	inventoryv1 "grove/kitex_gen/inventory/v1"
)

func TestInventoryService(t *testing.T) {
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

	// Create item first for foreign key constraint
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

	// Initialize inventory with 50 units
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

	// 1. Get Inventory
	getRes, err := svc.GetInventory(ctx, &inventoryv1.GetInventoryRequest{ItemId: itemID})
	if err != nil {
		t.Fatalf("failed to get inventory: %v", err)
	}
	if getRes.Inventory.Quantity != 50 || getRes.Inventory.AvailableQuantity != 50 {
		t.Errorf("expected 50 qty and avail, got %+v", getRes.Inventory)
	}

	// 2. Reserve Stock (15 units)
	resvRes, err := svc.ReserveStock(ctx, &inventoryv1.ReserveStockRequest{
		ItemId:   itemID,
		Quantity: 15,
		OrderId:  "order_test_1",
		Operator: "order_svc",
	})
	if err != nil {
		t.Fatalf("failed to reserve stock: %v", err)
	}
	if !resvRes.Success || resvRes.RemainingAvailable != 35 {
		t.Errorf("expected success=true remaining=35, got %+v", resvRes)
	}

	// 3. Excess Reserve Stock (40 units > 35 available) -> should fail gracefully
	excessRes, err := svc.ReserveStock(ctx, &inventoryv1.ReserveStockRequest{
		ItemId:   itemID,
		Quantity: 40,
		OrderId:  "order_test_2",
		Operator: "order_svc",
	})
	if err != nil {
		t.Fatalf("unexpected error on excess reserve: %v", err)
	}
	if excessRes.Success {
		t.Errorf("expected excess reservation to fail, but got success")
	}

	// 4. Deduct Stock (10 units)
	deductRes, err := svc.DeductStock(ctx, &inventoryv1.DeductStockRequest{
		ItemId:   itemID,
		Quantity: 10,
		OrderId:  "order_test_1",
		Operator: "order_svc",
	})
	if err != nil {
		t.Fatalf("failed to deduct stock: %v", err)
	}
	if !deductRes.Success || deductRes.RemainingQuantity != 40 {
		t.Errorf("expected success=true remaining=40, got %+v", deductRes)
	}

	// 5. Release Stock (5 remaining reserved units)
	relRes, err := svc.ReleaseStock(ctx, &inventoryv1.ReleaseStockRequest{
		ItemId:   itemID,
		Quantity: 5,
		OrderId:  "order_test_1",
		Operator: "order_svc",
	})
	if err != nil {
		t.Fatalf("failed to release stock: %v", err)
	}
	if !relRes.Success || relRes.RemainingAvailable != 40 {
		t.Errorf("expected success=true remaining=40, got %+v", relRes)
	}
}

func TestInventoryServiceWithValkeyLock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	repo, err := db.NewRepository(ctx, db.DriverPostgres, "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable")
	if err != nil {
		t.Skipf("skipping live db test: %v", err)
		return
	}
	defer repo.Close()

	locker, err := cache.NewLocker("localhost:6379")
	if err != nil {
		t.Skipf("skipping live valkey test: %v", err)
		return
	}
	defer locker.Close()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemID := "item_lock_" + suffix

	// Seed item and 100 units of stock
	if err := repo.Items().Create(ctx, &db.Item{
		ID:        itemID,
		SKU:       "SKU-LOCK-" + suffix,
		Name:      "Locked Item",
		Price:     5000,
		CreatedBy: "tester",
		UpdatedBy: "tester",
	}); err != nil {
		t.Fatalf("failed to create base item: %v", err)
	}

	if err := repo.Inventories().Create(ctx, &db.Inventory{
		ItemID:           itemID,
		Quantity:         100,
		ReservedQuantity: 0,
		CreatedBy:        "tester",
		UpdatedBy:        "tester",
	}); err != nil {
		t.Fatalf("failed to create base inventory: %v", err)
	}

	svc := NewService(repo.Inventories(), WithLocker(locker))

	// Reserve 25 units under lock
	res, err := svc.ReserveStock(ctx, &inventoryv1.ReserveStockRequest{
		ItemId:   itemID,
		Quantity: 25,
		OrderId:  "ord_lock_1",
		Operator: "tester",
	})
	if err != nil {
		t.Fatalf("failed to reserve stock under lock: %v", err)
	}
	if !res.Success || res.RemainingAvailable != 75 {
		t.Errorf("expected 75 remaining, got %+v", res)
	}
}
