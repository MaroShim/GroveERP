package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// NewRepository creates a driver-specific RepositoryRegistry implementing the DIP interfaces.
func NewRepository(ctx context.Context, driver string, dsn string) (RepositoryRegistry, error) {
	norm := strings.ToLower(strings.TrimSpace(driver))
	switch norm {
	case DriverPostgres:
		pool, err := pgxpool.New(ctx, dsn)
		if err != nil {
			return nil, fmt.Errorf("failed to connect to postgres pool: %w", err)
		}
		if err := pool.Ping(ctx); err != nil {
			pool.Close()
			return nil, fmt.Errorf("postgres ping failed: %w", err)
		}
		return NewPostgresRegistry(pool), nil

	case DriverMariaDB, DriverMySQL:
		db, err := sql.Open("mysql", dsn)
		if err != nil {
			return nil, fmt.Errorf("failed to open mariadb connection: %w", err)
		}
		if err := db.PingContext(ctx); err != nil {
			db.Close()
			return nil, fmt.Errorf("mariadb ping failed: %w", err)
		}
		return NewMariaDBRegistry(db), nil

	default:
		return nil, fmt.Errorf("unsupported repository driver: %q (supported: postgres, mariadb, mysql)", driver)
	}
}
