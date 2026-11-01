package hermetic

import (
	"context"
	"testing"
	"time"
)

func TestHermeticHarness_FullCycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	harness, err := NewHarness()
	if err != nil {
		t.Fatalf("failed to create hermetic harness: %v", err)
	}

	if err := harness.SeedDemoData(ctx); err != nil {
		t.Fatalf("failed to seed demo data: %v", err)
	}

	res, err := harness.RunCycle(ctx)
	if err != nil {
		t.Fatalf("hermetic cycle failed: %v", err)
	}

	if !res.Passed {
		t.Errorf("expected passed result, got: %s", res.Message)
	}

	if res.Duration > 500*time.Millisecond {
		t.Errorf("hermetic run too slow: took %v (expected < 500ms)", res.Duration)
	}

	// Verify stock state in memory (restored to 1000 by Step 7 Saga, then incremented by 20 via Step 14 PO Inbound 3-Way Match)
	inv, err := harness.Registry.Inventories().Get(ctx, "item_hermetic_aeron")
	if err != nil {
		t.Fatalf("failed to get inventory: %v", err)
	}

	if inv.Quantity != 1020 {
		t.Errorf("expected quantity 1020 (restored by Saga + restocked by PO), got %d", inv.Quantity)
	}
	if inv.AvailableQuantity != 1020 {
		t.Errorf("expected available quantity 1020 (restored by Saga + restocked by PO), got %d", inv.AvailableQuantity)
	}
	if inv.ReservedQuantity != 0 {
		t.Errorf("expected reserved quantity 0, got %d", inv.ReservedQuantity)
	}

	// Verify transaction log
	txs, err := harness.Registry.InventoryTransactions().ListByItem(ctx, "item_hermetic_aeron", 10)
	if err != nil {
		t.Fatalf("failed to list txs: %v", err)
	}
	if len(txs) == 0 {
		t.Errorf("expected at least 1 inventory transaction recorded")
	}
}
