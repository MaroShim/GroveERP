package cache

import (
	"context"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bytedance/sonic"
	"github.com/redis/rueidis"
	"golang.org/x/sync/singleflight"
)

// MemoryCache provides an in-memory, thread-safe implementation of Cache with Singleflight protection.
type MemoryCache struct {
	mu            sync.RWMutex
	store         map[string][]byte
	flightGroup   singleflight.Group
	l1Hits        uint64
	l2Hits        uint64
	misses        uint64
	sets          uint64
	deletes       uint64
	invalidations uint64
}

// NewMemoryCache initializes an in-memory cache instance.
func NewMemoryCache() *MemoryCache {
	return &MemoryCache{
		store: make(map[string][]byte),
	}
}

// Get retrieves data from in-memory cache.
func (m *MemoryCache) Get(ctx context.Context, key string, dest any) (bool, error) {
	m.mu.RLock()
	data, exists := m.store[key]
	m.mu.RUnlock()

	if !exists {
		atomic.AddUint64(&m.misses, 1)
		return false, nil
	}

	atomic.AddUint64(&m.l1Hits, 1)
	if err := sonic.Unmarshal(data, dest); err != nil {
		return false, err
	}
	return true, nil
}

// GetOrCompute retrieves data from cache or executes computeFn with Singleflight suppression.
func (m *MemoryCache) GetOrCompute(ctx context.Context, key string, dest any, ttl time.Duration, computeFn func(ctx context.Context) (any, error)) error {
	found, err := m.Get(ctx, key, dest)
	if err == nil && found {
		return nil
	}

	val, err, _ := m.flightGroup.Do(key, func() (any, error) {
		// Double check inside flight
		var recheck any
		destType := reflect.TypeOf(dest)
		if destType != nil && destType.Kind() == reflect.Pointer {
			recheck = reflect.New(destType.Elem()).Interface()
			if f, e := m.Get(ctx, key, recheck); e == nil && f {
				return recheck, nil
			}
		}

		res, computeErr := computeFn(ctx)
		if computeErr != nil {
			return nil, computeErr
		}

		_ = m.Set(ctx, key, res, ttl)
		return res, nil
	})

	if err != nil {
		return err
	}

	if val == dest {
		return nil
	}

	bytes, marshalErr := sonic.Marshal(val)
	if marshalErr != nil {
		return marshalErr
	}
	return sonic.Unmarshal(bytes, dest)
}

// Set stores data in the in-memory map.
func (m *MemoryCache) Set(ctx context.Context, key string, val any, ttl time.Duration) error {
	data, err := sonic.Marshal(val)
	if err != nil {
		return err
	}

	m.mu.Lock()
	m.store[key] = data
	m.mu.Unlock()

	atomic.AddUint64(&m.sets, 1)
	return nil
}

// Delete removes a key from the in-memory map.
func (m *MemoryCache) Delete(ctx context.Context, key string) error {
	m.mu.Lock()
	_, exists := m.store[key]
	if exists {
		delete(m.store, key)
		atomic.AddUint64(&m.invalidations, 1)
	}
	m.mu.Unlock()

	atomic.AddUint64(&m.deletes, 1)
	return nil
}

// Stats returns a snapshot of in-memory cache metrics.
func (m *MemoryCache) Stats() Metrics {
	return Metrics{
		L1Hits:        atomic.LoadUint64(&m.l1Hits),
		L2Hits:        atomic.LoadUint64(&m.l2Hits),
		Misses:        atomic.LoadUint64(&m.misses),
		Sets:          atomic.LoadUint64(&m.sets),
		Deletes:       atomic.LoadUint64(&m.deletes),
		Invalidations: atomic.LoadUint64(&m.invalidations),
	}
}

// RawClient returns nil for in-memory cache.
func (m *MemoryCache) RawClient() rueidis.Client {
	return nil
}

// Close cleans up the in-memory map.
func (m *MemoryCache) Close() {
	m.mu.Lock()
	m.store = make(map[string][]byte)
	m.mu.Unlock()
}
