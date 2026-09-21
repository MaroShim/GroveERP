package cache

import (
	"context"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/vmihailenco/msgpack/v5"
)

type testItem struct {
	ID        string    `json:"id" msgpack:"id"`
	SKU       string    `json:"sku" msgpack:"sku"`
	Price     int64     `json:"price" msgpack:"price"`
	CreatedAt time.Time `json:"created_at" msgpack:"created_at"`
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
	now := time.Now().Truncate(time.Millisecond)
	item := testItem{ID: "prod_99", SKU: "LAPTOP-OLED", Price: 2500000, CreatedAt: now}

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

	// 4. Get after delete
	var deleted testItem
	foundAfterDel, err := c.Get(ctx, key, &deleted)
	if err != nil {
		t.Fatalf("unexpected error getting deleted key: %v", err)
	}
	if foundAfterDel {
		t.Errorf("expected key to be deleted, but found: %+v", deleted)
	}
}

// BenchmarkSerialization compares Sonic JSON vs MessagePack v5 serialization performance and memory footprint.
func BenchmarkSerialization(b *testing.B) {
	item := testItem{
		ID:        "prod_01J8ABC1234567890DEFGHJKMN",
		SKU:       "LAPTOP-PRO-16-MAX-512GB",
		Price:     3890000,
		CreatedAt: time.Date(2026, 9, 22, 10, 0, 0, 0, time.UTC),
	}

	// Size comparison
	sonicBytes, err := sonic.Marshal(item)
	if err != nil {
		b.Fatalf("sonic marshal failed: %v", err)
	}
	msgpackBytes, err := msgpack.Marshal(item)
	if err != nil {
		b.Fatalf("msgpack marshal failed: %v", err)
	}

	b.Logf("[Payload Size Comparison]")
	b.Logf("  Sonic JSON  : %d bytes (%s)", len(sonicBytes), string(sonicBytes))
	b.Logf("  MsgPack v5  : %d bytes (savings: %.1f%%)", len(msgpackBytes), float64(len(sonicBytes)-len(msgpackBytes))/float64(len(sonicBytes))*100)

	b.Run("Sonic_Marshal", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			data, err := sonic.Marshal(item)
			if err != nil || len(data) == 0 {
				b.Fatal(err)
			}
		}
	})

	b.Run("MsgPack_Marshal", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			data, err := msgpack.Marshal(item)
			if err != nil || len(data) == 0 {
				b.Fatal(err)
			}
		}
	})

	b.Run("Sonic_Unmarshal", func(b *testing.B) {
		b.ReportAllocs()
		var out testItem
		for i := 0; i < b.N; i++ {
			if err := sonic.Unmarshal(sonicBytes, &out); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("MsgPack_Unmarshal", func(b *testing.B) {
		b.ReportAllocs()
		var out testItem
		for i := 0; i < b.N; i++ {
			if err := msgpack.Unmarshal(msgpackBytes, &out); err != nil {
				b.Fatal(err)
			}
		}
	})
}
