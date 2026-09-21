package cache

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/rueidis"
	"github.com/vmihailenco/msgpack/v5"
)

// Cache abstracts Rueidis Client-Side Caching (CSC L1/L2) with MessagePack serialization.
type Cache interface {
	Get(ctx context.Context, key string, dest any) (bool, error)
	Set(ctx context.Context, key string, val any, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	RawClient() rueidis.Client
	Close()
}

type rueidisCache struct {
	client     rueidis.Client
	defaultTTL time.Duration
}

// Config configures the Rueidis CSC Cache.
type Config struct {
	Addrs       []string
	Password    string
	DB          int
	EnableCSC   bool
	L1MaxMemory int64 // in bytes (e.g. 64MB)
	DefaultTTL  time.Duration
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

	clientOption := rueidis.ClientOption{
		InitAddress:       cfg.Addrs,
		Password:          cfg.Password,
		SelectDB:          cfg.DB,
		DisableCache:      !cfg.EnableCSC,
		CacheSizeEachConn: int(cfg.L1MaxMemory),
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

	return &rueidisCache{
		client:     client,
		defaultTTL: cfg.DefaultTTL,
	}, nil
}

// Get performs ultra-fast 0ms L1 RAM retrieval via Client-Side Caching (DoCache) using MessagePack.
func (c *rueidisCache) Get(ctx context.Context, key string, dest any) (bool, error) {
	ttl := c.defaultTTL
	cmd := c.client.B().Get().Key(key).Cache()
	resp := c.client.DoCache(ctx, cmd, ttl)

	if err := resp.Error(); err != nil {
		if rueidis.IsRedisNil(err) {
			return false, nil
		}
		return false, err
	}

	data, err := resp.AsBytes()
	if err != nil {
		return false, err
	}

	if err := msgpack.Unmarshal(data, dest); err != nil {
		return false, fmt.Errorf("failed to unmarshal cached data: %w", err)
	}

	return true, nil
}

// Set stores data in cache using binary MessagePack serialization.
func (c *rueidisCache) Set(ctx context.Context, key string, val any, ttl time.Duration) error {
	data, err := msgpack.Marshal(val)
	if err != nil {
		return fmt.Errorf("failed to marshal cache value: %w", err)
	}

	if ttl <= 0 {
		ttl = c.defaultTTL
	}

	cmd := c.client.B().Set().Key(key).Value(rueidis.BinaryString(data)).Ex(ttl).Build()
	return c.client.Do(ctx, cmd).Error()
}

// Delete removes a key from cache and invalidates L1 across all nodes.
func (c *rueidisCache) Delete(ctx context.Context, key string) error {
	cmd := c.client.B().Del().Key(key).Build()
	return c.client.Do(ctx, cmd).Error()
}

// RawClient returns the underlying rueidis.Client.
func (c *rueidisCache) RawClient() rueidis.Client {
	return c.client
}

// Close closes the cache connection pool.
func (c *rueidisCache) Close() {
	c.client.Close()
}
