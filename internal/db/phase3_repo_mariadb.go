package db

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"grove/internal/id"
)

// --- Scenarios 11 & 12: ManufacturingRepository on mariadbProcurementRepo ---

func (r *mariadbProcurementRepo) CreateBOM(ctx context.Context, bom *BOMHeader, lines []*BOMLine) error {
	if bom.Version == "" {
		bom.Version = "v1"
	}
	if bom.Status == "" {
		bom.Status = "ACTIVE"
	}
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO bom_headers (id, product_item_id, version, status, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		bom.ID, bom.ProductItemID, bom.Version, bom.Status, now, bom.CreatedBy, now, bom.UpdatedBy,
	)
	if err != nil {
		return err
	}
	bom.CreatedAt = now
	bom.UpdatedAt = now
	for _, l := range lines {
		l.BOMID = bom.ID
		if _, err := r.router.masterDB.ExecContext(ctx,
			`INSERT INTO bom_lines (id, bom_id, component_item_id, quantity_per_unit, created_at, created_by, updated_at, updated_by)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			l.ID, l.BOMID, l.ComponentItemID, l.QuantityPerUnit, now, l.CreatedBy, now, l.UpdatedBy,
		); err != nil {
			return err
		}
		l.CreatedAt = now
		l.UpdatedAt = now
	}
	bom.Lines = lines
	return nil
}

func (r *mariadbProcurementRepo) GetActiveBOMByProduct(ctx context.Context, productItemID string) (*BOMHeader, error) {
	bom := &BOMHeader{}
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT id, product_item_id, version, status, created_at, created_by, updated_at, updated_by
		 FROM bom_headers WHERE product_item_id = ? AND status = 'ACTIVE' ORDER BY created_at DESC LIMIT 1`,
		productItemID,
	).Scan(&bom.ID, &bom.ProductItemID, &bom.Version, &bom.Status, &bom.CreatedAt, &bom.CreatedBy, &bom.UpdatedAt, &bom.UpdatedBy)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT id, bom_id, component_item_id, quantity_per_unit, created_at, created_by, updated_at, updated_by
		 FROM bom_lines WHERE bom_id = ? ORDER BY id ASC`, bom.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		l := &BOMLine{}
		if err := rows.Scan(&l.ID, &l.BOMID, &l.ComponentItemID, &l.QuantityPerUnit, &l.CreatedAt, &l.CreatedBy, &l.UpdatedAt, &l.UpdatedBy); err != nil {
			return nil, err
		}
		bom.Lines = append(bom.Lines, l)
	}
	return bom, rows.Err()
}

func (r *mariadbProcurementRepo) CreateWorkOrder(ctx context.Context, wo *WorkOrder) error {
	if wo.Status == "" {
		wo.Status = "PLANNED"
	}
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO work_orders (id, wo_number, product_item_id, bom_id, planned_qty, completed_qty, wip_cost, status, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		wo.ID, wo.WONumber, wo.ProductItemID, wo.BOMID, wo.PlannedQty, wo.CompletedQty, wo.WIPCost, wo.Status, now, wo.CreatedBy, now, wo.UpdatedBy,
	)
	if err != nil {
		return err
	}
	wo.CreatedAt = now
	wo.UpdatedAt = now
	return nil
}

func (r *mariadbProcurementRepo) GetWorkOrder(ctx context.Context, woID string) (*WorkOrder, error) {
	wo := &WorkOrder{}
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT id, wo_number, product_item_id, bom_id, planned_qty, completed_qty, wip_cost, status, created_at, created_by, updated_at, updated_by
		 FROM work_orders WHERE id = ?`, woID,
	).Scan(&wo.ID, &wo.WONumber, &wo.ProductItemID, &wo.BOMID, &wo.PlannedQty, &wo.CompletedQty, &wo.WIPCost, &wo.Status, &wo.CreatedAt, &wo.CreatedBy, &wo.UpdatedAt, &wo.UpdatedBy)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return wo, nil
}

func (r *mariadbProcurementRepo) AddWorkOrderWIP(ctx context.Context, woID string, costDelta int64, actor string) (*WorkOrder, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE work_orders SET wip_cost = wip_cost + ?, status = 'IN_PROGRESS', updated_at = CURRENT_TIMESTAMP, updated_by = ?
		 WHERE id = ? AND status <> 'COMPLETED'`,
		costDelta, actor, woID,
	)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, ErrNotFound
	}
	return r.GetWorkOrder(ctx, woID)
}

func (r *mariadbProcurementRepo) CompleteWorkOrder(ctx context.Context, woID string, completedQty int32, actor string) (*WorkOrder, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE work_orders SET completed_qty = ?, status = 'COMPLETED', updated_at = CURRENT_TIMESTAMP, updated_by = ?
		 WHERE id = ? AND status = 'IN_PROGRESS'`,
		completedQty, actor, woID,
	)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, ErrNotFound
	}
	return r.GetWorkOrder(ctx, woID)
}

// --- Scenario 13: FixedAssetRepository on mariadbFinanceRepo ---

func (r *mariadbFinanceRepo) CreateFixedAsset(ctx context.Context, asset *FixedAsset) error {
	if asset.Status == "" {
		asset.Status = "ACTIVE"
	}
	if asset.BookValue == 0 {
		asset.BookValue = asset.AcquisitionCost - asset.AccumulatedDepreciation
	}
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO fixed_assets (id, asset_code, name, acquisition_cost, salvage_value, useful_life_months, depreciation_method, accumulated_depreciation, book_value, status, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		asset.ID, asset.AssetCode, asset.Name, asset.AcquisitionCost, asset.SalvageValue, asset.UsefulLifeMonths,
		string(asset.DepreciationMethod), asset.AccumulatedDepreciation, asset.BookValue, asset.Status, now, asset.CreatedBy, now, asset.UpdatedBy,
	)
	if err != nil {
		return err
	}
	asset.CreatedAt = now
	asset.UpdatedAt = now
	return nil
}

func (r *mariadbFinanceRepo) GetFixedAsset(ctx context.Context, assetID string) (*FixedAsset, error) {
	a := &FixedAsset{}
	var method string
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT id, asset_code, name, acquisition_cost, salvage_value, useful_life_months, depreciation_method, accumulated_depreciation, book_value, status, created_at, created_by, updated_at, updated_by
		 FROM fixed_assets WHERE id = ?`, assetID,
	).Scan(&a.ID, &a.AssetCode, &a.Name, &a.AcquisitionCost, &a.SalvageValue, &a.UsefulLifeMonths,
		&method, &a.AccumulatedDepreciation, &a.BookValue, &a.Status, &a.CreatedAt, &a.CreatedBy, &a.UpdatedAt, &a.UpdatedBy)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	a.DepreciationMethod = DepreciationMethod(method)
	return a, nil
}

func (r *mariadbFinanceRepo) ApplyDepreciation(ctx context.Context, assetID string, deprAmount int64, actor string) (*FixedAsset, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE fixed_assets
		 SET accumulated_depreciation = accumulated_depreciation + ?, book_value = book_value - ?, updated_at = CURRENT_TIMESTAMP, updated_by = ?
		 WHERE id = ? AND status = 'ACTIVE' AND (book_value - ?) >= salvage_value`,
		deprAmount, deprAmount, actor, assetID, deprAmount,
	)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, ErrNotFound
	}
	return r.GetFixedAsset(ctx, assetID)
}

func (r *mariadbFinanceRepo) DisposeFixedAsset(ctx context.Context, assetID, actor string) (*FixedAsset, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE fixed_assets SET status = 'DISPOSED', updated_at = CURRENT_TIMESTAMP, updated_by = ?
		 WHERE id = ? AND status = 'ACTIVE'`,
		actor, assetID,
	)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, ErrNotFound
	}
	return r.GetFixedAsset(ctx, assetID)
}

// --- Scenario 18: LotTraceabilityRepository on mariadbInventoryRepo ---

func (r *mariadbInventoryRepo) CreateLot(ctx context.Context, lot *InventoryLot) error {
	if lot.WarehouseID == "" {
		lot.WarehouseID = "wh_default"
	}
	now := time.Now()
	if lot.ReceivedAt.IsZero() {
		lot.ReceivedAt = now
	}
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO inventory_lots (id, item_id, lot_number, warehouse_id, quantity, remaining_qty, expiry_date, received_at, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		lot.ID, lot.ItemID, lot.LotNumber, lot.WarehouseID, lot.Quantity, lot.RemainingQty, lot.ExpiryDate, lot.ReceivedAt, now, lot.CreatedBy, now, lot.UpdatedBy,
	)
	if err != nil {
		return err
	}
	lot.CreatedAt = now
	lot.UpdatedAt = now
	return nil
}

func (r *mariadbInventoryRepo) ListLotsByItem(ctx context.Context, itemID string) ([]*InventoryLot, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT id, item_id, lot_number, warehouse_id, quantity, remaining_qty, expiry_date, received_at, created_at, created_by, updated_at, updated_by
		 FROM inventory_lots WHERE item_id = ? AND remaining_qty > 0 ORDER BY expiry_date ASC, id ASC`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*InventoryLot
	for rows.Next() {
		l := &InventoryLot{}
		if err := rows.Scan(&l.ID, &l.ItemID, &l.LotNumber, &l.WarehouseID, &l.Quantity, &l.RemainingQty, &l.ExpiryDate, &l.ReceivedAt, &l.CreatedAt, &l.CreatedBy, &l.UpdatedAt, &l.UpdatedBy); err != nil {
			return nil, err
		}
		res = append(res, l)
	}
	return res, rows.Err()
}

func (r *mariadbInventoryRepo) AllocateLotsFEFO(ctx context.Context, itemID, orderID, customerID string, qty int32, actor string) ([]*LotAllocation, error) {
	if qty <= 0 {
		return nil, ErrInvalidFulfillmentQty
	}
	if actor == "" {
		actor = DefaultActorID
	}
	lots, err := r.ListLotsByItem(ctx, itemID)
	if err != nil {
		return nil, err
	}
	var totalAvail int32
	for _, l := range lots {
		totalAvail += l.RemainingQty
	}
	if totalAvail < qty {
		return nil, ErrInsufficientStock
	}

	qtyLeft := qty
	now := time.Now()
	var allocs []*LotAllocation
	for _, l := range lots {
		if qtyLeft <= 0 {
			break
		}
		take := l.RemainingQty
		if take > qtyLeft {
			take = qtyLeft
		}
		if _, err := r.router.masterDB.ExecContext(ctx,
			`UPDATE inventory_lots SET remaining_qty = remaining_qty - ?, updated_at = CURRENT_TIMESTAMP, updated_by = ? WHERE id = ?`,
			take, actor, l.ID,
		); err != nil {
			return nil, err
		}
		alloc := &LotAllocation{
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
		if _, err := r.router.masterDB.ExecContext(ctx,
			`INSERT INTO lot_allocations (id, lot_id, item_id, order_id, customer_id, quantity, allocated_at, created_at, created_by, updated_at, updated_by)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			alloc.ID, alloc.LotID, alloc.ItemID, alloc.OrderID, alloc.CustomerID, alloc.Quantity, now, now, alloc.CreatedBy, now, alloc.UpdatedBy,
		); err != nil {
			return nil, err
		}
		allocs = append(allocs, alloc)
		qtyLeft -= take
	}
	return allocs, nil
}

func (r *mariadbInventoryRepo) TraceLotRecall(ctx context.Context, itemID, lotNumber string) ([]*LotAllocation, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT la.id, la.lot_id, la.item_id, la.order_id, la.customer_id, la.quantity, la.allocated_at, la.created_at, la.created_by, la.updated_at, la.updated_by
		 FROM lot_allocations la
		 JOIN inventory_lots il ON il.id = la.lot_id
		 WHERE il.item_id = ? AND il.lot_number = ?
		 ORDER BY la.allocated_at ASC`,
		itemID, lotNumber,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*LotAllocation
	for rows.Next() {
		a := &LotAllocation{}
		if err := rows.Scan(&a.ID, &a.LotID, &a.ItemID, &a.OrderID, &a.CustomerID, &a.Quantity, &a.AllocatedAt, &a.CreatedAt, &a.CreatedBy, &a.UpdatedAt, &a.UpdatedBy); err != nil {
			return nil, err
		}
		res = append(res, a)
	}
	return res, rows.Err()
}
