package order

import (
	"context"
	"fmt"
	"testing"
	"time"

	"grove/internal/db"
	orderv1 "grove/kitex_gen/order/v1"
)

func TestOrderService(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	repo, err := db.NewRepository(ctx, db.DriverPostgres, "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable")
	if err != nil {
		t.Skipf("skipping live db test: %v", err)
		return
	}
	defer repo.Close()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemID := "item_ord_" + suffix

	// Create item for foreign key constraint
	if err := repo.Items().Create(ctx, &db.Item{
		ID:        itemID,
		SKU:       "SKU-ORD-" + suffix,
		Name:      "Order Test Item",
		Price:     12000,
		CreatedBy: "tester",
		UpdatedBy: "tester",
	}); err != nil {
		t.Fatalf("failed to create item: %v", err)
	}

	svc := NewService(repo.Orders(), repo.Outbox())

	customerID := "cust_" + suffix
	idempotencyKey := "ik_order_" + suffix

	// 1. Create Order
	createReq := &orderv1.CreateOrderRequest{
		CustomerId: customerID,
		Items: []*orderv1.CreateOrderItemInput{
			{
				ItemId:    itemID,
				Quantity:  3,
				UnitPrice: 12000,
			},
		},
		IdempotencyKey: idempotencyKey,
		Operator:       "checkout_svc",
	}

	res1, err := svc.CreateOrder(ctx, createReq)
	if err != nil {
		t.Fatalf("failed to create order: %v", err)
	}
	if res1.Order.TotalAmount != 36000 {
		t.Errorf("expected total 36000, got %d", res1.Order.TotalAmount)
	}
	if len(res1.Order.Items) != 1 {
		t.Errorf("expected 1 order item, got %d", len(res1.Order.Items))
	}

	// 2. Idempotent Retry with same key -> should return the same order
	res2, err := svc.CreateOrder(ctx, createReq)
	if err != nil {
		t.Fatalf("failed idempotent retry: %v", err)
	}
	if res2.Order.Id != res1.Order.Id {
		t.Errorf("expected same order id %s, got %s", res1.Order.Id, res2.Order.Id)
	}

	// 3. Get Order
	getRes, err := svc.GetOrder(ctx, &orderv1.GetOrderRequest{Id: res1.Order.Id})
	if err != nil {
		t.Fatalf("failed to get order: %v", err)
	}
	if getRes.Order.CustomerId != customerID {
		t.Errorf("expected customer %s, got %s", customerID, getRes.Order.CustomerId)
	}

	// 4. List Orders by Customer
	listRes, err := svc.ListOrders(ctx, &orderv1.ListOrdersRequest{CustomerId: customerID})
	if err != nil {
		t.Fatalf("failed to list orders: %v", err)
	}
	if len(listRes.Orders) != 1 {
		t.Errorf("expected 1 order for customer, got %d", len(listRes.Orders))
	}
}
