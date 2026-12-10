package hermetic

import (
	"context"
	"sort"
	"time"

	"grove/internal/db"
	"grove/internal/id"
)

// --- Scenario 08: FiscalPeriodRepository on memoryFinanceRepo ---

func periodKey(companyID, fiscalPeriod string) string {
	if companyID == "" {
		companyID = db.DefaultCompanyID
	}
	return companyID + "|" + fiscalPeriod
}

func (r *memoryFinanceRepo) OpenPeriod(ctx context.Context, companyID, fiscalPeriod, actor string) (*db.FiscalPeriod, error) {
	if companyID == "" {
		companyID = db.DefaultCompanyID
	}
	if actor == "" {
		actor = db.DefaultActorID
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.periods == nil {
		r.periods = make(map[string]*db.FiscalPeriod)
	}
	key := periodKey(companyID, fiscalPeriod)
	now := time.Now()
	fp, ok := r.periods[key]
	if !ok {
		fp = &db.FiscalPeriod{
			ID:           id.NewWithPrefix("fp_"),
			CompanyID:    companyID,
			FiscalPeriod: fiscalPeriod,
			CreatedAt:    now,
			CreatedBy:    actor,
		}
		r.periods[key] = fp
	}
	fp.Status = "OPEN"
	fp.ClosedAt = nil
	fp.ClosedBy = ""
	fp.UpdatedAt = now
	fp.UpdatedBy = actor
	cp := *fp
	return &cp, nil
}

func (r *memoryFinanceRepo) ClosePeriod(ctx context.Context, companyID, fiscalPeriod, actor string) (*db.FiscalPeriod, error) {
	if companyID == "" {
		companyID = db.DefaultCompanyID
	}
	if actor == "" {
		actor = db.DefaultActorID
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.periods == nil {
		r.periods = make(map[string]*db.FiscalPeriod)
	}
	key := periodKey(companyID, fiscalPeriod)
	now := time.Now()
	fp, ok := r.periods[key]
	if !ok {
		fp = &db.FiscalPeriod{
			ID:           id.NewWithPrefix("fp_"),
			CompanyID:    companyID,
			FiscalPeriod: fiscalPeriod,
			CreatedAt:    now,
			CreatedBy:    actor,
		}
		r.periods[key] = fp
	}
	fp.Status = "CLOSED"
	fp.ClosedAt = &now
	fp.ClosedBy = actor
	fp.UpdatedAt = now
	fp.UpdatedBy = actor
	cp := *fp
	return &cp, nil
}

func (r *memoryFinanceRepo) GetPeriod(ctx context.Context, companyID, fiscalPeriod string) (*db.FiscalPeriod, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.periods == nil {
		return nil, db.ErrNotFound
	}
	fp, ok := r.periods[periodKey(companyID, fiscalPeriod)]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *fp
	return &cp, nil
}

func (r *memoryFinanceRepo) IsPeriodClosed(ctx context.Context, companyID, fiscalPeriod string) (bool, error) {
	fp, err := r.GetPeriod(ctx, companyID, fiscalPeriod)
	if err != nil {
		if err == db.ErrNotFound {
			return false, nil
		}
		return false, err
	}
	return fp.Status == "CLOSED", nil
}

// --- Scenario 06: StockTransferRepository on memoryInventoryRepo ---

func (r *memoryInventoryRepo) CreateStockTransfer(ctx context.Context, tr *db.StockTransfer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.transfers == nil {
		r.transfers = make(map[string]*db.StockTransfer)
	}
	now := time.Now()
	tr.CreatedAt = now
	tr.UpdatedAt = now
	cp := *tr
	r.transfers[tr.ID] = &cp
	return nil
}

func (r *memoryInventoryRepo) CompleteStockTransfer(ctx context.Context, transferID, actor string) (*db.StockTransfer, error) {
	if actor == "" {
		actor = db.DefaultActorID
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.transfers == nil {
		return nil, db.ErrNotFound
	}
	tr, ok := r.transfers[transferID]
	if !ok || tr.Status != "IN_TRANSIT" {
		return nil, db.ErrNotFound
	}
	now := time.Now()
	tr.Status = "RECEIVED"
	tr.ReceivedAt = &now
	tr.ReceivedBy = actor
	tr.UpdatedAt = now
	tr.UpdatedBy = actor
	cp := *tr
	return &cp, nil
}

func (r *memoryInventoryRepo) GetStockTransfer(ctx context.Context, transferID string) (*db.StockTransfer, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.transfers == nil {
		return nil, db.ErrNotFound
	}
	tr, ok := r.transfers[transferID]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *tr
	return &cp, nil
}

// --- Scenario 07: CostingRepository on memoryInventoryRepo ---

func (r *memoryInventoryRepo) AddCostLayer(ctx context.Context, layer *db.InventoryCostLayer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if layer.WarehouseID == "" {
		layer.WarehouseID = "wh_default"
	}
	now := time.Now()
	if layer.ReceivedAt.IsZero() {
		layer.ReceivedAt = now
	}
	layer.CreatedAt = now
	layer.UpdatedAt = now
	cp := *layer
	r.costLayers = append(r.costLayers, &cp)
	return nil
}

func (r *memoryInventoryRepo) ListCostLayers(ctx context.Context, itemID string) ([]*db.InventoryCostLayer, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var res []*db.InventoryCostLayer
	for _, l := range r.costLayers {
		if l.ItemID == itemID && l.RemainingQty > 0 {
			cp := *l
			res = append(res, &cp)
		}
	}
	return res, nil
}

func (r *memoryInventoryRepo) ConsumeCostLayers(ctx context.Context, itemID string, qty int32, method db.CostingMethod, actor string) (int64, error) {
	if qty <= 0 {
		return 0, db.ErrInvalidFulfillmentQty
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	var itemLayers []*db.InventoryCostLayer
	var totalQty int32
	var totalVal int64
	for _, l := range r.costLayers {
		if l.ItemID == itemID && l.RemainingQty > 0 {
			itemLayers = append(itemLayers, l)
			totalQty += l.RemainingQty
			totalVal += int64(l.RemainingQty) * l.UnitCost
		}
	}
	if totalQty < qty {
		return 0, db.ErrInsufficientStock
	}

	var cogs int64
	if method == db.CostingMovingAvg {
		cogs = (totalVal * int64(qty)) / int64(totalQty)
	}

	qtyLeft := qty
	now := time.Now()
	for _, l := range itemLayers {
		if qtyLeft <= 0 {
			break
		}
		take := l.RemainingQty
		if take > qtyLeft {
			take = qtyLeft
		}
		if method == db.CostingFIFO {
			cogs += int64(take) * l.UnitCost
		}
		l.RemainingQty -= take
		l.UpdatedAt = now
		l.UpdatedBy = actor
		qtyLeft -= take
	}
	return cogs, nil
}

// --- Scenario 09: ReportingRepository on memoryBillingRepo ---

func (r *memoryBillingRepo) GetTrialBalance(ctx context.Context) ([]*db.TrialBalanceRow, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	agg := make(map[string]*db.TrialBalanceRow)
	for _, lines := range r.lines {
		for _, l := range lines {
			row, ok := agg[l.AccountCode]
			if !ok {
				accType := "ASSET"
				accName := l.AccountName
				if r.finRepo != nil {
					if acc, err := r.finRepo.GetAccount(ctx, l.AccountCode); err == nil && acc != nil {
						accType = acc.Type
						accName = acc.Name
					}
				}
				row = &db.TrialBalanceRow{
					AccountCode: l.AccountCode,
					AccountName: accName,
					AccountType: accType,
				}
				agg[l.AccountCode] = row
			}
			row.TotalDebit += l.DebitAmount
			row.TotalCredit += l.CreditAmount
		}
	}

	res := make([]*db.TrialBalanceRow, 0, len(agg))
	for _, row := range agg {
		res = append(res, row)
	}
	sort.Slice(res, func(i, j int) bool {
		return res[i].AccountCode < res[j].AccountCode
	})
	return res, nil
}
