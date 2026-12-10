package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"grove/internal/id"
)

// --- Scenario 08: FiscalPeriodRepository on pgFinanceRepo ---

func (r *pgFinanceRepo) OpenPeriod(ctx context.Context, companyID, fiscalPeriod, actor string) (*FiscalPeriod, error) {
	if companyID == "" {
		companyID = DefaultCompanyID
	}
	if actor == "" {
		actor = DefaultActorID
	}
	fpID := id.NewWithPrefix("fp_")
	fp := &FiscalPeriod{}
	var closedAt pgtype.Timestamptz
	var createdAt, updatedAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO fiscal_periods (id, company_id, fiscal_period, status, created_by, updated_by)
		 VALUES ($1, $2, $3, 'OPEN', $4, $4)
		 ON CONFLICT (company_id, fiscal_period)
		 DO UPDATE SET status = 'OPEN', closed_at = NULL, closed_by = '', updated_at = CURRENT_TIMESTAMP, updated_by = $4
		 RETURNING id, company_id, fiscal_period, status, closed_at, closed_by, created_at, created_by, updated_at, updated_by`,
		fpID, companyID, fiscalPeriod, actor,
	).Scan(&fp.ID, &fp.CompanyID, &fp.FiscalPeriod, &fp.Status, &closedAt, &fp.ClosedBy,
		&createdAt, &fp.CreatedBy, &updatedAt, &fp.UpdatedBy)
	if err != nil {
		return nil, err
	}
	if closedAt.Valid {
		t := closedAt.Time
		fp.ClosedAt = &t
	}
	fp.CreatedAt = createdAt.Time
	fp.UpdatedAt = updatedAt.Time
	return fp, nil
}

func (r *pgFinanceRepo) ClosePeriod(ctx context.Context, companyID, fiscalPeriod, actor string) (*FiscalPeriod, error) {
	if companyID == "" {
		companyID = DefaultCompanyID
	}
	if actor == "" {
		actor = DefaultActorID
	}
	fpID := id.NewWithPrefix("fp_")
	fp := &FiscalPeriod{}
	var closedAt, createdAt, updatedAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO fiscal_periods (id, company_id, fiscal_period, status, closed_at, closed_by, created_by, updated_by)
		 VALUES ($1, $2, $3, 'CLOSED', CURRENT_TIMESTAMP, $4, $4, $4)
		 ON CONFLICT (company_id, fiscal_period)
		 DO UPDATE SET status = 'CLOSED', closed_at = CURRENT_TIMESTAMP, closed_by = $4, updated_at = CURRENT_TIMESTAMP, updated_by = $4
		 RETURNING id, company_id, fiscal_period, status, closed_at, closed_by, created_at, created_by, updated_at, updated_by`,
		fpID, companyID, fiscalPeriod, actor,
	).Scan(&fp.ID, &fp.CompanyID, &fp.FiscalPeriod, &fp.Status, &closedAt, &fp.ClosedBy,
		&createdAt, &fp.CreatedBy, &updatedAt, &fp.UpdatedBy)
	if err != nil {
		return nil, err
	}
	if closedAt.Valid {
		t := closedAt.Time
		fp.ClosedAt = &t
	}
	fp.CreatedAt = createdAt.Time
	fp.UpdatedAt = updatedAt.Time
	return fp, nil
}

func (r *pgFinanceRepo) GetPeriod(ctx context.Context, companyID, fiscalPeriod string) (*FiscalPeriod, error) {
	if companyID == "" {
		companyID = DefaultCompanyID
	}
	fp := &FiscalPeriod{}
	var closedAt, createdAt, updatedAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, company_id, fiscal_period, status, closed_at, closed_by, created_at, created_by, updated_at, updated_by
		 FROM fiscal_periods WHERE company_id = $1 AND fiscal_period = $2`,
		companyID, fiscalPeriod,
	).Scan(&fp.ID, &fp.CompanyID, &fp.FiscalPeriod, &fp.Status, &closedAt, &fp.ClosedBy,
		&createdAt, &fp.CreatedBy, &updatedAt, &fp.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if closedAt.Valid {
		t := closedAt.Time
		fp.ClosedAt = &t
	}
	fp.CreatedAt = createdAt.Time
	fp.UpdatedAt = updatedAt.Time
	return fp, nil
}

func (r *pgFinanceRepo) IsPeriodClosed(ctx context.Context, companyID, fiscalPeriod string) (bool, error) {
	fp, err := r.GetPeriod(ctx, companyID, fiscalPeriod)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return fp.Status == "CLOSED", nil
}

// --- Scenario 06: StockTransferRepository on pgInventoryRepo ---

func (r *pgInventoryRepo) CreateStockTransfer(ctx context.Context, tr *StockTransfer) error {
	var createdAt, updatedAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO stock_transfers (id, item_id, from_warehouse_id, to_warehouse_id, quantity, status, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 RETURNING created_at, updated_at`,
		tr.ID, tr.ItemID, tr.FromWarehouseID, tr.ToWarehouseID, tr.Quantity, tr.Status, tr.CreatedBy, tr.UpdatedBy,
	).Scan(&createdAt, &updatedAt)
	if err != nil {
		return err
	}
	tr.CreatedAt = createdAt.Time
	tr.UpdatedAt = updatedAt.Time
	return nil
}

func (r *pgInventoryRepo) CompleteStockTransfer(ctx context.Context, transferID, actor string) (*StockTransfer, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	tr := &StockTransfer{}
	var receivedAt, createdAt, updatedAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE stock_transfers
			SET status = 'RECEIVED', received_at = CURRENT_TIMESTAMP, received_by = $2, updated_at = CURRENT_TIMESTAMP, updated_by = $2
			WHERE id = $1 AND status = 'IN_TRANSIT'
			RETURNING id, item_id, from_warehouse_id, to_warehouse_id, quantity, status, received_at, received_by, created_at, created_by, updated_at, updated_by
		)
		SELECT id, item_id, from_warehouse_id, to_warehouse_id, quantity, status, received_at, received_by, created_at, created_by, updated_at, updated_by
		FROM upd`,
		transferID, actor,
	).Scan(&tr.ID, &tr.ItemID, &tr.FromWarehouseID, &tr.ToWarehouseID, &tr.Quantity, &tr.Status,
		&receivedAt, &tr.ReceivedBy, &createdAt, &tr.CreatedBy, &updatedAt, &tr.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if receivedAt.Valid {
		t := receivedAt.Time
		tr.ReceivedAt = &t
	}
	tr.CreatedAt = createdAt.Time
	tr.UpdatedAt = updatedAt.Time
	return tr, nil
}

func (r *pgInventoryRepo) GetStockTransfer(ctx context.Context, transferID string) (*StockTransfer, error) {
	tr := &StockTransfer{}
	var receivedAt, createdAt, updatedAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, item_id, from_warehouse_id, to_warehouse_id, quantity, status, received_at, received_by, created_at, created_by, updated_at, updated_by
		 FROM stock_transfers WHERE id = $1`, transferID,
	).Scan(&tr.ID, &tr.ItemID, &tr.FromWarehouseID, &tr.ToWarehouseID, &tr.Quantity, &tr.Status,
		&receivedAt, &tr.ReceivedBy, &createdAt, &tr.CreatedBy, &updatedAt, &tr.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if receivedAt.Valid {
		t := receivedAt.Time
		tr.ReceivedAt = &t
	}
	tr.CreatedAt = createdAt.Time
	tr.UpdatedAt = updatedAt.Time
	return tr, nil
}

// --- Scenario 07: CostingRepository on pgInventoryRepo ---

func (r *pgInventoryRepo) AddCostLayer(ctx context.Context, layer *InventoryCostLayer) error {
	if layer.WarehouseID == "" {
		layer.WarehouseID = "wh_default"
	}
	if layer.ReceivedAt.IsZero() {
		layer.ReceivedAt = time.Now().UTC()
	}
	var createdAt, updatedAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO inventory_cost_layers (id, item_id, warehouse_id, unit_cost, remaining_qty, received_at, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 RETURNING created_at, updated_at`,
		layer.ID, layer.ItemID, layer.WarehouseID, layer.UnitCost, layer.RemainingQty, layer.ReceivedAt, layer.CreatedBy, layer.UpdatedBy,
	).Scan(&createdAt, &updatedAt)
	if err != nil {
		return err
	}
	layer.CreatedAt = createdAt.Time
	layer.UpdatedAt = updatedAt.Time
	return nil
}

func (r *pgInventoryRepo) ListCostLayers(ctx context.Context, itemID string) ([]*InventoryCostLayer, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, item_id, warehouse_id, unit_cost, remaining_qty, received_at, created_at, created_by, updated_at, updated_by
		 FROM inventory_cost_layers WHERE item_id = $1 AND remaining_qty > 0 ORDER BY received_at ASC, id ASC`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*InventoryCostLayer
	for rows.Next() {
		l := &InventoryCostLayer{}
		var recAt, cAt, uAt pgtype.Timestamptz
		if err := rows.Scan(&l.ID, &l.ItemID, &l.WarehouseID, &l.UnitCost, &l.RemainingQty, &recAt, &cAt, &l.CreatedBy, &uAt, &l.UpdatedBy); err != nil {
			return nil, err
		}
		l.ReceivedAt = recAt.Time
		l.CreatedAt = cAt.Time
		l.UpdatedAt = uAt.Time
		res = append(res, l)
	}
	return res, rows.Err()
}

func (r *pgInventoryRepo) ConsumeCostLayers(ctx context.Context, itemID string, qty int32, method CostingMethod, actor string) (int64, error) {
	if qty <= 0 {
		return 0, ErrInvalidFulfillmentQty
	}
	layers, err := r.ListCostLayers(ctx, itemID)
	if err != nil {
		return 0, err
	}
	var totalQty int32
	var totalVal int64
	for _, l := range layers {
		totalQty += l.RemainingQty
		totalVal += int64(l.RemainingQty) * l.UnitCost
	}
	if totalQty < qty {
		return 0, ErrInsufficientStock
	}

	var cogs int64
	if method == CostingMovingAvg {
		cogs = (totalVal * int64(qty)) / int64(totalQty)
	}

	qtyLeft := qty
	for _, l := range layers {
		if qtyLeft <= 0 {
			break
		}
		take := l.RemainingQty
		if take > qtyLeft {
			take = qtyLeft
		}
		if method == CostingFIFO {
			cogs += int64(take) * l.UnitCost
		}
		if _, err := r.router.masterPool.Exec(ctx,
			`UPDATE inventory_cost_layers SET remaining_qty = remaining_qty - $2, updated_at = CURRENT_TIMESTAMP, updated_by = $3 WHERE id = $1`,
			l.ID, take, actor,
		); err != nil {
			return 0, err
		}
		qtyLeft -= take
	}
	return cogs, nil
}

// --- Scenario 09: ReportingRepository on pgBillingRepo ---

func (r *pgBillingRepo) GetTrialBalance(ctx context.Context) ([]*TrialBalanceRow, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT jl.account_code,
		        COALESCE(coa.name, MAX(jl.account_name)) AS account_name,
		        COALESCE(coa.type, 'ASSET') AS account_type,
		        COALESCE(SUM(jl.debit_amount), 0) AS total_debit,
		        COALESCE(SUM(jl.credit_amount), 0) AS total_credit
		 FROM journal_lines jl
		 LEFT JOIN chart_of_accounts coa ON coa.code = jl.account_code
		 GROUP BY jl.account_code, coa.name, coa.type
		 ORDER BY jl.account_code ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*TrialBalanceRow
	for rows.Next() {
		row := &TrialBalanceRow{}
		if err := rows.Scan(&row.AccountCode, &row.AccountName, &row.AccountType, &row.TotalDebit, &row.TotalCredit); err != nil {
			return nil, err
		}
		res = append(res, row)
	}
	return res, rows.Err()
}
