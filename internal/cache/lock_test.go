package cache

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestValkeyDistributedLock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	locker, err := NewLocker("localhost:6379")
	if err != nil {
		t.Skipf("skipping live valkey test: %v", err)
		return
	}
	defer locker.Close()

	lockKey := "test:lock:" + time.Now().Format("150405.000000")

	// 1. TryAcquire
	unlock, ok, err := locker.TryAcquire(ctx, lockKey, 2*time.Second)
	if err != nil {
		t.Fatalf("failed to try acquire lock: %v", err)
	}
	if !ok {
		t.Fatal("expected lock acquisition to succeed, got false")
	}

	// 2. Second attempt must fail while held
	_, ok2, err := locker.TryAcquire(ctx, lockKey, 2*time.Second)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ok2 {
		t.Fatal("expected second lock acquisition to fail, but succeeded")
	}

	// 3. Release and re-acquire
	unlock()

	unlock3, ok3, err := locker.TryAcquire(ctx, lockKey, 2*time.Second)
	if err != nil {
		t.Fatalf("unexpected error on re-acquire: %v", err)
	}
	if !ok3 {
		t.Fatal("expected lock re-acquisition to succeed after release")
	}
	unlock3()

	// 4. High-concurrency race test: 10 parallel goroutines with mutual exclusion
	concurrency := 10
	var wg sync.WaitGroup
	var activeLocks int32 = 0
	var violations int32 = 0

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			subCtx, subCancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer subCancel()

			unl, err := locker.Acquire(subCtx, lockKey+":contest", 1*time.Second)
			if err != nil {
				return
			}
			defer unl()

			// Check mutual exclusion: only 1 goroutine should hold the lock at any time
			curr := atomic.AddInt32(&activeLocks, 1)
			if curr > 1 {
				atomic.AddInt32(&violations, 1)
			}
			time.Sleep(20 * time.Millisecond)
			atomic.AddInt32(&activeLocks, -1)
		}()
	}

	wg.Wait()

	if violations > 0 {
		t.Fatalf("critical error: detected %d mutual exclusion violations in distributed lock!", violations)
	}
}

func TestValkeyLock_ContextCancellation(t *testing.T) {
	locker, err := NewLocker("localhost:6379")
	if err != nil {
		t.Skipf("skipping live valkey test: %v", err)
		return
	}
	defer locker.Close()

	lockKey := "test:lock:cancel:" + time.Now().Format("150405.000000")
	ctx := context.Background()

	// 1. Hold lock
	unlock, ok, err := locker.TryAcquire(ctx, lockKey, 5*time.Second)
	if err != nil || !ok {
		t.Fatalf("failed to hold initial lock: %v", err)
	}
	defer unlock()

	// 2. Attempt to Acquire with short cancelled context
	cancelCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err = locker.Acquire(cancelCtx, lockKey, 1*time.Second)
	duration := time.Since(start)

	if err != ErrLockAcquireTimeout {
		t.Errorf("expected ErrLockAcquireTimeout, got: %v", err)
	}
	if duration > 200*time.Millisecond {
		t.Errorf("expected immediate context timeout exit, took %v", duration)
	}
}
