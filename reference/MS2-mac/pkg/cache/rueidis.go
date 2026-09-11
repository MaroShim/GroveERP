package cache

import (
	"context"
	"fmt"
	"time"

	"github.com/bytedance/sonic"
	"github.com/redis/rueidis"
	"github.com/rs/zerolog/log"

	"ms2/pkg/config"
)

// Cache Rueidis 기반 CSC 지원 캐시 인터페이스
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

// NewCache Rueidis 클라이언트 초기화 (Client-Side Caching 활성화)
func NewCache(cfg config.CacheConfig) (Cache, error) {
	clientOption := rueidis.ClientOption{
		InitAddress:      cfg.Addrs,
		Password:         cfg.Password,
		SelectDB:         cfg.DB,
		DisableCache:     !cfg.EnableCSC,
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

	log.Info().
		Strs("addrs", cfg.Addrs).
		Bool("csc_enabled", cfg.EnableCSC).
		Msg("Connected to Valkey/Redis cache with CSC")

	return &rueidisCache{
		client:     client,
		defaultTTL: cfg.DefaultTTL,
	}, nil
}

// Get Client-Side Caching(DoCache)을 통한 고성능 캐시 조회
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

	if err := sonic.Unmarshal(data, dest); err != nil {
		return false, fmt.Errorf("failed to unmarshal cached data: %w", err)
	}

	return true, nil
}

// Set 캐시 데이터 저장 (Sonic JSON 직렬화)
func (c *rueidisCache) Set(ctx context.Context, key string, val any, ttl time.Duration) error {
	data, err := sonic.Marshal(val)
	if err != nil {
		return fmt.Errorf("failed to marshal cache value: %w", err)
	}

	if ttl <= 0 {
		ttl = c.defaultTTL
	}

	cmd := c.client.B().Set().Key(key).Value(rueidis.BinaryString(data)).Ex(ttl).Build()
	return c.client.Do(ctx, cmd).Error()
}

// Delete 캐시 삭제
func (c *rueidisCache) Delete(ctx context.Context, key string) error {
	cmd := c.client.B().Del().Key(key).Build()
	return c.client.Do(ctx, cmd).Error()
}

func (c *rueidisCache) RawClient() rueidis.Client {
	return c.client
}

func (c *rueidisCache) Close() {
	if c.client != nil {
		c.client.Close()
		log.Info().Msg("Valkey/Redis cache client closed")
	}
}
