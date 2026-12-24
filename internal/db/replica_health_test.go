package db

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestReplicaHealthRing_SkipUnhealthyAndRecover(t *testing.T) {
	now := time.Unix(1000, 0)
	ring := newReplicaHealthRing(2)
	ring.cooldown = 10 * time.Second
	ring.nowFn = func() time.Time { return now }

	// Both healthy: round-robin returns 0 or 1
	idx := ring.Next(func(int) bool { return false })
	if idx != 0 && idx != 1 {
		t.Fatalf("expected index 0 or 1, got %d", idx)
	}

	// Mark replica 0 unhealthy: Next must only return 1
	ring.MarkUnhealthy(0)
	for i := 0; i < 4; i++ {
		if got := ring.Next(func(int) bool { return false }); got != 1 {
			t.Fatalf("expected replica 1 while replica 0 is unhealthy, got %d", got)
		}
	}

	// Mark replica 1 unhealthy too: Next must return -1 (triggering Master fallback)
	ring.MarkUnhealthy(1)
	if got := ring.Next(func(int) bool { return false }); got != -1 {
		t.Fatalf("expected -1 when all replicas unhealthy, got %d", got)
	}

	// Advance clock past cooldown: replicas recover automatically
	now = now.Add(11 * time.Second)
	if got := ring.Next(func(int) bool { return false }); got < 0 {
		t.Fatalf("expected replica recovery after cooldown, got %d", got)
	}
}

func TestExecWithMasterFallback(t *testing.T) {
	ring := newReplicaHealthRing(2)
	ctx := context.Background()

	// 1. Replica runtime failure -> marks unhealthy and falls back to master
	masterCalls := 0
	val, err := ExecWithMasterFallback(
		ctx,
		ring,
		func(int) bool { return false },
		func(err error) bool { return errors.Is(err, ErrNotFound) },
		func(idx int) (string, error) {
			return "", errors.New("connection reset by peer")
		},
		func() (string, error) {
			masterCalls++
			return "from_master", nil
		},
	)
	if err != nil || val != "from_master" || masterCalls != 1 {
		t.Fatalf("expected master fallback, got val=%q err=%v masterCalls=%d", val, err, masterCalls)
	}

	// 2. ErrNotFound on healthy replica -> must NOT fall back to master
	masterCalls = 0
	_, err = ExecWithMasterFallback(
		ctx,
		ring,
		func(int) bool { return false },
		func(err error) bool { return errors.Is(err, ErrNotFound) },
		func(idx int) (string, error) {
			return "", ErrNotFound
		},
		func() (string, error) {
			masterCalls++
			return "from_master", nil
		},
	)
	if !errors.Is(err, ErrNotFound) || masterCalls != 0 {
		t.Fatalf("expected ErrNotFound without master fallback, got err=%v masterCalls=%d", err, masterCalls)
	}

	// 3. WithReadFromMaster -> bypasses replicas directly to master
	masterCalls = 0
	val, err = ExecWithMasterFallback(
		WithReadFromMaster(ctx),
		ring,
		func(int) bool { return false },
		nil,
		func(idx int) (string, error) {
			t.Fatal("replica must not be called when WithReadFromMaster is set")
			return "", nil
		},
		func() (string, error) {
			masterCalls++
			return "strict_master", nil
		},
	)
	if err != nil || val != "strict_master" || masterCalls != 1 {
		t.Fatalf("expected strict_master, got val=%q err=%v masterCalls=%d", val, err, masterCalls)
	}
}
