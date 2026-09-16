package cache

import (
	"context"
	"errors"
	"fmt"
	"time"

	"grove/internal/id"
	"github.com/redis/rueidis"
)

var (
	ErrLockAcquireTimeout = errors.New("timed out acquiring distributed lock")
	ErrLockNotHeld        = errors.New("lock is not held or expired")
)

const unlockLua = `
if redis.call("GET", KEYS[1]) == ARGV[1] then
    return redis.call("DEL", KEYS[1])
else
    return 0
end
`

// Locker provides Valkey-based distributed locking for high-concurrency domains (Rule 7).
type Locker struct {
	client     rueidis.Client
	unlockLua  *rueidis.Lua
}

// NewLocker initializes a connection to Valkey/Redis with Client-Side Caching enabled.
func NewLocker(addr string) (*Locker, error) {
	client, err := rueidis.NewClient(rueidis.ClientOption{
		InitAddress: []string{addr},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to valkey at %s: %w", addr, err)
	}

	return &Locker{
		client:    client,
		unlockLua: rueidis.NewLuaScript(unlockLua),
	}, nil
}

// Close terminates the Valkey connection pool.
func (l *Locker) Close() {
	l.client.Close()
}

// Client returns the underlying rueidis client for CSC and custom queries.
func (l *Locker) Client() rueidis.Client {
	return l.client
}

// TryAcquire attempts once to acquire a lock without retrying.
func (l *Locker) TryAcquire(ctx context.Context, key string, ttl time.Duration) (func(), bool, error) {
	lockID := id.NewWithPrefix("lock_")
	cmd := l.client.B().Set().Key(key).Value(lockID).Nx().Px(ttl).Build()
	res := l.client.Do(ctx, cmd)

	if err := res.Error(); err != nil {
		if rueidis.IsRedisNil(err) {
			return nil, false, nil
		}
		return nil, false, err
	}

	unlock := func() {
		_ = l.unlockLua.Exec(context.Background(), l.client, []string{key}, []string{lockID})
	}

	return unlock, true, nil
}

// Acquire retries acquiring the lock with exponential backoff until the context deadline expires.
func (l *Locker) Acquire(ctx context.Context, key string, ttl time.Duration) (func(), error) {
	backoff := 10 * time.Millisecond
	maxBackoff := 100 * time.Millisecond

	for {
		select {
		case <-ctx.Done():
			return nil, ErrLockAcquireTimeout
		default:
		}

		unlock, ok, err := l.TryAcquire(ctx, key, ttl)
		if err != nil {
			return nil, err
		}
		if ok {
			return unlock, nil
		}

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ErrLockAcquireTimeout
		case <-timer.C:
		}

		backoff = backoff * 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

// InventoryItemLockKey generates the canonical lock key for inventory item reservations (Rule 7).
func InventoryItemLockKey(itemID string) string {
	return fmt.Sprintf("lock:inventory:item:%s", itemID)
}
