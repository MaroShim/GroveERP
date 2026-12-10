package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"grove/internal/id"
)

// --- Scenarios 11 & 12: ManufacturingRepository on pgProcurementRepo ---

func (r *pgProcurementRepo) CreateBOM(ctx context.Context, bom *BOMHeader, lines []*BOMLine) error {
	if bom.Version == "" {
		bom.Version = "v1"
	}
	if bom.Status == "" {
		bom.Status = "ACTIVE"
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO bom_headers (id, product_item_id, version, status, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6) RETURNING created_at, updated_at`,
		bom.ID, bom.ProductItemID, bom.Version, bom.Status, bom.CreatedBy, bom.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		return err
	}
	bom.CreatedAt = cAt.Time
	bom.UpdatedAt = uAt.Time
	for _, l := range lines {
		l.BOMID = bom.ID
		var lcAt, luAt pgtype.Timestamptz
		if err := r.router.masterPool.QueryRow(ctx,
			`INSERT INTO bom_lines (id, bom_id, component_item_id, quantity_per_unit, created_by, updated_by)
			 VALUES ($1, $2, $3, $4, $5, $6) RETURNING created_at, updated_at`,
			l.ID, l.BOMID, l.ComponentItemID, l.QuantityPerUnit, l.CreatedBy, l.UpdatedBy,
		).Scan(&lcAt, &luAt); err != nil {
			return err
		}
		l.CreatedAt = lcAt.Time
		l.UpdatedAt = luAt.Time
	}
	bom.Lines = lines
	return nil
}

func (r *pgProcurementRepo) GetActiveBOMByProduct(ctx context.Context, productItemID string) (*BOMHeader, error) {
	bom := &BOMHeader{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, product_item_id, version, status, created_at, created_by, updated_at, updated_by
		 FROM bom_headers WHERE product_item_id = $1 AND status = 'ACTIVE' ORDER BY created_at DESC LIMIT 1`,
		productItemID,
	).Scan(&bom.ID, &bom.ProductItemID, &bom.Version, &bom.Status, &cAt, &bom.CreatedBy, &uAt, &bom.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	bom.CreatedAt = cAt.Time
	bom.UpdatedAt = uAt.Time

	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, bom_id, component_item_id, quantity_per_unit, created_at, created_by, updated_at, updated_by
		 FROM bom_lines WHERE bom_id = $1 ORDER BY id ASC`, bom.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		l := &BOMLine{}
		var lcAt, luAt pgtype.Timestamptz
		if err := rows.Scan(&l.ID, &l.BOMID, &l.ComponentItemID, &l.QuantityPerUnit, &lcAt, &l.CreatedBy, &luAt, &l.UpdatedBy); err != nil {
			return nil, err
		}
		l.CreatedAt = lcAt.Time
		l.UpdatedAt = luAt.Time
		bom.Lines = append(bom.Lines, l)
	}
	return bom, rows.Err()
}

func (r *pgProcurementRepo) CreateWorkOrder(ctx context.Context, wo *WorkOrder) error {
	if wo.Status == "" {
		wo.Status = "PLANNED"
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO work_orders (id, wo_number, product_item_id, bom_id, planned_qty, completed_qty, wip_cost, status, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING created_at, updated_at`,
		wo.ID, wo.WONumber, wo.ProductItemID, wo.BOMID, wo.PlannedQty, wo.CompletedQty, wo.WIPCost, wo.Status, wo.CreatedBy, wo.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	wo.CreatedAt = cAt.Time
	wo.UpdatedAt = uAt.Time
	return nil
}

func (r *pgProcurementRepo) GetWorkOrder(ctx context.Context, woID string) (*WorkOrder, error) {
	wo := &WorkOrder{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, wo_number, product_item_id, bom_id, planned_qty, completed_qty, wip_cost, status, created_at, created_by, updated_at, updated_by
		 FROM work_orders WHERE id = $1`, woID,
	).Scan(&wo.ID, &wo.WONumber, &wo.ProductItemID, &wo.BOMID, &wo.PlannedQty, &wo.CompletedQty, &wo.WIPCost, &wo.Status, &cAt, &wo.CreatedBy, &uAt, &wo.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	wo.CreatedAt = cAt.Time
	wo.UpdatedAt = uAt.Time
	return wo, nil
}

func (r *pgProcurementRepo) AddWorkOrderWIP(ctx context.Context, woID string, costDelta int64, actor string) (*WorkOrder, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	wo := &WorkOrder{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE work_orders
			SET wip_cost = wip_cost + $2, status = 'IN_PROGRESS', updated_at = CURRENT_TIMESTAMP, updated_by = $3
			WHERE id = $1 AND status <> 'COMPLETED'
			RETURNING id, wo_number, product_item_id, bom_id, planned_qty, completed_qty, wip_cost, status, created_at, created_by, updated_at, updated_by
		)
		SELECT id, wo_number, product_item_id, bom_id, planned_qty, completed_qty, wip_cost, status, created_at, created_by, updated_at, updated_by FROM upd`,
		woID, costDelta, actor,
	).Scan(&wo.ID, &wo.WONumber, &wo.ProductItemID, &wo.BOMID, &wo.PlannedQty, &wo.CompletedQty, &wo.WIPCost, &wo.Status, &cAt, &wo.CreatedBy, &uAt, &wo.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	wo.CreatedAt = cAt.Time
	wo.UpdatedAt = uAt.Time
	return wo, nil
}

func (r *pgProcurementRepo) CompleteWorkOrder(ctx context.Context, woID string, completedQty int32, actor string) (*WorkOrder, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	wo := &WorkOrder{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE work_orders
			SET completed_qty = $2, status = 'COMPLETED', updated_at = CURRENT_TIMESTAMP, updated_by = $3
			WHERE id = $1 AND status = 'IN_PROGRESS'
			RETURNING id, wo_number, product_item_id, bom_id, planned_qty, completed_qty, wip_cost, status, created_at, created_by, updated_at, updated_by
		)
		SELECT id, wo_number, product_item_id, bom_id, planned_qty, completed_qty, wip_cost, status, created_at, created_by, updated_at, updated_by FROM upd`,
		woID, completedQty, actor,
	).Scan(&wo.ID, &wo.WONumber, &wo.ProductItemID, &wo.BOMID, &wo.PlannedQty, &wo.CompletedQty, &wo.WIPCost, &wo.Status, &cAt, &wo.CreatedBy, &uAt, &wo.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	wo.CreatedAt = cAt.Time
	wo.UpdatedAt = uAt.Time
	return wo, nil
}

// --- Scenario 13: FixedAssetRepository on pgFinanceRepo ---

func (r *pgFinanceRepo) CreateFixedAsset(ctx context.Context, asset *FixedAsset) error {
	if asset.Status == "" {
		asset.Status = "ACTIVE"
	}
	if asset.BookValue == 0 {
		asset.BookValue = asset.AcquisitionCost - asset.AccumulatedDepreciation
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO fixed_assets (id, asset_code, name, acquisition_cost, salvage_value, useful_life_months, depreciation_method, accumulated_depreciation, book_value, status, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING created_at, updated_at`,
		asset.ID, asset.AssetCode, asset.Name, asset.AcquisitionCost, asset.SalvageValue, asset.UsefulLifeMonths,
		string(asset.DepreciationMethod), asset.AccumulatedDepreciation, asset.BookValue, asset.Status, asset.CreatedBy, asset.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	asset.CreatedAt = cAt.Time
	asset.UpdatedAt = uAt.Time
	return nil
}

func (r *pgFinanceRepo) GetFixedAsset(ctx context.Context, assetID string) (*FixedAsset, error) {
	a := &FixedAsset{}
	var method string
	var cAt, uAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, asset_code, name, acquisition_cost, salvage_value, useful_life_months, depreciation_method, accumulated_depreciation, book_value, status, created_at, created_by, updated_at, updated_by
		 FROM fixed_assets WHERE id = $1`, assetID,
	).Scan(&a.ID, &a.AssetCode, &a.Name, &a.AcquisitionCost, &a.SalvageValue, &a.UsefulLifeMonths,
		&method, &a.AccumulatedDepreciation, &a.BookValue, &a.Status, &cAt, &a.CreatedBy, &uAt, &a.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	a.DepreciationMethod = DepreciationMethod(method)
	a.CreatedAt = cAt.Time
	a.UpdatedAt = uAt.Time
	return a, nil
}

func (r *pgFinanceRepo) ApplyDepreciation(ctx context.Context, assetID string, deprAmount int64, actor string) (*FixedAsset, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	a := &FixedAsset{}
	var method string
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE fixed_assets
			SET accumulated_depreciation = accumulated_depreciation + $2,
			    book_value = book_value - $2,
			    updated_at = CURRENT_TIMESTAMP,
			    updated_by = $3
			WHERE id = $1 AND status = 'ACTIVE' AND (book_value - $2) >= salvage_value
			RETURNING id, asset_code, name, acquisition_cost, salvage_value, useful_life_months, depreciation_method, accumulated_depreciation, book_value, status, created_at, created_by, updated_at, updated_by
		)
		SELECT id, asset_code, name, acquisition_cost, salvage_value, useful_life_months, depreciation_method, accumulated_depreciation, book_value, status, created_at, created_by, updated_at, updated_by FROM upd`,
		assetID, deprAmount, actor,
	).Scan(&a.ID, &a.AssetCode, &a.Name, &a.AcquisitionCost, &a.SalvageValue, &a.UsefulLifeMonths,
		&method, &a.AccumulatedDepreciation, &a.BookValue, &a.Status, &cAt, &a.CreatedBy, &uAt, &a.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	a.DepreciationMethod = DepreciationMethod(method)
	a.CreatedAt = cAt.Time
	a.UpdatedAt = uAt.Time
	return a, nil
}

func (r *pgFinanceRepo) DisposeFixedAsset(ctx context.Context, assetID, actor string) (*FixedAsset, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	a := &FixedAsset{}
	var method string
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE fixed_assets
			SET status = 'DISPOSED', updated_at = CURRENT_TIMESTAMP, updated_by = $2
			WHERE id = $1 AND status = 'ACTIVE'
			RETURNING id, asset_code, name, acquisition_cost, salvage_value, useful_life_months, depreciation_method, accumulated_depreciation, book_value, status, created_at, created_by, updated_at, updated_by
		)
		SELECT id, asset_code, name, acquisition_cost, salvage_value, useful_life_months, depreciation_method, accumulated_depreciation, book_value, status, created_at, created_by, updated_at, updated_by FROM upd`,
		assetID, actor,
	).Scan(&a.ID, &a.AssetCode, &a.Name, &a.AcquisitionCost, &a.SalvageValue, &a.UsefulLifeMonths,
		&method, &a.AccumulatedDepreciation, &a.BookValue, &a.Status, &cAt, &a.CreatedBy, &uAt, &a.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	a.DepreciationMethod = DepreciationMethod(method)
	a.CreatedAt = cAt.Time
	a.UpdatedAt = uAt.Time
	return a, nil
}

// --- Scenario 18: LotTraceabilityRepository on pgInventoryRepo ---

func (r *pgInventoryRepo) CreateLot(ctx context.Context, lot *InventoryLot) error {
	if lot.WarehouseID == "" {
		lot.WarehouseID = "wh_default"
	}
	if lot.ReceivedAt.IsZero() {
		lot.ReceivedAt = time.Now().UTC()
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO inventory_lots (id, item_id, lot_number, warehouse_id, quantity, remaining_qty, expiry_date, received_at, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING created_at, updated_at`,
		lot.ID, lot.ItemID, lot.LotNumber, lot.WarehouseID, lot.Quantity, lot.RemainingQty, lot.ExpiryDate, lot.ReceivedAt, lot.CreatedBy, lot.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	lot.CreatedAt = cAt.Time
	lot.UpdatedAt = uAt.Time
	return nil
}

func (r *pgInventoryRepo) ListLotsByItem(ctx context.Context, itemID string) ([]*InventoryLot, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, item_id, lot_number, warehouse_id, quantity, remaining_qty, expiry_date, received_at, created_at, created_by, updated_at, updated_by
		 FROM inventory_lots WHERE item_id = $1 AND remaining_qty > 0 ORDER BY expiry_date ASC, id ASC`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*InventoryLot
	for rows.Next() {
		l := &InventoryLot{}
		var expAt, recAt, cAt, uAt pgtype.Timestamptz
		if err := rows.Scan(&l.ID, &l.ItemID, &l.LotNumber, &l.WarehouseID, &l.Quantity, &l.RemainingQty, &expAt, &recAt, &cAt, &l.CreatedBy, &uAt, &l.UpdatedBy); err != nil {
			return nil, err
		}
		l.ExpiryDate = expAt.Time
		l.ReceivedAt = recAt.Time
		l.CreatedAt = cAt.Time
		l.UpdatedAt = uAt.Time
		res = append(res, l)
	}
	return res, rows.Err()
}

func (r *pgInventoryRepo) AllocateLotsFEFO(ctx context.Context, itemID, orderID, customerID string, qty int32, actor string) ([]*LotAllocation, error) {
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
	var allocs []*LotAllocation
	for _, l := range lots {
		if qtyLeft <= 0 {
			break
		}
		take := l.RemainingQty
		if take > qtyLeft {
			take = qtyLeft
		}
		if _, err := r.router.masterPool.Exec(ctx,
			`UPDATE inventory_lots SET remaining_qty = remaining_qty - $2, updated_at = CURRENT_TIMESTAMP, updated_by = $3 WHERE id = $1`,
			l.ID, take, actor,
		); err != nil {
			return nil, err
		}
		alloc := &LotAllocation{
			ID:         id.NewWithPrefix("la_"),
			LotID:      l.ID,
			ItemID:     itemID,
			OrderID:    orderID,
			CustomerID: customerID,
			Quantity:   take,
			CreatedBy:  actor,
			UpdatedBy:  actor,
		}
		var allocAt, cAt, uAt pgtype.Timestamptz
		if err := r.router.masterPool.QueryRow(ctx,
			`INSERT INTO lot_allocations (id, lot_id, item_id, order_id, customer_id, quantity, created_by, updated_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING allocated_at, created_at, updated_at`,
			alloc.ID, alloc.LotID, alloc.ItemID, alloc.OrderID, alloc.CustomerID, alloc.Quantity, alloc.CreatedBy, alloc.UpdatedBy,
		).Scan(&allocAt, &cAt, &uAt); err != nil {
			return nil, err
		}
		alloc.AllocatedAt = allocAt.Time
		alloc.CreatedAt = cAt.Time
		alloc.UpdatedAt = uAt.Time
		allocs = append(allocs, alloc)
		qtyLeft -= take
	}
	return allocs, nil
}

func (r *pgInventoryRepo) TraceLotRecall(ctx context.Context, itemID, lotNumber string) ([]*LotAllocation, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT la.id, la.lot_id, la.item_id, la.order_id, la.customer_id, la.quantity, la.allocated_at, la.created_at, la.created_by, la.updated_at, la.updated_by
		 FROM lot_allocations la
		 JOIN inventory_lots il ON il.id = la.lot_id
		 WHERE il.item_id = $1 AND il.lot_number = $2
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
		var allocAt, cAt, uAt pgtype.Timestamptz
		if err := rows.Scan(&a.ID, &a.LotID, &a.ItemID, &a.OrderID, &a.CustomerID, &a.Quantity, &allocAt, &cAt, &a.CreatedBy, &uAt, &a.UpdatedBy); err != nil {
			return nil, err
		}
		a.AllocatedAt = allocAt.Time
		a.CreatedAt = cAt.Time
		a.UpdatedAt = uAt.Time
		res = append(res, a)
	}
	return res, rows.Err()
}
