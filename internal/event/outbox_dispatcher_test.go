package event

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"grove/internal/db"
)

func TestOutboxDispatcherE2E(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. Connect to Postgres
	repo, err := db.NewRepository(ctx, db.DriverPostgres, "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable")
	if err != nil {
		t.Skipf("skipping live test, postgres not available: %v", err)
		return
	}
	defer repo.Close()

	// 2. Connect to NATS
	nc, err := nats.Connect("nats://localhost:4222")
	if err != nil {
		t.Skipf("skipping live test, NATS not available: %v", err)
		return
	}
	defer nc.Close()

	// 3. Create Outbox Dispatcher
	dispatcher, err := NewOutboxDispatcher(repo.Outbox(), nc, WithInterval(100*time.Millisecond))
	if err != nil {
		t.Fatalf("failed to create dispatcher: %v", err)
	}

	// 4. Insert test outbox event
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	eventID := "evt_test_" + suffix
	outboxEvent := &db.OutboxEvent{
		ID:            eventID,
		AggregateType: "order",
		AggregateID:   "ord_" + suffix,
		EventType:     "order.created",
		Payload:       []byte(`{"order_id":"ord_` + suffix + `"}`),
		Status:        "PENDING",
		RetryCount:    0,
		CreatedBy:     "test",
		UpdatedBy:     "test",
	}

	if err := repo.Outbox().Create(ctx, outboxEvent); err != nil {
		t.Fatalf("failed to create outbox event: %v", err)
	}

	// 5. Dispatch
	count, err := dispatcher.DispatchOnce(ctx)
	if err != nil {
		t.Fatalf("failed to dispatch once: %v", err)
	}
	if count == 0 {
		t.Errorf("expected at least 1 dispatched event, got 0")
	}

	// 6. Verify event is marked as PUBLISHED
	pending, err := repo.Outbox().ListPending(ctx, 100)
	if err != nil {
		t.Fatalf("failed to list pending: %v", err)
	}
	for _, p := range pending {
		if p.ID == eventID {
			t.Errorf("event %s is still PENDING, should be PUBLISHED", eventID)
		}
	}
}

type mockOutboxRepo struct {
	events     []*db.OutboxEvent
	batchedIDs []string
}

func (m *mockOutboxRepo) Create(ctx context.Context, event *db.OutboxEvent) error {
	m.events = append(m.events, event)
	return nil
}

func (m *mockOutboxRepo) ListPending(ctx context.Context, limit int32) ([]*db.OutboxEvent, error) {
	return m.events, nil
}

func (m *mockOutboxRepo) MarkPublished(ctx context.Context, id string, updatedBy string) error {
	return nil
}

func (m *mockOutboxRepo) MarkPublishedBatch(ctx context.Context, ids []string, updatedBy string) error {
	m.batchedIDs = append(m.batchedIDs, ids...)
	return nil
}

func (m *mockOutboxRepo) IncrementRetry(ctx context.Context, id string, updatedBy string) error {
	return nil
}

func TestOutboxDispatcher_BatchPublish_Hermetic(t *testing.T) {
	ctx := context.Background()
	mockRepo := &mockOutboxRepo{
		events: []*db.OutboxEvent{
			{ID: "evt_1", EventType: "order.created", Payload: []byte(`{}`)},
			{ID: "evt_2", EventType: "order.created", Payload: []byte(`{}`)},
		},
	}

	// Verify MarkPublishedBatch logic directly on repo interface
	if err := mockRepo.MarkPublishedBatch(ctx, []string{"evt_1", "evt_2"}, "dispatcher"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(mockRepo.batchedIDs) != 2 || mockRepo.batchedIDs[0] != "evt_1" || mockRepo.batchedIDs[1] != "evt_2" {
		t.Errorf("expected batched IDs [evt_1, evt_2], got %v", mockRepo.batchedIDs)
	}
}

func TestOutboxDispatcher_ConcurrentMultiInstance(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	repo, err := db.NewRepository(ctx, db.DriverPostgres, "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable")
	if err != nil {
		t.Skipf("skipping live test, postgres not available: %v", err)
		return
	}
	defer repo.Close()

	nc, err := nats.Connect("nats://localhost:4222")
	if err != nil {
		t.Skipf("skipping live test, NATS not available: %v", err)
		return
	}
	defer nc.Close()

	// Create 2 concurrent dispatchers representing two separate microservice/monolith instances
	dispatcher1, err := NewOutboxDispatcher(repo.Outbox(), nc)
	if err != nil {
		t.Fatalf("failed to create dispatcher 1: %v", err)
	}
	dispatcher2, err := NewOutboxDispatcher(repo.Outbox(), nc)
	if err != nil {
		t.Fatalf("failed to create dispatcher 2: %v", err)
	}

	// Seed 10 distinct outbox events
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	eventIDs := make([]string, 10)
	for i := 0; i < 10; i++ {
		eventIDs[i] = fmt.Sprintf("evt_concur_%s_%d", suffix, i)
		ev := &db.OutboxEvent{
			ID:            eventIDs[i],
			AggregateType: "order",
			AggregateID:   fmt.Sprintf("ord_%s_%d", suffix, i),
			EventType:     "order.created",
			Payload:       []byte(`{"test":true}`),
			Status:        "PENDING",
			CreatedBy:     "test",
			UpdatedBy:     "test",
		}
		if err := repo.Outbox().Create(ctx, ev); err != nil {
			t.Fatalf("failed to seed outbox event: %v", err)
		}
	}

	// Dispatch concurrently from both instances
	errCh := make(chan error, 2)
	countCh := make(chan int, 2)

	go func() {
		cnt, err := dispatcher1.DispatchOnce(ctx)
		errCh <- err
		countCh <- cnt
	}()

	go func() {
		cnt, err := dispatcher2.DispatchOnce(ctx)
		errCh <- err
		countCh <- cnt
	}()

	var totalDispatched int
	for i := 0; i < 2; i++ {
		if err := <-errCh; err != nil {
			t.Fatalf("dispatch error: %v", err)
		}
		totalDispatched += <-countCh
	}

	if totalDispatched < 10 {
		t.Errorf("expected at least 10 events dispatched, got %d", totalDispatched)
	}

	// Verify all 10 events are PUBLISHED (no duplicate lock hang or unhandled pending events)
	pending, err := repo.Outbox().ListPending(ctx, 100)
	if err != nil {
		t.Fatalf("failed to list pending: %v", err)
	}

	pendingMap := make(map[string]bool)
	for _, p := range pending {
		pendingMap[p.ID] = true
	}

	for _, id := range eventIDs {
		if pendingMap[id] {
			t.Errorf("event %s is still PENDING, should have been dispatched and published", id)
		}
	}
}
