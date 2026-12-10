package inventory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"grove/internal/db"
	"grove/internal/id"
)

// InitiateTransfer creates an IN_TRANSIT inter-warehouse stock transfer after verifying available stock (Scenario 06).
func (s *Service) InitiateTransfer(ctx context.Context, itemID, fromWh, toWh string, qty int32, operator string) (*db.StockTransfer, error) {
	if itemID == "" || fromWh == "" || toWh == "" || qty <= 0 {
		return nil, errors.New("item_id, from/to warehouse IDs, and positive quantity are required")
	}
	if fromWh == toWh {
		return nil, errors.New("cannot transfer stock to the same warehouse")
	}
	if operator == "" {
		operator = "system"
	}

	trRepo, ok := s.repo.(db.StockTransferRepository)
	if !ok {
		return nil, errors.New("inventory repository does not support stock transfers")
	}

	inv, err := s.repo.Get(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if inv.AvailableQuantity < qty {
		return nil, db.ErrInsufficientStock
	}

	tr := &db.StockTransfer{
		ID:              id.NewWithPrefix("xfer_"),
		ItemID:          itemID,
		FromWarehouseID: fromWh,
		ToWarehouseID:   toWh,
		Quantity:        qty,
		Status:          "IN_TRANSIT",
		CreatedBy:       operator,
		UpdatedBy:       operator,
	}
	if err := trRepo.CreateStockTransfer(ctx, tr); err != nil {
		return nil, err
	}
	s.logTransaction(ctx, itemID, fromWh, db.TxTypeTransfer, qty, inv.Quantity, operator, tr.ID+":OUT")
	return tr, nil
}

// CompleteTransfer marks an IN_TRANSIT transfer as RECEIVED at the destination warehouse while keeping total stock invariant (Scenario 06).
func (s *Service) CompleteTransfer(ctx context.Context, transferID, operator string) (*db.StockTransfer, error) {
	if transferID == "" {
		return nil, errors.New("transfer_id is required")
	}
	if operator == "" {
		operator = "system"
	}
	trRepo, ok := s.repo.(db.StockTransferRepository)
	if !ok {
		return nil, errors.New("inventory repository does not support stock transfers")
	}
	tr, err := trRepo.CompleteStockTransfer(ctx, transferID, operator)
	if err != nil {
		return nil, err
	}
	updatedInv, err := s.repo.Restock(ctx, tr.ItemID, tr.ToWarehouseID, 0, operator)
	if err != nil {
		return nil, err
	}
	s.logTransaction(ctx, tr.ItemID, tr.ToWarehouseID, db.TxTypeTransfer, tr.Quantity, updatedInv.Quantity, operator, tr.ID+":IN")
	return tr, nil
}

// RecordCycleCountAdjustment reconciles physical count vs system quantity and posts shrinkage loss
// (Dr. 5002 Inventory Shrinkage / Cr. 1200 Inventory) via PostingEngine when shrinkage occurs (Scenario 06).
func (s *Service) RecordCycleCountAdjustment(ctx context.Context, itemID, warehouseID string, countedQty int32, unitCost int64, operator string) (*db.Inventory, *db.JournalEntry, error) {
	if itemID == "" || countedQty < 0 || unitCost < 0 {
		return nil, nil, errors.New("item_id, non-negative counted_qty, and non-negative unit_cost are required")
	}
	if warehouseID == "" {
		warehouseID = "wh_default"
	}
	if operator == "" {
		operator = "system"
	}

	inv, err := s.repo.Get(ctx, itemID)
	if err != nil {
		return nil, nil, err
	}
	delta := countedQty - inv.Quantity
	if delta == 0 {
		return inv, nil, nil
	}
	if delta < 0 && inv.AvailableQuantity < -delta {
		return nil, nil, db.ErrInsufficientStock
	}

	updatedInv, err := s.repo.Restock(ctx, itemID, warehouseID, delta, operator)
	if err != nil {
		return nil, nil, err
	}
	s.logTransaction(ctx, itemID, warehouseID, db.TxTypeAdjustment, delta, updatedInv.Quantity, operator, "CYCLE-COUNT")

	var je *db.JournalEntry
	if delta < 0 && unitCost > 0 && s.postingEngine != nil {
		lossAmt := int64(-delta) * unitCost
		jeID := id.NewWithPrefix("je_")
		je = &db.JournalEntry{
			ID:          jeID,
			Description: fmt.Sprintf("Cycle count shrinkage for %s (%d units)", itemID, -delta),
			TotalAmount: lossAmt,
			CreatedBy:   operator,
			UpdatedBy:   operator,
		}
		lines := []*db.JournalLine{
			{
				ID:             id.NewWithPrefix("jl_"),
				JournalEntryID: jeID,
				AccountCode:    "5002",
				AccountName:    "재고감모손실 (Inventory Shrinkage Loss)",
				DebitAmount:    lossAmt,
				CreditAmount:   0,
				CreatedBy:      operator,
				UpdatedBy:      operator,
			},
			{
				ID:             id.NewWithPrefix("jl_"),
				JournalEntryID: jeID,
				AccountCode:    "1200",
				AccountName:    "재고자산 (Inventory)",
				DebitAmount:    0,
				CreditAmount:   lossAmt,
				CreatedBy:      operator,
				UpdatedBy:      operator,
			},
		}
		if err := s.postingEngine.Post(ctx, db.PostingRequest{
			ActorID: operator,
			Entry:   je,
			Lines:   lines,
		}); err != nil {
			return nil, nil, err
		}
	}
	return updatedInv, je, nil
}

// ReceiveCostedStock restocks inventory and appends a cost layer for Moving Average / FIFO valuation (Scenario 07).
func (s *Service) ReceiveCostedStock(ctx context.Context, itemID, warehouseID string, qty int32, unitCost int64, operator string) (*db.Inventory, error) {
	if itemID == "" || qty <= 0 || unitCost < 0 {
		return nil, errors.New("item_id, positive qty, and non-negative unit_cost are required")
	}
	if warehouseID == "" {
		warehouseID = "wh_default"
	}
	if operator == "" {
		operator = "system"
	}

	costRepo, ok := s.repo.(db.CostingRepository)
	if !ok {
		return nil, errors.New("inventory repository does not support cost layers")
	}

	inv, err := s.repo.Restock(ctx, itemID, warehouseID, qty, operator)
	if err != nil {
		return nil, err
	}
	s.logTransaction(ctx, itemID, warehouseID, db.TxTypeInbound, qty, inv.Quantity, operator, "COSTED-INBOUND")

	layer := &db.InventoryCostLayer{
		ID:           id.NewWithPrefix("cl_"),
		ItemID:       itemID,
		WarehouseID:  warehouseID,
		UnitCost:     unitCost,
		RemainingQty: qty,
		ReceivedAt:   time.Now().UTC(),
		CreatedBy:    operator,
		UpdatedBy:    operator,
	}
	if err := costRepo.AddCostLayer(ctx, layer); err != nil {
		return nil, err
	}
	return inv, nil
}

// IssueStockWithCOGS consumes inventory cost layers using Moving Average or FIFO, deducts physical stock,
// and posts Dr. 5001 COGS / Cr. 1200 Inventory via PostingEngine (Scenario 07).
func (s *Service) IssueStockWithCOGS(ctx context.Context, itemID, warehouseID string, qty int32, method db.CostingMethod, refID, operator string) (int64, *db.JournalEntry, error) {
	if itemID == "" || qty <= 0 {
		return 0, nil, db.ErrInvalidFulfillmentQty
	}
	if method != db.CostingMovingAvg && method != db.CostingFIFO {
		return 0, nil, fmt.Errorf("unsupported costing method: %s", method)
	}
	if warehouseID == "" {
		warehouseID = "wh_default"
	}
	if operator == "" {
		operator = "system"
	}

	costRepo, ok := s.repo.(db.CostingRepository)
	if !ok {
		return 0, nil, errors.New("inventory repository does not support cost layers")
	}

	inv, err := s.repo.Get(ctx, itemID)
	if err != nil {
		return 0, nil, err
	}
	if inv.AvailableQuantity < qty {
		return 0, nil, db.ErrInsufficientStock
	}

	cogs, err := costRepo.ConsumeCostLayers(ctx, itemID, qty, method, operator)
	if err != nil {
		return 0, nil, err
	}

	updatedInv, err := s.repo.Restock(ctx, itemID, warehouseID, -qty, operator)
	if err != nil {
		return 0, nil, err
	}
	s.logTransaction(ctx, itemID, warehouseID, db.TxTypeOutbound, qty, updatedInv.Quantity, operator, refID)

	var je *db.JournalEntry
	if cogs > 0 && s.postingEngine != nil {
		jeID := id.NewWithPrefix("je_")
		je = &db.JournalEntry{
			ID:          jeID,
			Description: fmt.Sprintf("COGS (%s) for %s x%d (%s)", method, itemID, qty, refID),
			TotalAmount: cogs,
			CreatedBy:   operator,
			UpdatedBy:   operator,
		}
		lines := []*db.JournalLine{
			{
				ID:             id.NewWithPrefix("jl_"),
				JournalEntryID: jeID,
				AccountCode:    "5001",
				AccountName:    "매출원가 (COGS)",
				DebitAmount:    cogs,
				CreditAmount:   0,
				CreatedBy:      operator,
				UpdatedBy:      operator,
			},
			{
				ID:             id.NewWithPrefix("jl_"),
				JournalEntryID: jeID,
				AccountCode:    "1200",
				AccountName:    "재고자산 (Inventory)",
				DebitAmount:    0,
				CreditAmount:   cogs,
				CreatedBy:      operator,
				UpdatedBy:      operator,
			},
		}
		if err := s.postingEngine.Post(ctx, db.PostingRequest{
			ActorID: operator,
			Entry:   je,
			Lines:   lines,
		}); err != nil {
			return 0, nil, err
		}
	}
	return cogs, je, nil
}
