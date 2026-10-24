package cache

import (
	"context"
	"fmt"
	"reflect"
	"sync/atomic"
	"time"

	"github.com/bytedance/sonic"
	"github.com/redis/rueidis"
	"golang.org/x/sync/singleflight"
)

// Metrics records Client-Side Caching (L1) and Valkey (L2) operation statistics.
type Metrics struct {
	L1Hits        uint64 `json:"l1_hits"`
	L2Hits        uint64 `json:"l2_hits"`
	Misses        uint64 `json:"misses"`
	Sets          uint64 `json:"sets"`
	Deletes       uint64 `json:"deletes"`
	Invalidations uint64 `json:"invalidations"`
}

// TotalRequests returns the total count of cache lookups.
func (m Metrics) TotalRequests() uint64 {
	return m.L1Hits + m.L2Hits + m.Misses
}

// L1HitRatio returns the percentage (0.0 to 100.0) of requests served directly from L1 RAM (Zero-Network).
func (m Metrics) L1HitRatio() float64 {
	total := m.TotalRequests()
	if total == 0 {
		return 0.0
	}
	return (float64(m.L1Hits) / float64(total)) * 100.0
}

// Cache abstracts Rueidis Client-Side Caching (CSC L1/L2) with SIMD JSON and Singleflight duplicate suppression.
type Cache interface {
	Get(ctx context.Context, key string, dest any) (bool, error)
	GetOrCompute(ctx context.Context, key string, dest any, ttl time.Duration, computeFn func(ctx context.Context) (any, error)) error
	Set(ctx context.Context, key string, val any, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	Stats() Metrics
	RawClient() rueidis.Client
	Close()
}

type rueidisCache struct {
	client        rueidis.Client
	defaultTTL    time.Duration
	flightGroup   singleflight.Group
	l1Hits        uint64
	l2Hits        uint64
	misses        uint64
	sets          uint64
	deletes       uint64
	invalidations uint64
}

// Config configures the Rueidis CSC Cache.
type Config struct {
	Addrs          []string
	Password       string
	DB             int
	EnableCSC      bool
	L1MaxMemory    int64 // in bytes (e.g. 64MB)
	DefaultTTL     time.Duration
	OnInvalidation func(key string) // optional hook when invalidation event arrives
}

// NewCache initializes a Rueidis client with Client-Side Caching (CSC) active.
func NewCache(cfg Config) (Cache, error) {
	if len(cfg.Addrs) == 0 {
		cfg.Addrs = []string{"127.0.0.1:6379"}
	}
	if cfg.DefaultTTL <= 0 {
		cfg.DefaultTTL = 10 * time.Minute
	}
	if cfg.L1MaxMemory <= 0 {
		cfg.L1MaxMemory = 64 * 1024 * 1024 // 64MB
	}

	c := &rueidisCache{
		defaultTTL: cfg.DefaultTTL,
	}

	clientOption := rueidis.ClientOption{
		InitAddress:       cfg.Addrs,
		Password:          cfg.Password,
		SelectDB:          cfg.DB,
		DisableCache:      !cfg.EnableCSC,
		CacheSizeEachConn: int(cfg.L1MaxMemory),
		OnInvalidations: func(msgs []rueidis.RedisMessage) {
			atomic.AddUint64(&c.invalidations, uint64(len(msgs)))
			if cfg.OnInvalidation != nil {
				for _, m := range msgs {
					if s, err := m.ToString(); err == nil {
						cfg.OnInvalidation(s)
					}
				}
			}
		},
	}

	client, err := rueidis.NewClient(clientOption)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize rueidis client: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cmd := client.B().Ping().Build()
	if err := client.Do(ctx, cmd).Error(); err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to ping valkey/redis: %w", err)
	}

	c.client = client
	return c, nil
}

// Get performs ultra-fast 0ms L1 RAM retrieval via Client-Side Caching (DoCache).
func (c *rueidisCache) Get(ctx context.Context, key string, dest any) (bool, error) {
	ttl := c.defaultTTL
	cmd := c.client.B().Get().Key(key).Cache()
	resp := c.client.DoCache(ctx, cmd, ttl)

	if err := resp.Error(); err != nil {
		if rueidis.IsRedisNil(err) {
			atomic.AddUint64(&c.misses, 1)
			return false, nil
		}
		return false, err
	}

	if resp.IsCacheHit() {
		atomic.AddUint64(&c.l1Hits, 1)
	} else {
		atomic.AddUint64(&c.l2Hits, 1)
	}

	data, err := resp.AsBytes()
	if err != nil {
		return false, err
	}

	if err := sonic.Unmarshal(data, dest); err != nil {
		return false, fmt.Errorf("failed to unmarshal cached data: %w", err)
	}

	return true, nil
}

// GetOrCompute retrieves data from L1/L2 cache, or executes computeFn with Singleflight protection to eliminate Cache Stampedes.
func (c *rueidisCache) GetOrCompute(ctx context.Context, key string, dest any, ttl time.Duration, computeFn func(ctx context.Context) (any, error)) error {
	found, err := c.Get(ctx, key, dest)
	if err == nil && found {
		return nil
	}

	// Singleflight across concurrent goroutines for the same key
	val, err, _ := c.flightGroup.Do(key, func() (any, error) {
		// Double check inside flight
		var recheck any
		destType := reflect.TypeOf(dest)
		if destType != nil && destType.Kind() == reflect.Pointer {
			recheck = reflect.New(destType.Elem()).Interface()
			if f, e := c.Get(ctx, key, recheck); e == nil && f {
				return recheck, nil
			}
		}

		res, computeErr := computeFn(ctx)
		if computeErr != nil {
			return nil, computeErr
		}

		if setErr := c.Set(ctx, key, res, ttl); setErr != nil {
			// Cache write failure is non-fatal for computation result
			_ = setErr
		}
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

// Set stores data in cache using SIMD Sonic JSON serialization.
func (c *rueidisCache) Set(ctx context.Context, key string, val any, ttl time.Duration) error {
	data, err := sonic.Marshal(val)
	if err != nil {
		return fmt.Errorf("failed to marshal cache value: %w", err)
	}

	if ttl <= 0 {
		ttl = c.defaultTTL
	}

	atomic.AddUint64(&c.sets, 1)
	cmd := c.client.B().Set().Key(key).Value(rueidis.BinaryString(data)).Ex(ttl).Build()
	return c.client.Do(ctx, cmd).Error()
}

// Delete removes a key from cache and invalidates L1 across all nodes.
func (c *rueidisCache) Delete(ctx context.Context, key string) error {
	atomic.AddUint64(&c.deletes, 1)
	cmd := c.client.B().Del().Key(key).Build()
	return c.client.Do(ctx, cmd).Error()
}

// Stats returns a snapshot of current cache metrics.
func (c *rueidisCache) Stats() Metrics {
	return Metrics{
		L1Hits:        atomic.LoadUint64(&c.l1Hits),
		L2Hits:        atomic.LoadUint64(&c.l2Hits),
		Misses:        atomic.LoadUint64(&c.misses),
		Sets:          atomic.LoadUint64(&c.sets),
		Deletes:       atomic.LoadUint64(&c.deletes),
		Invalidations: atomic.LoadUint64(&c.invalidations),
	}
}

// RawClient returns the underlying rueidis.Client.
func (c *rueidisCache) RawClient() rueidis.Client {
	return c.client
}

// Close closes the cache connection pool.
func (c *rueidisCache) Close() {
	c.client.Close()
}
