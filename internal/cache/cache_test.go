package cache

import (
	"context"
	"testing"
	"time"
)

type testItem struct {
	ID    string `json:"id"`
	SKU   string `json:"sku"`
	Price int64  `json:"price"`
}

func TestRueidisCache_OfflineFallback(t *testing.T) {
	// Connecting to unavailable port should fail gracefully
	_, err := NewCache(Config{
		Addrs:     []string{"127.0.0.1:54329"},
		EnableCSC: true,
	})
	if err == nil {
		t.Fatal("expected error connecting to non-existent cache server, got nil")
	}
}

func TestRueidisCache_LiveLifecycle(t *testing.T) {
	c, err := NewCache(Config{
		Addrs:       []string{"127.0.0.1:6379"},
		EnableCSC:   true,
		DefaultTTL:  1 * time.Minute,
		L1MaxMemory: 16 * 1024 * 1024,
	})
	if err != nil {
		t.Skipf("skipping live cache test, valkey/redis not reachable: %v", err)
		return
	}
	defer c.Close()

	ctx := context.Background()
	key := "test:item:99"
	item := testItem{ID: "prod_99", SKU: "LAPTOP-OLED", Price: 2500000}

	// 1. Set
	if err := c.Set(ctx, key, item, 30*time.Second); err != nil {
		t.Fatalf("failed to set cache key: %v", err)
	}

	// 2. Get
	var cached testItem
	found, err := c.Get(ctx, key, &cached)
	if err != nil || !found {
		t.Fatalf("expected to find cached item: found=%v, err=%v", found, err)
	}
	if cached.ID != item.ID || cached.SKU != item.SKU || cached.Price != item.Price {
		t.Errorf("mismatched cached item: %+v", cached)
	}

	// 3. Delete
	if err := c.Delete(ctx, key); err != nil {
		t.Fatalf("failed to delete cache key: %v", err)
	}

	// 4. Get after delete (poll deterministically for RESP3 CSC invalidation push notification)
	var deleted testItem
	var foundAfterDel bool
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		foundAfterDel, err = c.Get(ctx, key, &deleted)
		if err != nil {
			t.Fatalf("unexpected error getting deleted key: %v", err)
		}
		if !foundAfterDel {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if foundAfterDel {
		t.Errorf("expected key to be deleted, but found: %+v", deleted)
	}
}
