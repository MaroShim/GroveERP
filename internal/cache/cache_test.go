package cache

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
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
	key := fmt.Sprintf("test:item:%d", time.Now().UnixNano())
	item := testItem{ID: "prod_99", SKU: "LAPTOP-OLED", Price: 2500000}

	// 1. Set
	if err := c.Set(ctx, key, item, 30*time.Second); err != nil {
		t.Fatalf("failed to set cache key: %v", err)
	}

	// 2. First Get -> L2 Hit
	var cached testItem
	found, err := c.Get(ctx, key, &cached)
	if err != nil || !found {
		t.Fatalf("expected to find cached item: found=%v, err=%v", found, err)
	}
	if cached.ID != item.ID || cached.SKU != item.SKU || cached.Price != item.Price {
		t.Errorf("mismatched cached item: %+v", cached)
	}

	// 3. Second Get -> L1 Hit (Zero-Network)
	var cachedL1 testItem
	foundL1, err := c.Get(ctx, key, &cachedL1)
	if err != nil || !foundL1 {
		t.Fatalf("expected to find cached item from L1: found=%v, err=%v", foundL1, err)
	}

	stats := c.Stats()
	if stats.L1Hits < 1 {
		t.Errorf("expected at least 1 L1 hit, got stats: %+v", stats)
	}
	if stats.L1HitRatio() <= 0.0 {
		t.Errorf("expected positive L1 hit ratio, got: %f", stats.L1HitRatio())
	}

	// 4. Delete
	if err := c.Delete(ctx, key); err != nil {
		t.Fatalf("failed to delete cache key: %v", err)
	}

	// 5. Get after delete (poll deterministically for RESP3 CSC invalidation push notification)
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

func TestRueidisCache_DistributedInvalidationHarness(t *testing.T) {
	// Create two distinct client instances simulating Node A and Node B
	invalReceived := make(chan string, 10)
	clientA, err := NewCache(Config{
		Addrs:       []string{"127.0.0.1:6379"},
		EnableCSC:   true,
		DefaultTTL:  5 * time.Minute,
		L1MaxMemory: 16 * 1024 * 1024,
		OnInvalidation: func(k string) {
			select {
			case invalReceived <- k:
			default:
			}
		},
	})
	if err != nil {
		t.Skipf("skipping live distributed invalidation test: %v", err)
		return
	}
	defer clientA.Close()

	clientB, err := NewCache(Config{
		Addrs:       []string{"127.0.0.1:6379"},
		EnableCSC:   true,
		DefaultTTL:  5 * time.Minute,
		L1MaxMemory: 16 * 1024 * 1024,
	})
	if err != nil {
		t.Skipf("skipping live distributed invalidation test: %v", err)
		return
	}
	defer clientB.Close()

	ctx := context.Background()
	testKey := fmt.Sprintf("inval:product:%d", time.Now().UnixNano())

	// Step 1: Client B sets initial value
	initialItem := testItem{ID: "p1", SKU: "ORIGINAL", Price: 1000}
	if err := clientB.Set(ctx, testKey, initialItem, 5*time.Minute); err != nil {
		t.Fatalf("clientB failed to set initial item: %v", err)
	}

	// Step 2: Client A reads key (populating Client A's L1 cache)
	var itemA1 testItem
	found, err := clientA.Get(ctx, testKey, &itemA1)
	if err != nil || !found {
		t.Fatalf("clientA failed to get item: found=%v, err=%v", found, err)
	}
	if itemA1.SKU != "ORIGINAL" {
		t.Fatalf("expected ORIGINAL, got %s", itemA1.SKU)
	}

	// Step 3: Client A reads again -> must hit L1 RAM
	var itemA2 testItem
	found, err = clientA.Get(ctx, testKey, &itemA2)
	if err != nil || !found {
		t.Fatalf("clientA failed to get item on L1: found=%v, err=%v", found, err)
	}
	if clientA.Stats().L1Hits < 1 {
		t.Fatalf("expected clientA L1 hits >= 1, got %+v", clientA.Stats())
	}

	// Step 4: Client B updates the value (simulating write on another node)
	updatedItem := testItem{ID: "p1", SKU: "UPDATED_BY_B", Price: 2000}
	if err := clientB.Set(ctx, testKey, updatedItem, 5*time.Minute); err != nil {
		t.Fatalf("clientB failed to update item: %v", err)
	}

	// Step 5: Wait for RESP3 Invalidation push to invalidate Client A's L1 cache
	select {
	case k := <-invalReceived:
		t.Logf("clientA received invalidation push for key: %s", k)
	case <-time.After(1 * time.Second):
		t.Log("invalidation notification timeout, proceeding with read check")
	}

	// Step 6: Client A reads key -> must immediately see the updated value (Zero Stale Data)
	var itemA3 testItem
	found, err = clientA.Get(ctx, testKey, &itemA3)
	if err != nil || !found {
		t.Fatalf("clientA failed to get updated item: found=%v, err=%v", found, err)
	}
	if itemA3.SKU != "UPDATED_BY_B" || itemA3.Price != 2000 {
		t.Fatalf("clientA returned stale data: %+v (expected UPDATED_BY_B)", itemA3)
	}
}

func TestRueidisCache_SingleflightSuppression(t *testing.T) {
	c, err := NewCache(Config{
		Addrs:       []string{"127.0.0.1:6379"},
		EnableCSC:   true,
		DefaultTTL:  1 * time.Minute,
		L1MaxMemory: 16 * 1024 * 1024,
	})
	if err != nil {
		t.Skipf("skipping live singleflight test: %v", err)
		return
	}
	defer c.Close()

	ctx := context.Background()
	key := fmt.Sprintf("flight:item:%d", time.Now().UnixNano())

	var computeExecutions int64
	computeFn := func(ctx context.Context) (any, error) {
		atomic.AddInt64(&computeExecutions, 1)
		time.Sleep(50 * time.Millisecond) // simulate heavy DB query
		return testItem{ID: "sf_1", SKU: "HEAVY-QUERY", Price: 99000}, nil
	}

	// Launch 30 concurrent goroutines calling GetOrCompute for the same non-cached key
	const concurrency = 30
	var wg sync.WaitGroup
	results := make([]testItem, concurrency)
	errorsList := make([]error, concurrency)

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		idx := i
		go func() {
			defer wg.Done()
			var item testItem
			err := c.GetOrCompute(ctx, key, &item, 1*time.Minute, computeFn)
			results[idx] = item
			errorsList[idx] = err
		}()
	}
	wg.Wait()

	for i, err := range errorsList {
		if err != nil {
			t.Fatalf("goroutine %d failed: %v", i, err)
		}
		if results[i].SKU != "HEAVY-QUERY" {
			t.Fatalf("goroutine %d returned incorrect SKU: %s", i, results[i].SKU)
		}
	}

	// Singleflight must ensure computeFn ran exactly 1 time!
	execs := atomic.LoadInt64(&computeExecutions)
	if execs != 1 {
		t.Fatalf("expected singleflight computeFn to execute exactly 1 time, got %d", execs)
	}

	// Subsequent GetOrCompute call must return from L1 cache without calling computeFn
	var itemPost testItem
	if err := c.GetOrCompute(ctx, key, &itemPost, 1*time.Minute, computeFn); err != nil {
		t.Fatalf("post get failed: %v", err)
	}
	if atomic.LoadInt64(&computeExecutions) != 1 {
		t.Fatalf("computeFn was called again after cache population")
	}
}

func TestMemoryCache_SingleflightAndStats(t *testing.T) {
	c := NewMemoryCache()
	defer c.Close()

	ctx := context.Background()
	key := "test:memory:sf"

	var computeExecutions int64
	computeFn := func(ctx context.Context) (any, error) {
		atomic.AddInt64(&computeExecutions, 1)
		time.Sleep(30 * time.Millisecond)
		return testItem{ID: "mem_1", SKU: "MEM-ITEM", Price: 12000}, nil
	}

	const concurrency = 20
	var wg sync.WaitGroup
	results := make([]testItem, concurrency)

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		idx := i
		go func() {
			defer wg.Done()
			var item testItem
			if err := c.GetOrCompute(ctx, key, &item, 1*time.Minute, computeFn); err != nil {
				t.Errorf("GetOrCompute failed: %v", err)
			}
			results[idx] = item
		}()
	}
	wg.Wait()

	if execs := atomic.LoadInt64(&computeExecutions); execs != 1 {
		t.Fatalf("expected singleflight computeFn to execute 1 time, got %d", execs)
	}

	for i, it := range results {
		if it.SKU != "MEM-ITEM" {
			t.Fatalf("result[%d] invalid SKU: %s", i, it.SKU)
		}
	}

	// Subsequent Get should be L1 hit
	var second testItem
	found, err := c.Get(ctx, key, &second)
	if err != nil || !found {
		t.Fatalf("second get failed: found=%v, err=%v", found, err)
	}

	stats := c.Stats()
	if stats.L1Hits < 1 {
		t.Fatalf("expected at least 1 L1 hit, got: %+v", stats)
	}
	if stats.L1HitRatio() <= 0.0 {
		t.Fatalf("expected positive L1 hit ratio, got %f", stats.L1HitRatio())
	}

	// Delete and verify invalidation metric
	if err := c.Delete(ctx, key); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	if c.Stats().Invalidations != 1 {
		t.Fatalf("expected 1 invalidation, got %d", c.Stats().Invalidations)
	}
}

