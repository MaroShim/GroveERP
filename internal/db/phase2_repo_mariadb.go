package db

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"grove/internal/id"
)

// --- Scenario 08: FiscalPeriodRepository on mariadbFinanceRepo ---

func (r *mariadbFinanceRepo) OpenPeriod(ctx context.Context, companyID, fiscalPeriod, actor string) (*FiscalPeriod, error) {
	if companyID == "" {
		companyID = DefaultCompanyID
	}
	if actor == "" {
		actor = DefaultActorID
	}
	fpID := id.NewWithPrefix("fp_")
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO fiscal_periods (id, company_id, fiscal_period, status, created_by, updated_by)
		 VALUES (?, ?, ?, 'OPEN', ?, ?)
		 ON DUPLICATE KEY UPDATE status = 'OPEN', closed_at = NULL, closed_by = '', updated_at = CURRENT_TIMESTAMP, updated_by = ?`,
		fpID, companyID, fiscalPeriod, actor, actor, actor,
	)
	if err != nil {
		return nil, err
	}
	return r.GetPeriod(ctx, companyID, fiscalPeriod)
}

func (r *mariadbFinanceRepo) ClosePeriod(ctx context.Context, companyID, fiscalPeriod, actor string) (*FiscalPeriod, error) {
	if companyID == "" {
		companyID = DefaultCompanyID
	}
	if actor == "" {
		actor = DefaultActorID
	}
	fpID := id.NewWithPrefix("fp_")
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO fiscal_periods (id, company_id, fiscal_period, status, closed_at, closed_by, created_by, updated_by)
		 VALUES (?, ?, ?, 'CLOSED', CURRENT_TIMESTAMP, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE status = 'CLOSED', closed_at = CURRENT_TIMESTAMP, closed_by = ?, updated_at = CURRENT_TIMESTAMP, updated_by = ?`,
		fpID, companyID, fiscalPeriod, actor, actor, actor, actor, actor,
	)
	if err != nil {
		return nil, err
	}
	return r.GetPeriod(ctx, companyID, fiscalPeriod)
}

func (r *mariadbFinanceRepo) GetPeriod(ctx context.Context, companyID, fiscalPeriod string) (*FiscalPeriod, error) {
	if companyID == "" {
		companyID = DefaultCompanyID
	}
	fp := &FiscalPeriod{}
	var closedAt sql.NullTime
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT id, company_id, fiscal_period, status, closed_at, closed_by, created_at, created_by, updated_at, updated_by
		 FROM fiscal_periods WHERE company_id = ? AND fiscal_period = ?`,
		companyID, fiscalPeriod,
	).Scan(&fp.ID, &fp.CompanyID, &fp.FiscalPeriod, &fp.Status, &closedAt, &fp.ClosedBy,
		&fp.CreatedAt, &fp.CreatedBy, &fp.UpdatedAt, &fp.UpdatedBy)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if closedAt.Valid {
		t := closedAt.Time
		fp.ClosedAt = &t
	}
	return fp, nil
}

func (r *mariadbFinanceRepo) IsPeriodClosed(ctx context.Context, companyID, fiscalPeriod string) (bool, error) {
	fp, err := r.GetPeriod(ctx, companyID, fiscalPeriod)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return fp.Status == "CLOSED", nil
}

// --- Scenario 06: StockTransferRepository on mariadbInventoryRepo ---

func (r *mariadbInventoryRepo) CreateStockTransfer(ctx context.Context, tr *StockTransfer) error {
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO stock_transfers (id, item_id, from_warehouse_id, to_warehouse_id, quantity, status, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tr.ID, tr.ItemID, tr.FromWarehouseID, tr.ToWarehouseID, tr.Quantity, tr.Status, now, tr.CreatedBy, now, tr.UpdatedBy,
	)
	if err != nil {
		return err
	}
	tr.CreatedAt = now
	tr.UpdatedAt = now
	return nil
}

func (r *mariadbInventoryRepo) CompleteStockTransfer(ctx context.Context, transferID, actor string) (*StockTransfer, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE stock_transfers
		 SET status = 'RECEIVED', received_at = CURRENT_TIMESTAMP, received_by = ?, updated_at = CURRENT_TIMESTAMP, updated_by = ?
		 WHERE id = ? AND status = 'IN_TRANSIT'`,
		actor, actor, transferID,
	)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, ErrNotFound
	}
	return r.GetStockTransfer(ctx, transferID)
}

func (r *mariadbInventoryRepo) GetStockTransfer(ctx context.Context, transferID string) (*StockTransfer, error) {
	tr := &StockTransfer{}
	var receivedAt sql.NullTime
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT id, item_id, from_warehouse_id, to_warehouse_id, quantity, status, received_at, received_by, created_at, created_by, updated_at, updated_by
		 FROM stock_transfers WHERE id = ?`, transferID,
	).Scan(&tr.ID, &tr.ItemID, &tr.FromWarehouseID, &tr.ToWarehouseID, &tr.Quantity, &tr.Status,
		&receivedAt, &tr.ReceivedBy, &tr.CreatedAt, &tr.CreatedBy, &tr.UpdatedAt, &tr.UpdatedBy)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if receivedAt.Valid {
		t := receivedAt.Time
		tr.ReceivedAt = &t
	}
	return tr, nil
}

// --- Scenario 07: CostingRepository on mariadbInventoryRepo ---

func (r *mariadbInventoryRepo) AddCostLayer(ctx context.Context, layer *InventoryCostLayer) error {
	if layer.WarehouseID == "" {
		layer.WarehouseID = "wh_default"
	}
	now := time.Now()
	if layer.ReceivedAt.IsZero() {
		layer.ReceivedAt = now
	}
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO inventory_cost_layers (id, item_id, warehouse_id, unit_cost, remaining_qty, received_at, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		layer.ID, layer.ItemID, layer.WarehouseID, layer.UnitCost, layer.RemainingQty, layer.ReceivedAt, now, layer.CreatedBy, now, layer.UpdatedBy,
	)
	if err != nil {
		return err
	}
	layer.CreatedAt = now
	layer.UpdatedAt = now
	return nil
}

func (r *mariadbInventoryRepo) ListCostLayers(ctx context.Context, itemID string) ([]*InventoryCostLayer, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT id, item_id, warehouse_id, unit_cost, remaining_qty, received_at, created_at, created_by, updated_at, updated_by
		 FROM inventory_cost_layers WHERE item_id = ? AND remaining_qty > 0 ORDER BY received_at ASC, id ASC`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*InventoryCostLayer
	for rows.Next() {
		l := &InventoryCostLayer{}
		if err := rows.Scan(&l.ID, &l.ItemID, &l.WarehouseID, &l.UnitCost, &l.RemainingQty, &l.ReceivedAt, &l.CreatedAt, &l.CreatedBy, &l.UpdatedAt, &l.UpdatedBy); err != nil {
			return nil, err
		}
		res = append(res, l)
	}
	return res, rows.Err()
}

func (r *mariadbInventoryRepo) ConsumeCostLayers(ctx context.Context, itemID string, qty int32, method CostingMethod, actor string) (int64, error) {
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
		if _, err := r.router.masterDB.ExecContext(ctx,
			`UPDATE inventory_cost_layers SET remaining_qty = remaining_qty - ?, updated_at = CURRENT_TIMESTAMP, updated_by = ? WHERE id = ?`,
			take, actor, l.ID,
		); err != nil {
			return 0, err
		}
		qtyLeft -= take
	}
	return cogs, nil
}

// --- Scenario 09: ReportingRepository on mariadbBillingRepo ---

func (r *mariadbBillingRepo) GetTrialBalance(ctx context.Context) ([]*TrialBalanceRow, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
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
