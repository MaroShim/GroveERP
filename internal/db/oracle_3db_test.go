package db

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

// TestLive3DBDifferentialOracle executes identical core ERP invariants across
// PostgreSQL 16, MariaDB 11, and LionSQL and asserts identical final state.
func TestLive3DBDifferentialOracle(t *testing.T) {
	if os.Getenv("GROVE_ORACLE_3DB") != "1" {
		t.Skip("set GROVE_ORACLE_3DB=1 to run live 3-DB (PG16/MariaDB/LionSQL) differential oracle")
	}

	pgDSN := os.Getenv("PG16_DSN")
	if pgDSN == "" {
		pgDSN = "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable"
	}
	mariaDSN := os.Getenv("MARIADB_DSN")
	if mariaDSN == "" {
		mariaDSN = "root:rootpassword@tcp(127.0.0.1:3306)/grove_db?parseTime=true&multiStatements=true"
	}
	lionDSN := os.Getenv("LIONSQL_DSN")
	if lionDSN == "" {
		lionDSN = "postgres://postgres:1234567890@127.0.0.1:5433/grove_db?sslmode=disable"
	}

	targets := []struct {
		name   string
		driver string
		dsn    string
	}{
		{"postgres", DriverPostgres, pgDSN},
		{"mariadb", DriverMariaDB, mariaDSN},
		{"lionsql", DriverLionSQL, lionDSN},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	type state struct {
		avail int32
		invOK bool
		jeTot int64
	}
	results := make(map[string]state)

	for _, tg := range targets {
		reg, err := NewRepository(ctx, tg.driver, tg.dsn)
		if err != nil {
			t.Fatalf("[%s] NewRepository failed: %v", tg.name, err)
		}
		itemID := "item_oracle_" + suffix
		_ = reg.Items().Create(ctx, &Item{ID: itemID, SKU: "SKU-ORC-" + suffix, Name: "Oracle Item", Price: 25000, CreatedBy: "oracle", UpdatedBy: "oracle"})
		_ = reg.Inventories().Create(ctx, &Inventory{ItemID: itemID, Quantity: 20, CreatedBy: "oracle", UpdatedBy: "oracle"})
		if err := reg.Inventories().Reserve(ctx, itemID, 5, "oracle"); err != nil {
			_ = reg.Close()
			t.Fatalf("[%s] Reserve failed: %v", tg.name, err)
		}
		inv, err := reg.Inventories().Get(ctx, itemID)
		if err != nil {
			_ = reg.Close()
			t.Fatalf("[%s] Get inventory failed: %v", tg.name, err)
		}

		jeID := "je_oracle_" + suffix
		err = reg.Billing().CreateJournal(ctx, &JournalEntry{
			ID:          jeID,
			InvoiceID:   "inv_oracle_" + suffix,
			Description: "3-DB Oracle Check",
			TotalAmount: 125000,
			CreatedBy:   "oracle",
			UpdatedBy:   "oracle",
		}, []*JournalLine{
			{ID: "jl_dr_" + suffix, JournalEntryID: jeID, AccountCode: "1100", AccountName: "AR", DebitAmount: 125000, CreatedBy: "oracle", UpdatedBy: "oracle"},
			{ID: "jl_cr_" + suffix, JournalEntryID: jeID, AccountCode: "4100", AccountName: "Sales", CreditAmount: 125000, CreatedBy: "oracle", UpdatedBy: "oracle"},
		})
		if err != nil {
			_ = reg.Close()
			t.Fatalf("[%s] CreateJournal failed: %v", tg.name, err)
		}
		je, err := reg.Billing().GetJournal(ctx, jeID)
		_ = reg.Close()
		if err != nil {
			t.Fatalf("[%s] GetJournal failed: %v", tg.name, err)
		}
		results[tg.name] = state{avail: inv.AvailableQuantity, invOK: inv.AvailableQuantity == 15, jeTot: je.TotalAmount}
	}

	pgRes := results["postgres"]
	for _, name := range []string{"mariadb", "lionsql"} {
		if results[name] != pgRes {
			t.Fatalf("3-DB differential mismatch: postgres=%+v %s=%+v", pgRes, name, results[name])
		}
	}
}
