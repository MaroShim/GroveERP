package procurement

import (
	"context"
	"errors"
	"fmt"

	"grove/internal/db"
	"grove/internal/id"
	inventoryv1 "grove/kitex_gen/inventory/v1"
)

const maxBOMExplosionDepth = 128

// ExplodeBOMAndRunMRP performs an iterative multi-level BOM explosion (bounded <= 128 depth),
// checks component stock against (required + safety_stock_threshold), and auto-creates PurchaseOrders
// for raw material shortages (Scenario 11).
func (s *Service) ExplodeBOMAndRunMRP(ctx context.Context, invRepo db.InventoryRepository, itemRepo db.ItemRepository, productItemID string, demandQty int32, vendorID, operator string) ([]*db.PurchaseOrder, map[string]int32, error) {
	if productItemID == "" || demandQty <= 0 || vendorID == "" {
		return nil, nil, errors.New("product_item_id, positive demand_qty, and vendor_id are required")
	}
	if operator == "" {
		operator = "mrp_runner"
	}
	mfgRepo, ok := s.repo.(db.ManufacturingRepository)
	if !ok {
		return nil, nil, errors.New("repository does not support ManufacturingRepository")
	}

	type node struct {
		itemID string
		qty    int32
		depth  int
	}
	stack := []node{{itemID: productItemID, qty: demandQty, depth: 0}}
	rawDemand := make(map[string]int32)

	for len(stack) > 0 {
		curr := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if curr.depth > maxBOMExplosionDepth {
			return nil, nil, errors.New("BOM explosion depth exceeded limit (possible cycle)")
		}
		bom, err := mfgRepo.GetActiveBOMByProduct(ctx, curr.itemID)
		if err != nil {
			if errors.Is(err, db.ErrNotFound) {
				if curr.depth > 0 {
					rawDemand[curr.itemID] += curr.qty
				}
				continue
			}
			return nil, nil, err
		}
		for _, line := range bom.Lines {
			stack = append(stack, node{
				itemID: line.ComponentItemID,
				qty:    curr.qty * line.QuantityPerUnit,
				depth:  curr.depth + 1,
			})
		}
	}

	var createdPOs []*db.PurchaseOrder
	for compID, reqQty := range rawDemand {
		var avail, safety int32
		if invRepo != nil {
			if inv, err := invRepo.Get(ctx, compID); err == nil && inv != nil {
				avail = inv.AvailableQuantity
				safety = inv.SafetyStockThreshold
			}
		}
		needed := reqQty + safety - avail
		if needed <= 0 {
			continue
		}

		var unitPrice int64 = 1000
		if itemRepo != nil {
			if it, err := itemRepo.Get(ctx, compID); err == nil && it != nil && it.Price > 0 {
				unitPrice = it.Price
			}
		}
		poID := id.NewWithPrefix("po_")
		po := &db.PurchaseOrder{
			ID:          poID,
			PONumber:    "MRP-" + id.New(),
			VendorID:    vendorID,
			TotalAmount: int64(needed) * unitPrice,
			Status:      "APPROVED",
			CreatedBy:   operator,
			UpdatedBy:   operator,
		}
		poItems := []*db.PurchaseOrderItem{
			{
				ID:        id.NewWithPrefix("poi_"),
				POID:      poID,
				ItemID:    compID,
				Quantity:  needed,
				UnitPrice: unitPrice,
				Subtotal:  int64(needed) * unitPrice,
				CreatedBy: operator,
			},
		}
		if err := s.repo.CreatePurchaseOrder(ctx, po, poItems); err != nil {
			return nil, nil, err
		}
		po.Items = poItems
		createdPOs = append(createdPOs, po)
	}
	return createdPOs, rawDemand, nil
}

// IssueWorkOrderMaterials deducts BOM components from raw material inventory, accumulates WIP cost
// on the WorkOrder, and posts Dr. 1210 WIP / Cr. 1200 Inventory via PostingEngine (Scenario 12).
func (s *Service) IssueWorkOrderMaterials(ctx context.Context, invRepo db.InventoryRepository, woID, warehouseID string, unitCosts map[string]int64, operator string) (*db.WorkOrder, *db.JournalEntry, error) {
	if woID == "" {
		return nil, nil, errors.New("wo_id is required")
	}
	if warehouseID == "" {
		warehouseID = "wh_default"
	}
	if operator == "" {
		operator = "mfg_runner"
	}
	mfgRepo, ok := s.repo.(db.ManufacturingRepository)
	if !ok {
		return nil, nil, errors.New("repository does not support ManufacturingRepository")
	}

	wo, err := mfgRepo.GetWorkOrder(ctx, woID)
	if err != nil {
		return nil, nil, err
	}
	if wo.Status == "COMPLETED" {
		return nil, nil, errors.New("work order is already completed")
	}
	bom, err := mfgRepo.GetActiveBOMByProduct(ctx, wo.ProductItemID)
	if err != nil {
		return nil, nil, err
	}

	var totalCost int64
	for _, line := range bom.Lines {
		issueQty := wo.PlannedQty * line.QuantityPerUnit
		if invRepo != nil {
			inv, err := invRepo.Get(ctx, line.ComponentItemID)
			if err != nil {
				return nil, nil, err
			}
			if inv.AvailableQuantity < issueQty {
				return nil, nil, db.ErrInsufficientStock
			}
			if _, err := invRepo.Restock(ctx, line.ComponentItemID, warehouseID, -issueQty, operator); err != nil {
				return nil, nil, err
			}
		}
		uc := unitCosts[line.ComponentItemID]
		totalCost += int64(issueQty) * uc
	}

	updatedWO, err := mfgRepo.AddWorkOrderWIP(ctx, woID, totalCost, operator)
	if err != nil {
		return nil, nil, err
	}

	var je *db.JournalEntry
	if totalCost > 0 && (s.postingEngine != nil || s.billingRepo != nil) {
		jeID := id.NewWithPrefix("je_")
		je = &db.JournalEntry{
			ID:          jeID,
			Description: fmt.Sprintf("WIP Material Issue for WO %s", wo.WONumber),
			TotalAmount: totalCost,
			CreatedBy:   operator,
			UpdatedBy:   operator,
		}
		lines := []*db.JournalLine{
			{
				ID:             id.NewWithPrefix("jl_"),
				JournalEntryID: jeID,
				AccountCode:    "1210",
				AccountName:    "재공품(WIP)",
				DebitAmount:    totalCost,
				CreatedBy:      operator,
				UpdatedBy:      operator,
			},
			{
				ID:             id.NewWithPrefix("jl_"),
				JournalEntryID: jeID,
				AccountCode:    "1200",
				AccountName:    "재고자산(원자재)",
				CreditAmount:   totalCost,
				CreatedBy:      operator,
				UpdatedBy:      operator,
			},
		}
		if err := s.postProcurementJournal(ctx, je, lines, operator); err != nil {
			return nil, nil, err
		}
	}
	return updatedWO, je, nil
}

// CompleteWorkOrderToInventory finishes a WorkOrder, restocks finished goods, and posts
// Dr. 1200 Finished Goods Inventory / Cr. 1210 WIP via PostingEngine (Scenario 12).
func (s *Service) CompleteWorkOrderToInventory(ctx context.Context, woID, warehouseID string, completedQty int32, operator string) (*db.WorkOrder, *db.JournalEntry, error) {
	if woID == "" || completedQty <= 0 {
		return nil, nil, errors.New("wo_id and positive completed_qty are required")
	}
	if warehouseID == "" {
		warehouseID = "wh_default"
	}
	if operator == "" {
		operator = "mfg_runner"
	}
	mfgRepo, ok := s.repo.(db.ManufacturingRepository)
	if !ok {
		return nil, nil, errors.New("repository does not support ManufacturingRepository")
	}

	wo, err := mfgRepo.CompleteWorkOrder(ctx, woID, completedQty, operator)
	if err != nil {
		return nil, nil, err
	}

	if s.inventory != nil {
		if _, err := s.inventory.Restock(ctx, &inventoryv1.RestockRequest{
			ItemId:      wo.ProductItemID,
			Quantity:    completedQty,
			WarehouseId: warehouseID,
			Operator:    operator,
		}); err != nil {
			return nil, nil, err
		}
	}

	var je *db.JournalEntry
	if wo.WIPCost > 0 && (s.postingEngine != nil || s.billingRepo != nil) {
		jeID := id.NewWithPrefix("je_")
		je = &db.JournalEntry{
			ID:          jeID,
			Description: fmt.Sprintf("Finished Goods Receipt for WO %s", wo.WONumber),
			TotalAmount: wo.WIPCost,
			CreatedBy:   operator,
			UpdatedBy:   operator,
		}
		lines := []*db.JournalLine{
			{
				ID:             id.NewWithPrefix("jl_"),
				JournalEntryID: jeID,
				AccountCode:    "1200",
				AccountName:    "재고자산(완제품)",
				DebitAmount:    wo.WIPCost,
				CreatedBy:      operator,
				UpdatedBy:      operator,
			},
			{
				ID:             id.NewWithPrefix("jl_"),
				JournalEntryID: jeID,
				AccountCode:    "1210",
				AccountName:    "재공품(WIP)",
				CreditAmount:   wo.WIPCost,
				CreatedBy:      operator,
				UpdatedBy:      operator,
			},
		}
		if err := s.postProcurementJournal(ctx, je, lines, operator); err != nil {
			return nil, nil, err
		}
	}
	return wo, je, nil
}
