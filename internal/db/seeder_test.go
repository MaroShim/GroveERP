package db

import (
	"context"
	"testing"
	"time"
)

func TestSeedDemoData_NilRepo(t *testing.T) {
	_, err := SeedDemoData(context.Background(), nil)
	if err == nil {
		t.Fatal("expected error when repo is nil, got nil")
	}
}

func TestSeedDemoData_LiveDB(t *testing.T) {
	drivers := []struct {
		name   string
		driver string
		dsn    string
	}{
		{
			name:   "PostgreSQL",
			driver: DriverPostgres,
			dsn:    "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable",
		},
		{
			name:   "MariaDB",
			driver: DriverMariaDB,
			dsn:    "grove:grovepassword@tcp(localhost:3306)/grove_db?parseTime=true",
		},
	}

	for _, d := range drivers {
		t.Run(d.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			repo, err := NewRepository(ctx, d.driver, d.dsn)
			if err != nil {
				t.Skipf("skipping %s seeder test, db unavailable: %v", d.name, err)
				return
			}
			defer repo.Close()

			// First run: should create records or skip if already seeded
			res1, err := SeedDemoData(ctx, repo)
			if err != nil {
				t.Fatalf("first seed run failed: %v", err)
			}
			t.Logf("[%s] First seed run: %+v", d.name, res1)

			// Second run: must be 100% idempotent (all skipped, 0 created)
			res2, err := SeedDemoData(ctx, repo)
			if err != nil {
				t.Fatalf("second seed run (idempotency) failed: %v", err)
			}
			if res2.ItemsCreated != 0 {
				t.Errorf("expected 0 items created on second run, got %d", res2.ItemsCreated)
			}
			if res2.InventoriesCreated != 0 {
				t.Errorf("expected 0 inventories created on second run, got %d", res2.InventoriesCreated)
			}
		})
	}
}
