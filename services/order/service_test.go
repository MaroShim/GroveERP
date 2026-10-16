package order

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"grove/internal/db"
	orderv1 "grove/kitex_gen/order/v1"
)

type mockOrderRepo struct {
	mu     sync.Mutex
	orders map[string]*db.Order
	items  map[string][]*db.OrderItem
	keys   map[string]*db.Order
}

func newMockOrderRepo() *mockOrderRepo {
	return &mockOrderRepo{
		orders: make(map[string]*db.Order),
		items:  make(map[string][]*db.OrderItem),
		keys:   make(map[string]*db.Order),
	}
}

func (m *mockOrderRepo) Create(ctx context.Context, order *db.Order, items []*db.OrderItem) error {
	return m.CreateWithOutbox(ctx, order, items, nil)
}

func (m *mockOrderRepo) CreateWithOutbox(ctx context.Context, order *db.Order, items []*db.OrderItem, outbox *db.OutboxEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if order.IdempotencyKey != "" {
		if _, exists := m.keys[order.IdempotencyKey]; exists {
			return db.ErrDuplicateKey
		}
		m.keys[order.IdempotencyKey] = order
	}

	m.orders[order.ID] = order
	m.items[order.ID] = items
	return nil
}

func (m *mockOrderRepo) Get(ctx context.Context, id string) (*db.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ord, ok := m.orders[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	return ord, nil
}

func (m *mockOrderRepo) GetByIdempotencyKey(ctx context.Context, key string) (*db.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ord, ok := m.keys[key]
	if !ok {
		return nil, db.ErrNotFound
	}
	return ord, nil
}

func (m *mockOrderRepo) ListRecent(ctx context.Context, limit, offset int32) ([]*db.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var res []*db.Order
	for _, ord := range m.orders {
		res = append(res, ord)
	}
	return res, nil
}

func (m *mockOrderRepo) ListByCustomer(ctx context.Context, customerID string, limit, offset int32) ([]*db.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var res []*db.Order
	for _, ord := range m.orders {
		if ord.CustomerID == customerID {
			res = append(res, ord)
		}
	}
	return res, nil
}

func (m *mockOrderRepo) ListItems(ctx context.Context, orderID string) ([]*db.OrderItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.items[orderID], nil
}

func (m *mockOrderRepo) UpdateStatus(ctx context.Context, id string, status string, updatedBy string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ord, ok := m.orders[id]
	if !ok {
		return db.ErrNotFound
	}
	ord.Status = status
	ord.UpdatedBy = updatedBy
	return nil
}

type mockOutboxRepo struct {
	mu     sync.Mutex
	events map[string]*db.OutboxEvent
}

func newMockOutboxRepo() *mockOutboxRepo {
	return &mockOutboxRepo{events: make(map[string]*db.OutboxEvent)}
}

func (m *mockOutboxRepo) Create(ctx context.Context, event *db.OutboxEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events[event.ID] = event
	return nil
}

func (m *mockOutboxRepo) ListPending(ctx context.Context, limit int32) ([]*db.OutboxEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var res []*db.OutboxEvent
	for _, ev := range m.events {
		if ev.Status == "PENDING" {
			res = append(res, ev)
		}
	}
	return res, nil
}

func (m *mockOutboxRepo) MarkPublished(ctx context.Context, id string, updatedBy string) error {
	return nil
}

func (m *mockOutboxRepo) MarkPublishedBatch(ctx context.Context, ids []string, updatedBy string) error {
	return nil
}

func (m *mockOutboxRepo) IncrementRetry(ctx context.Context, id string, updatedBy string) error {
	return nil
}

func TestOrderService_AtomicCreateWithOutbox(t *testing.T) {
	ctx := context.Background()
	orderRepo := newMockOrderRepo()
	outboxRepo := newMockOutboxRepo()

	svc := NewService(orderRepo, outboxRepo)

	req := &orderv1.CreateOrderRequest{
		CustomerId: "cust_atomic_1",
		Items: []*orderv1.CreateOrderItemInput{
			{ItemId: "item_a", Quantity: 2, UnitPrice: 15000},
			{ItemId: "item_b", Quantity: 1, UnitPrice: 30000},
		},
		IdempotencyKey: "ik_atomic_99",
		Operator:       "unit_tester",
	}

	res, err := svc.CreateOrder(ctx, req)
	if err != nil {
		t.Fatalf("failed to create order: %v", err)
	}

	if res.Order.TotalAmount != 60000 {
		t.Errorf("expected total amount 60000, got %d", res.Order.TotalAmount)
	}
	if len(res.Order.Items) != 2 {
		t.Errorf("expected 2 items, got %d", len(res.Order.Items))
	}

	// Verify order was saved
	ord, err := orderRepo.Get(ctx, res.Order.Id)
	if err != nil || ord.CustomerID != "cust_atomic_1" {
		t.Errorf("expected saved order, got err=%v, ord=%+v", err, ord)
	}

	// Verify idempotency
	res2, err := svc.CreateOrder(ctx, req)
	if err != nil {
		t.Fatalf("failed idempotent create: %v", err)
	}
	if res2.Order.Id != res.Order.Id {
		t.Errorf("expected same order id %s, got %s", res.Order.Id, res2.Order.Id)
	}
}

func TestOrderService_LiveDB(t *testing.T) {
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
}

func TestListOrders_RecentAndCustomer(t *testing.T) {
	ctx := context.Background()
	orderRepo := newMockOrderRepo()
	outboxRepo := newMockOutboxRepo()
	svc := NewService(orderRepo, outboxRepo)

	// Create 2 orders for cust_a and 1 for cust_b
	_ = orderRepo.Create(ctx, &db.Order{ID: "ord_1", CustomerID: "cust_a", TotalAmount: 1000, Status: "PENDING"}, nil)
	_ = orderRepo.Create(ctx, &db.Order{ID: "ord_2", CustomerID: "cust_a", TotalAmount: 2000, Status: "PENDING"}, nil)
	_ = orderRepo.Create(ctx, &db.Order{ID: "ord_3", CustomerID: "cust_b", TotalAmount: 3000, Status: "PENDING"}, nil)

	// 1. List Recent (all orders when CustomerId is empty)
	allRes, err := svc.ListOrders(ctx, &orderv1.ListOrdersRequest{Limit: 10})
	if err != nil {
		t.Fatalf("ListOrders recent failed: %v", err)
	}
	if len(allRes.Orders) != 3 {
		t.Errorf("expected 3 recent orders, got %d", len(allRes.Orders))
	}

	// 2. List By Customer
	custRes, err := svc.ListOrders(ctx, &orderv1.ListOrdersRequest{CustomerId: "cust_a", Limit: 10})
	if err != nil {
		t.Fatalf("ListOrders by customer failed: %v", err)
	}
	if len(custRes.Orders) != 2 {
		t.Errorf("expected 2 orders for cust_a, got %d", len(custRes.Orders))
	}
}

func TestCancelOrder(t *testing.T) {
	ctx := context.Background()
	orderRepo := newMockOrderRepo()
	outboxRepo := newMockOutboxRepo()
	svc := NewService(orderRepo, outboxRepo)

	// Setup order with item
	order := &db.Order{
		ID:          "ord_cancel_1",
		CustomerID:  "cust_test",
		TotalAmount: 50000,
		Status:      "CONFIRMED",
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	items := []*db.OrderItem{
		{
			ID:        "item_line_1",
			OrderID:   order.ID,
			ItemID:    "item_aeron",
			Quantity:  1,
			UnitPrice: 50000,
		},
	}
	_ = orderRepo.Create(ctx, order, items)

	// 1. Cancel existing confirmed order
	cancelRes, err := svc.CancelOrder(ctx, &orderv1.CancelOrderRequest{
		Id:       order.ID,
		Reason:   "customer_request",
		Operator: "test_operator",
	})
	if err != nil {
		t.Fatalf("unexpected cancel error: %v", err)
	}
	if cancelRes.Order.Status != "CANCELLED" {
		t.Errorf("expected status CANCELLED, got %s", cancelRes.Order.Status)
	}

	// Verify order status in repo
	updated, err := orderRepo.Get(ctx, order.ID)
	if err != nil {
		t.Fatalf("failed to fetch updated order: %v", err)
	}
	if updated.Status != "CANCELLED" {
		t.Errorf("expected repo status CANCELLED, got %s", updated.Status)
	}

	// Verify outbox event created
	pendingEvents, err := outboxRepo.ListPending(ctx, 10)
	if err != nil {
		t.Fatalf("failed to list pending outbox: %v", err)
	}
	var cancelEvt *db.OutboxEvent
	for _, ev := range pendingEvents {
		if ev.AggregateID == order.ID && ev.EventType == "order.cancelled" {
			cancelEvt = ev
			break
		}
	}
	if cancelEvt == nil {
		t.Fatalf("expected order.cancelled outbox event for order %s", order.ID)
	}

	// 2. Already cancelled order returns error
	_, err = svc.CancelOrder(ctx, &orderv1.CancelOrderRequest{
		Id:       order.ID,
		Reason:   "duplicate_cancellation",
		Operator: "test_operator",
	})
	if err == nil {
		t.Fatalf("expected error when cancelling already cancelled order, got nil")
	}

	// 3. Non-existent order returns error
	_, err = svc.CancelOrder(ctx, &orderv1.CancelOrderRequest{
		Id:       "ord_non_existent",
		Reason:   "invalid",
		Operator: "test_operator",
	})
	if err == nil {
		t.Fatalf("expected error when cancelling non-existent order, got nil")
	}
}
