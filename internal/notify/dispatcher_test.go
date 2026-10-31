package notify

import (
	"context"
	"testing"
)

func TestMemoryDispatcher_PublishAndList(t *testing.T) {
	d := NewMemoryDispatcher(3) // Cap at 3 for bounded buffer test

	ctx := context.Background()

	// 1. Publish 2 notifications
	_ = d.Publish(ctx, Notification{Type: "ORDER", Message: "Order 1 created"})
	_ = d.Publish(ctx, Notification{Type: "ORDER", Message: "Order 2 created"})

	list := d.ListRecent(10)
	if len(list) != 2 {
		t.Fatalf("expected 2 notifications, got %d", len(list))
	}
	if list[0].Message != "Order 2 created" {
		t.Errorf("expected newest first, got %s", list[0].Message)
	}

	// 2. Publish 2 more -> total 4, capacity 3 -> oldest should be evicted
	_ = d.Publish(ctx, Notification{Type: "INVENTORY", Message: "Order 3 created"})
	_ = d.Publish(ctx, Notification{Type: "FINANCE", Message: "Order 4 created"})

	list = d.ListRecent(10)
	if len(list) != 3 {
		t.Fatalf("expected 3 notifications after capacity eviction, got %d", len(list))
	}
	if list[0].Message != "Order 4 created" || list[2].Message != "Order 2 created" {
		t.Errorf("unexpected buffer order: %+v", list)
	}
}

func TestMemoryDispatcher_SubscriberFanOut(t *testing.T) {
	d := NewMemoryDispatcher(10)
	ch := make(chan Notification, 5)
	unsub := d.Subscribe(ch)
	defer unsub()

	ctx := context.Background()
	_ = d.Publish(ctx, Notification{Type: "HRM", Message: "Employee onboarded"})

	select {
	case n := <-ch:
		if n.Message != "Employee onboarded" || n.ID == "" {
			t.Errorf("unexpected notification received: %+v", n)
		}
	default:
		t.Fatal("expected notification in subscriber channel")
	}

	// Test unsubscribe
	unsub()
	_ = d.Publish(ctx, Notification{Type: "SYSTEM", Message: "System updated"})

	select {
	case n := <-ch:
		t.Fatalf("unexpected notification received after unsubscribe: %+v", n)
	default:
		// OK
	}
}
