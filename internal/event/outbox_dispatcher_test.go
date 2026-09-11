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
