package inventory

import (
	"context"
	"errors"
	"time"

	"grove/internal/db"
	"grove/internal/id"
)

// ReceiveLotStock records a new lot with expiry_date and increments warehouse stock (Scenario 18).
func (s *Service) ReceiveLotStock(ctx context.Context, itemID, lotNumber, warehouseID string, qty int32, expiryDate time.Time, operator string) (*db.InventoryLot, error) {
	if itemID == "" || lotNumber == "" || qty <= 0 || expiryDate.IsZero() {
		return nil, errors.New("item_id, lot_number, positive qty, and expiry_date are required")
	}
	if warehouseID == "" {
		warehouseID = "wh_default"
	}
	if operator == "" {
		operator = "wh_user"
	}
	lotRepo, ok := s.repo.(db.LotTraceabilityRepository)
	if !ok {
		return nil, errors.New("inventory repository does not support LotTraceabilityRepository")
	}

	lot := &db.InventoryLot{
		ID:           id.NewWithPrefix("lot_"),
		ItemID:       itemID,
		LotNumber:    lotNumber,
		WarehouseID:  warehouseID,
		Quantity:     qty,
		RemainingQty: qty,
		ExpiryDate:   expiryDate,
		ReceivedAt:   time.Now().UTC(),
		CreatedBy:    operator,
		UpdatedBy:    operator,
	}
	if err := lotRepo.CreateLot(ctx, lot); err != nil {
		return nil, err
	}

	inv, err := s.repo.Restock(ctx, itemID, warehouseID, qty, operator)
	if err != nil {
		return nil, err
	}
	s.logTransaction(ctx, itemID, warehouseID, db.TxTypeInbound, qty, inv.Quantity, operator, "LOT:"+lotNumber)
	return lot, nil
}

// AllocateStockFEFO allocates stock from earliest-expiring lots first (FEFO) and logs recall links (Scenario 18).
func (s *Service) AllocateStockFEFO(ctx context.Context, itemID, orderID, customerID string, qty int32, operator string) ([]*db.LotAllocation, error) {
	if itemID == "" || orderID == "" || customerID == "" || qty <= 0 {
		return nil, errors.New("item_id, order_id, customer_id, and positive qty are required")
	}
	if operator == "" {
		operator = "wh_user"
	}
	lotRepo, ok := s.repo.(db.LotTraceabilityRepository)
	if !ok {
		return nil, errors.New("inventory repository does not support LotTraceabilityRepository")
	}

	allocs, err := lotRepo.AllocateLotsFEFO(ctx, itemID, orderID, customerID, qty, operator)
	if err != nil {
		return nil, err
	}
	inv, err := s.repo.Restock(ctx, itemID, "wh_default", -qty, operator)
	if err != nil {
		return nil, err
	}
	s.logTransaction(ctx, itemID, "wh_default", db.TxTypeOutbound, qty, inv.Quantity, operator, "FEFO:"+orderID)
	return allocs, nil
}

// TraceLotRecall returns all outbound order/customer allocations for a specific lot_number (Scenario 18).
func (s *Service) TraceLotRecall(ctx context.Context, itemID, lotNumber string) ([]*db.LotAllocation, error) {
	if itemID == "" || lotNumber == "" {
		return nil, errors.New("item_id and lot_number are required")
	}
	lotRepo, ok := s.repo.(db.LotTraceabilityRepository)
	if !ok {
		return nil, errors.New("inventory repository does not support LotTraceabilityRepository")
	}
	return lotRepo.TraceLotRecall(ctx, itemID, lotNumber)
}
