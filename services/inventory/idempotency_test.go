package inventory

import (
	"context"
	"sync"
	"testing"

	"grove/internal/db"
	inventoryv1 "grove/kitex_gen/inventory/v1"
)

// memTxRepo is an in-memory InventoryTransactionRepository.
type memTxRepo struct {
	mu  sync.Mutex
	txs []*db.InventoryTransaction
}

func (m *memTxRepo) Create(_ context.Context, tx *db.InventoryTransaction) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.txs = append(m.txs, tx)
	return nil
}

func (m *memTxRepo) ListByItem(_ context.Context, itemID string, _ int32) ([]*db.InventoryTransaction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*db.InventoryTransaction
	for _, t := range m.txs {
		if t.ItemID == itemID {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *memTxRepo) ExistsByReference(_ context.Context, itemID, txType, ref string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.txs {
		if t.ItemID == itemID && t.TransactionType == txType && t.ReferenceID == ref {
			return true, nil
		}
	}
	return false, nil
}

// A redelivered fulfillment event must not consume another order's reservation.
func TestDeductStock_IdempotentPerOrder(t *testing.T) {
	ctx := context.Background()
	repo := newMockInventoryRepo()
	txRepo := &memTxRepo{}
	svc := NewService(repo, WithTransactionRepo(txRepo))

	if err := repo.Create(ctx, &db.Inventory{ItemID: "item_a", Quantity: 10, AvailableQuantity: 10}); err != nil {
		t.Fatal(err)
	}
	// Two orders each reserve 1 unit.
	for i := 0; i < 2; i++ {
		res, err := svc.ReserveStock(ctx, &inventoryv1.ReserveStockRequest{ItemId: "item_a", Quantity: 1, Operator: "gw"})
		if err != nil || !res.Success {
			t.Fatalf("reserve %d failed: %v %+v", i, err, res)
		}
	}

	deduct := func(orderID string) *inventoryv1.DeductStockResponse {
		res, err := svc.DeductStock(ctx, &inventoryv1.DeductStockRequest{ItemId: "item_a", Quantity: 1, OrderId: orderID, Operator: "worker"})
		if err != nil {
			t.Fatalf("deduct %s: %v", orderID, err)
		}
		return res
	}

	if !deduct("ord_1").Success {
		t.Fatal("first deduct of ord_1 must succeed")
	}
	// Duplicate delivery of ord_1: must succeed without consuming ord_2's reservation.
	if !deduct("ord_1").Success {
		t.Fatal("duplicate deduct of ord_1 must be reported as success")
	}
	if !deduct("ord_2").Success {
		t.Fatal("ord_2 must still find its reservation after ord_1 was redelivered")
	}

	inv, _ := repo.Get(ctx, "item_a")
	if inv.Quantity != 8 || inv.ReservedQuantity != 0 {
		t.Errorf("expected quantity=8 reserved=0, got quantity=%d reserved=%d", inv.Quantity, inv.ReservedQuantity)
	}
	outbound := 0
	for _, tx := range txRepo.txs {
		if tx.TransactionType == db.TxTypeOutbound {
			outbound++
		}
	}
	if outbound != 2 {
		t.Errorf("expected exactly 2 outbound transactions, got %d", outbound)
	}
}
