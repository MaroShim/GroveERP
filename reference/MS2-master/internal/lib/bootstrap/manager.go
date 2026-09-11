package bootstrap

import (
	"context"
	"database/sql"
	"log"
	"ms2/infrastructure/observability"
	"ms2/pkg/cache"
	"ms2/pkg/events"
	"sync"
)

// InfraManager handles the lifecycle and lazy initialization of shared infrastructure.
type InfraManager struct {
	cfg   *Config
	mu    sync.Mutex
	db    *sql.DB
	cache *cache.Cache
	bus   events.EventBus
}

func NewInfraManager(cfg *Config) *InfraManager {
	return &InfraManager{cfg: cfg}
}

// GetDB returns a lazy-loaded PostgreSQL connection pool. It will log and return nil on failure.
func (m *InfraManager) GetDB() *sql.DB {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.db == nil {
		dbUrl := m.cfg.Get("DB_URL", "postgres://user:password@localhost:5432/ms2db?sslmode=disable")
		conn, err := InitPostgres(context.Background(), dbUrl)
		if err != nil {
			observability.Error().Err(err).Msg("Failed to initialize DB")
			return nil
		}
		m.db = conn
	}
	return m.db
}

// GetCache returns a lazy-loaded Valkey/Redis cache client.
func (m *InfraManager) GetCache() *cache.Cache {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.cache == nil {
		valkeyAddr := m.cfg.Get("VALKEY_ADDR", "localhost:6379")
		c, err := cache.NewCache([]string{valkeyAddr})
		if err != nil {
			observability.Error().Err(err).Msg("Cache initialization failed")
			return nil
		}
		observability.Info().Msg("[Cache] Initialized with rueidis for high-performance CSC")
		m.cache = c
	}
	return m.cache
}

// GetBus returns a lazy-loaded Event Bus.
func (m *InfraManager) GetBus() events.EventBus {
	c := m.GetCache()
	if c == nil {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.bus == nil {
		m.bus = events.NewRedisEventBus(c.GetInternalClient())
		observability.Info().Msg("[Events] Initialized Redis Event Bus")
	}
	return m.bus
}

// Close gracefully shuts down all initialized infrastructure resources.
func (m *InfraManager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.db != nil {
		m.db.Close()
		log.Println("DB connection closed")
	}
	if m.cache != nil {
		m.cache.Close()
		log.Println("Cache connection closed")
	}
	// EventBus might not need explicit close if it's local memory based,
	// but we could add Close() to Service if needed.
}
