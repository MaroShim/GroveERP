package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"grove/internal/db/postgres"
)

// --- Items ---

type pgItemRepo struct {
	router *pgRouter
}

func (r *pgItemRepo) Get(ctx context.Context, id string) (*Item, error) {
	row, err := r.router.readQueries().GetItem(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainItem(row), nil
}

func (r *pgItemRepo) GetBySKU(ctx context.Context, sku string) (*Item, error) {
	row, err := r.router.readQueries().GetItemBySKU(ctx, sku)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainItem(row), nil
}

func (r *pgItemRepo) List(ctx context.Context, limit, offset int32) ([]*Item, error) {
	rows, err := r.router.readQueries().ListItems(ctx, postgres.ListItemsParams{Limit: limit, Offset: offset})
	if err != nil {
		return nil, err
	}
	res := make([]*Item, len(rows))
	for i, row := range rows {
		res[i] = toDomainItem(row)
	}
	return res, nil
}

func (r *pgItemRepo) Create(ctx context.Context, item *Item) error {
	row, err := r.router.masterQueries.CreateItem(ctx, postgres.CreateItemParams{
		ID:        item.ID,
		Sku:       item.SKU,
		Name:      item.Name,
		Price:     item.Price,
		CreatedBy: item.CreatedBy,
		UpdatedBy: item.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*item = *toDomainItem(row)
	return nil
}

func (r *pgItemRepo) Update(ctx context.Context, id string, name string, price int64, updatedBy string) (*Item, error) {
	row, err := r.router.masterQueries.UpdateItem(ctx, postgres.UpdateItemParams{
		ID:        id,
		Name:      name,
		Price:     price,
		UpdatedBy: updatedBy,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainItem(row), nil
}

func toDomainItem(i postgres.Item) *Item {
	return &Item{
		ID:        i.ID,
		SKU:       i.Sku,
		Name:      i.Name,
		Price:     i.Price,
		CreatedAt: i.CreatedAt.Time,
		CreatedBy: i.CreatedBy,
		UpdatedAt: i.UpdatedAt.Time,
		UpdatedBy: i.UpdatedBy,
	}
}

// --- Inventories ---

type pgInventoryRepo struct {
	router *pgRouter
}

func (r *pgInventoryRepo) Get(ctx context.Context, itemID string) (*Inventory, error) {
	row, err := r.router.readQueries().GetInventory(ctx, itemID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainInventory(row), nil
}

// List returns up to limit inventory rows ordered by item_id for dashboard display.
func (r *pgInventoryRepo) List(ctx context.Context, limit int32) ([]*Inventory, error) {
	pool := r.router.readPool()
	if pool == nil {
		return nil, nil
	}
	rows, err := pool.Query(ctx,
		`SELECT item_id, COALESCE(warehouse_id, 'wh_default') AS warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_at, created_by, updated_at, updated_by
		 FROM inventories ORDER BY item_id LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*Inventory
	for rows.Next() {
		var i postgres.Inventory
		if err := rows.Scan(&i.ItemID, &i.WarehouseID, &i.Quantity, &i.ReservedQuantity,
			&i.SafetyStockThreshold, &i.CreatedAt, &i.CreatedBy, &i.UpdatedAt, &i.UpdatedBy); err != nil {
			continue
		}
		result = append(result, toDomainInventory(i))
	}
	return result, rows.Err()
}

func (r *pgInventoryRepo) Create(ctx context.Context, inv *Inventory) error {
	whID := inv.WarehouseID
	if whID == "" {
		whID = "wh_default"
	}
	safetyStock := inv.SafetyStockThreshold
	if safetyStock == 0 {
		safetyStock = 10
	}
	row, err := r.router.masterQueries.CreateInventory(ctx, postgres.CreateInventoryParams{
		ItemID:               inv.ItemID,
		WarehouseID:          whID,
		Quantity:             inv.Quantity,
		ReservedQuantity:     inv.ReservedQuantity,
		SafetyStockThreshold: safetyStock,
		CreatedBy:            inv.CreatedBy,
		UpdatedBy:            inv.UpdatedBy,
	})
	if err != nil {
		return err
	}
	*inv = *toDomainInventory(row)
	return nil
}

func (r *pgInventoryRepo) Reserve(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	_, err := r.ReserveReturning(ctx, itemID, qty, updatedBy)
	return err
}

func (r *pgInventoryRepo) ReserveReturning(ctx context.Context, itemID string, qty int32, updatedBy string) (*Inventory, error) {
	var row postgres.Inventory
	err := r.router.retryOnConflict(ctx, func() error {
		var qErr error
		row, qErr = r.router.masterQueries.ReserveInventory(ctx, postgres.ReserveInventoryParams{
			ItemID:           itemID,
			ReservedQuantity: qty,
			UpdatedBy:        updatedBy,
		})
		return qErr
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrInsufficientStock
		}
		return nil, err
	}
	return toDomainInventory(row), nil
}

func (r *pgInventoryRepo) ReserveWithTxReturning(ctx context.Context, itemID, warehouseID string, qty int32, txID, updatedBy string) (*Inventory, error) {
	if warehouseID == "" {
		warehouseID = "wh_default"
	}
	const cteSQL = `
		WITH upd_inv AS (
			UPDATE inventories
			SET reserved_quantity = reserved_quantity + $2,
			    updated_by = $3,
			    updated_at = CURRENT_TIMESTAMP
			WHERE item_id = $1
			  AND (quantity - reserved_quantity) >= $2
			RETURNING item_id, warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_at, created_by, updated_at, updated_by
		), ins_tx AS (
			INSERT INTO inventory_transactions (
				id, item_id, warehouse_id, transaction_type, quantity, balance_after, reference_id, created_by, updated_by
			)
			SELECT $4, item_id, $5, 'RESERVE', $2, (quantity - reserved_quantity), $3, $3, $3
			FROM upd_inv
		)
		SELECT item_id, COALESCE(warehouse_id, 'wh_default') AS warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_at, created_by, updated_at, updated_by
		FROM upd_inv
	`
	var row postgres.Inventory
	err := r.router.retryOnConflict(ctx, func() error {
		return r.router.masterDB().QueryRow(ctx, cteSQL, itemID, qty, updatedBy, txID, warehouseID).Scan(
			&row.ItemID, &row.WarehouseID, &row.Quantity, &row.ReservedQuantity,
			&row.SafetyStockThreshold, &row.CreatedAt, &row.CreatedBy, &row.UpdatedAt, &row.UpdatedBy,
		)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrInsufficientStock
		}
		return nil, err
	}
	return toDomainInventory(row), nil
}

func (r *pgInventoryRepo) Deduct(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	_, err := r.DeductReturning(ctx, itemID, qty, updatedBy)
	return err
}

func (r *pgInventoryRepo) DeductReturning(ctx context.Context, itemID string, qty int32, updatedBy string) (*Inventory, error) {
	var row postgres.Inventory
	err := r.router.retryOnConflict(ctx, func() error {
		var qErr error
		row, qErr = r.router.masterQueries.DeductInventory(ctx, postgres.DeductInventoryParams{
			ItemID:    itemID,
			Quantity:  qty,
			UpdatedBy: updatedBy,
		})
		return qErr
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrInsufficientStock
		}
		return nil, err
	}
	return toDomainInventory(row), nil
}

func (r *pgInventoryRepo) Release(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	err := r.router.retryOnConflict(ctx, func() error {
		_, qErr := r.router.masterQueries.ReleaseInventory(ctx, postgres.ReleaseInventoryParams{
			ItemID:           itemID,
			ReservedQuantity: qty,
			UpdatedBy:        updatedBy,
		})
		return qErr
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

func (r *pgInventoryRepo) Restore(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	err := r.router.retryOnConflict(ctx, func() error {
		_, qErr := r.router.masterQueries.RestoreInventory(ctx, postgres.RestoreInventoryParams{
			ItemID:    itemID,
			Quantity:  qty,
			UpdatedBy: updatedBy,
		})
		return qErr
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

func (r *pgInventoryRepo) Restock(ctx context.Context, itemID, warehouseID string, qty int32, updatedBy string) (*Inventory, error) {
	if warehouseID == "" {
		warehouseID = "wh_default"
	}
	var row postgres.Inventory
	err := r.router.retryOnConflict(ctx, func() error {
		var qErr error
		row, qErr = r.router.masterQueries.RestockInventory(ctx, postgres.RestockInventoryParams{
			ItemID:      itemID,
			WarehouseID: warehouseID,
			Quantity:    qty,
			CreatedBy:   updatedBy,
		})
		return qErr
	})
	if err != nil {
		return nil, err
	}
	return toDomainInventory(row), nil
}

func toDomainInventory(i postgres.Inventory) *Inventory {
	whID := i.WarehouseID
	if whID == "" {
		whID = "wh_default"
	}
	return &Inventory{
		ItemID:               i.ItemID,
		WarehouseID:          whID,
		Quantity:             i.Quantity,
		ReservedQuantity:     i.ReservedQuantity,
		AvailableQuantity:    i.Quantity - i.ReservedQuantity,
		SafetyStockThreshold: i.SafetyStockThreshold,
		CreatedAt:            i.CreatedAt.Time,
		CreatedBy:            i.CreatedBy,
		UpdatedAt:            i.UpdatedAt.Time,
		UpdatedBy:            i.UpdatedBy,
	}
}

// --- Inventory Transactions ---

type pgInventoryTxRepo struct {
	router *pgRouter
}

func (r *pgInventoryTxRepo) Create(ctx context.Context, tx *InventoryTransaction) error {
	whID := tx.WarehouseID
	if whID == "" {
		whID = "wh_default"
	}
	row, err := r.router.masterQueries.CreateInventoryTransaction(ctx, postgres.CreateInventoryTransactionParams{
		ID:              tx.ID,
		ItemID:          tx.ItemID,
		WarehouseID:     whID,
		TransactionType: tx.TransactionType,
		Quantity:        tx.Quantity,
		BalanceAfter:    tx.BalanceAfter,
		ReferenceID:     tx.ReferenceID,
		CreatedBy:       tx.CreatedBy,
		UpdatedBy:       tx.UpdatedBy,
	})
	if err != nil {
		return err
	}
	*tx = *toDomainInventoryTx(row)
	return nil
}

func (r *pgInventoryTxRepo) ListByItem(ctx context.Context, itemID string, limit int32) ([]*InventoryTransaction, error) {
	rows, err := r.router.readQueries().ListInventoryTransactionsByItem(ctx, postgres.ListInventoryTransactionsByItemParams{
		ItemID: itemID,
		Limit:  limit,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*InventoryTransaction, len(rows))
	for i, row := range rows {
		res[i] = toDomainInventoryTx(row)
	}
	return res, nil
}

func (r *pgInventoryTxRepo) ExistsByReference(ctx context.Context, itemID, txType, referenceID string) (bool, error) {
	return r.router.readQueries().ExistsInventoryTransactionByReference(ctx, postgres.ExistsInventoryTransactionByReferenceParams{
		ItemID:          itemID,
		TransactionType: txType,
		ReferenceID:     referenceID,
	})
}

func toDomainInventoryTx(t postgres.InventoryTransaction) *InventoryTransaction {
	whID := t.WarehouseID
	if whID == "" {
		whID = "wh_default"
	}
	return &InventoryTransaction{
		ID:              t.ID,
		ItemID:          t.ItemID,
		WarehouseID:     whID,
		TransactionType: t.TransactionType,
		Quantity:        t.Quantity,
		BalanceAfter:    t.BalanceAfter,
		ReferenceID:     t.ReferenceID,
		CreatedAt:       t.CreatedAt.Time,
		CreatedBy:       t.CreatedBy,
		UpdatedAt:       t.UpdatedAt.Time,
		UpdatedBy:       t.UpdatedBy,
	}
}

// --- Warehouses ---

type pgWarehouseRepo struct {
	router *pgRouter
}

func (r *pgWarehouseRepo) Get(ctx context.Context, id string) (*Warehouse, error) {
	row, err := r.router.readQueries().GetWarehouse(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainWarehouse(row), nil
}

func (r *pgWarehouseRepo) GetByCode(ctx context.Context, code string) (*Warehouse, error) {
	row, err := r.router.readQueries().GetWarehouseByCode(ctx, code)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainWarehouse(row), nil
}

func (r *pgWarehouseRepo) List(ctx context.Context, limit, offset int32) ([]*Warehouse, error) {
	rows, err := r.router.readQueries().ListWarehouses(ctx, postgres.ListWarehousesParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*Warehouse, len(rows))
	for i, row := range rows {
		res[i] = toDomainWarehouse(row)
	}
	return res, nil
}

func (r *pgWarehouseRepo) Create(ctx context.Context, w *Warehouse) error {
	row, err := r.router.masterQueries.CreateWarehouse(ctx, postgres.CreateWarehouseParams{
		ID:        w.ID,
		Code:      w.Code,
		Name:      w.Name,
		Location:  w.Location,
		Status:    w.Status,
		CreatedBy: w.CreatedBy,
		UpdatedBy: w.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*w = *toDomainWarehouse(row)
	return nil
}

func toDomainWarehouse(w postgres.Warehouse) *Warehouse {
	return &Warehouse{
		ID:        w.ID,
		Code:      w.Code,
		Name:      w.Name,
		Location:  w.Location,
		Status:    w.Status,
		CreatedAt: w.CreatedAt.Time,
		CreatedBy: w.CreatedBy,
		UpdatedAt: w.UpdatedAt.Time,
		UpdatedBy: w.UpdatedBy,
	}
}

func (r *pgInventoryTxRepo) ListByItemCursor(ctx context.Context, itemID, cursorID string, limit int32) ([]*InventoryTransaction, error) {
	rows, err := r.router.readQueries().ListInventoryTransactionsByItemCursor(ctx, postgres.ListInventoryTransactionsByItemCursorParams{
		ItemID:   itemID,
		Limit:    normalizeCursorLimit(limit),
		CursorID: cursorID,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*InventoryTransaction, len(rows))
	for i, row := range rows {
		res[i] = toDomainInventoryTx(row)
	}
	return res, nil
}
