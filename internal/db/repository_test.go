package db

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestRepositoriesE2E(t *testing.T) {
	drivers := []struct {
		name   string
		driver string
		dsn    string
	}{
		{
			name:   "PostgreSQL",
			driver: DriverPostgres,
			dsn:    "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable",
		},
		{
			name:   "MariaDB",
			driver: DriverMariaDB,
			dsn:    "grove:grovepassword@tcp(localhost:3306)/grove_db?parseTime=true",
		},
	}

	for _, d := range drivers {
		t.Run(d.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			repo, err := NewRepository(ctx, d.driver, d.dsn)
			if err != nil {
				t.Skipf("skipping %s test, connection failed: %v", d.name, err)
				return
			}
			defer repo.Close()

			runRepositoryTests(ctx, t, repo)
		})
	}
}

func runRepositoryTests(ctx context.Context, t *testing.T, repo RepositoryRegistry) {
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	// 1. Items Domain Test
	item := &Item{
		ID:        "item_" + suffix,
		SKU:       "SKU-" + suffix,
		Name:      "Test Item " + suffix,
		Price:     15000,
		CreatedBy: "test_user",
		UpdatedBy: "test_user",
	}

	if err := repo.Items().Create(ctx, item); err != nil {
		t.Fatalf("failed to create item: %v", err)
	}

	fetchedItem, err := repo.Items().Get(ctx, item.ID)
	if err != nil {
		t.Fatalf("failed to get item: %v", err)
	}
	if fetchedItem.Name != item.Name || fetchedItem.Price != item.Price {
		t.Errorf("expected item %+v, got %+v", item, fetchedItem)
	}

	bySKU, err := repo.Items().GetBySKU(ctx, item.SKU)
	if err != nil {
		t.Fatalf("failed to get item by SKU: %v", err)
	}
	if bySKU.ID != item.ID {
		t.Errorf("expected id %s, got %s", item.ID, bySKU.ID)
	}

	// Test Duplicate SKU rejection
	dupItem := &Item{
		ID:        "item_dup_" + suffix,
		SKU:       item.SKU,
		Name:      "Duplicate SKU Item",
		Price:     20000,
		CreatedBy: "test_user",
		UpdatedBy: "test_user",
	}
	if err := repo.Items().Create(ctx, dupItem); err != ErrDuplicateKey {
		t.Errorf("expected ErrDuplicateKey, got %v", err)
	}

	// 2. Inventory Domain Test
	inv := &Inventory{
		ItemID:           item.ID,
		Quantity:         100,
		ReservedQuantity: 0,
		CreatedBy:        "test_user",
		UpdatedBy:        "test_user",
	}
	if err := repo.Inventories().Create(ctx, inv); err != nil {
		t.Fatalf("failed to create inventory: %v", err)
	}

	// Reserve 30 units
	if err := repo.Inventories().Reserve(ctx, item.ID, 30, "order_svc"); err != nil {
		t.Fatalf("failed to reserve inventory: %v", err)
	}

	fetchedInv, err := repo.Inventories().Get(ctx, item.ID)
	if err != nil {
		t.Fatalf("failed to get inventory: %v", err)
	}
	if fetchedInv.ReservedQuantity != 30 || fetchedInv.AvailableQuantity != 70 {
		t.Errorf("expected reserved=30 avail=70, got %+v", fetchedInv)
	}

	// Reserve more than available (80 > 70) -> must fail
	if err := repo.Inventories().Reserve(ctx, item.ID, 80, "order_svc"); err != ErrInsufficientStock {
		t.Errorf("expected ErrInsufficientStock on excess reservation, got %v", err)
	}

	// Deduct 20 units
	if err := repo.Inventories().Deduct(ctx, item.ID, 20, "order_svc"); err != nil {
		t.Fatalf("failed to deduct inventory: %v", err)
	}

	afterDeduct, err := repo.Inventories().Get(ctx, item.ID)
	if err != nil {
		t.Fatalf("failed to get inventory after deduct: %v", err)
	}
	if afterDeduct.Quantity != 80 || afterDeduct.ReservedQuantity != 10 {
		t.Errorf("expected qty=80 reserved=10, got %+v", afterDeduct)
	}

	// Release 10 units
	if err := repo.Inventories().Release(ctx, item.ID, 10, "order_svc"); err != nil {
		t.Fatalf("failed to release inventory: %v", err)
	}

	afterRelease, err := repo.Inventories().Get(ctx, item.ID)
	if err != nil {
		t.Fatalf("failed to get inventory after release: %v", err)
	}
	if afterRelease.ReservedQuantity != 0 {
		t.Errorf("expected reserved=0, got %d", afterRelease.ReservedQuantity)
	}

	// 3. Order Domain Test
	order := &Order{
		ID:             "order_" + suffix,
		CustomerID:     "cust_" + suffix,
		TotalAmount:    30000,
		Status:         "PENDING",
		IdempotencyKey: "ik_" + suffix,
		CreatedBy:      "test_user",
		UpdatedBy:      "test_user",
	}
	orderItems := []*OrderItem{
		{
			ID:        "oi_1_" + suffix,
			OrderID:   order.ID,
			ItemID:    item.ID,
			Quantity:  2,
			UnitPrice: 15000,
			CreatedBy: "test_user",
			UpdatedBy: "test_user",
		},
	}

	if err := repo.Orders().Create(ctx, order, orderItems); err != nil {
		t.Fatalf("failed to create order with items: %v", err)
	}

	fetchedOrder, err := repo.Orders().Get(ctx, order.ID)
	if err != nil {
		t.Fatalf("failed to get order: %v", err)
	}
	if fetchedOrder.TotalAmount != 30000 || fetchedOrder.Status != "PENDING" {
		t.Errorf("expected order total=30000 status=PENDING, got %+v", fetchedOrder)
	}

	byIK, err := repo.Orders().GetByIdempotencyKey(ctx, order.IdempotencyKey)
	if err != nil {
		t.Fatalf("failed to get order by idempotency key: %v", err)
	}
	if byIK.ID != order.ID {
		t.Errorf("expected id %s, got %s", order.ID, byIK.ID)
	}

	itemsList, err := repo.Orders().ListItems(ctx, order.ID)
	if err != nil {
		t.Fatalf("failed to list order items: %v", err)
	}
	if len(itemsList) != 1 || itemsList[0].UnitPrice != 15000 {
		t.Errorf("expected 1 order item with unit_price 15000, got %+v", itemsList)
	}

	if err := repo.Orders().UpdateStatus(ctx, order.ID, "CONFIRMED", "system"); err != nil {
		t.Fatalf("failed to update order status: %v", err)
	}

	// 4. Outbox Domain Test
	outboxEvent := &OutboxEvent{
		ID:            "evt_" + suffix,
		AggregateType: "order",
		AggregateID:   order.ID,
		EventType:     "order.created",
		Payload:       []byte(`{"order_id":"` + order.ID + `"}`),
		Status:        "PENDING",
		RetryCount:    0,
		CreatedBy:     "order_svc",
		UpdatedBy:     "order_svc",
	}

	if err := repo.Outbox().Create(ctx, outboxEvent); err != nil {
		t.Fatalf("failed to create outbox event: %v", err)
	}

	pending, err := repo.Outbox().ListPending(ctx, 10)
	if err != nil {
		t.Fatalf("failed to list pending outbox events: %v", err)
	}
	foundPending := false
	for _, p := range pending {
		if p.ID == outboxEvent.ID {
			foundPending = true
			break
		}
	}
	if !foundPending {
		t.Errorf("new outbox event %s not found in pending list", outboxEvent.ID)
	}

	if err := repo.Outbox().MarkPublished(ctx, outboxEvent.ID, "nats_dispatcher"); err != nil {
		t.Fatalf("failed to mark outbox event published: %v", err)
	}
}
