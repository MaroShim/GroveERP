package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// PostgreSQL Connection Pool Tunings (MS2 Proven Baseline)
	DefaultPostgresMaxConns    int32         = 50
	DefaultPostgresMinConns    int32         = 10
	DefaultPostgresMaxConnIdle time.Duration = 15 * time.Minute
	DefaultPostgresMaxConnLife time.Duration = 1 * time.Hour

	// MariaDB / MySQL Connection Pool Tunings
	DefaultMariaDBMaxOpenConns int           = 50
	DefaultMariaDBMaxIdleConns int           = 20
	DefaultMariaDBConnMaxLife  time.Duration = 1 * time.Hour
)

// NewRepository creates a driver-specific RepositoryRegistry implementing the DIP interfaces.
func NewRepository(ctx context.Context, driver string, dsn string) (RepositoryRegistry, error) {
	norm := strings.ToLower(strings.TrimSpace(driver))
	switch norm {
	case DriverPostgres:
		poolConfig, err := pgxpool.ParseConfig(dsn)
		if err != nil {
			return nil, fmt.Errorf("unable to parse postgres config: %w", err)
		}

		poolConfig.MaxConns = DefaultPostgresMaxConns
		poolConfig.MinConns = DefaultPostgresMinConns
		poolConfig.MaxConnIdleTime = DefaultPostgresMaxConnIdle
		poolConfig.MaxConnLifetime = DefaultPostgresMaxConnLife

		ctxTimeout, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()

		pool, err := pgxpool.NewWithConfig(ctxTimeout, poolConfig)
		if err != nil {
			return nil, fmt.Errorf("failed to create postgres pool: %w", err)
		}
		if err := pool.Ping(ctxTimeout); err != nil {
			pool.Close()
			return nil, fmt.Errorf("postgres ping failed: %w", err)
		}
		return NewPostgresRegistry(pool), nil

	case DriverMariaDB, DriverMySQL:
		db, err := sql.Open("mysql", dsn)
		if err != nil {
			return nil, fmt.Errorf("failed to open mariadb connection: %w", err)
		}

		db.SetMaxOpenConns(DefaultMariaDBMaxOpenConns)
		db.SetMaxIdleConns(DefaultMariaDBMaxIdleConns)
		db.SetConnMaxLifetime(DefaultMariaDBConnMaxLife)

		ctxTimeout, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()

		if err := db.PingContext(ctxTimeout); err != nil {
			db.Close()
			return nil, fmt.Errorf("mariadb ping failed: %w", err)
		}
		return NewMariaDBRegistry(db), nil

	default:
		return nil, fmt.Errorf("unsupported repository driver: %q (supported: postgres, mariadb, mysql)", driver)
	}
}
