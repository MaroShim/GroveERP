package hermetic

import (
	"context"
	"sort"
	"time"

	"grove/internal/db"
	"grove/internal/id"
)

// --- Scenarios 11 & 12: ManufacturingRepository on memoryProcurementRepo ---

func (r *memoryProcurementRepo) CreateBOM(ctx context.Context, bom *db.BOMHeader, lines []*db.BOMLine) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.boms == nil {
		r.boms = make(map[string]*db.BOMHeader)
	}
	if bom.Version == "" {
		bom.Version = "v1"
	}
	if bom.Status == "" {
		bom.Status = "ACTIVE"
	}
	now := time.Now()
	bom.CreatedAt = now
	bom.UpdatedAt = now
	cp := *bom
	cpLines := make([]*db.BOMLine, len(lines))
	for i, l := range lines {
		l.BOMID = bom.ID
		l.CreatedAt = now
		l.UpdatedAt = now
		lcp := *l
		cpLines[i] = &lcp
	}
	cp.Lines = cpLines
	r.boms[bom.ID] = &cp
	return nil
}

func (r *memoryProcurementRepo) GetActiveBOMByProduct(ctx context.Context, productItemID string) (*db.BOMHeader, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var latest *db.BOMHeader
	for _, b := range r.boms {
		if b.ProductItemID == productItemID && b.Status == "ACTIVE" {
			latest = b
		}
	}
	if latest == nil {
		return nil, db.ErrNotFound
	}
	cp := *latest
	cp.Lines = make([]*db.BOMLine, len(latest.Lines))
	for i, l := range latest.Lines {
		lcp := *l
		cp.Lines[i] = &lcp
	}
	return &cp, nil
}

func (r *memoryProcurementRepo) CreateWorkOrder(ctx context.Context, wo *db.WorkOrder) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.workOrders == nil {
		r.workOrders = make(map[string]*db.WorkOrder)
	}
	for _, existing := range r.workOrders {
		if existing.WONumber == wo.WONumber {
			return db.ErrDuplicateKey
		}
	}
	if wo.Status == "" {
		wo.Status = "PLANNED"
	}
	now := time.Now()
	wo.CreatedAt = now
	wo.UpdatedAt = now
	cp := *wo
	r.workOrders[wo.ID] = &cp
	return nil
}

func (r *memoryProcurementRepo) GetWorkOrder(ctx context.Context, woID string) (*db.WorkOrder, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	wo, ok := r.workOrders[woID]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *wo
	return &cp, nil
}

func (r *memoryProcurementRepo) AddWorkOrderWIP(ctx context.Context, woID string, costDelta int64, actor string) (*db.WorkOrder, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	wo, ok := r.workOrders[woID]
	if !ok || wo.Status == "COMPLETED" {
		return nil, db.ErrNotFound
	}
	wo.WIPCost += costDelta
	wo.Status = "IN_PROGRESS"
	wo.UpdatedAt = time.Now()
	wo.UpdatedBy = actor
	cp := *wo
	return &cp, nil
}

func (r *memoryProcurementRepo) CompleteWorkOrder(ctx context.Context, woID string, completedQty int32, actor string) (*db.WorkOrder, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	wo, ok := r.workOrders[woID]
	if !ok || wo.Status != "IN_PROGRESS" {
		return nil, db.ErrNotFound
	}
	wo.CompletedQty = completedQty
	wo.Status = "COMPLETED"
	wo.UpdatedAt = time.Now()
	wo.UpdatedBy = actor
	cp := *wo
	return &cp, nil
}

// --- Scenario 13: FixedAssetRepository on memoryFinanceRepo ---

func (r *memoryFinanceRepo) CreateFixedAsset(ctx context.Context, asset *db.FixedAsset) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.assets == nil {
		r.assets = make(map[string]*db.FixedAsset)
	}
	for _, existing := range r.assets {
		if existing.AssetCode == asset.AssetCode {
			return db.ErrDuplicateKey
		}
	}
	if asset.Status == "" {
		asset.Status = "ACTIVE"
	}
	if asset.BookValue == 0 {
		asset.BookValue = asset.AcquisitionCost - asset.AccumulatedDepreciation
	}
	now := time.Now()
	asset.CreatedAt = now
	asset.UpdatedAt = now
	cp := *asset
	r.assets[asset.ID] = &cp
	return nil
}

func (r *memoryFinanceRepo) GetFixedAsset(ctx context.Context, assetID string) (*db.FixedAsset, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.assets[assetID]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *a
	return &cp, nil
}

func (r *memoryFinanceRepo) ApplyDepreciation(ctx context.Context, assetID string, deprAmount int64, actor string) (*db.FixedAsset, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.assets[assetID]
	if !ok || a.Status != "ACTIVE" || (a.BookValue-deprAmount) < a.SalvageValue {
		return nil, db.ErrNotFound
	}
	a.AccumulatedDepreciation += deprAmount
	a.BookValue -= deprAmount
	a.UpdatedAt = time.Now()
	a.UpdatedBy = actor
	cp := *a
	return &cp, nil
}

func (r *memoryFinanceRepo) DisposeFixedAsset(ctx context.Context, assetID, actor string) (*db.FixedAsset, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.assets[assetID]
	if !ok || a.Status != "ACTIVE" {
		return nil, db.ErrNotFound
	}
	a.Status = "DISPOSED"
	a.UpdatedAt = time.Now()
	a.UpdatedBy = actor
	cp := *a
	return &cp, nil
}

// --- Scenario 18: LotTraceabilityRepository on memoryInventoryRepo ---

func (r *memoryInventoryRepo) CreateLot(ctx context.Context, lot *db.InventoryLot) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.lots {
		if existing.ItemID == lot.ItemID && existing.LotNumber == lot.LotNumber {
			return db.ErrDuplicateKey
		}
	}
	if lot.WarehouseID == "" {
		lot.WarehouseID = "wh_default"
	}
	now := time.Now()
	if lot.ReceivedAt.IsZero() {
		lot.ReceivedAt = now
	}
	lot.CreatedAt = now
	lot.UpdatedAt = now
	cp := *lot
	r.lots = append(r.lots, &cp)
	return nil
}

func (r *memoryInventoryRepo) ListLotsByItem(ctx context.Context, itemID string) ([]*db.InventoryLot, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var res []*db.InventoryLot
	for _, l := range r.lots {
		if l.ItemID == itemID && l.RemainingQty > 0 {
			cp := *l
			res = append(res, &cp)
		}
	}
	sort.Slice(res, func(i, j int) bool {
		if !res[i].ExpiryDate.Equal(res[j].ExpiryDate) {
			return res[i].ExpiryDate.Before(res[j].ExpiryDate)
		}
		return res[i].ID < res[j].ID
	})
	return res, nil
}

func (r *memoryInventoryRepo) AllocateLotsFEFO(ctx context.Context, itemID, orderID, customerID string, qty int32, actor string) ([]*db.LotAllocation, error) {
	if qty <= 0 {
		return nil, db.ErrInvalidFulfillmentQty
	}
	if actor == "" {
		actor = db.DefaultActorID
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	var itemLots []*db.InventoryLot
	var totalAvail int32
	for _, l := range r.lots {
		if l.ItemID == itemID && l.RemainingQty > 0 {
			itemLots = append(itemLots, l)
			totalAvail += l.RemainingQty
		}
	}
	if totalAvail < qty {
		return nil, db.ErrInsufficientStock
	}
	sort.Slice(itemLots, func(i, j int) bool {
		if !itemLots[i].ExpiryDate.Equal(itemLots[j].ExpiryDate) {
			return itemLots[i].ExpiryDate.Before(itemLots[j].ExpiryDate)
		}
		return itemLots[i].ID < itemLots[j].ID
	})

	qtyLeft := qty
	now := time.Now()
	var allocs []*db.LotAllocation
	for _, l := range itemLots {
		if qtyLeft <= 0 {
			break
		}
		take := l.RemainingQty
		if take > qtyLeft {
			take = qtyLeft
		}
		l.RemainingQty -= take
		l.UpdatedAt = now
		l.UpdatedBy = actor
		alloc := &db.LotAllocation{
			ID:          id.NewWithPrefix("la_"),
			LotID:       l.ID,
			ItemID:      itemID,
			OrderID:     orderID,
			CustomerID:  customerID,
			Quantity:    take,
			AllocatedAt: now,
			CreatedAt:   now,
			CreatedBy:   actor,
			UpdatedAt:   now,
			UpdatedBy:   actor,
		}
		cp := *alloc
		r.lotAllocs = append(r.lotAllocs, &cp)
		allocs = append(allocs, alloc)
		qtyLeft -= take
	}
	return allocs, nil
}

func (r *memoryInventoryRepo) TraceLotRecall(ctx context.Context, itemID, lotNumber string) ([]*db.LotAllocation, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var lotID string
	for _, l := range r.lots {
		if l.ItemID == itemID && l.LotNumber == lotNumber {
			lotID = l.ID
			break
		}
	}
	if lotID == "" {
		return nil, nil
	}
	var res []*db.LotAllocation
	for _, a := range r.lotAllocs {
		if a.LotID == lotID {
			cp := *a
			res = append(res, &cp)
		}
	}
	return res, nil
}
