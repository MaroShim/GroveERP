package id

import (
	"sync"
	"testing"
	"time"
)

func TestULID_Generation(t *testing.T) {
	// 1. Standard ULID
	uid := New()
	if len(uid) != 26 {
		t.Fatalf("expected ULID length 26, got %d (%s)", len(uid), uid)
	}
	if !IsValid(uid) {
		t.Fatalf("expected valid ULID, got false for %s", uid)
	}

	// 2. Prefixed ULID
	ordID := NewWithPrefix("ord_")
	if len(ordID) != 30 {
		t.Fatalf("expected prefixed ULID length 30, got %d (%s)", len(ordID), ordID)
	}
	if !IsValid(ordID) {
		t.Fatalf("expected valid prefixed ULID, got false for %s", ordID)
	}

	// 3. Timestamp extraction
	now := time.Now()
	tm, err := Time(uid)
	if err != nil {
		t.Fatalf("failed to extract time: %v", err)
	}
	if tm.Before(now.Add(-2*time.Second)) || tm.After(now.Add(2*time.Second)) {
		t.Errorf("extracted time %v differs significantly from now %v", tm, now)
	}
}

func TestULID_MonotonicOrdering(t *testing.T) {
	count := 100
	ids := make([]string, count)
	for i := 0; i < count; i++ {
		ids[i] = New()
	}

	for i := 1; i < count; i++ {
		if ids[i] <= ids[i-1] {
			t.Fatalf("monotonicity violation: id[%d] %s <= id[%d] %s", i, ids[i], i-1, ids[i-1])
		}
	}
}

func TestULID_Concurrency(t *testing.T) {
	var wg sync.WaitGroup
	count := 50
	idMap := sync.Map{}

	for i := 0; i < count; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				uid := NewWithPrefix("test_")
				if _, exists := idMap.LoadOrStore(uid, true); exists {
					t.Errorf("duplicate ULID generated: %s", uid)
				}
			}
		}()
	}

	wg.Wait()
}
