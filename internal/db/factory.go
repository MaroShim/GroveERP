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
	// PostgreSQL Connection Pool Tunings (High-Throughput 256-Conn Pool)
	DefaultPostgresMaxConns    int32         = 256
	DefaultPostgresMinConns    int32         = 32
	DefaultPostgresMaxConnIdle time.Duration = 15 * time.Minute
	DefaultPostgresMaxConnLife time.Duration = 1 * time.Hour

	// MariaDB / MySQL Connection Pool Tunings
	DefaultMariaDBMaxOpenConns int           = 256
	DefaultMariaDBMaxIdleConns int           = 64
	DefaultMariaDBConnMaxLife  time.Duration = 1 * time.Hour

	// LionSQL TDS (Port 1433) Connection Pool Tunings
	DefaultTDSMaxOpenConns int           = 256
	DefaultTDSMaxIdleConns int           = 64
	DefaultTDSConnMaxLife  time.Duration = 1 * time.Hour
)

// RepositoryConfig configures database connection pools with optional Read Replica routing
// and optional LionSQL TDS Data-Plane acceleration.
type RepositoryConfig struct {
	Driver          string
	MasterDSN       string
	ReadReplicaDSNs []string
	TDSDSN          string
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
	if IsPostgresCompatible(norm) {
		poolConfig, err := pgxpool.ParseConfig(cfg.MasterDSN)
		if err != nil {
			return nil, fmt.Errorf("unable to parse %s config: %w", norm, err)
		}

		poolConfig.MaxConns = DefaultPostgresMaxConns
		poolConfig.MinConns = DefaultPostgresMinConns
		poolConfig.MaxConnIdleTime = DefaultPostgresMaxConnIdle
		poolConfig.MaxConnLifetime = DefaultPostgresMaxConnLife

		// Application identification & connection hygiene for PostgreSQL & LionSQL
		if poolConfig.ConnConfig.RuntimeParams == nil {
			poolConfig.ConnConfig.RuntimeParams = make(map[string]string)
		}
		if _, ok := poolConfig.ConnConfig.RuntimeParams["application_name"]; !ok {
			poolConfig.ConnConfig.RuntimeParams["application_name"] = "grove-erp"
		}
		if _, ok := poolConfig.ConnConfig.RuntimeParams["search_path"]; !ok {
			poolConfig.ConnConfig.RuntimeParams["search_path"] = "public"
		}

		ctxTimeout, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()

		masterPool, err := pgxpool.NewWithConfig(ctxTimeout, poolConfig)
		if err != nil {
			return nil, fmt.Errorf("failed to create %s pool: %w", norm, err)
		}
		if err := masterPool.Ping(ctxTimeout); err != nil {
			masterPool.Close()
			return nil, fmt.Errorf("%s ping failed: %w", norm, err)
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
			if rConfig.ConnConfig.RuntimeParams == nil {
				rConfig.ConnConfig.RuntimeParams = make(map[string]string)
			}
			if _, ok := rConfig.ConnConfig.RuntimeParams["application_name"]; !ok {
				rConfig.ConnConfig.RuntimeParams["application_name"] = "grove-erp-replica"
			}
			rPool, rErr := pgxpool.NewWithConfig(ctxTimeout, rConfig)
			if rErr == nil && rPool.Ping(ctxTimeout) == nil {
				replicaPools = append(replicaPools, rPool)
			} else if rPool != nil {
				rPool.Close()
			}
		}

		pgReg := NewPostgresRegistryWithReplica(masterPool, replicaPools)
		if norm == DriverLionSQL && strings.TrimSpace(cfg.TDSDSN) != "" {
			tdsReg, err := NewLionSQLTDSRegistry(ctx, cfg)
			if err != nil {
				_ = pgReg.Close()
				return nil, err
			}
			if tr, ok := tdsReg.(*tdsRegistry); ok {
				if pr, ok := pgReg.(*postgresRegistry); ok {
					tr.pgFallback = pr
				}
			}
			return tdsReg, nil
		}
		return pgReg, nil

	} else if IsMySQLCompatible(norm) {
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

	} else if IsTDSCompatible(norm) {
		return NewLionSQLTDSRegistry(ctx, cfg)

	} else {
		return nil, fmt.Errorf("unsupported repository driver: %q (supported: postgres, mariadb, mysql, lionsql, lionsql-tds)", cfg.Driver)
	}
}
