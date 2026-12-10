package hermetic

import (
	"context"
	"errors"
	"testing"
	"time"

	"grove/internal/db"
	"grove/internal/id"
)

// Scenario 11 (Manufacturing): Multi-Level BOM Explosion & Auto-MRP PO Generation
func TestPhase3_Scenario11_MultiLevelBOMAndMRP(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	mfgRepo, ok := h.Registry.Procurement().(db.ManufacturingRepository)
	if !ok {
		t.Fatal("memoryProcurementRepo must implement ManufacturingRepository")
	}

	// Setup multi-level BOM: Finished(FG) -> 2x SubAssembly(SA) -> 3x RawMaterial(RM_STEEL)
	_ = h.Registry.Items().Create(ctx, &db.Item{ID: "fg_chair", SKU: "FG-01", Name: "Ergo Chair", Price: 500000, CreatedBy: "tester", UpdatedBy: "tester"})
	_ = h.Registry.Items().Create(ctx, &db.Item{ID: "sa_frame", SKU: "SA-01", Name: "Chair Frame", Price: 100000, CreatedBy: "tester", UpdatedBy: "tester"})
	_ = h.Registry.Items().Create(ctx, &db.Item{ID: "rm_steel", SKU: "RM-01", Name: "Steel Tube", Price: 5000, CreatedBy: "tester", UpdatedBy: "tester"})
	// RM_STEEL has 5 available, safety threshold 10
	_ = h.Registry.Inventories().Create(ctx, &db.Inventory{
		ItemID: "rm_steel", WarehouseID: "wh_default", Quantity: 5, AvailableQuantity: 5, SafetyStockThreshold: 10,
		CreatedBy: "tester", UpdatedBy: "tester",
	})

	_ = mfgRepo.CreateBOM(ctx, &db.BOMHeader{ID: "bom_fg", ProductItemID: "fg_chair", CreatedBy: "tester", UpdatedBy: "tester"}, []*db.BOMLine{
		{ID: id.NewWithPrefix("bl_"), ComponentItemID: "sa_frame", QuantityPerUnit: 2, CreatedBy: "tester", UpdatedBy: "tester"},
	})
	_ = mfgRepo.CreateBOM(ctx, &db.BOMHeader{ID: "bom_sa", ProductItemID: "sa_frame", CreatedBy: "tester", UpdatedBy: "tester"}, []*db.BOMLine{
		{ID: id.NewWithPrefix("bl_"), ComponentItemID: "rm_steel", QuantityPerUnit: 3, CreatedBy: "tester", UpdatedBy: "tester"},
	})

	// Boundary checks
	if _, _, err := h.Procurement.ExplodeBOMAndRunMRP(ctx, h.Registry.Inventories(), h.Registry.Items(), "fg_chair", 0, "vnd_hermetic_supply", "mrp"); err == nil {
		t.Fatal("expected error for zero demand_qty")
	}

	// Demand = 4 FG -> needs 4 * 2 * 3 = 24 RM_STEEL + 10 safety - 5 avail = 29 PO qty
	pos, demand, err := h.Procurement.ExplodeBOMAndRunMRP(ctx, h.Registry.Inventories(), h.Registry.Items(), "fg_chair", 4, "vnd_hermetic_supply", "mrp")
	if err != nil {
		t.Fatalf("ExplodeBOMAndRunMRP failed: %v", err)
	}
	if demand["rm_steel"] != 24 {
		t.Fatalf("expected raw demand 24, got %d", demand["rm_steel"])
	}
	if len(pos) != 1 || len(pos[0].Items) != 1 || pos[0].Items[0].Quantity != 29 {
		t.Fatalf("expected 1 MRP PO for 29 rm_steel, got %+v", pos)
	}
}

// Scenario 12 (Manufacturing): Work Order & WIP Cost Roll-Up
func TestPhase3_Scenario12_WorkOrderAndWIPCosting(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	mfgRepo := h.Registry.Procurement().(db.ManufacturingRepository)
	_ = h.Registry.Items().Create(ctx, &db.Item{ID: "fg_desk", SKU: "FG-DESK", Name: "Standing Desk", Price: 800000, CreatedBy: "tester", UpdatedBy: "tester"})
	_ = h.Registry.Items().Create(ctx, &db.Item{ID: "rm_wood", SKU: "RM-WOOD", Name: "Oak Top", Price: 50000, CreatedBy: "tester", UpdatedBy: "tester"})
	_ = h.Registry.Inventories().Create(ctx, &db.Inventory{
		ItemID: "rm_wood", WarehouseID: "wh_default", Quantity: 20, AvailableQuantity: 20, SafetyStockThreshold: 2,
		CreatedBy: "tester", UpdatedBy: "tester",
	})
	_ = mfgRepo.CreateBOM(ctx, &db.BOMHeader{ID: "bom_desk", ProductItemID: "fg_desk", CreatedBy: "tester", UpdatedBy: "tester"}, []*db.BOMLine{
		{ID: id.NewWithPrefix("bl_"), ComponentItemID: "rm_wood", QuantityPerUnit: 2, CreatedBy: "tester", UpdatedBy: "tester"},
	})

	wo := &db.WorkOrder{
		ID: id.NewWithPrefix("wo_"), WONumber: "WO-2026-001", ProductItemID: "fg_desk", BOMID: "bom_desk",
		PlannedQty: 5, Status: "PLANNED", CreatedBy: "tester", UpdatedBy: "tester",
	}
	if err := mfgRepo.CreateWorkOrder(ctx, wo); err != nil {
		t.Fatalf("CreateWorkOrder failed: %v", err)
	}

	// Issue 5 * 2 = 10 rm_wood @ 50,000 = 500,000 WIP
	woInProg, jeIssue, err := h.Procurement.IssueWorkOrderMaterials(ctx, h.Registry.Inventories(), wo.ID, "wh_default", map[string]int64{"rm_wood": 50000}, "mfg_op")
	if err != nil {
		t.Fatalf("IssueWorkOrderMaterials failed: %v", err)
	}
	if woInProg.Status != "IN_PROGRESS" || woInProg.WIPCost != 500000 {
		t.Fatalf("expected IN_PROGRESS WIP=500000, got status=%s wip=%d", woInProg.Status, woInProg.WIPCost)
	}
	if jeIssue == nil || jeIssue.Lines[0].AccountCode != "1210" || jeIssue.Lines[1].AccountCode != "1200" || jeIssue.TotalAmount != 500000 {
		t.Fatalf("unexpected WIP issue journal: %+v", jeIssue)
	}

	// Complete 5 finished goods -> Dr. 1200 FG / Cr. 1210 WIP = 500,000
	woDone, jeDone, err := h.Procurement.CompleteWorkOrderToInventory(ctx, wo.ID, "wh_default", 5, "mfg_op")
	if err != nil {
		t.Fatalf("CompleteWorkOrderToInventory failed: %v", err)
	}
	if woDone.Status != "COMPLETED" || woDone.CompletedQty != 5 {
		t.Fatalf("expected COMPLETED qty=5, got status=%s qty=%d", woDone.Status, woDone.CompletedQty)
	}
	if jeDone == nil || jeDone.Lines[0].AccountCode != "1200" || jeDone.Lines[1].AccountCode != "1210" || jeDone.TotalAmount != 500000 {
		t.Fatalf("unexpected FG completion journal: %+v", jeDone)
	}
	fgInv, _ := h.Registry.Inventories().Get(ctx, "fg_desk")
	if fgInv.Quantity != 5 {
		t.Fatalf("expected fg_desk stock=5, got %d", fgInv.Quantity)
	}
}

// Scenario 13 (Fixed Assets): Capitalization, Monthly Depreciation & Disposal Gain/Loss
func TestPhase3_Scenario13_FixedAssetsLifecycle(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	// Boundary checks
	if _, _, err := h.Billing.CapitalizeFixedAsset(ctx, "FA-BAD", "Bad", 1000, 2000, 12, db.DeprStraightLine, "cfo"); err == nil {
		t.Fatal("expected error when salvage >= acquisition_cost")
	}

	// Straight-Line: Cost 1,300,000, Salvage 100,000, Life 12 months -> 100,000/month
	asset, jeCap, err := h.Billing.CapitalizeFixedAsset(ctx, "FA-CNC-01", "CNC Milling Machine", 1300000, 100000, 12, db.DeprStraightLine, "cfo")
	if err != nil {
		t.Fatalf("CapitalizeFixedAsset failed: %v", err)
	}
	if jeCap.Lines[0].AccountCode != "1500" || jeCap.Lines[1].AccountCode != "1001" {
		t.Fatalf("unexpected capitalization journal: %+v", jeCap)
	}

	// Run 2 months of depreciation -> 200,000 accum, book_value = 1,100,000
	for i := 0; i < 2; i++ {
		var jeDepr *db.JournalEntry
		asset, jeDepr, err = h.Billing.RunMonthlyDepreciation(ctx, asset.ID, "cfo")
		if err != nil {
			t.Fatalf("RunMonthlyDepreciation month %d failed: %v", i+1, err)
		}
		if jeDepr.TotalAmount != 100000 || jeDepr.Lines[0].AccountCode != "6010" || jeDepr.Lines[1].AccountCode != "1510" {
			t.Fatalf("unexpected depreciation journal: %+v", jeDepr)
		}
	}
	if asset.AccumulatedDepreciation != 200000 || asset.BookValue != 1100000 {
		t.Fatalf("expected accum=200000 book=1100000, got accum=%d book=%d", asset.AccumulatedDepreciation, asset.BookValue)
	}

	// Dispose for 1,250,000 -> Gain on Disposal = 150,000 (Cr. 7001)
	disposed, jeDisp, err := h.Billing.DisposeFixedAsset(ctx, asset.ID, 1250000, "cfo")
	if err != nil {
		t.Fatalf("DisposeFixedAsset failed: %v", err)
	}
	if disposed.Status != "DISPOSED" {
		t.Fatalf("expected DISPOSED, got %s", disposed.Status)
	}
	// Dr: Cash 1,250,000 + AccumDepr 200,000 = 1,450,000
	// Cr: Asset 1,300,000 + Gain 150,000 = 1,450,000
	if jeDisp.TotalAmount != 1450000 {
		t.Fatalf("expected balanced disposal total=1450000, got %d", jeDisp.TotalAmount)
	}

	// Disposed asset cannot be depreciated again
	if _, _, err := h.Billing.RunMonthlyDepreciation(ctx, asset.ID, "cfo"); err == nil {
		t.Fatal("expected error depreciating disposed asset")
	}
}

// Scenario 18 (Traceability): Lot/FEFO Expiration Allocation & Recall Reverse Trace
func TestPhase3_Scenario18_LotFEFOAndRecallTrace(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	itemID := "item_pharma_1"
	_ = h.Registry.Items().Create(ctx, &db.Item{ID: itemID, SKU: "PH-01", Name: "Vaccine Kit", Price: 25000, CreatedBy: "tester", UpdatedBy: "tester"})

	// Receive Lot B (expires later: +60 days, 10 units) first, then Lot A (expires sooner: +10 days, 5 units)
	if _, err := h.Inv.ReceiveLotStock(ctx, itemID, "LOT-B-LATER", "wh_default", 10, time.Now().Add(60*24*time.Hour), "wh"); err != nil {
		t.Fatalf("ReceiveLotStock(LOT-B) failed: %v", err)
	}
	if _, err := h.Inv.ReceiveLotStock(ctx, itemID, "LOT-A-SOON", "wh_default", 5, time.Now().Add(10*24*time.Hour), "wh"); err != nil {
		t.Fatalf("ReceiveLotStock(LOT-A) failed: %v", err)
	}

	// Boundary: over-allocation rejected
	if _, err := h.Inv.AllocateStockFEFO(ctx, itemID, "ord_over", "cust_1", 16, "wh"); !errors.Is(err, db.ErrInsufficientStock) {
		t.Fatalf("expected ErrInsufficientStock, got %v", err)
	}

	// Allocate 7 units -> FEFO must consume all 5 from LOT-A-SOON first, then 2 from LOT-B-LATER!
	allocs, err := h.Inv.AllocateStockFEFO(ctx, itemID, "ord_fefo_1", "cust_hospital_a", 7, "wh")
	if err != nil {
		t.Fatalf("AllocateStockFEFO(7) failed: %v", err)
	}
	if len(allocs) != 2 || allocs[0].Quantity != 5 || allocs[1].Quantity != 2 {
		t.Fatalf("expected FEFO split [5, 2], got %+v", allocs)
	}

	// Recall reverse trace for LOT-A-SOON must pinpoint ord_fefo_1 / cust_hospital_a
	recalled, err := h.Inv.TraceLotRecall(ctx, itemID, "LOT-A-SOON")
	if err != nil {
		t.Fatalf("TraceLotRecall failed: %v", err)
	}
	if len(recalled) != 1 || recalled[0].OrderID != "ord_fefo_1" || recalled[0].CustomerID != "cust_hospital_a" || recalled[0].Quantity != 5 {
		t.Fatalf("unexpected recall trace: %+v", recalled)
	}
}
