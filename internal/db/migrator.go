package db

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/postgres/*.sql
var postgresMigrations embed.FS

//go:embed migrations/mariadb/*.sql
var mariadbMigrations embed.FS

const (
	DriverPostgres   = "postgres"
	DriverMariaDB    = "mariadb"
	DriverMySQL      = "mysql"
	DriverLionSQL    = "lionsql"
	DriverLionSQLTDS = "lionsql-tds"
)

// IsPostgresCompatible returns true if driver speaks PostgreSQL protocol and dialect (postgres, lionsql).
func IsPostgresCompatible(driver string) bool {
	norm := strings.ToLower(strings.TrimSpace(driver))
	return norm == DriverPostgres || norm == DriverLionSQL
}

// IsMySQLCompatible returns true if driver speaks MySQL/MariaDB protocol and dialect (mariadb, mysql).
func IsMySQLCompatible(driver string) bool {
	norm := strings.ToLower(strings.TrimSpace(driver))
	return norm == DriverMariaDB || norm == DriverMySQL
}

// IsTDSCompatible returns true if driver speaks TDS (T-SQL / SQL Server) protocol (lionsql-tds, tds).
func IsTDSCompatible(driver string) bool {
	norm := strings.ToLower(strings.TrimSpace(driver))
	return norm == DriverLionSQLTDS || norm == "tds"
}

// MigrationConfig contains parameters to run goose database migrations.
type MigrationConfig struct {
	Driver  string
	DSN     string
	Command string
	Args    []string
}

// GetMigrationFS returns the embedded filesystem and relative path for the specified driver.
func GetMigrationFS(driver string) (fs.FS, string, string, error) {
	if IsPostgresCompatible(driver) {
		sub, err := fs.Sub(postgresMigrations, "migrations/postgres")
		if err != nil {
			return nil, "", "", fmt.Errorf("failed to get postgres migration fs: %w", err)
		}
		if strings.EqualFold(strings.TrimSpace(driver), DriverLionSQL) {
			return &lionSQLMigrationFS{base: sub}, ".", "postgres", nil
		}
		return sub, ".", "postgres", nil
	}
	if IsMySQLCompatible(driver) {
		sub, err := fs.Sub(mariadbMigrations, "migrations/mariadb")
		if err != nil {
			return nil, "", "", fmt.Errorf("failed to get mariadb migration fs: %w", err)
		}
		return sub, ".", "mysql", nil
	}
	return nil, "", "", fmt.Errorf("unsupported database driver: %q (supported: postgres, mariadb, mysql, lionsql)", driver)
}

// ResolveDriverSQLDriver maps the dialect string to the registered database/sql driver name.
func ResolveDriverSQLDriver(driver string) (string, error) {
	if IsPostgresCompatible(driver) {
		return "pgx", nil
	}
	if IsMySQLCompatible(driver) {
		return "mysql", nil
	}
	if IsTDSCompatible(driver) {
		return "sqlserver", nil
	}
	return "", fmt.Errorf("unsupported database driver: %q (supported: postgres, mariadb, mysql, lionsql, lionsql-tds)", driver)
}

// Run executes the migration against a database connection string.
func Run(ctx context.Context, cfg MigrationConfig) error {
	sqlDriver, err := ResolveDriverSQLDriver(cfg.Driver)
	if err != nil {
		return err
	}

	db, err := sql.Open(sqlDriver, cfg.DSN)
	if err != nil {
		return fmt.Errorf("failed to open database connection (%s): %w", cfg.Driver, err)
	}
	defer db.Close()

	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("database connection ping failed: %w", err)
	}

	return RunWithDB(ctx, cfg.Driver, db, cfg.Command, cfg.Args...)
}

// RunWithDB executes the migration on an existing *sql.DB instance.
func RunWithDB(ctx context.Context, driver string, db *sql.DB, command string, args ...string) error {
	subFS, dir, dialect, err := GetMigrationFS(driver)
	if err != nil {
		return err
	}

	goose.SetBaseFS(subFS)
	defer goose.SetBaseFS(nil)

	if err := goose.SetDialect(dialect); err != nil {
		return fmt.Errorf("failed to set goose dialect %q: %w", dialect, err)
	}

	cmd := strings.ToLower(strings.TrimSpace(command))
	if cmd == "" {
		cmd = "up"
	}

	switch cmd {
	case "up":
		return goose.UpContext(ctx, db, dir)
	case "up-by-one":
		return goose.UpByOneContext(ctx, db, dir)
	case "down":
		return goose.DownContext(ctx, db, dir)
	case "redo":
		return goose.RedoContext(ctx, db, dir)
	case "reset":
		return goose.ResetContext(ctx, db, dir)
	case "status":
		return goose.StatusContext(ctx, db, dir)
	case "version":
		return goose.VersionContext(ctx, db, dir)
	default:
		return goose.RunContext(ctx, cmd, db, dir, args...)
	}
}

// lionSQLMigrationFS adapts PostgreSQL DDL migrations (such as 00020 ClickHouse-style
// dynamic PARTITION BY syntax) for LionSQL without duplicating the entire migrations tree.
type lionSQLMigrationFS struct {
	base fs.FS
}

func rewriteLionSQL00020(raw []byte) []byte {
	s := string(raw)
	s = strings.Replace(s, ") PARTITION BY RANGE (fiscal_year);", ") PARTITION BY fiscal_year;", 1)
	const pgChildren = `CREATE TABLE IF NOT EXISTS ledger_archive_2025 PARTITION OF ledger_archive_partitioned
    FOR VALUES FROM (2025) TO (2026);
CREATE TABLE IF NOT EXISTS ledger_archive_2026 PARTITION OF ledger_archive_partitioned
    FOR VALUES FROM (2026) TO (2027);
CREATE TABLE IF NOT EXISTS ledger_archive_2027 PARTITION OF ledger_archive_partitioned
    FOR VALUES FROM (2027) TO (2028);`
	s = strings.Replace(s, pgChildren, "-- LionSQL auto-creates partitions dynamically on insert (PARTITION BY fiscal_year).", 1)
	return []byte(s)
}

func (f *lionSQLMigrationFS) Open(name string) (fs.File, error) {
	if name == "00020_phase8_privacy_and_partitioning.sql" {
		raw, err := fs.ReadFile(f.base, name)
		if err != nil {
			return nil, err
		}
		rewritten := rewriteLionSQL00020(raw)
		return &memReadFile{name: name, data: rewritten, r: bytes.NewReader(rewritten)}, nil
	}
	return f.base.Open(name)
}

func (f *lionSQLMigrationFS) ReadDir(name string) ([]fs.DirEntry, error) {
	return fs.ReadDir(f.base, name)
}

func (f *lionSQLMigrationFS) ReadFile(name string) ([]byte, error) {
	raw, err := fs.ReadFile(f.base, name)
	if err != nil {
		return nil, err
	}
	if name == "00020_phase8_privacy_and_partitioning.sql" {
		return rewriteLionSQL00020(raw), nil
	}
	return raw, nil
}

type memReadFile struct {
	name string
	data []byte
	r    *bytes.Reader
}

func (m *memReadFile) Stat() (fs.FileInfo, error) { return memFileInfo{name: m.name, size: int64(len(m.data))}, nil }
func (m *memReadFile) Read(p []byte) (int, error) { return m.r.Read(p) }
func (m *memReadFile) Close() error               { return nil }

type memFileInfo struct {
	name string
	size int64
}

func (i memFileInfo) Name() string       { return i.name }
func (i memFileInfo) Size() int64        { return i.size }
func (i memFileInfo) Mode() fs.FileMode  { return 0444 }
func (i memFileInfo) ModTime() time.Time { return time.Time{} }
func (i memFileInfo) IsDir() bool        { return false }
func (i memFileInfo) Sys() any           { return nil }

var _ io.Reader = (*memReadFile)(nil)
