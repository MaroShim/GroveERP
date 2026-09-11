package cache

import (
	"context"
	"log"
	"time"

	"github.com/redis/rueidis"
)

// Cache handles Valkey caching using rueidis, which provides high-performance
// auto-pipelining and built-in Client Side Caching (CSC).
type Cache struct {
	client rueidis.Client
}

// NewCache creates a new high-performance Cache instance using rueidis.
func NewCache(addrs []string) (*Cache, error) {
	client, err := rueidis.NewClient(rueidis.ClientOption{
		InitAddress: addrs,
		// Client Side Caching is enabled by default in rueidis if we use DoCache.
		// It automatically handles invalidations via Redis Tracking.
	})
	if err != nil {
		return nil, err
	}

	log.Println("[Cache] Initialized with rueidis for high-performance CSC")
	return &Cache{
		client: client,
	}, nil
}

// Get retrieves a value. It uses rueidis DoCache which automatically
// checks the L1 (client-side) cache before hitting the server.
func (c *Cache) Get(ctx context.Context, key string, ttl time.Duration) (string, error) {
	// rueidis.DoCache handles the L1 lookup and L2 fetch automatically.
	// The L1 is invalidated automatically when the server sends an invalidation signal.
	resp := c.client.DoCache(ctx, c.client.B().Get().Key(key).Cache(), ttl)

	if resp.IsCacheHit() {
		// log.Printf("[Cache] L1 (rueidis) Hit: %s", key)
	} else {
		// log.Printf("[Cache] L1 (rueidis) Miss / L2 Fetch: %s", key)
	}

	if err := resp.Error(); err != nil {
		return "", err
	}

	return resp.ToString()
}

// GetStandard retrieves a value directly from Valkey (L2), bypassing L1.
func (c *Cache) GetStandard(ctx context.Context, key string) (string, error) {
	cmd := c.client.B().Get().Key(key).Build()
	return c.client.Do(ctx, cmd).ToString()
}

// Set sets a value in Valkey (L2).
func (c *Cache) Set(ctx context.Context, key, value string, expiration time.Duration) error {
	cmd := c.client.B().Set().Key(key).Value(value).Ex(expiration).Build()
	return c.client.Do(ctx, cmd).Error()
}

// GetInternalClient returns the underlying rueidis client.
func (c *Cache) GetInternalClient() rueidis.Client {
	return c.client
}

// Close closes the rueidis client.
func (c *Cache) Close() {
	if c.client != nil {
		c.client.Close()
	}
}
