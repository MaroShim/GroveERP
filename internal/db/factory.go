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

// RepositoryConfig configures database connection pools with optional Read Replica routing.
type RepositoryConfig struct {
	Driver          string
	MasterDSN       string
	ReadReplicaDSNs []string
}

// NewRepository creates a driver-specific RepositoryRegistry implementing the DIP interfaces.
func NewRepository(ctx context.Context, driver string, dsn string) (RepositoryRegistry, error) {
	return NewRepositoryWithConfig(ctx, RepositoryConfig{
		Driver:    driver,
		MasterDSN: dsn,
	})
}

// NewRepositoryWithConfig creates a driver-specific RepositoryRegistry with optional Read Replica routing.
func NewRepositoryWithConfig(ctx context.Context, cfg RepositoryConfig) (RepositoryRegistry, error) {
	norm := strings.ToLower(strings.TrimSpace(cfg.Driver))
	switch norm {
	case DriverPostgres:
		poolConfig, err := pgxpool.ParseConfig(cfg.MasterDSN)
		if err != nil {
			return nil, fmt.Errorf("unable to parse postgres config: %w", err)
		}

		poolConfig.MaxConns = DefaultPostgresMaxConns
		poolConfig.MinConns = DefaultPostgresMinConns
		poolConfig.MaxConnIdleTime = DefaultPostgresMaxConnIdle
		poolConfig.MaxConnLifetime = DefaultPostgresMaxConnLife

		ctxTimeout, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()

		masterPool, err := pgxpool.NewWithConfig(ctxTimeout, poolConfig)
		if err != nil {
			return nil, fmt.Errorf("failed to create postgres pool: %w", err)
		}
		if err := masterPool.Ping(ctxTimeout); err != nil {
			masterPool.Close()
			return nil, fmt.Errorf("postgres ping failed: %w", err)
		}

		var replicaPools []*pgxpool.Pool
		for _, rdsn := range cfg.ReadReplicaDSNs {
			rdsn = strings.TrimSpace(rdsn)
			if rdsn == "" {
				continue
			}
			rConfig, rErr := pgxpool.ParseConfig(rdsn)
			if rErr != nil {
				continue
			}
			rConfig.MaxConns = DefaultPostgresMaxConns
			rConfig.MinConns = DefaultPostgresMinConns
			rPool, rErr := pgxpool.NewWithConfig(ctxTimeout, rConfig)
			if rErr == nil && rPool.Ping(ctxTimeout) == nil {
				replicaPools = append(replicaPools, rPool)
			} else if rPool != nil {
				rPool.Close()
			}
		}

		return NewPostgresRegistryWithReplica(masterPool, replicaPools), nil

	case DriverMariaDB, DriverMySQL:
		db, err := sql.Open("mysql", cfg.MasterDSN)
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

		var replicaDBs []*sql.DB
		for _, rdsn := range cfg.ReadReplicaDSNs {
			rdsn = strings.TrimSpace(rdsn)
			if rdsn == "" {
				continue
			}
			rdb, rErr := sql.Open("mysql", rdsn)
			if rErr != nil {
				continue
			}
			rdb.SetMaxOpenConns(DefaultMariaDBMaxOpenConns)
			rdb.SetMaxIdleConns(DefaultMariaDBMaxIdleConns)
			rdb.SetConnMaxLifetime(DefaultMariaDBConnMaxLife)
			if rdb.PingContext(ctxTimeout) == nil {
				replicaDBs = append(replicaDBs, rdb)
			} else {
				_ = rdb.Close()
			}
		}

		return NewMariaDBRegistryWithReplica(db, replicaDBs), nil

	default:
		return nil, fmt.Errorf("unsupported repository driver: %q (supported: postgres, mariadb, mysql)", cfg.Driver)
	}
}
