package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"grove/internal/db/postgres"
)

type pgRouter struct {
	masterPool     *pgxpool.Pool
	masterTx       pgx.Tx
	replicaPools   []*pgxpool.Pool
	masterQueries  *postgres.Queries
	replicaQueries []*postgres.Queries
	replicaIndex   uint64
}

func (r *pgRouter) masterDB() postgres.DBTX {
	if r.masterTx != nil {
		return r.masterTx
	}
	return r.masterPool
}

// retryOnConflict retries fn on transient PG/PGWire serialization (40001) or deadlock (40P01)
// conflicts when executing outside an outer pgUOW transaction.
func (r *pgRouter) retryOnConflict(ctx context.Context, fn func() error) error {
	attempts := 5
	if r.masterTx != nil {
		attempts = 1 // Let outer pgUOW retry the entire transaction
	}
	return retryOnConflict(ctx, attempts, isPGRetryableConflict, fn)
}

func (r *pgRouter) withMasterTx(ctx context.Context, fn func(qtx *postgres.Queries) error) error {
	if r.masterTx != nil {
		return fn(r.masterQueries)
	}
	tx, err := r.masterPool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin tx: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := fn(r.masterQueries.WithTx(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit tx: %w", err)
	}
	return nil
}

func newPGRouter(masterPool *pgxpool.Pool, replicaPools []*pgxpool.Pool) *pgRouter {
	rQueries := make([]*postgres.Queries, len(replicaPools))
	for i, pool := range replicaPools {
		if pool != nil {
			rQueries[i] = postgres.New(pool)
		}
	}
	var mQueries *postgres.Queries
	if masterPool != nil {
		mQueries = postgres.New(masterPool)
	}
	return &pgRouter{
		masterPool:     masterPool,
		replicaPools:   replicaPools,
		masterQueries:  mQueries,
		replicaQueries: rQueries,
	}
}

func (r *pgRouter) readPool() *pgxpool.Pool {
	if len(r.replicaPools) == 0 {
		return r.masterPool
	}
	idx := atomic.AddUint64(&r.replicaIndex, 1) % uint64(len(r.replicaPools))
	pool := r.replicaPools[idx]
	if pool != nil {
		return pool
	}
	return r.masterPool
}

func (r *pgRouter) readQueries() *postgres.Queries {
	if len(r.replicaQueries) == 0 {
		return r.masterQueries
	}
	idx := atomic.AddUint64(&r.replicaIndex, 1) % uint64(len(r.replicaQueries))
	if q := r.replicaQueries[idx]; q != nil {
		return q
	}
	return r.masterQueries
}

func isPGUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "duplicate key") || strings.Contains(msg, "23505") || strings.Contains(msg, "UNIQUE constraint")
}

type postgresRegistry struct {
	router      *pgRouter
	items       *pgItemRepo
	inventories *pgInventoryRepo
	invTx       *pgInventoryTxRepo
	warehouses  *pgWarehouseRepo
	orders      *pgOrderRepo
	billing     *pgBillingRepo
	finance     *pgFinanceRepo
	customers   *pgCustomerRepo
	hrm         *pgHRMRepo
	procurement *pgProcurementRepo
	payroll     *pgPayrollRepo
	outbox      *pgOutboxRepo
}

func NewPostgresRegistry(pool *pgxpool.Pool) RepositoryRegistry {
	return NewPostgresRegistryWithReplica(pool, nil)
}

func NewPostgresRegistryWithReplica(pool *pgxpool.Pool, replicas []*pgxpool.Pool) RepositoryRegistry {
	router := newPGRouter(pool, replicas)
	return &postgresRegistry{
		router:      router,
		items:       &pgItemRepo{router: router},
		inventories: &pgInventoryRepo{router: router},
		invTx:       &pgInventoryTxRepo{router: router},
		warehouses:  &pgWarehouseRepo{router: router},
		orders:      &pgOrderRepo{router: router},
		billing:     &pgBillingRepo{router: router},
		finance:     &pgFinanceRepo{router: router},
		customers:   &pgCustomerRepo{router: router},
		hrm:         &pgHRMRepo{router: router},
		procurement: &pgProcurementRepo{router: router},
		payroll:     &pgPayrollRepo{router: router},
		outbox:      &pgOutboxRepo{router: router},
	}
}

func (r *postgresRegistry) Items() ItemRepository                                   { return r.items }
func (r *postgresRegistry) Inventories() InventoryRepository                         { return r.inventories }
func (r *postgresRegistry) InventoryTransactions() InventoryTransactionRepository   { return r.invTx }
func (r *postgresRegistry) Warehouses() WarehouseRepository                         { return r.warehouses }
func (r *postgresRegistry) Orders() OrderRepository                                 { return r.orders }
func (r *postgresRegistry) Billing() BillingRepository                               { return r.billing }
func (r *postgresRegistry) Finance() FinanceRepository                               { return r.finance }
func (r *postgresRegistry) Customers() CustomerRepository                           { return r.customers }
func (r *postgresRegistry) HRM() HRMRepository                                       { return r.hrm }
func (r *postgresRegistry) Procurement() ProcurementRepository                       { return r.procurement }
func (r *postgresRegistry) Payroll() PayrollRepository                               { return r.payroll }
func (r *postgresRegistry) Outbox() OutboxRepository                                 { return r.outbox }
func (r *postgresRegistry) Close() error {
	r.router.masterPool.Close()
	for _, rep := range r.router.replicaPools {
		if rep != nil {
			rep.Close()
		}
	}
	return nil
}

// CreateOrderAtomic executes the full E2E order lifecycle (stock reservation + inventory tx +
// order + order item + outbox + invoice + double-entry journal) in a single-roundtrip Writable CTE.
func (r *postgresRegistry) CreateOrderAtomic(ctx context.Context, req AtomicOrderRequest) (*Inventory, error) {
	whID, payloadStr, err := prepareAtomicOrderRequest(req)
	if err != nil {
		return nil, err
	}

	const cteSQL = `
		WITH upd_inv AS (
			UPDATE inventories
			SET reserved_quantity = reserved_quantity + $2,
			    updated_by = $17,
			    updated_at = CURRENT_TIMESTAMP
			WHERE item_id = $1
			  AND (quantity - reserved_quantity) >= $2
			RETURNING item_id, warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_at, created_by, updated_at, updated_by
		), ins_inv_tx AS (
			INSERT INTO inventory_transactions (
				id, item_id, warehouse_id, transaction_type, quantity, balance_after, reference_id, created_by, updated_by
			)
			SELECT $4, item_id, $3, 'RESERVE', $2, (quantity - reserved_quantity), $5, $17, $17
			FROM upd_inv
		), ins_order AS (
			INSERT INTO orders (
				id, customer_id, total_amount, status, idempotency_key, created_by, updated_by
			)
			SELECT $5, $7, $9, 'CONFIRMED', NULLIF($10, ''), $17, $17
			FROM upd_inv
		), ins_item AS (
			INSERT INTO order_items (
				id, order_id, item_id, quantity, unit_price, created_by, updated_by
			)
			SELECT $6, $5, $1, $2, $8, $17, $17
			FROM upd_inv
		), ins_outbox AS (
			INSERT INTO outbox_events (
				id, aggregate_type, aggregate_id, event_type, payload, status, retry_count, created_by, updated_by
			)
			SELECT $11, 'order', $5, 'order.created', $12, 'PENDING', 0, $17, $17
			FROM upd_inv
		), ins_invoice AS (
			INSERT INTO invoices (
				id, order_id, idempotency_key, amount, status, created_by, updated_by
			)
			SELECT $13, $5, $13, $9, 'ISSUED', $17, $17
			FROM upd_inv
		), ins_je AS (
			INSERT INTO journal_entries (
				id, invoice_id, description, total_amount, created_by, updated_by
			)
			SELECT $14, $13, $5, $9, $17, $17
			FROM upd_inv
		), ins_jl AS (
			INSERT INTO journal_lines (
				id, journal_entry_id, account_code, account_name, debit_amount, credit_amount, created_by, updated_by
			)
			SELECT $15, $14, '1100', 'Accounts Receivable', $9, 0, $17, $17 FROM upd_inv
			UNION ALL
			SELECT $16, $14, '4001', 'Product Sales', 0, $9, $17, $17 FROM upd_inv
		)
		SELECT item_id, COALESCE(warehouse_id, 'wh_default') AS warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_at, created_by, updated_at, updated_by
		FROM upd_inv
	`

	var row postgres.Inventory
	err = r.router.retryOnConflict(ctx, func() error {
		return r.router.masterDB().QueryRow(ctx, cteSQL,
			req.ItemID, req.Quantity, whID, req.InvTxID,
			req.OrderID, req.OrderItemID, req.CustomerID, req.UnitPrice, req.TotalAmount, req.IdempotencyKey,
			req.OutboxEventID, payloadStr, req.InvoiceID, req.JournalID, req.DebitLineID, req.CreditLineID, req.Operator,
		).Scan(
			&row.ItemID, &row.WarehouseID, &row.Quantity, &row.ReservedQuantity,
			&row.SafetyStockThreshold, &row.CreatedAt, &row.CreatedBy, &row.UpdatedAt, &row.UpdatedBy,
		)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrInsufficientStock
		}
		if isPGUniqueViolation(err) {
			return nil, ErrDuplicateKey
		}
		return nil, err
	}
	return toDomainInventory(row), nil
}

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

// --- Orders ---

type pgOrderRepo struct {
	router *pgRouter
}

func buildMultiItemOutboxCTE(order *Order, ik pgtype.Text, items []*OrderItem, outbox *OutboxEvent) (string, []any) {
	var b strings.Builder
	args := make([]any, 0, 7+len(items)*6+9)
	args = append(args, order.ID, order.CustomerID, order.TotalAmount, order.Status, ik, order.CreatedBy, order.UpdatedBy)

	b.WriteString(`
		WITH ins_order AS (
			INSERT INTO orders (id, customer_id, total_amount, status, idempotency_key, created_by, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING created_at, updated_at
		), ins_items AS (
			INSERT INTO order_items (id, order_id, item_id, quantity, unit_price, created_by, updated_by)
			VALUES `)

	paramIdx := 8
	for i, it := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "($%d, $1, $%d, $%d, $%d, $%d, $%d)",
			paramIdx, paramIdx+1, paramIdx+2, paramIdx+3, paramIdx+4, paramIdx+5)
		args = append(args, it.ID, it.ItemID, it.Quantity, it.UnitPrice, it.CreatedBy, it.UpdatedBy)
		paramIdx += 6
	}

	fmt.Fprintf(&b, `
			RETURNING created_at, updated_at
		), ins_outbox AS (
			INSERT INTO outbox_events (id, aggregate_type, aggregate_id, event_type, payload, status, retry_count, created_by, updated_by)
			VALUES ($%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d)
			RETURNING created_at, updated_at
		)
		SELECT o.created_at, o.updated_at, i.created_at, i.updated_at, e.created_at, e.updated_at
		FROM ins_order o, ins_items i, ins_outbox e
		LIMIT 1`,
		paramIdx, paramIdx+1, paramIdx+2, paramIdx+3, paramIdx+4, paramIdx+5, paramIdx+6, paramIdx+7, paramIdx+8)
	args = append(args, outbox.ID, outbox.AggregateType, outbox.AggregateID, outbox.EventType, outbox.Payload, outbox.Status, outbox.RetryCount, outbox.CreatedBy, outbox.UpdatedBy)
	return b.String(), args
}

func (r *pgOrderRepo) Create(ctx context.Context, order *Order, items []*OrderItem) error {
	return r.CreateWithOutbox(ctx, order, items, nil)
}

func (r *pgOrderRepo) CreateWithOutbox(ctx context.Context, order *Order, items []*OrderItem, outbox *OutboxEvent) error {
	var ik pgtype.Text
	if order.IdempotencyKey != "" {
		ik = pgtype.Text{String: order.IdempotencyKey, Valid: true}
	}

	// Fast-path 1: collapse Order + single OrderItem + OutboxEvent into a 1-roundtrip atomic CTE.
	if len(items) == 1 && outbox != nil {
		it := items[0]
		const cteSQL = `
			WITH ins_order AS (
				INSERT INTO orders (id, customer_id, total_amount, status, idempotency_key, created_by, updated_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7)
				RETURNING created_at, updated_at
			), ins_item AS (
				INSERT INTO order_items (id, order_id, item_id, quantity, unit_price, created_by, updated_by)
				VALUES ($8, $1, $9, $10, $11, $12, $13)
				RETURNING created_at, updated_at
			), ins_outbox AS (
				INSERT INTO outbox_events (id, aggregate_type, aggregate_id, event_type, payload, status, retry_count, created_by, updated_by)
				VALUES ($14, $15, $16, $17, $18, $19, $20, $21, $22)
				RETURNING created_at, updated_at
			)
			SELECT o.created_at, o.updated_at, i.created_at, i.updated_at, e.created_at, e.updated_at
			FROM ins_order o, ins_item i, ins_outbox e
		`
		var oCreated, oUpdated, iCreated, iUpdated, eCreated, eUpdated pgtype.Timestamptz
		err := r.router.retryOnConflict(ctx, func() error {
			return r.router.masterDB().QueryRow(ctx, cteSQL,
				order.ID, order.CustomerID, order.TotalAmount, order.Status, ik, order.CreatedBy, order.UpdatedBy,
				it.ID, it.ItemID, it.Quantity, it.UnitPrice, it.CreatedBy, it.UpdatedBy,
				outbox.ID, outbox.AggregateType, outbox.AggregateID, outbox.EventType, outbox.Payload, outbox.Status, outbox.RetryCount, outbox.CreatedBy, outbox.UpdatedBy,
			).Scan(&oCreated, &oUpdated, &iCreated, &iUpdated, &eCreated, &eUpdated)
		})
		if err != nil {
			if isPGUniqueViolation(err) {
				return ErrDuplicateKey
			}
			return err
		}
		order.CreatedAt = oCreated.Time
		order.UpdatedAt = oUpdated.Time
		it.OrderID = order.ID
		it.CreatedAt = iCreated.Time
		it.UpdatedAt = iUpdated.Time
		outbox.CreatedAt = eCreated.Time
		outbox.UpdatedAt = eUpdated.Time
		return nil
	}

	// Fast-path 2: collapse Order + multi-item VALUES + OutboxEvent into a 1-roundtrip atomic CTE.
	if len(items) > 1 && outbox != nil {
		multiCteSQL, args := buildMultiItemOutboxCTE(order, ik, items, outbox)
		var oCreated, oUpdated, iCreated, iUpdated, eCreated, eUpdated pgtype.Timestamptz
		err := r.router.retryOnConflict(ctx, func() error {
			return r.router.masterDB().QueryRow(ctx, multiCteSQL, args...).Scan(
				&oCreated, &oUpdated, &iCreated, &iUpdated, &eCreated, &eUpdated,
			)
		})
		if err != nil {
			if isPGUniqueViolation(err) {
				return ErrDuplicateKey
			}
			return err
		}
		order.CreatedAt = oCreated.Time
		order.UpdatedAt = oUpdated.Time
		for _, it := range items {
			it.OrderID = order.ID
			it.CreatedAt = iCreated.Time
			it.UpdatedAt = iUpdated.Time
		}
		outbox.CreatedAt = eCreated.Time
		outbox.UpdatedAt = eUpdated.Time
		return nil
	}

	var createdOrder postgres.Order
	err := r.router.withMasterTx(ctx, func(qtx *postgres.Queries) error {
		var err error
		createdOrder, err = qtx.CreateOrder(ctx, postgres.CreateOrderParams{
		ID:             order.ID,
		CustomerID:     order.CustomerID,
		TotalAmount:    order.TotalAmount,
		Status:         order.Status,
		IdempotencyKey: ik,
		CreatedBy:      order.CreatedBy,
		UpdatedBy:      order.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}

	for _, it := range items {
		createdItem, err := qtx.CreateOrderItem(ctx, postgres.CreateOrderItemParams{
			ID:        it.ID,
			OrderID:   order.ID,
			ItemID:    it.ItemID,
			Quantity:  it.Quantity,
			UnitPrice: it.UnitPrice,
			CreatedBy: it.CreatedBy,
			UpdatedBy: it.UpdatedBy,
		})
		if err != nil {
			return err
		}
		*it = *toDomainOrderItem(createdItem)
	}

	if outbox != nil {
		row, err := qtx.CreateOutboxEvent(ctx, postgres.CreateOutboxEventParams{
			ID:            outbox.ID,
			AggregateType: outbox.AggregateType,
			AggregateID:   outbox.AggregateID,
			EventType:     outbox.EventType,
			Payload:       outbox.Payload,
			Status:        outbox.Status,
			RetryCount:    outbox.RetryCount,
			CreatedBy:     outbox.CreatedBy,
			UpdatedBy:     outbox.UpdatedBy,
		})
		if err != nil {
			return fmt.Errorf("failed to create outbox event in tx: %w", err)
		}
		*outbox = *toDomainOutbox(row)
		}
		return nil
	})
	if err != nil {
		return err
	}

	*order = *toDomainOrder(createdOrder)
	return nil
}

func (r *pgOrderRepo) Get(ctx context.Context, id string) (*Order, error) {
	row, err := r.router.readQueries().GetOrder(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainOrder(row), nil
}

func (r *pgOrderRepo) GetByIdempotencyKey(ctx context.Context, key string) (*Order, error) {
	row, err := r.router.readQueries().GetOrderByIdempotencyKey(ctx, pgtype.Text{String: key, Valid: true})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainOrder(row), nil
}

func (r *pgOrderRepo) ListRecent(ctx context.Context, limit, offset int32) ([]*Order, error) {
	query := `SELECT id, customer_id, total_amount, status, created_at, created_by, updated_at, updated_by FROM orders ORDER BY created_at DESC LIMIT $1 OFFSET $2`
	rows, err := r.router.readPool().Query(ctx, query, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var res []*Order
	for rows.Next() {
		var o Order
		if err := rows.Scan(&o.ID, &o.CustomerID, &o.TotalAmount, &o.Status, &o.CreatedAt, &o.CreatedBy, &o.UpdatedAt, &o.UpdatedBy); err != nil {
			return nil, err
		}
		res = append(res, &o)
	}
	return res, rows.Err()
}

func (r *pgOrderRepo) ListByCustomer(ctx context.Context, customerID string, limit, offset int32) ([]*Order, error) {
	rows, err := r.router.readQueries().ListOrdersByCustomer(ctx, postgres.ListOrdersByCustomerParams{
		CustomerID: customerID,
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*Order, len(rows))
	for i, row := range rows {
		res[i] = toDomainOrder(row)
	}
	return res, nil
}

func (r *pgOrderRepo) ListItems(ctx context.Context, orderID string) ([]*OrderItem, error) {
	rows, err := r.router.readQueries().ListOrderItems(ctx, orderID)
	if err != nil {
		return nil, err
	}
	res := make([]*OrderItem, len(rows))
	for i, row := range rows {
		res[i] = toDomainOrderItem(row)
	}
	return res, nil
}

func (r *pgOrderRepo) UpdateStatus(ctx context.Context, id string, status string, updatedBy string) error {
	_, err := r.router.masterQueries.UpdateOrderStatus(ctx, postgres.UpdateOrderStatusParams{
		ID:        id,
		Status:    status,
		UpdatedBy: updatedBy,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

func toDomainOrder(o postgres.Order) *Order {
	return &Order{
		ID:             o.ID,
		CustomerID:     o.CustomerID,
		TotalAmount:    o.TotalAmount,
		Status:         o.Status,
		IdempotencyKey: o.IdempotencyKey.String,
		CreatedAt:      o.CreatedAt.Time,
		CreatedBy:      o.CreatedBy,
		UpdatedAt:      o.UpdatedAt.Time,
		UpdatedBy:      o.UpdatedBy,
	}
}

func toDomainOrderItem(oi postgres.OrderItem) *OrderItem {
	return &OrderItem{
		ID:        oi.ID,
		OrderID:   oi.OrderID,
		ItemID:    oi.ItemID,
		Quantity:  oi.Quantity,
		UnitPrice: oi.UnitPrice,
		CreatedAt: oi.CreatedAt.Time,
		CreatedBy: oi.CreatedBy,
		UpdatedAt: oi.UpdatedAt.Time,
		UpdatedBy: oi.UpdatedBy,
	}
}

// --- Outbox ---

type pgOutboxRepo struct {
	router *pgRouter
}

func (r *pgOutboxRepo) Create(ctx context.Context, event *OutboxEvent) error {
	row, err := r.router.masterQueries.CreateOutboxEvent(ctx, postgres.CreateOutboxEventParams{
		ID:            event.ID,
		AggregateType: event.AggregateType,
		AggregateID:   event.AggregateID,
		EventType:     event.EventType,
		Payload:       event.Payload,
		Status:        event.Status,
		RetryCount:    event.RetryCount,
		CreatedBy:     event.CreatedBy,
		UpdatedBy:     event.UpdatedBy,
	})
	if err != nil {
		return err
	}
	*event = *toDomainOutbox(row)
	return nil
}

func (r *pgOutboxRepo) ListPending(ctx context.Context, limit int32) ([]*OutboxEvent, error) {
	rows, err := r.router.masterQueries.ListPendingOutboxEvents(ctx, limit)
	if err != nil {
		return nil, err
	}
	res := make([]*OutboxEvent, len(rows))
	for i, row := range rows {
		res[i] = toDomainOutbox(row)
	}
	return res, nil
}

func (r *pgOutboxRepo) MarkPublished(ctx context.Context, id string, updatedBy string) error {
	_, err := r.router.masterQueries.MarkOutboxEventPublished(ctx, postgres.MarkOutboxEventPublishedParams{
		ID:        id,
		UpdatedBy: updatedBy,
	})
	return err
}

func (r *pgOutboxRepo) MarkPublishedBatch(ctx context.Context, ids []string, updatedBy string) error {
	if len(ids) == 0 {
		return nil
	}
	query := `UPDATE outbox_events SET status = 'PUBLISHED', updated_by = $1, updated_at = CURRENT_TIMESTAMP WHERE id = ANY($2)`
	_, err := r.router.masterDB().Exec(ctx, query, updatedBy, ids)
	return err
}

func (r *pgOutboxRepo) IncrementRetry(ctx context.Context, id string, updatedBy string) error {
	_, err := r.router.masterQueries.IncrementOutboxEventRetry(ctx, postgres.IncrementOutboxEventRetryParams{
		ID:        id,
		UpdatedBy: updatedBy,
	})
	return err
}

func toDomainOutbox(o postgres.OutboxEvent) *OutboxEvent {
	return &OutboxEvent{
		ID:            o.ID,
		AggregateType: o.AggregateType,
		AggregateID:   o.AggregateID,
		EventType:     o.EventType,
		Payload:       o.Payload,
		Status:        o.Status,
		RetryCount:    o.RetryCount,
		CreatedAt:     o.CreatedAt.Time,
		CreatedBy:     o.CreatedBy,
		UpdatedAt:     o.UpdatedAt.Time,
		UpdatedBy:     o.UpdatedBy,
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

// --- Billing & Journal Ledger ---

type pgBillingRepo struct {
	router *pgRouter
}

func (r *pgBillingRepo) CreateInvoice(ctx context.Context, invoice *Invoice) error {
	row, err := r.router.masterQueries.CreateInvoice(ctx, postgres.CreateInvoiceParams{
		ID:             invoice.ID,
		OrderID:        invoice.OrderID,
		IdempotencyKey: invoice.IdempotencyKey,
		Amount:         invoice.Amount,
		Status:         invoice.Status,
		CreatedBy:      invoice.CreatedBy,
		UpdatedBy:      invoice.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*invoice = *toDomainInvoice(row)
	return nil
}

func (r *pgBillingRepo) GetInvoice(ctx context.Context, id string) (*Invoice, error) {
	row, err := r.router.readQueries().GetInvoice(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainInvoice(row), nil
}

func (r *pgBillingRepo) GetInvoiceByIdempotencyKey(ctx context.Context, key string) (*Invoice, error) {
	row, err := r.router.readQueries().GetInvoiceByIdempotencyKey(ctx, key)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainInvoice(row), nil
}

// ListInvoices returns up to limit invoices ordered by created_at descending for dashboard display.
func (r *pgBillingRepo) ListInvoices(ctx context.Context, limit int32) ([]*Invoice, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, order_id, idempotency_key, amount, status, created_at, created_by, updated_at, updated_by
		 FROM invoices ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*Invoice
	for rows.Next() {
		inv := &Invoice{}
		var idempKey string
		var createdAt, updatedAt pgtype.Timestamptz
		if err := rows.Scan(&inv.ID, &inv.OrderID, &idempKey, &inv.Amount, &inv.Status,
			&createdAt, &inv.CreatedBy, &updatedAt, &inv.UpdatedBy); err != nil {
			continue
		}
		inv.IdempotencyKey = idempKey
		inv.CreatedAt = createdAt.Time
		inv.UpdatedAt = updatedAt.Time
		result = append(result, inv)
	}
	return result, rows.Err()
}

func (r *pgBillingRepo) CreateJournal(ctx context.Context, entry *JournalEntry, lines []*JournalLine) error {
	if err := ValidateJournalEntry(entry, lines); err != nil {
		return err
	}

	// Fast-path: collapse JournalEntry + 2 balanced JournalLines into a 1-roundtrip atomic CTE.
	if len(lines) == 2 {
		l1, l2 := lines[0], lines[1]
		const cteSQL = `
			WITH ins_entry AS (
				INSERT INTO journal_entries (id, invoice_id, description, total_amount, created_by, updated_by)
				VALUES ($1, $2, $3, $4, $5, $6)
				RETURNING created_at, updated_at
			), ins_l1 AS (
				INSERT INTO journal_lines (id, journal_entry_id, account_code, account_name, debit_amount, credit_amount, created_by, updated_by)
				VALUES ($7, $1, $8, $9, $10, $11, $12, $13)
				RETURNING created_at, updated_at
			), ins_l2 AS (
				INSERT INTO journal_lines (id, journal_entry_id, account_code, account_name, debit_amount, credit_amount, created_by, updated_by)
				VALUES ($14, $1, $15, $16, $17, $18, $19, $20)
				RETURNING created_at, updated_at
			)
			SELECT e.created_at, e.updated_at, l1.created_at, l1.updated_at, l2.created_at, l2.updated_at
			FROM ins_entry e, ins_l1 l1, ins_l2 l2
		`
		var eCreated, eUpdated, l1Created, l1Updated, l2Created, l2Updated pgtype.Timestamptz
		err := r.router.masterDB().QueryRow(ctx, cteSQL,
			entry.ID, entry.InvoiceID, entry.Description, entry.TotalAmount, entry.CreatedBy, entry.UpdatedBy,
			l1.ID, l1.AccountCode, l1.AccountName, l1.DebitAmount, l1.CreditAmount, l1.CreatedBy, l1.UpdatedBy,
			l2.ID, l2.AccountCode, l2.AccountName, l2.DebitAmount, l2.CreditAmount, l2.CreatedBy, l2.UpdatedBy,
		).Scan(&eCreated, &eUpdated, &l1Created, &l1Updated, &l2Created, &l2Updated)
		if err != nil {
			return fmt.Errorf("create journal cte: %w", err)
		}
		entry.CreatedAt = eCreated.Time
		entry.UpdatedAt = eUpdated.Time
		l1.JournalEntryID = entry.ID
		l1.CreatedAt = l1Created.Time
		l1.UpdatedAt = l1Updated.Time
		l2.JournalEntryID = entry.ID
		l2.CreatedAt = l2Created.Time
		l2.UpdatedAt = l2Updated.Time
		entry.Lines = []JournalLine{*l1, *l2}
		return nil
	}

	var entryRow postgres.JournalEntry
	outLines := make([]JournalLine, len(lines))
	err := r.router.withMasterTx(ctx, func(qtx *postgres.Queries) error {
		var err error
		entryRow, err = qtx.CreateJournalEntry(ctx, postgres.CreateJournalEntryParams{
		ID:          entry.ID,
		InvoiceID:   entry.InvoiceID,
		Description: entry.Description,
		TotalAmount: entry.TotalAmount,
		CreatedBy:   entry.CreatedBy,
		UpdatedBy:   entry.UpdatedBy,
	})
	if err != nil {
		return fmt.Errorf("create journal entry: %w", err)
	}

	for i, l := range lines {
		lineRow, err := qtx.CreateJournalLine(ctx, postgres.CreateJournalLineParams{
			ID:             l.ID,
			JournalEntryID: entry.ID,
			AccountCode:    l.AccountCode,
			AccountName:    l.AccountName,
			DebitAmount:    l.DebitAmount,
			CreditAmount:   l.CreditAmount,
			CreatedBy:      l.CreatedBy,
			UpdatedBy:      l.UpdatedBy,
		})
		if err != nil {
			return fmt.Errorf("create journal line %s: %w", l.AccountCode, err)
		}
		outLines[i] = *toDomainJournalLine(lineRow)
		}
		return nil
	})
	if err != nil {
		return err
	}

	*entry = *toDomainJournalEntry(entryRow)
	entry.Lines = outLines
	return nil
}

func (r *pgBillingRepo) GetJournal(ctx context.Context, id string) (*JournalEntry, error) {
	row, err := r.router.readQueries().GetJournalEntry(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	lines, err := r.router.readQueries().ListJournalLinesByEntry(ctx, id)
	if err != nil {
		return nil, err
	}

	entry := toDomainJournalEntry(row)
	entry.Lines = make([]JournalLine, len(lines))
	for i, l := range lines {
		entry.Lines[i] = *toDomainJournalLine(l)
	}
	return entry, nil
}

func toDomainInvoice(i postgres.Invoice) *Invoice {
	return &Invoice{
		ID:             i.ID,
		OrderID:        i.OrderID,
		IdempotencyKey: i.IdempotencyKey,
		Amount:         i.Amount,
		Status:         i.Status,
		CreatedAt:      i.CreatedAt.Time,
		CreatedBy:      i.CreatedBy,
		UpdatedAt:      i.UpdatedAt.Time,
		UpdatedBy:      i.UpdatedBy,
	}
}

func toDomainJournalEntry(j postgres.JournalEntry) *JournalEntry {
	return &JournalEntry{
		ID:          j.ID,
		InvoiceID:   j.InvoiceID,
		Description: j.Description,
		TotalAmount: j.TotalAmount,
		CreatedAt:   j.CreatedAt.Time,
		CreatedBy:   j.CreatedBy,
		UpdatedAt:   j.UpdatedAt.Time,
		UpdatedBy:   j.UpdatedBy,
	}
}

func toDomainJournalLine(l postgres.JournalLine) *JournalLine {
	return &JournalLine{
		ID:             l.ID,
		JournalEntryID: l.JournalEntryID,
		AccountCode:    l.AccountCode,
		AccountName:    l.AccountName,
		DebitAmount:    l.DebitAmount,
		CreditAmount:   l.CreditAmount,
		CreatedAt:      l.CreatedAt.Time,
		CreatedBy:      l.CreatedBy,
		UpdatedAt:      l.UpdatedAt.Time,
		UpdatedBy:      l.UpdatedBy,
	}
}

// --- Customers ---

type pgCustomerRepo struct {
	router *pgRouter
}

func (r *pgCustomerRepo) Get(ctx context.Context, id string) (*Customer, error) {
	row, err := r.router.readQueries().GetCustomer(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresCustomer(row), nil
}

func (r *pgCustomerRepo) GetByTaxID(ctx context.Context, taxID string) (*Customer, error) {
	row, err := r.router.readQueries().GetCustomerByTaxID(ctx, taxID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresCustomer(row), nil
}

func (r *pgCustomerRepo) List(ctx context.Context, limit, offset int32) ([]*Customer, error) {
	rows, err := r.router.readQueries().ListCustomers(ctx, postgres.ListCustomersParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*Customer, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresCustomer(row)
	}
	return res, nil
}

func (r *pgCustomerRepo) Create(ctx context.Context, customer *Customer) error {
	row, err := r.router.masterQueries.CreateCustomer(ctx, postgres.CreateCustomerParams{
		ID:                 customer.ID,
		Name:               customer.Name,
		TaxID:              customer.TaxID,
		Tier:               customer.Tier,
		Status:             customer.Status,
		CreditLimit:        customer.CreditLimit,
		OutstandingBalance: customer.OutstandingBalance,
		PaymentTerms:       customer.PaymentTerms,
		ContactEmail:       customer.ContactEmail,
		ContactPhone:       customer.ContactPhone,
		CreatedBy:          customer.CreatedBy,
		UpdatedBy:          customer.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*customer = *toDomainPostgresCustomer(row)
	return nil
}

func (r *pgCustomerRepo) Update(ctx context.Context, customer *Customer) error {
	row, err := r.router.masterQueries.UpdateCustomer(ctx, postgres.UpdateCustomerParams{
		ID:           customer.ID,
		Name:         customer.Name,
		TaxID:        customer.TaxID,
		Tier:         customer.Tier,
		Status:       customer.Status,
		CreditLimit:  customer.CreditLimit,
		PaymentTerms: customer.PaymentTerms,
		ContactEmail: customer.ContactEmail,
		ContactPhone: customer.ContactPhone,
		UpdatedBy:    customer.UpdatedBy,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*customer = *toDomainPostgresCustomer(row)
	return nil
}

func (r *pgCustomerRepo) AdjustBalance(ctx context.Context, id string, deltaAmount int64, updatedBy string) (*Customer, error) {
	row, err := r.router.masterQueries.AdjustCustomerBalance(ctx, postgres.AdjustCustomerBalanceParams{
		ID:                 id,
		OutstandingBalance: deltaAmount,
		UpdatedBy:          updatedBy,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresCustomer(row), nil
}

func toDomainPostgresCustomer(c postgres.Customer) *Customer {
	return &Customer{
		ID:                 c.ID,
		Name:               c.Name,
		TaxID:              c.TaxID,
		Tier:               c.Tier,
		Status:             c.Status,
		CreditLimit:        c.CreditLimit,
		OutstandingBalance: c.OutstandingBalance,
		PaymentTerms:       c.PaymentTerms,
		ContactEmail:       c.ContactEmail,
		ContactPhone:       c.ContactPhone,
		CreatedAt:          c.CreatedAt.Time,
		CreatedBy:          c.CreatedBy,
		UpdatedAt:          c.UpdatedAt.Time,
		UpdatedBy:          c.UpdatedBy,
	}
}

type pgFinanceRepo struct {
	router *pgRouter
}

func (r *pgFinanceRepo) GetAccount(ctx context.Context, code string) (*Account, error) {
	row, err := r.router.readQueries().GetAccount(ctx, code)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresAccount(row), nil
}

func (r *pgFinanceRepo) ListAccounts(ctx context.Context, accountType string, limit, offset int32) ([]*Account, int64, error) {
	total, err := r.router.readQueries().CountAccounts(ctx, accountType)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListAccounts(ctx, postgres.ListAccountsParams{
		Column1: accountType,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Account, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresAccount(row)
	}
	return res, total, nil
}

func (r *pgFinanceRepo) CreateAccount(ctx context.Context, account *Account) error {
	row, err := r.router.masterQueries.CreateAccount(ctx, postgres.CreateAccountParams{
		Code:      account.Code,
		Name:      account.Name,
		Type:      account.Type,
		Balance:   account.Balance,
		Status:    account.Status,
		CreatedBy: account.CreatedBy,
		UpdatedBy: account.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*account = *toDomainPostgresAccount(row)
	return nil
}

func (r *pgFinanceRepo) AdjustAccountBalance(ctx context.Context, code string, delta int64, updatedBy string) (*Account, error) {
	row, err := r.router.masterQueries.AdjustAccountBalance(ctx, postgres.AdjustAccountBalanceParams{
		Code:      code,
		Balance:   delta,
		UpdatedBy: updatedBy,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresAccount(row), nil
}

func (r *pgFinanceRepo) CreatePaymentReceipt(ctx context.Context, receipt *PaymentReceipt) error {
	row, err := r.router.masterQueries.CreatePaymentReceipt(ctx, postgres.CreatePaymentReceiptParams{
		ID:             receipt.ID,
		CustomerID:     receipt.CustomerID,
		InvoiceID:      receipt.InvoiceID,
		Amount:         receipt.Amount,
		PaymentMethod:  receipt.PaymentMethod,
		Reference:      receipt.Reference,
		Status:         receipt.Status,
		JournalEntryID: receipt.JournalEntryID,
		CreatedBy:      receipt.CreatedBy,
		UpdatedBy:      receipt.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*receipt = *toDomainPostgresPaymentReceipt(row)
	return nil
}

func (r *pgFinanceRepo) GetPaymentReceipt(ctx context.Context, id string) (*PaymentReceipt, error) {
	row, err := r.router.readQueries().GetPaymentReceipt(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresPaymentReceipt(row), nil
}

func (r *pgFinanceRepo) ListPaymentReceipts(ctx context.Context, limit, offset int32) ([]*PaymentReceipt, error) {
	rows, err := r.router.readQueries().ListPaymentReceipts(ctx, postgres.ListPaymentReceiptsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*PaymentReceipt, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresPaymentReceipt(row)
	}
	return res, nil
}

func (r *pgFinanceRepo) CreateVendorPayment(ctx context.Context, payment *VendorPayment) error {
	row, err := r.router.masterQueries.CreateVendorPayment(ctx, postgres.CreateVendorPaymentParams{
		ID:             payment.ID,
		VendorID:       payment.VendorID,
		Amount:         payment.Amount,
		PaymentMethod:  payment.PaymentMethod,
		Reference:      payment.Reference,
		Status:         payment.Status,
		JournalEntryID: payment.JournalEntryID,
		CreatedBy:      payment.CreatedBy,
		UpdatedBy:      payment.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*payment = *toDomainPostgresVendorPayment(row)
	return nil
}

func (r *pgFinanceRepo) GetVendorPayment(ctx context.Context, id string) (*VendorPayment, error) {
	row, err := r.router.readQueries().GetVendorPayment(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresVendorPayment(row), nil
}

func (r *pgFinanceRepo) ListVendorPayments(ctx context.Context, limit, offset int32) ([]*VendorPayment, error) {
	rows, err := r.router.readQueries().ListVendorPayments(ctx, postgres.ListVendorPaymentsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*VendorPayment, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresVendorPayment(row)
	}
	return res, nil
}

func (r *pgFinanceRepo) CreateExpenseClaim(ctx context.Context, claim *ExpenseClaim) error {
	row, err := r.router.masterQueries.CreateExpenseClaim(ctx, postgres.CreateExpenseClaimParams{
		ID:             claim.ID,
		EmployeeID:     claim.EmployeeID,
		AccountCode:    claim.AccountCode,
		Amount:         claim.Amount,
		Description:    claim.Description,
		Status:         claim.Status,
		JournalEntryID: claim.JournalEntryID,
		CreatedBy:      claim.CreatedBy,
		UpdatedBy:      claim.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*claim = *toDomainPostgresExpenseClaim(row)
	return nil
}

func (r *pgFinanceRepo) GetExpenseClaim(ctx context.Context, id string) (*ExpenseClaim, error) {
	row, err := r.router.readQueries().GetExpenseClaim(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresExpenseClaim(row), nil
}

func (r *pgFinanceRepo) UpdateExpenseClaimStatus(ctx context.Context, id, status, journalEntryID, updatedBy string) (*ExpenseClaim, error) {
	row, err := r.router.masterQueries.UpdateExpenseClaimStatus(ctx, postgres.UpdateExpenseClaimStatusParams{
		ID:             id,
		Status:         status,
		JournalEntryID: journalEntryID,
		UpdatedBy:      updatedBy,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresExpenseClaim(row), nil
}

func (r *pgFinanceRepo) ListExpenseClaims(ctx context.Context, status string, limit, offset int32) ([]*ExpenseClaim, int64, error) {
	total, err := r.router.readQueries().CountExpenseClaims(ctx, status)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListExpenseClaims(ctx, postgres.ListExpenseClaimsParams{
		Column1: status,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*ExpenseClaim, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresExpenseClaim(row)
	}
	return res, total, nil
}

func toDomainPostgresAccount(a postgres.ChartOfAccount) *Account {
	return &Account{
		Code:      a.Code,
		Name:      a.Name,
		Type:      a.Type,
		Balance:   a.Balance,
		Status:    a.Status,
		CreatedAt: a.CreatedAt.Time,
		CreatedBy: a.CreatedBy,
		UpdatedAt: a.UpdatedAt.Time,
		UpdatedBy: a.UpdatedBy,
	}
}

func toDomainPostgresPaymentReceipt(r postgres.PaymentReceipt) *PaymentReceipt {
	return &PaymentReceipt{
		ID:             r.ID,
		CustomerID:     r.CustomerID,
		InvoiceID:      r.InvoiceID,
		Amount:         r.Amount,
		PaymentMethod:  r.PaymentMethod,
		Reference:      r.Reference,
		Status:         r.Status,
		JournalEntryID: r.JournalEntryID,
		CreatedAt:      r.CreatedAt.Time,
		CreatedBy:      r.CreatedBy,
		UpdatedAt:      r.UpdatedAt.Time,
		UpdatedBy:      r.UpdatedBy,
	}
}

func toDomainPostgresVendorPayment(p postgres.VendorPayment) *VendorPayment {
	return &VendorPayment{
		ID:             p.ID,
		VendorID:       p.VendorID,
		Amount:         p.Amount,
		PaymentMethod:  p.PaymentMethod,
		Reference:      p.Reference,
		Status:         p.Status,
		JournalEntryID: p.JournalEntryID,
		CreatedAt:      p.CreatedAt.Time,
		CreatedBy:      p.CreatedBy,
		UpdatedAt:      p.UpdatedAt.Time,
		UpdatedBy:      p.UpdatedBy,
	}
}

func toDomainPostgresExpenseClaim(e postgres.ExpenseClaim) *ExpenseClaim {
	return &ExpenseClaim{
		ID:             e.ID,
		EmployeeID:     e.EmployeeID,
		AccountCode:    e.AccountCode,
		Amount:         e.Amount,
		Description:    e.Description,
		Status:         e.Status,
		JournalEntryID: e.JournalEntryID,
		CreatedAt:      e.CreatedAt.Time,
		CreatedBy:      e.CreatedBy,
		UpdatedAt:      e.UpdatedAt.Time,
		UpdatedBy:      e.UpdatedBy,
	}
}

// --- HRM ---

type pgHRMRepo struct {
	router *pgRouter
}

func (r *pgHRMRepo) GetDepartment(ctx context.Context, id string) (*Department, error) {
	row, err := r.router.readQueries().GetDepartment(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresDepartment(row), nil
}

func (r *pgHRMRepo) GetDepartmentByCode(ctx context.Context, code string) (*Department, error) {
	row, err := r.router.readQueries().GetDepartmentByCode(ctx, code)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresDepartment(row), nil
}

func (r *pgHRMRepo) ListDepartments(ctx context.Context, limit, offset int32) ([]*Department, int64, error) {
	total, err := r.router.readQueries().CountDepartments(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListDepartments(ctx, postgres.ListDepartmentsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Department, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresDepartment(row)
	}
	return res, total, nil
}

func (r *pgHRMRepo) CreateDepartment(ctx context.Context, dept *Department) error {
	row, err := r.router.masterQueries.CreateDepartment(ctx, postgres.CreateDepartmentParams{
		ID:        dept.ID,
		Code:      dept.Code,
		Name:      dept.Name,
		ParentID:  dept.ParentID,
		ManagerID: dept.ManagerID,
		CreatedBy: dept.CreatedBy,
		UpdatedBy: dept.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*dept = *toDomainPostgresDepartment(row)
	return nil
}

func (r *pgHRMRepo) GetEmployee(ctx context.Context, id string) (*Employee, error) {
	row, err := r.router.readQueries().GetEmployee(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresEmployee(row), nil
}

func (r *pgHRMRepo) GetEmployeeByNumber(ctx context.Context, number string) (*Employee, error) {
	row, err := r.router.readQueries().GetEmployeeByNumber(ctx, number)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresEmployee(row), nil
}

func (r *pgHRMRepo) GetEmployeeByUserID(ctx context.Context, userID string) (*Employee, error) {
	row, err := r.router.readQueries().GetEmployeeByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresEmployee(row), nil
}

func (r *pgHRMRepo) ListEmployees(ctx context.Context, departmentID, status string, limit, offset int32) ([]*Employee, int64, error) {
	total, err := r.router.readQueries().CountEmployees(ctx, postgres.CountEmployeesParams{
		Column1: departmentID,
		Column2: status,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListEmployees(ctx, postgres.ListEmployeesParams{
		Column1: departmentID,
		Column2: status,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Employee, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresEmployee(row)
	}
	return res, total, nil
}

func (r *pgHRMRepo) CreateEmployee(ctx context.Context, emp *Employee) error {
	hireDate := pgtype.Date{Valid: false}
	if !emp.HireDate.IsZero() {
		hireDate = pgtype.Date{Time: emp.HireDate, Valid: true}
	}
	row, err := r.router.masterQueries.CreateEmployee(ctx, postgres.CreateEmployeeParams{
		ID:             emp.ID,
		UserID:         emp.UserID,
		EmployeeNumber: emp.EmployeeNumber,
		Name:           emp.Name,
		Email:          emp.Email,
		Phone:          emp.Phone,
		DepartmentID:   emp.DepartmentID,
		Position:       emp.Position,
		Status:         emp.Status,
		HireDate:       hireDate,
		CreatedBy:      emp.CreatedBy,
		UpdatedBy:      emp.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*emp = *toDomainPostgresEmployee(row)
	return nil
}

func (r *pgHRMRepo) UpdateEmployeeStatus(ctx context.Context, id, status, updatedBy string) (*Employee, error) {
	row, err := r.router.masterQueries.UpdateEmployeeStatus(ctx, postgres.UpdateEmployeeStatusParams{
		ID:        id,
		Status:    status,
		UpdatedBy: updatedBy,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresEmployee(row), nil
}

func (r *pgHRMRepo) RecordAttendance(ctx context.Context, att *Attendance) (*Attendance, error) {
	workDate := pgtype.Date{Time: att.WorkDate, Valid: true}
	row, err := r.router.masterQueries.RecordAttendance(ctx, postgres.RecordAttendanceParams{
		ID:         att.ID,
		EmployeeID: att.EmployeeID,
		WorkDate:   workDate,
		CheckIn:    att.CheckIn,
		CheckOut:   att.CheckOut,
		Status:     att.Status,
		Notes:      att.Notes,
		CreatedBy:  att.CreatedBy,
	})
	if err != nil {
		return nil, err
	}
	return toDomainPostgresAttendance(row), nil
}

func (r *pgHRMRepo) ListAttendances(ctx context.Context, employeeID string, workDate *time.Time, limit, offset int32) ([]*Attendance, int64, error) {
	dateParam := pgtype.Date{Valid: false}
	if workDate != nil && !workDate.IsZero() {
		dateParam = pgtype.Date{Time: *workDate, Valid: true}
	}
	total, err := r.router.readQueries().CountAttendances(ctx, postgres.CountAttendancesParams{
		Column1: employeeID,
		Column2: dateParam,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListAttendances(ctx, postgres.ListAttendancesParams{
		Column1: employeeID,
		Column2: dateParam,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Attendance, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresAttendance(row)
	}
	return res, total, nil
}

func toDomainPostgresDepartment(d postgres.Department) *Department {
	return &Department{
		ID:        d.ID,
		Code:      d.Code,
		Name:      d.Name,
		ParentID:  d.ParentID,
		ManagerID: d.ManagerID,
		CreatedAt: d.CreatedAt.Time,
		CreatedBy: d.CreatedBy,
		UpdatedAt: d.UpdatedAt.Time,
		UpdatedBy: d.UpdatedBy,
	}
}

func toDomainPostgresEmployee(e postgres.Employee) *Employee {
	var hireDate time.Time
	if e.HireDate.Valid {
		hireDate = e.HireDate.Time
	}
	return &Employee{
		ID:             e.ID,
		UserID:         e.UserID,
		EmployeeNumber: e.EmployeeNumber,
		Name:           e.Name,
		Email:          e.Email,
		Phone:          e.Phone,
		DepartmentID:   e.DepartmentID,
		Position:       e.Position,
		Status:         e.Status,
		HireDate:       hireDate,
		CreatedAt:      e.CreatedAt.Time,
		CreatedBy:      e.CreatedBy,
		UpdatedAt:      e.UpdatedAt.Time,
		UpdatedBy:      e.UpdatedBy,
	}
}

func toDomainPostgresAttendance(a postgres.Attendance) *Attendance {
	var workDate time.Time
	if a.WorkDate.Valid {
		workDate = a.WorkDate.Time
	}
	return &Attendance{
		ID:         a.ID,
		EmployeeID: a.EmployeeID,
		WorkDate:   workDate,
		CheckIn:    a.CheckIn,
		CheckOut:   a.CheckOut,
		Status:     a.Status,
		Notes:      a.Notes,
		CreatedAt:  a.CreatedAt.Time,
		CreatedBy:  a.CreatedBy,
	}
}

// --- Procurement ---

type pgProcurementRepo struct {
	router *pgRouter
}

func (r *pgProcurementRepo) GetVendor(ctx context.Context, id string) (*Vendor, error) {
	row, err := r.router.readQueries().GetVendor(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresVendor(row), nil
}

func (r *pgProcurementRepo) GetVendorByCode(ctx context.Context, code string) (*Vendor, error) {
	row, err := r.router.readQueries().GetVendorByCode(ctx, code)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresVendor(row), nil
}

func (r *pgProcurementRepo) ListVendors(ctx context.Context, limit, offset int32) ([]*Vendor, int64, error) {
	total, err := r.router.readQueries().CountVendors(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListVendors(ctx, postgres.ListVendorsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Vendor, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresVendor(row)
	}
	return res, total, nil
}

func (r *pgProcurementRepo) CreateVendor(ctx context.Context, v *Vendor) error {
	row, err := r.router.masterQueries.CreateVendor(ctx, postgres.CreateVendorParams{
		ID:           v.ID,
		Code:         v.Code,
		Name:         v.Name,
		ContactEmail: v.ContactEmail,
		ContactPhone: v.ContactPhone,
		PaymentTerms: v.PaymentTerms,
		Status:       v.Status,
		CreatedBy:    v.CreatedBy,
		UpdatedBy:    v.UpdatedBy,
	})
	if err != nil {
		return err
	}
	*v = *toDomainPostgresVendor(row)
	return nil
}

func (r *pgProcurementRepo) GetPurchaseOrder(ctx context.Context, id string) (*PurchaseOrder, error) {
	row, err := r.router.readQueries().GetPurchaseOrder(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	items, err := r.router.readQueries().ListPurchaseOrderItems(ctx, id)
	if err != nil {
		return nil, err
	}
	po := toDomainPostgresPurchaseOrder(row)
	po.Items = make([]*PurchaseOrderItem, len(items))
	for i, it := range items {
		po.Items[i] = toDomainPostgresPurchaseOrderItem(it)
	}
	return po, nil
}

func (r *pgProcurementRepo) GetPurchaseOrderByNumber(ctx context.Context, poNumber string) (*PurchaseOrder, error) {
	row, err := r.router.readQueries().GetPurchaseOrderByNumber(ctx, poNumber)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return r.GetPurchaseOrder(ctx, row.ID)
}

func (r *pgProcurementRepo) ListPurchaseOrders(ctx context.Context, vendorID, status string, limit, offset int32) ([]*PurchaseOrder, int64, error) {
	total, err := r.router.readQueries().CountPurchaseOrders(ctx, postgres.CountPurchaseOrdersParams{
		Column1: vendorID,
		Column2: status,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListPurchaseOrders(ctx, postgres.ListPurchaseOrdersParams{
		Column1: vendorID,
		Column2: status,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*PurchaseOrder, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresPurchaseOrder(row)
	}
	return res, total, nil
}

func (r *pgProcurementRepo) CreatePurchaseOrder(ctx context.Context, po *PurchaseOrder, items []*PurchaseOrderItem) error {
	tx, err := r.router.masterPool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := r.router.masterQueries.WithTx(tx)
	row, err := qtx.CreatePurchaseOrder(ctx, postgres.CreatePurchaseOrderParams{
		ID:          po.ID,
		PoNumber:    po.PONumber,
		VendorID:    po.VendorID,
		TotalAmount: po.TotalAmount,
		Status:      po.Status,
		CreatedBy:   po.CreatedBy,
		UpdatedBy:   po.UpdatedBy,
	})
	if err != nil {
		return err
	}

	resItems := make([]*PurchaseOrderItem, len(items))
	for i, it := range items {
		itemRow, err := qtx.CreatePurchaseOrderItem(ctx, postgres.CreatePurchaseOrderItemParams{
			ID:        it.ID,
			PoID:      po.ID,
			ItemID:    it.ItemID,
			Quantity:  it.Quantity,
			UnitPrice: it.UnitPrice,
			Subtotal:  it.Subtotal,
			CreatedBy: it.CreatedBy,
		})
		if err != nil {
			return err
		}
		resItems[i] = toDomainPostgresPurchaseOrderItem(itemRow)
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}

	*po = *toDomainPostgresPurchaseOrder(row)
	po.Items = resItems
	return nil
}

func (r *pgProcurementRepo) UpdatePurchaseOrderStatus(ctx context.Context, id, status, updatedBy string) error {
	_, err := r.router.masterQueries.UpdatePurchaseOrderStatus(ctx, postgres.UpdatePurchaseOrderStatusParams{
		ID:        id,
		Status:    status,
		UpdatedBy: updatedBy,
	})
	return err
}

func (r *pgProcurementRepo) CreateGoodsReceipt(ctx context.Context, gr *GoodsReceipt) error {
	row, err := r.router.masterQueries.CreateGoodsReceipt(ctx, postgres.CreateGoodsReceiptParams{
		ID:             gr.ID,
		PoID:           gr.POID,
		WarehouseID:    gr.WarehouseID,
		Quantity:       gr.Quantity,
		Status:         gr.Status,
		JournalEntryID: gr.JournalEntryID,
		ReceivedBy:     gr.ReceivedBy,
	})
	if err != nil {
		return err
	}
	*gr = *toDomainPostgresGoodsReceipt(row)
	return nil
}

func (r *pgProcurementRepo) GetGoodsReceipt(ctx context.Context, id string) (*GoodsReceipt, error) {
	row, err := r.router.readQueries().GetGoodsReceipt(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresGoodsReceipt(row), nil
}

func (r *pgProcurementRepo) ListGoodsReceipts(ctx context.Context, poID string, limit, offset int32) ([]*GoodsReceipt, int64, error) {
	total, err := r.router.readQueries().CountGoodsReceipts(ctx, poID)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListGoodsReceipts(ctx, postgres.ListGoodsReceiptsParams{
		Column1: poID,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*GoodsReceipt, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresGoodsReceipt(row)
	}
	return res, total, nil
}

func toDomainPostgresVendor(v postgres.Vendor) *Vendor {
	return &Vendor{
		ID:           v.ID,
		Code:         v.Code,
		Name:         v.Name,
		ContactEmail: v.ContactEmail,
		ContactPhone: v.ContactPhone,
		PaymentTerms: v.PaymentTerms,
		Status:       v.Status,
		CreatedAt:    v.CreatedAt.Time,
		CreatedBy:    v.CreatedBy,
		UpdatedAt:    v.UpdatedAt.Time,
		UpdatedBy:    v.UpdatedBy,
	}
}

func toDomainPostgresPurchaseOrder(po postgres.PurchaseOrder) *PurchaseOrder {
	return &PurchaseOrder{
		ID:          po.ID,
		PONumber:    po.PoNumber,
		VendorID:    po.VendorID,
		TotalAmount: po.TotalAmount,
		Status:      po.Status,
		CreatedAt:   po.CreatedAt.Time,
		CreatedBy:   po.CreatedBy,
		UpdatedAt:   po.UpdatedAt.Time,
		UpdatedBy:   po.UpdatedBy,
	}
}

func toDomainPostgresPurchaseOrderItem(it postgres.PurchaseOrderItem) *PurchaseOrderItem {
	return &PurchaseOrderItem{
		ID:        it.ID,
		POID:      it.PoID,
		ItemID:    it.ItemID,
		Quantity:  it.Quantity,
		UnitPrice: it.UnitPrice,
		Subtotal:  it.Subtotal,
		CreatedAt: it.CreatedAt.Time,
		CreatedBy: it.CreatedBy,
	}
}

func toDomainPostgresGoodsReceipt(gr postgres.GoodsReceipt) *GoodsReceipt {
	return &GoodsReceipt{
		ID:             gr.ID,
		POID:           gr.PoID,
		WarehouseID:    gr.WarehouseID,
		Quantity:       gr.Quantity,
		Status:         gr.Status,
		JournalEntryID: gr.JournalEntryID,
		ReceivedAt:     gr.ReceivedAt.Time,
		ReceivedBy:     gr.ReceivedBy,
	}
}

// --- Payroll ---

type pgPayrollRepo struct {
	router *pgRouter
}

func (r *pgPayrollRepo) CreateSalaryStructure(ctx context.Context, s *SalaryStructure) error {
	now := pgtype.Timestamptz{Time: time.Now(), Valid: true}
	if !s.CreatedAt.IsZero() {
		now.Time = s.CreatedAt
	}
	row, err := r.router.masterQueries.CreateSalaryStructure(ctx, postgres.CreateSalaryStructureParams{
		ID:                 s.ID,
		EmployeeID:         s.EmployeeID,
		BaseSalary:         s.BaseSalary,
		MealAllowance:      s.MealAllowance,
		TransportAllowance: s.TransportAllowance,
		Status:             s.Status,
		CreatedAt:          now,
		CreatedBy:          s.CreatedBy,
		UpdatedAt:          now,
		UpdatedBy:          s.UpdatedBy,
	})
	if err != nil {
		return err
	}
	*s = *toDomainPostgresSalaryStructure(row)
	return nil
}

func (r *pgPayrollRepo) GetSalaryStructureByEmployee(ctx context.Context, employeeID string) (*SalaryStructure, error) {
	row, err := r.router.readQueries().GetSalaryStructureByEmployee(ctx, employeeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresSalaryStructure(row), nil
}

func (r *pgPayrollRepo) ListSalaryStructures(ctx context.Context, limit, offset int32) ([]*SalaryStructure, int64, error) {
	total, err := r.router.readQueries().CountSalaryStructures(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListSalaryStructures(ctx, postgres.ListSalaryStructuresParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	list := make([]*SalaryStructure, len(rows))
	for i, row := range rows {
		list[i] = toDomainPostgresSalaryStructure(row)
	}
	return list, total, nil
}

func (r *pgPayrollRepo) ListActiveSalaryStructures(ctx context.Context) ([]*SalaryStructure, error) {
	rows, err := r.router.readQueries().ListActiveSalaryStructures(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]*SalaryStructure, len(rows))
	for i, row := range rows {
		list[i] = toDomainPostgresSalaryStructure(row)
	}
	return list, nil
}

func (r *pgPayrollRepo) CreatePayrollRun(ctx context.Context, run *PayrollRun) error {
	now := pgtype.Timestamptz{Time: time.Now(), Valid: true}
	if !run.CreatedAt.IsZero() {
		now.Time = run.CreatedAt
	}
	row, err := r.router.masterQueries.CreatePayrollRun(ctx, postgres.CreatePayrollRunParams{
		ID:             run.ID,
		RunNumber:      run.RunNumber,
		PeriodMonth:    run.PeriodMonth,
		TotalGross:     run.TotalGross,
		TotalDeduction: run.TotalDeduction,
		TotalNet:       run.TotalNet,
		Status:         run.Status,
		JournalEntryID: run.JournalEntryID,
		CreatedAt:      now,
		CreatedBy:      run.CreatedBy,
		UpdatedAt:      now,
		UpdatedBy:      run.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*run = *toDomainPostgresPayrollRun(row)
	return nil
}

func (r *pgPayrollRepo) GetPayrollRun(ctx context.Context, id string) (*PayrollRun, error) {
	row, err := r.router.readQueries().GetPayrollRun(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresPayrollRun(row), nil
}

func (r *pgPayrollRepo) ListPayrollRuns(ctx context.Context, limit, offset int32) ([]*PayrollRun, int64, error) {
	total, err := r.router.readQueries().CountPayrollRuns(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListPayrollRuns(ctx, postgres.ListPayrollRunsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	list := make([]*PayrollRun, len(rows))
	for i, row := range rows {
		list[i] = toDomainPostgresPayrollRun(row)
	}
	return list, total, nil
}

func (r *pgPayrollRepo) UpdatePayrollRunStatus(ctx context.Context, id, status, journalEntryID, updatedBy string) error {
	return r.router.masterQueries.UpdatePayrollRunStatus(ctx, postgres.UpdatePayrollRunStatusParams{
		ID:             id,
		Status:         status,
		JournalEntryID: journalEntryID,
		UpdatedBy:      updatedBy,
	})
}

func (r *pgPayrollRepo) CreatePayslip(ctx context.Context, p *Payslip) error {
	now := pgtype.Timestamptz{Time: time.Now(), Valid: true}
	if !p.CreatedAt.IsZero() {
		now.Time = p.CreatedAt
	}
	row, err := r.router.masterQueries.CreatePayslip(ctx, postgres.CreatePayslipParams{
		ID:                  p.ID,
		PayrollRunID:        p.PayrollRunID,
		EmployeeID:          p.EmployeeID,
		BaseSalary:          p.BaseSalary,
		MealAllowance:       p.MealAllowance,
		TransportAllowance:  p.TransportAllowance,
		GrossPay:            p.GrossPay,
		NationalPension:     p.NationalPension,
		HealthInsurance:     p.HealthInsurance,
		EmploymentInsurance: p.EmploymentInsurance,
		IncomeTax:           p.IncomeTax,
		TotalDeduction:      p.TotalDeduction,
		NetPay:              p.NetPay,
		Status:              p.Status,
		CreatedAt:           now,
		CreatedBy:           p.CreatedBy,
	})
	if err != nil {
		return err
	}
	*p = *toDomainPostgresPayslip(row)
	return nil
}

func (r *pgPayrollRepo) ListPayslipsByRun(ctx context.Context, runID string) ([]*Payslip, error) {
	rows, err := r.router.readQueries().ListPayslipsByRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	list := make([]*Payslip, len(rows))
	for i, row := range rows {
		list[i] = toDomainPostgresPayslip(row)
	}
	return list, nil
}

func (r *pgPayrollRepo) ListPayslipsByEmployee(ctx context.Context, employeeID string, limit, offset int32) ([]*Payslip, int64, error) {
	total, err := r.router.readQueries().CountPayslipsByEmployee(ctx, employeeID)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListPayslipsByEmployee(ctx, postgres.ListPayslipsByEmployeeParams{
		EmployeeID: employeeID,
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		return nil, 0, err
	}
	list := make([]*Payslip, len(rows))
	for i, row := range rows {
		list[i] = toDomainPostgresPayslip(row)
	}
	return list, total, nil
}

func toDomainPostgresSalaryStructure(s postgres.SalaryStructure) *SalaryStructure {
	return &SalaryStructure{
		ID:                 s.ID,
		EmployeeID:         s.EmployeeID,
		BaseSalary:         s.BaseSalary,
		MealAllowance:      s.MealAllowance,
		TransportAllowance: s.TransportAllowance,
		Status:             s.Status,
		CreatedAt:          s.CreatedAt.Time,
		CreatedBy:          s.CreatedBy,
		UpdatedAt:          s.UpdatedAt.Time,
		UpdatedBy:          s.UpdatedBy,
	}
}

func toDomainPostgresPayrollRun(r postgres.PayrollRun) *PayrollRun {
	return &PayrollRun{
		ID:             r.ID,
		RunNumber:      r.RunNumber,
		PeriodMonth:    r.PeriodMonth,
		TotalGross:     r.TotalGross,
		TotalDeduction: r.TotalDeduction,
		TotalNet:       r.TotalNet,
		Status:         r.Status,
		JournalEntryID: r.JournalEntryID,
		CreatedAt:      r.CreatedAt.Time,
		CreatedBy:      r.CreatedBy,
		UpdatedAt:      r.UpdatedAt.Time,
		UpdatedBy:      r.UpdatedBy,
	}
}

func toDomainPostgresPayslip(p postgres.Payslip) *Payslip {
	return &Payslip{
		ID:                  p.ID,
		PayrollRunID:        p.PayrollRunID,
		EmployeeID:          p.EmployeeID,
		BaseSalary:          p.BaseSalary,
		MealAllowance:       p.MealAllowance,
		TransportAllowance:  p.TransportAllowance,
		GrossPay:            p.GrossPay,
		NationalPension:     p.NationalPension,
		HealthInsurance:     p.HealthInsurance,
		EmploymentInsurance: p.EmploymentInsurance,
		IncomeTax:           p.IncomeTax,
		TotalDeduction:      p.TotalDeduction,
		NetPay:              p.NetPay,
		Status:              p.Status,
		CreatedAt:           p.CreatedAt.Time,
		CreatedBy:           p.CreatedBy,
	}
}






// pgTx implements Tx for PostgreSQL transactions.
type pgTx struct {
	tx       pgx.Tx
	registry *postgresRegistry
	router   *pgRouter
}

func (t *pgTx) Orders() OrderRepository {
	return &pgOrderRepo{router: t.router}
}

func (t *pgTx) Inventories() InventoryRepository {
	return &pgInventoryRepo{router: t.router}
}

func (t *pgTx) InventoryTransactions() InventoryTransactionRepository {
	return &pgInventoryTxRepo{router: t.router}
}

func (t *pgTx) Billing() BillingRepository {
	return &pgBillingRepo{router: t.router}
}

func (t *pgTx) Finance() FinanceRepository {
	return &pgFinanceRepo{router: t.router}
}

func (t *pgTx) Procurement() ProcurementRepository {
	return &pgProcurementRepo{router: t.router}
}

func (t *pgTx) Payroll() PayrollRepository {
	return &pgPayrollRepo{router: t.router}
}

func (t *pgTx) Customers() CustomerRepository {
	return &pgCustomerRepo{router: t.router}
}

// isPGRetryableConflict returns true if err represents a transient PostgreSQL/PGWire
// serialization failure (SQLSTATE 40001) or deadlock (SQLSTATE 40P01).
func isPGRetryableConflict(err error) bool {
	if err == nil {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "40001" || pgErr.Code == "40P01"
	}
	return false
}

// pgUOW implements UnitOfWork for PostgreSQL.
type pgUOW struct {
	pool *pgxpool.Pool
}

func (u *pgUOW) Execute(ctx context.Context, fn func(tx Tx) error) error {
	return retryOnConflict(ctx, 5, isPGRetryableConflict, func() error {
		tx, err := u.pool.Begin(ctx)
		if err != nil {
			return fmt.Errorf("failed to begin postgres transaction: %w", err)
		}
		defer func() {
			_ = tx.Rollback(ctx)
		}()

		q := postgres.New(tx)
		txRouter := &pgRouter{
			masterTx:       tx,
			masterQueries:  q,
			replicaQueries: []*postgres.Queries{q},
		}

		txWrapper := &pgTx{
			tx:     tx,
			router: txRouter,
		}

		if err := fn(txWrapper); err != nil {
			return err
		}

		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("failed to commit postgres transaction: %w", err)
		}
		return nil
	})
}

// UnitOfWork returns the UnitOfWork implementation for postgresRegistry.
func (r *postgresRegistry) UnitOfWork() UnitOfWork {
	return &pgUOW{pool: r.router.masterPool}
}
