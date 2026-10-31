package db

import (
	"context"
	"io/fs"
	"strings"
	"testing"
)

func TestGetMigrationFS(t *testing.T) {
	tests := []struct {
		name          string
		driver        string
		expectDialect string
		expectErr     bool
	}{
		{name: "postgres", driver: "postgres", expectDialect: "postgres", expectErr: false},
		{name: "lionsql", driver: "lionsql", expectDialect: "postgres", expectErr: false},
		{name: "mariadb", driver: "mariadb", expectDialect: "mysql", expectErr: false},
		{name: "mysql", driver: "mysql", expectDialect: "mysql", expectErr: false},
		{name: "case insensitive", driver: "Postgres", expectDialect: "postgres", expectErr: false},
		{name: "case insensitive lionsql", driver: "LionSQL", expectDialect: "postgres", expectErr: false},
		{name: "unsupported", driver: "sqlite", expectDialect: "", expectErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			subFS, dir, dialect, err := GetMigrationFS(tt.driver)
			if tt.expectErr {
				if err == nil {
					t.Fatalf("expected error for driver %q, got nil", tt.driver)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for driver %q: %v", tt.driver, err)
			}
			if dir != "." {
				t.Errorf("expected dir '.', got %q", dir)
			}
			if dialect != tt.expectDialect {
				t.Errorf("expected dialect %q, got %q", tt.expectDialect, dialect)
			}

			// Verify 00001_init_schema.sql exists in embedded filesystem
			entries, err := fs.ReadDir(subFS, ".")
			if err != nil {
				t.Fatalf("failed to read embedded dir: %v", err)
			}
			if len(entries) == 0 {
				t.Fatalf("no migration files found in %s", tt.driver)
			}

			foundInit := false
			for _, entry := range entries {
				if entry.Name() == "00001_init_schema.sql" {
					foundInit = true
					break
				}
			}
			if !foundInit {
				t.Errorf("00001_init_schema.sql not found in %s migrations", tt.driver)
			}
		})
	}
}

func TestResolveDriverSQLDriver(t *testing.T) {
	tests := []struct {
		driver    string
		expected  string
		expectErr bool
	}{
		{driver: "postgres", expected: "pgx", expectErr: false},
		{driver: "lionsql", expected: "pgx", expectErr: false},
		{driver: "mariadb", expected: "mysql", expectErr: false},
		{driver: "mysql", expected: "mysql", expectErr: false},
		{driver: "unknown", expected: "", expectErr: true},
	}

	for _, tt := range tests {
		got, err := ResolveDriverSQLDriver(tt.driver)
		if tt.expectErr {
			if err == nil {
				t.Errorf("expected error for %q, got nil", tt.driver)
			}
		} else {
			if err != nil {
				t.Errorf("unexpected error for %q: %v", tt.driver, err)
			}
			if got != tt.expected {
				t.Errorf("expected %q, got %q", tt.expected, got)
			}
		}
	}
}

func TestEmbeddedSchemaIntegrity(t *testing.T) {
	drivers := []string{DriverPostgres, DriverMariaDB}
	requiredTables := []string{"items", "inventories", "orders", "order_items", "outbox_events"}
	auditColumns := []string{"created_at", "created_by", "updated_at", "updated_by"}

	for _, driver := range drivers {
		t.Run(driver, func(t *testing.T) {
			subFS, _, _, err := GetMigrationFS(driver)
			if err != nil {
				t.Fatalf("failed to get fs for %s: %v", driver, err)
			}

			content, err := fs.ReadFile(subFS, "00001_init_schema.sql")
			if err != nil {
				t.Fatalf("failed to read 00001_init_schema.sql: %v", err)
			}
			sqlText := string(content)

			if !strings.Contains(sqlText, "+goose Up") {
				t.Errorf("+goose Up annotation missing in %s", driver)
			}
			if !strings.Contains(sqlText, "+goose Down") {
				t.Errorf("+goose Down annotation missing in %s", driver)
			}

			for _, table := range requiredTables {
				if !strings.Contains(sqlText, table) {
					t.Errorf("table %q missing in %s schema", table, driver)
				}
			}

			for _, col := range auditColumns {
				if !strings.Contains(sqlText, col) {
					t.Errorf("audit column %q missing in %s schema", col, driver)
				}
			}
		})
	}
}

func TestRunWithDB_InvalidDriver(t *testing.T) {
	err := RunWithDB(context.Background(), "unsupported", nil, "up")
	if err == nil {
		t.Fatal("expected error for unsupported driver, got nil")
	}
}

func TestDriverCompatibilityHelpers(t *testing.T) {
	// PostgreSQL family
	for _, d := range []string{"postgres", "Postgres", "POSTGRES", "lionsql", "LionSQL", "LIONSQL"} {
		if !IsPostgresCompatible(d) {
			t.Errorf("expected %q to be Postgres-compatible", d)
		}
		if IsMySQLCompatible(d) {
			t.Errorf("expected %q NOT to be MySQL-compatible", d)
		}
	}

	// MySQL/MariaDB family
	for _, d := range []string{"mariadb", "MariaDB", "mysql", "MySQL"} {
		if !IsMySQLCompatible(d) {
			t.Errorf("expected %q to be MySQL-compatible", d)
		}
		if IsPostgresCompatible(d) {
			t.Errorf("expected %q NOT to be Postgres-compatible", d)
		}
	}

	// Unsupported
	for _, d := range []string{"sqlite", "oracle", "sqlserver", ""} {
		if IsPostgresCompatible(d) {
			t.Errorf("expected %q NOT to be Postgres-compatible", d)
		}
		if IsMySQLCompatible(d) {
			t.Errorf("expected %q NOT to be MySQL-compatible", d)
		}
	}
}
