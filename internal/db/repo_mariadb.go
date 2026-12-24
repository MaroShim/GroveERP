package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"grove/internal/db/mariadb"
)

type mariadbRouter struct {
	masterDB      *sql.DB
	replicaDBs    []*sql.DB
	masterQueries *mariadb.Queries
	replicaHealth *replicaHealthRing
}

func newMariaDBRouter(masterDB *sql.DB, replicaDBs []*sql.DB) *mariadbRouter {
	return &mariadbRouter{
		masterDB:      masterDB,
		replicaDBs:    replicaDBs,
		masterQueries: mariadb.New(masterDB),
		replicaHealth: newReplicaHealthRing(len(replicaDBs)),
	}
}

func (r *mariadbRouter) readDB() *sql.DB {
	return r.readDBFor(context.Background())
}

func (r *mariadbRouter) readDBFor(ctx context.Context) *sql.DB {
	if len(r.replicaDBs) == 0 || ShouldReadFromMaster(ctx) || r.replicaHealth == nil {
		return r.masterDB
	}
	idx := r.replicaHealth.Next(func(i int) bool { return r.replicaDBs[i] == nil })
	if idx < 0 {
		return r.masterDB
	}
	return r.replicaDBs[idx]
}

func (r *mariadbRouter) readQueries() *mariadb.Queries {
	return r.readQueriesFor(context.Background())
}

func (r *mariadbRouter) readQueriesFor(ctx context.Context) *mariadb.Queries {
	db := r.readDBFor(ctx)
	if db == r.masterDB {
		return r.masterQueries
	}
	return mariadb.New(db)
}

func execMariaDBRead[T any](r *mariadbRouter, ctx context.Context, fn func(q *mariadb.Queries) (T, error)) (T, error) {
	return ExecWithMasterFallback(
		ctx,
		r.replicaHealth,
		func(i int) bool { return i >= len(r.replicaDBs) || r.replicaDBs[i] == nil },
		func(err error) bool { return errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) },
		func(i int) (T, error) { return fn(mariadb.New(r.replicaDBs[i])) },
		func() (T, error) { return fn(r.masterQueries) },
	)
}

type mariadbRegistry struct {
	router      *mariadbRouter
	items       *mariadbItemRepo
	inventories *mariadbInventoryRepo
	invTx       *mariadbInventoryTxRepo
	warehouses  *mariadbWarehouseRepo
	orders      *mariadbOrderRepo
	billing     *mariadbBillingRepo
	finance     *mariadbFinanceRepo
	customers   *mariadbCustomerRepo
	hrm         *mariadbHRMRepo
	procurement *mariadbProcurementRepo
	payroll     *mariadbPayrollRepo
	outbox      *mariadbOutboxRepo
}

func NewMariaDBRegistry(db *sql.DB) RepositoryRegistry {
	return NewMariaDBRegistryWithReplica(db, nil)
}

func NewMariaDBRegistryWithReplica(db *sql.DB, replicas []*sql.DB) RepositoryRegistry {
	router := newMariaDBRouter(db, replicas)
	return &mariadbRegistry{
		router:      router,
		items:       &mariadbItemRepo{router: router},
		inventories: &mariadbInventoryRepo{router: router},
		invTx:       &mariadbInventoryTxRepo{router: router},
		warehouses:  &mariadbWarehouseRepo{router: router},
		orders:      &mariadbOrderRepo{router: router},
		billing:     &mariadbBillingRepo{router: router},
		finance:     &mariadbFinanceRepo{router: router},
		customers:   &mariadbCustomerRepo{router: router},
		hrm:         &mariadbHRMRepo{router: router},
		procurement: &mariadbProcurementRepo{router: router},
		payroll:     &mariadbPayrollRepo{router: router},
		outbox:      &mariadbOutboxRepo{router: router},
	}
}

func (r *mariadbRegistry) Items() ItemRepository                                   { return r.items }
func (r *mariadbRegistry) Inventories() InventoryRepository                         { return r.inventories }
func (r *mariadbRegistry) InventoryTransactions() InventoryTransactionRepository   { return r.invTx }
func (r *mariadbRegistry) Warehouses() WarehouseRepository                         { return r.warehouses }
func (r *mariadbRegistry) Orders() OrderRepository                                 { return r.orders }
func (r *mariadbRegistry) Billing() BillingRepository                               { return r.billing }
func (r *mariadbRegistry) Finance() FinanceRepository                               { return r.finance }
func (r *mariadbRegistry) Customers() CustomerRepository                           { return r.customers }
func (r *mariadbRegistry) HRM() HRMRepository                                       { return r.hrm }
func (r *mariadbRegistry) Procurement() ProcurementRepository                       { return r.procurement }
func (r *mariadbRegistry) Payroll() PayrollRepository                               { return r.payroll }
func (r *mariadbRegistry) Outbox() OutboxRepository                                 { return r.outbox }
func (r *mariadbRegistry) Close() error {
	var firstErr error
	if err := r.router.masterDB.Close(); err != nil {
		firstErr = err
	}
	for _, rep := range r.router.replicaDBs {
		if rep != nil {
			if err := rep.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// --- Items ---

type mariadbItemRepo struct {
	router *mariadbRouter
}

func (r *mariadbItemRepo) Get(ctx context.Context, id string) (*Item, error) {
	row, err := r.router.readQueries().GetItem(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaItem(row), nil
}

func (r *mariadbItemRepo) GetBySKU(ctx context.Context, sku string) (*Item, error) {
	row, err := r.router.readQueries().GetItemBySKU(ctx, sku)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaItem(row), nil
}

func (r *mariadbItemRepo) List(ctx context.Context, limit, offset int32) ([]*Item, error) {
	rows, err := r.router.readQueries().ListItems(ctx, mariadb.ListItemsParams{Limit: limit, Offset: offset})
	if err != nil {
		return nil, err
	}
	res := make([]*Item, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaItem(row)
	}
	return res, nil
}

func (r *mariadbItemRepo) Create(ctx context.Context, item *Item) error {
	err := r.router.masterQueries.CreateItem(ctx, mariadb.CreateItemParams{
		ID:        item.ID,
		Sku:       item.SKU,
		Name:      item.Name,
		Price:     item.Price,
		CreatedBy: item.CreatedBy,
		UpdatedBy: item.UpdatedBy,
	})
	if err != nil {
		var myErr *mysql.MySQLError
		if errors.As(err, &myErr) && myErr.Number == 1062 {
			return ErrDuplicateKey
		}
		return err
	}
	// Fetch back to get canonical DB timestamps
	fetched, err := r.Get(ctx, item.ID)
	if err == nil {
		*item = *fetched
	}
	return nil
}

func (r *mariadbItemRepo) Update(ctx context.Context, id string, name string, price int64, updatedBy string) (*Item, error) {
	err := r.router.masterQueries.UpdateItem(ctx, mariadb.UpdateItemParams{
		Name:      name,
		Price:     price,
		UpdatedBy: updatedBy,
		ID:        id,
	})
	if err != nil {
		return nil, err
	}
	return r.Get(ctx, id)
}

func toDomainMariaItem(i mariadb.Item) *Item {
	return &Item{
		ID:        i.ID,
		SKU:       i.Sku,
		Name:      i.Name,
		Price:     i.Price,
		CreatedAt: i.CreatedAt,
		CreatedBy: i.CreatedBy,
		UpdatedAt: i.UpdatedAt,
		UpdatedBy: i.UpdatedBy,
	}
}

// --- Inventories ---

type mariadbInventoryRepo struct {
	router *mariadbRouter
}

func (r *mariadbInventoryRepo) Get(ctx context.Context, itemID string) (*Inventory, error) {
	row, err := r.router.readQueries().GetInventory(ctx, itemID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaInventory(row), nil
}

// List returns up to limit inventory rows ordered by item_id for dashboard display.
func (r *mariadbInventoryRepo) List(ctx context.Context, limit int32) ([]*Inventory, error) {
	db := r.router.readDB()
	if db == nil {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx,
		`SELECT item_id, warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_at, created_by, updated_at, updated_by
		 FROM inventories ORDER BY item_id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*Inventory
	for rows.Next() {
		var i mariadb.Inventory
		if err := rows.Scan(&i.ItemID, &i.WarehouseID, &i.Quantity, &i.ReservedQuantity,
			&i.SafetyStockThreshold, &i.CreatedAt, &i.CreatedBy, &i.UpdatedAt, &i.UpdatedBy); err != nil {
			continue
		}
		result = append(result, toDomainMariaInventory(i))
	}
	return result, rows.Err()
}

func (r *mariadbInventoryRepo) Create(ctx context.Context, inv *Inventory) error {
	whID := inv.WarehouseID
	if whID == "" {
		whID = "wh_default"
	}
	safetyStock := inv.SafetyStockThreshold
	if safetyStock == 0 {
		safetyStock = 10
	}
	err := r.router.masterQueries.CreateInventory(ctx, mariadb.CreateInventoryParams{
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
	fetched, err := r.Get(ctx, inv.ItemID)
	if err == nil {
		*inv = *fetched
	}
	return nil
}

func (r *mariadbInventoryRepo) Reserve(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	res, err := r.router.masterQueries.ReserveInventory(ctx, mariadb.ReserveInventoryParams{
		ReservedQuantity: qty,
		UpdatedBy:        updatedBy,
		ItemID:           itemID,
		Quantity:         qty,
	})
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrInsufficientStock
	}
	return nil
}

func (r *mariadbInventoryRepo) Deduct(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	res, err := r.router.masterQueries.DeductInventory(ctx, mariadb.DeductInventoryParams{
		Quantity:         qty,
		ReservedQuantity: qty,
		UpdatedBy:        updatedBy,
		ItemID:           itemID,
		ReservedQuantity_2: qty,
	})
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrInsufficientStock
	}
	return nil
}

func (r *mariadbInventoryRepo) Release(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	res, err := r.router.masterQueries.ReleaseInventory(ctx, mariadb.ReleaseInventoryParams{
		ReservedQuantity: qty,
		UpdatedBy:        updatedBy,
		ItemID:           itemID,
		ReservedQuantity_2: qty,
	})
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *mariadbInventoryRepo) Restore(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	res, err := r.router.masterQueries.RestoreInventory(ctx, mariadb.RestoreInventoryParams{
		Quantity:  qty,
		UpdatedBy: updatedBy,
		ItemID:    itemID,
	})
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *mariadbInventoryRepo) Restock(ctx context.Context, itemID, warehouseID string, qty int32, updatedBy string) (*Inventory, error) {
	if warehouseID == "" {
		warehouseID = "wh_default"
	}
	err := r.router.masterQueries.RestockInventory(ctx, mariadb.RestockInventoryParams{
		ItemID:      itemID,
		WarehouseID: warehouseID,
		Quantity:    qty,
		CreatedBy:   updatedBy,
		UpdatedBy:   updatedBy,
	})
	if err != nil {
		return nil, err
	}
	return r.Get(ctx, itemID)
}

func toDomainMariaInventory(i mariadb.Inventory) *Inventory {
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
		CreatedAt:            i.CreatedAt,
		CreatedBy:            i.CreatedBy,
		UpdatedAt:            i.UpdatedAt,
		UpdatedBy:            i.UpdatedBy,
	}
}

// --- Orders ---

type mariadbOrderRepo struct {
	router *mariadbRouter
}

func (r *mariadbOrderRepo) Create(ctx context.Context, order *Order, items []*OrderItem) error {
	return r.CreateWithOutbox(ctx, order, items, nil)
}

func (r *mariadbOrderRepo) CreateWithOutbox(ctx context.Context, order *Order, items []*OrderItem, outbox *OutboxEvent) error {
	tx, err := r.router.masterDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin tx: %w", err)
	}
	defer tx.Rollback()

	qtx := r.router.masterQueries.WithTx(tx)

	var ik sql.NullString
	if order.IdempotencyKey != "" {
		ik = sql.NullString{String: order.IdempotencyKey, Valid: true}
	}

	err = qtx.CreateOrder(ctx, mariadb.CreateOrderParams{
		ID:             order.ID,
		CustomerID:     order.CustomerID,
		TotalAmount:    order.TotalAmount,
		Status:         order.Status,
		IdempotencyKey: ik,
		CreatedBy:      order.CreatedBy,
		UpdatedBy:      order.UpdatedBy,
	})
	if err != nil {
		var myErr *mysql.MySQLError
		if errors.As(err, &myErr) && myErr.Number == 1062 {
			return ErrDuplicateKey
		}
		return err
	}

	for _, it := range items {
		err := qtx.CreateOrderItem(ctx, mariadb.CreateOrderItemParams{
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
	}

	if outbox != nil {
		err := qtx.CreateOutboxEvent(ctx, mariadb.CreateOutboxEventParams{
			ID:            outbox.ID,
			AggregateType: outbox.AggregateType,
			AggregateID:   outbox.AggregateID,
			EventType:     outbox.EventType,
			Payload:       json.RawMessage(outbox.Payload),
			Status:        outbox.Status,
			RetryCount:    outbox.RetryCount,
			CreatedBy:     outbox.CreatedBy,
			UpdatedBy:     outbox.UpdatedBy,
		})
		if err != nil {
			return fmt.Errorf("failed to create outbox event in tx: %w", err)
		}
		if outbox.CreatedAt.IsZero() {
			outbox.CreatedAt = time.Now()
		}
		outbox.UpdatedAt = outbox.CreatedAt
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit tx: %w", err)
	}

	fetched, err := r.Get(ctx, order.ID)
	if err == nil {
		*order = *fetched
	}
	return nil
}

func (r *mariadbOrderRepo) Get(ctx context.Context, id string) (*Order, error) {
	row, err := r.router.readQueries().GetOrder(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaOrder(row), nil
}

func (r *mariadbOrderRepo) GetByIdempotencyKey(ctx context.Context, key string) (*Order, error) {
	row, err := r.router.readQueries().GetOrderByIdempotencyKey(ctx, sql.NullString{String: key, Valid: true})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaOrder(row), nil
}

func (r *mariadbOrderRepo) ListRecent(ctx context.Context, limit, offset int32) ([]*Order, error) {
	query := `SELECT id, customer_id, total_amount, status, created_at, created_by, updated_at, updated_by FROM orders ORDER BY created_at DESC LIMIT ? OFFSET ?`
	rows, err := r.router.readDB().QueryContext(ctx, query, limit, offset)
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

func (r *mariadbOrderRepo) ListByCustomer(ctx context.Context, customerID string, limit, offset int32) ([]*Order, error) {
	rows, err := r.router.readQueries().ListOrdersByCustomer(ctx, mariadb.ListOrdersByCustomerParams{
		CustomerID: customerID,
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*Order, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaOrder(row)
	}
	return res, nil
}

func (r *mariadbOrderRepo) ListItems(ctx context.Context, orderID string) ([]*OrderItem, error) {
	rows, err := r.router.readQueries().ListOrderItems(ctx, orderID)
	if err != nil {
		return nil, err
	}
	res := make([]*OrderItem, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaOrderItem(row)
	}
	return res, nil
}

func (r *mariadbOrderRepo) UpdateStatus(ctx context.Context, id string, status string, updatedBy string) error {
	return r.router.masterQueries.UpdateOrderStatus(ctx, mariadb.UpdateOrderStatusParams{
		Status:    status,
		UpdatedBy: updatedBy,
		ID:        id,
	})
}

func toDomainMariaOrder(o mariadb.Order) *Order {
	return &Order{
		ID:             o.ID,
		CustomerID:     o.CustomerID,
		TotalAmount:    o.TotalAmount,
		Status:         o.Status,
		IdempotencyKey: o.IdempotencyKey.String,
		CreatedAt:      o.CreatedAt,
		CreatedBy:      o.CreatedBy,
		UpdatedAt:      o.UpdatedAt,
		UpdatedBy:      o.UpdatedBy,
	}
}

func toDomainMariaOrderItem(oi mariadb.OrderItem) *OrderItem {
	return &OrderItem{
		ID:        oi.ID,
		OrderID:   oi.OrderID,
		ItemID:    oi.ItemID,
		Quantity:  oi.Quantity,
		UnitPrice: oi.UnitPrice,
		CreatedAt: oi.CreatedAt,
		CreatedBy: oi.CreatedBy,
		UpdatedAt: oi.UpdatedAt,
		UpdatedBy: oi.UpdatedBy,
	}
}

func (r *mariadbOrderRepo) FulfillOrderItem(ctx context.Context, orderID, itemID string, fulfillQty int32, updatedBy string) (*OrderItem, string, error) {
	if fulfillQty <= 0 {
		return nil, "", ErrInvalidFulfillmentQty
	}
	if updatedBy == "" {
		updatedBy = "system"
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE order_items SET fulfilled_quantity = fulfilled_quantity + ?, updated_at = CURRENT_TIMESTAMP, updated_by = ?
		 WHERE order_id = ? AND item_id = ? AND fulfilled_quantity + ? <= quantity`,
		fulfillQty, updatedBy, orderID, itemID, fulfillQty,
	)
	if err != nil {
		return nil, "", err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		var cnt int
		_ = r.router.masterDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM order_items WHERE order_id = ? AND item_id = ?`, orderID, itemID).Scan(&cnt)
		if cnt == 0 {
			return nil, "", ErrNotFound
		}
		return nil, "", ErrOverFulfillment
	}
	item := &OrderItem{}
	err = r.router.masterDB.QueryRowContext(ctx,
		`SELECT id, order_id, item_id, quantity, fulfilled_quantity, unit_price, created_at, created_by, updated_at, updated_by
		 FROM order_items WHERE order_id = ? AND item_id = ?`, orderID, itemID,
	).Scan(&item.ID, &item.OrderID, &item.ItemID, &item.Quantity, &item.FulfilledQuantity, &item.UnitPrice,
		&item.CreatedAt, &item.CreatedBy, &item.UpdatedAt, &item.UpdatedBy)
	if err != nil {
		return nil, "", err
	}
	var remaining int
	if err := r.router.masterDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM order_items WHERE order_id = ? AND fulfilled_quantity < quantity`, orderID).Scan(&remaining); err != nil {
		return nil, "", err
	}
	newStatus := "PARTIALLY_FULFILLED"
	if remaining == 0 {
		newStatus = "FULFILLED"
	}
	if _, err := r.router.masterDB.ExecContext(ctx, `UPDATE orders SET status = ?, updated_at = CURRENT_TIMESTAMP, updated_by = ? WHERE id = ?`, newStatus, updatedBy, orderID); err != nil {
		return nil, "", err
	}
	return item, newStatus, nil
}

func (r *mariadbOrderRepo) CreateReturnAuthorization(ctx context.Context, rma *ReturnAuthorization) error {
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO return_authorizations (id, order_id, invoice_id, credit_note_id, item_id, quantity, refund_amount, reason, status, journal_entry_id, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rma.ID, rma.OrderID, rma.InvoiceID, rma.CreditNoteID, rma.ItemID, rma.Quantity, rma.RefundAmount, rma.Reason, rma.Status, rma.JournalEntryID, now, rma.CreatedBy, now, rma.UpdatedBy,
	)
	if err != nil {
		return err
	}
	rma.CreatedAt = now
	rma.UpdatedAt = now
	return nil
}

func (r *mariadbOrderRepo) ListReturnAuthorizations(ctx context.Context, orderID string) ([]*ReturnAuthorization, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT id, order_id, invoice_id, credit_note_id, item_id, quantity, refund_amount, reason, status, journal_entry_id, created_at, created_by, updated_at, updated_by
		 FROM return_authorizations WHERE order_id = ? ORDER BY created_at ASC`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*ReturnAuthorization
	for rows.Next() {
		rma := &ReturnAuthorization{}
		if err := rows.Scan(&rma.ID, &rma.OrderID, &rma.InvoiceID, &rma.CreditNoteID, &rma.ItemID,
			&rma.Quantity, &rma.RefundAmount, &rma.Reason, &rma.Status, &rma.JournalEntryID,
			&rma.CreatedAt, &rma.CreatedBy, &rma.UpdatedAt, &rma.UpdatedBy); err != nil {
			return nil, err
		}
		res = append(res, rma)
	}
	return res, rows.Err()
}

// --- Outbox ---

type mariadbOutboxRepo struct {
	router *mariadbRouter
}

func (r *mariadbOutboxRepo) Create(ctx context.Context, event *OutboxEvent) error {
	err := r.router.masterQueries.CreateOutboxEvent(ctx, mariadb.CreateOutboxEventParams{
		ID:            event.ID,
		AggregateType: event.AggregateType,
		AggregateID:   event.AggregateID,
		EventType:     event.EventType,
		Payload:       json.RawMessage(event.Payload),
		Status:        event.Status,
		RetryCount:    event.RetryCount,
		CreatedBy:     event.CreatedBy,
		UpdatedBy:     event.UpdatedBy,
	})
	if err != nil {
		return err
	}
	if event.CreatedAt.IsZero() {
		event.CreatedAt = time.Now()
	}
	event.UpdatedAt = event.CreatedAt
	return nil
}

func (r *mariadbOutboxRepo) ListPending(ctx context.Context, limit int32) ([]*OutboxEvent, error) {
	rows, err := r.router.masterQueries.ListPendingOutboxEvents(ctx, limit)
	if err != nil {
		return nil, err
	}
	res := make([]*OutboxEvent, len(rows))
	for i, row := range rows {
		res[i] = &OutboxEvent{
			ID:            row.ID,
			AggregateType: row.AggregateType,
			AggregateID:   row.AggregateID,
			EventType:     row.EventType,
			Payload:       []byte(row.Payload),
			Status:        row.Status,
			RetryCount:    row.RetryCount,
			CreatedAt:     row.CreatedAt,
			CreatedBy:     row.CreatedBy,
			UpdatedAt:     row.UpdatedAt,
			UpdatedBy:     row.UpdatedBy,
		}
	}
	return res, nil
}

func (r *mariadbOutboxRepo) MarkPublished(ctx context.Context, id string, updatedBy string) error {
	return r.router.masterQueries.MarkOutboxEventPublished(ctx, mariadb.MarkOutboxEventPublishedParams{
		UpdatedBy: updatedBy,
		ID:        id,
	})
}

func (r *mariadbOutboxRepo) MarkPublishedBatch(ctx context.Context, ids []string, updatedBy string) error {
	if len(ids) == 0 {
		return nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, updatedBy)
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
	}
	query := fmt.Sprintf("UPDATE outbox_events SET status = 'PUBLISHED', updated_by = ?, updated_at = CURRENT_TIMESTAMP WHERE id IN (%s)", strings.Join(placeholders, ","))
	_, err := r.router.masterDB.ExecContext(ctx, query, args...)
	return err
}

func (r *mariadbOutboxRepo) IncrementRetry(ctx context.Context, id string, updatedBy string) error {
	return r.router.masterQueries.IncrementOutboxEventRetry(ctx, mariadb.IncrementOutboxEventRetryParams{
		UpdatedBy: updatedBy,
		ID:        id,
	})
}

// --- Inventory Transactions ---

type mariadbInventoryTxRepo struct {
	router *mariadbRouter
}

func (r *mariadbInventoryTxRepo) Create(ctx context.Context, tx *InventoryTransaction) error {
	whID := tx.WarehouseID
	if whID == "" {
		whID = "wh_default"
	}
	return r.router.masterQueries.CreateInventoryTransaction(ctx, mariadb.CreateInventoryTransactionParams{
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
}

func (r *mariadbInventoryTxRepo) ListByItem(ctx context.Context, itemID string, limit int32) ([]*InventoryTransaction, error) {
	rows, err := r.router.readQueries().ListInventoryTransactionsByItem(ctx, mariadb.ListInventoryTransactionsByItemParams{
		ItemID: itemID,
		Limit:  limit,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*InventoryTransaction, len(rows))
	for i, row := range rows {
		whID := row.WarehouseID
		if whID == "" {
			whID = "wh_default"
		}
		res[i] = &InventoryTransaction{
			ID:              row.ID,
			ItemID:          row.ItemID,
			WarehouseID:     whID,
			TransactionType: row.TransactionType,
			Quantity:        row.Quantity,
			BalanceAfter:    row.BalanceAfter,
			ReferenceID:     row.ReferenceID,
			CreatedAt:       row.CreatedAt,
			CreatedBy:       row.CreatedBy,
			UpdatedAt:       row.UpdatedAt,
			UpdatedBy:       row.UpdatedBy,
		}
	}
	return res, nil
}

func (r *mariadbInventoryTxRepo) ExistsByReference(ctx context.Context, itemID, txType, referenceID string) (bool, error) {
	return r.router.readQueries().ExistsInventoryTransactionByReference(ctx, mariadb.ExistsInventoryTransactionByReferenceParams{
		ItemID:          itemID,
		TransactionType: txType,
		ReferenceID:     referenceID,
	})
}

// --- Warehouses ---

type mariadbWarehouseRepo struct {
	router *mariadbRouter
}

func (r *mariadbWarehouseRepo) Get(ctx context.Context, id string) (*Warehouse, error) {
	row, err := r.router.readQueries().GetWarehouse(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaWarehouse(row), nil
}

func (r *mariadbWarehouseRepo) GetByCode(ctx context.Context, code string) (*Warehouse, error) {
	row, err := r.router.readQueries().GetWarehouseByCode(ctx, code)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaWarehouse(row), nil
}

func (r *mariadbWarehouseRepo) List(ctx context.Context, limit, offset int32) ([]*Warehouse, error) {
	rows, err := r.router.readQueries().ListWarehouses(ctx, mariadb.ListWarehousesParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*Warehouse, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaWarehouse(row)
	}
	return res, nil
}

func (r *mariadbWarehouseRepo) Create(ctx context.Context, w *Warehouse) error {
	err := r.router.masterQueries.CreateWarehouse(ctx, mariadb.CreateWarehouseParams{
		ID:        w.ID,
		Code:      w.Code,
		Name:      w.Name,
		Location:  w.Location,
		Status:    w.Status,
		CreatedBy: w.CreatedBy,
		UpdatedBy: w.UpdatedBy,
	})
	if err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			return ErrDuplicateKey
		}
		return err
	}
	fetched, err := r.Get(ctx, w.ID)
	if err == nil {
		*w = *fetched
	}
	return nil
}

func toDomainMariaWarehouse(w mariadb.Warehouse) *Warehouse {
	return &Warehouse{
		ID:        w.ID,
		Code:      w.Code,
		Name:      w.Name,
		Location:  w.Location,
		Status:    w.Status,
		CreatedAt: w.CreatedAt,
		CreatedBy: w.CreatedBy,
		UpdatedAt: w.UpdatedAt,
		UpdatedBy: w.UpdatedBy,
	}
}

// --- Billing & Journal Ledger ---

type mariadbBillingRepo struct {
	router *mariadbRouter
}

func (r *mariadbBillingRepo) CreateInvoice(ctx context.Context, invoice *Invoice) error {
	err := r.router.masterQueries.CreateInvoice(ctx, mariadb.CreateInvoiceParams{
		ID:             invoice.ID,
		OrderID:        invoice.OrderID,
		IdempotencyKey: invoice.IdempotencyKey,
		Amount:         invoice.Amount,
		Status:         invoice.Status,
		CreatedBy:      invoice.CreatedBy,
		UpdatedBy:      invoice.UpdatedBy,
	})
	if err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			return ErrDuplicateKey
		}
		return err
	}
	return nil
}

func (r *mariadbBillingRepo) GetInvoice(ctx context.Context, id string) (*Invoice, error) {
	row, err := r.router.readQueries().GetInvoice(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &Invoice{
		ID:             row.ID,
		OrderID:        row.OrderID,
		IdempotencyKey: row.IdempotencyKey,
		Amount:         row.Amount,
		Status:         row.Status,
		CreatedAt:      row.CreatedAt,
		CreatedBy:      row.CreatedBy,
		UpdatedAt:      row.UpdatedAt,
		UpdatedBy:      row.UpdatedBy,
	}, nil
}

func (r *mariadbBillingRepo) GetInvoiceByOrderID(ctx context.Context, orderID string) (*Invoice, error) {
	var inv Invoice
	var ik sql.NullString
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT id, order_id, idempotency_key, amount, status, created_at, created_by, updated_at, updated_by
		 FROM invoices WHERE order_id = ? LIMIT 1`, orderID).
		Scan(&inv.ID, &inv.OrderID, &ik, &inv.Amount, &inv.Status, &inv.CreatedAt, &inv.CreatedBy, &inv.UpdatedAt, &inv.UpdatedBy)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	inv.IdempotencyKey = ik.String
	return &inv, nil
}

func (r *mariadbBillingRepo) GetInvoiceByIdempotencyKey(ctx context.Context, key string) (*Invoice, error) {
	row, err := r.router.readQueries().GetInvoiceByIdempotencyKey(ctx, key)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &Invoice{
		ID:             row.ID,
		OrderID:        row.OrderID,
		IdempotencyKey: row.IdempotencyKey,
		Amount:         row.Amount,
		Status:         row.Status,
		CreatedAt:      row.CreatedAt,
		CreatedBy:      row.CreatedBy,
		UpdatedAt:      row.UpdatedAt,
		UpdatedBy:      row.UpdatedBy,
	}, nil
}

// ListInvoices returns up to limit invoices ordered by created_at descending for dashboard display.
func (r *mariadbBillingRepo) ListInvoices(ctx context.Context, limit int32) ([]*Invoice, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT id, order_id, idempotency_key, amount, status, created_at, created_by, updated_at, updated_by
		 FROM invoices ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*Invoice
	for rows.Next() {
		inv := &Invoice{}
		if err := rows.Scan(&inv.ID, &inv.OrderID, &inv.IdempotencyKey, &inv.Amount, &inv.Status,
			&inv.CreatedAt, &inv.CreatedBy, &inv.UpdatedAt, &inv.UpdatedBy); err != nil {
			continue
		}
		result = append(result, inv)
	}
	return result, rows.Err()
}

func (r *mariadbBillingRepo) CreateJournal(ctx context.Context, entry *JournalEntry, lines []*JournalLine) error {
	if err := ValidateJournalEntry(entry, lines); err != nil {
		return err
	}

	tx, err := r.router.masterDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	qtx := r.router.masterQueries.WithTx(tx)

	if err := qtx.CreateJournalEntry(ctx, mariadb.CreateJournalEntryParams{
		ID:          entry.ID,
		InvoiceID:   entry.InvoiceID,
		Description: entry.Description,
		TotalAmount: entry.TotalAmount,
		CreatedBy:   entry.CreatedBy,
		UpdatedBy:   entry.UpdatedBy,
	}); err != nil {
		return fmt.Errorf("create journal entry: %w", err)
	}

	for _, l := range lines {
		if err := qtx.CreateJournalLine(ctx, mariadb.CreateJournalLineParams{
			ID:             l.ID,
			JournalEntryID: entry.ID,
			AccountCode:    l.AccountCode,
			AccountName:    l.AccountName,
			DebitAmount:    l.DebitAmount,
			CreditAmount:   l.CreditAmount,
			CreatedBy:      l.CreatedBy,
			UpdatedBy:      l.UpdatedBy,
		}); err != nil {
			return fmt.Errorf("create journal line %s: %w", l.AccountCode, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit journal transaction: %w", err)
	}

	return nil
}

func (r *mariadbBillingRepo) GetJournal(ctx context.Context, id string) (*JournalEntry, error) {
	row, err := r.router.readQueries().GetJournalEntry(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	lines, err := r.router.readQueries().ListJournalLinesByEntry(ctx, id)
	if err != nil {
		return nil, err
	}

	entry := &JournalEntry{
		ID:          row.ID,
		InvoiceID:   row.InvoiceID,
		Description: row.Description,
		TotalAmount: row.TotalAmount,
		CreatedAt:   row.CreatedAt,
		CreatedBy:   row.CreatedBy,
		UpdatedAt:   row.UpdatedAt,
		UpdatedBy:   row.UpdatedBy,
		Lines:       make([]JournalLine, len(lines)),
	}

	for i, l := range lines {
		entry.Lines[i] = JournalLine{
			ID:             l.ID,
			JournalEntryID: l.JournalEntryID,
			AccountCode:    l.AccountCode,
			AccountName:    l.AccountName,
			DebitAmount:    l.DebitAmount,
			CreditAmount:   l.CreditAmount,
			CreatedAt:      l.CreatedAt,
			CreatedBy:      l.CreatedBy,
			UpdatedAt:      l.UpdatedAt,
			UpdatedBy:      l.UpdatedBy,
		}
	}

	return entry, nil
}

func (r *mariadbBillingRepo) ApplyInvoicePayment(ctx context.Context, invoiceID string, amount int64, updatedBy string) (*Invoice, error) {
	if amount <= 0 {
		return nil, errors.New("payment amount must be positive")
	}
	if updatedBy == "" {
		updatedBy = "system"
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE invoices
		 SET paid_amount = paid_amount + ?,
		     status = CASE WHEN paid_amount + ? >= amount THEN 'PAID' ELSE 'PARTIALLY_PAID' END,
		     updated_at = CURRENT_TIMESTAMP,
		     updated_by = ?
		 WHERE id = ? AND paid_amount + ? <= amount`,
		amount, amount, updatedBy, invoiceID, amount,
	)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		var cnt int
		_ = r.router.masterDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM invoices WHERE id = ?`, invoiceID).Scan(&cnt)
		if cnt == 0 {
			return nil, ErrNotFound
		}
		return nil, ErrOverPayment
	}
	inv := &Invoice{}
	err = r.router.masterDB.QueryRowContext(ctx,
		`SELECT id, order_id, idempotency_key, amount, paid_amount, invoice_type, parent_invoice_id, status, created_at, created_by, updated_at, updated_by
		 FROM invoices WHERE id = ?`, invoiceID,
	).Scan(&inv.ID, &inv.OrderID, &inv.IdempotencyKey, &inv.Amount, &inv.PaidAmount,
		&inv.InvoiceType, &inv.ParentInvoiceID, &inv.Status,
		&inv.CreatedAt, &inv.CreatedBy, &inv.UpdatedAt, &inv.UpdatedBy)
	if err != nil {
		return nil, err
	}
	return inv, nil
}

// --- Customers ---

type mariadbCustomerRepo struct {
	router *mariadbRouter
}

func (r *mariadbCustomerRepo) Get(ctx context.Context, id string) (*Customer, error) {
	row, err := r.router.readQueries().GetCustomer(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaCustomer(row), nil
}

func (r *mariadbCustomerRepo) GetByTaxID(ctx context.Context, taxID string) (*Customer, error) {
	row, err := r.router.readQueries().GetCustomerByTaxID(ctx, taxID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaCustomer(row), nil
}

func (r *mariadbCustomerRepo) List(ctx context.Context, limit, offset int32) ([]*Customer, error) {
	rows, err := r.router.readQueries().ListCustomers(ctx, mariadb.ListCustomersParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*Customer, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaCustomer(row)
	}
	return res, nil
}

func (r *mariadbCustomerRepo) Create(ctx context.Context, customer *Customer) error {
	err := r.router.masterQueries.CreateCustomer(ctx, mariadb.CreateCustomerParams{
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
		var myErr *mysql.MySQLError
		if errors.As(err, &myErr) && myErr.Number == 1062 {
			return ErrDuplicateKey
		}
		return err
	}
	fetched, err := r.Get(ctx, customer.ID)
	if err == nil {
		*customer = *fetched
	}
	return nil
}

func (r *mariadbCustomerRepo) Update(ctx context.Context, customer *Customer) error {
	err := r.router.masterQueries.UpdateCustomer(ctx, mariadb.UpdateCustomerParams{
		Name:         customer.Name,
		TaxID:        customer.TaxID,
		Tier:         customer.Tier,
		Status:       customer.Status,
		CreditLimit:  customer.CreditLimit,
		PaymentTerms: customer.PaymentTerms,
		ContactEmail: customer.ContactEmail,
		ContactPhone: customer.ContactPhone,
		UpdatedBy:    customer.UpdatedBy,
		ID:           customer.ID,
	})
	if err != nil {
		var myErr *mysql.MySQLError
		if errors.As(err, &myErr) && myErr.Number == 1062 {
			return ErrDuplicateKey
		}
		return err
	}
	fetched, err := r.Get(ctx, customer.ID)
	if err != nil {
		return err
	}
	*customer = *fetched
	return nil
}

func (r *mariadbCustomerRepo) AdjustBalance(ctx context.Context, id string, deltaAmount int64, updatedBy string) (*Customer, error) {
	err := r.router.masterQueries.AdjustCustomerBalance(ctx, mariadb.AdjustCustomerBalanceParams{
		OutstandingBalance: deltaAmount,
		UpdatedBy:          updatedBy,
		ID:                 id,
	})
	if err != nil {
		return nil, err
	}
	return r.Get(ctx, id)
}

func toDomainMariaCustomer(c mariadb.Customer) *Customer {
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
		CreatedAt:          c.CreatedAt,
		CreatedBy:          c.CreatedBy,
		UpdatedAt:          c.UpdatedAt,
		UpdatedBy:          c.UpdatedBy,
	}
}

type mariadbFinanceRepo struct {
	router *mariadbRouter
}

func (r *mariadbFinanceRepo) GetAccount(ctx context.Context, code string) (*Account, error) {
	row, err := r.router.readQueries().GetAccount(ctx, code)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaAccount(row), nil
}

func (r *mariadbFinanceRepo) ListAccounts(ctx context.Context, accountType string, limit, offset int32) ([]*Account, int64, error) {
	total, err := r.router.readQueries().CountAccounts(ctx, mariadb.CountAccountsParams{
		Column1: accountType,
		Type:    accountType,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListAccounts(ctx, mariadb.ListAccountsParams{
		Column1: accountType,
		Type:    accountType,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Account, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaAccount(row)
	}
	return res, total, nil
}

func (r *mariadbFinanceRepo) CreateAccount(ctx context.Context, account *Account) error {
	err := r.router.masterQueries.CreateAccount(ctx, mariadb.CreateAccountParams{
		Code:      account.Code,
		Name:      account.Name,
		Type:      account.Type,
		Balance:   account.Balance,
		Status:    account.Status,
		CreatedBy: account.CreatedBy,
		UpdatedBy: account.UpdatedBy,
	})
	if err != nil {
		var myErr *mysql.MySQLError
		if errors.As(err, &myErr) && myErr.Number == 1062 {
			return ErrDuplicateKey
		}
		return err
	}
	fetched, err := r.GetAccount(ctx, account.Code)
	if err != nil {
		return err
	}
	*account = *fetched
	return nil
}

func (r *mariadbFinanceRepo) AdjustAccountBalance(ctx context.Context, code string, delta int64, updatedBy string) (*Account, error) {
	err := r.router.masterQueries.AdjustAccountBalance(ctx, mariadb.AdjustAccountBalanceParams{
		Balance:   delta,
		UpdatedBy: updatedBy,
		Code:      code,
	})
	if err != nil {
		return nil, err
	}
	return r.GetAccount(ctx, code)
}

func (r *mariadbFinanceRepo) CreatePaymentReceipt(ctx context.Context, receipt *PaymentReceipt) error {
	err := r.router.masterQueries.CreatePaymentReceipt(ctx, mariadb.CreatePaymentReceiptParams{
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
		var myErr *mysql.MySQLError
		if errors.As(err, &myErr) && myErr.Number == 1062 {
			return ErrDuplicateKey
		}
		return err
	}
	fetched, err := r.GetPaymentReceipt(ctx, receipt.ID)
	if err != nil {
		return err
	}
	*receipt = *fetched
	return nil
}

func (r *mariadbFinanceRepo) GetPaymentReceipt(ctx context.Context, id string) (*PaymentReceipt, error) {
	row, err := r.router.readQueries().GetPaymentReceipt(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaPaymentReceipt(row), nil
}

func (r *mariadbFinanceRepo) ListPaymentReceipts(ctx context.Context, limit, offset int32) ([]*PaymentReceipt, error) {
	rows, err := r.router.readQueries().ListPaymentReceipts(ctx, mariadb.ListPaymentReceiptsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*PaymentReceipt, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaPaymentReceipt(row)
	}
	return res, nil
}

func (r *mariadbFinanceRepo) CreateVendorPayment(ctx context.Context, payment *VendorPayment) error {
	err := r.router.masterQueries.CreateVendorPayment(ctx, mariadb.CreateVendorPaymentParams{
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
		var myErr *mysql.MySQLError
		if errors.As(err, &myErr) && myErr.Number == 1062 {
			return ErrDuplicateKey
		}
		return err
	}
	fetched, err := r.GetVendorPayment(ctx, payment.ID)
	if err != nil {
		return err
	}
	*payment = *fetched
	return nil
}

func (r *mariadbFinanceRepo) GetVendorPayment(ctx context.Context, id string) (*VendorPayment, error) {
	row, err := r.router.readQueries().GetVendorPayment(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaVendorPayment(row), nil
}

func (r *mariadbFinanceRepo) ListVendorPayments(ctx context.Context, limit, offset int32) ([]*VendorPayment, error) {
	rows, err := r.router.readQueries().ListVendorPayments(ctx, mariadb.ListVendorPaymentsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*VendorPayment, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaVendorPayment(row)
	}
	return res, nil
}

func (r *mariadbFinanceRepo) CreateExpenseClaim(ctx context.Context, claim *ExpenseClaim) error {
	err := r.router.masterQueries.CreateExpenseClaim(ctx, mariadb.CreateExpenseClaimParams{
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
		var myErr *mysql.MySQLError
		if errors.As(err, &myErr) && myErr.Number == 1062 {
			return ErrDuplicateKey
		}
		return err
	}
	fetched, err := r.GetExpenseClaim(ctx, claim.ID)
	if err != nil {
		return err
	}
	*claim = *fetched
	return nil
}

func (r *mariadbFinanceRepo) GetExpenseClaim(ctx context.Context, id string) (*ExpenseClaim, error) {
	row, err := r.router.readQueries().GetExpenseClaim(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaExpenseClaim(row), nil
}

func (r *mariadbFinanceRepo) UpdateExpenseClaimStatus(ctx context.Context, id, status, journalEntryID, updatedBy string) (*ExpenseClaim, error) {
	err := r.router.masterQueries.UpdateExpenseClaimStatus(ctx, mariadb.UpdateExpenseClaimStatusParams{
		Status:         status,
		JournalEntryID: journalEntryID,
		UpdatedBy:      updatedBy,
		ID:             id,
	})
	if err != nil {
		return nil, err
	}
	return r.GetExpenseClaim(ctx, id)
}

func (r *mariadbFinanceRepo) ListExpenseClaims(ctx context.Context, status string, limit, offset int32) ([]*ExpenseClaim, int64, error) {
	total, err := r.router.readQueries().CountExpenseClaims(ctx, mariadb.CountExpenseClaimsParams{
		Column1: status,
		Status:  status,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListExpenseClaims(ctx, mariadb.ListExpenseClaimsParams{
		Column1: status,
		Status:  status,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*ExpenseClaim, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaExpenseClaim(row)
	}
	return res, total, nil
}

func toDomainMariaAccount(a mariadb.ChartOfAccount) *Account {
	return &Account{
		Code:      a.Code,
		Name:      a.Name,
		Type:      a.Type,
		Balance:   a.Balance,
		Status:    a.Status,
		CreatedAt: a.CreatedAt,
		CreatedBy: a.CreatedBy,
		UpdatedAt: a.UpdatedAt,
		UpdatedBy: a.UpdatedBy,
	}
}

func toDomainMariaPaymentReceipt(r mariadb.PaymentReceipt) *PaymentReceipt {
	return &PaymentReceipt{
		ID:             r.ID,
		CustomerID:     r.CustomerID,
		InvoiceID:      r.InvoiceID,
		Amount:         r.Amount,
		PaymentMethod:  r.PaymentMethod,
		Reference:      r.Reference,
		Status:         r.Status,
		JournalEntryID: r.JournalEntryID,
		CreatedAt:      r.CreatedAt,
		CreatedBy:      r.CreatedBy,
		UpdatedAt:      r.UpdatedAt,
		UpdatedBy:      r.UpdatedBy,
	}
}

func toDomainMariaVendorPayment(p mariadb.VendorPayment) *VendorPayment {
	return &VendorPayment{
		ID:             p.ID,
		VendorID:       p.VendorID,
		Amount:         p.Amount,
		PaymentMethod:  p.PaymentMethod,
		Reference:      p.Reference,
		Status:         p.Status,
		JournalEntryID: p.JournalEntryID,
		CreatedAt:      p.CreatedAt,
		CreatedBy:      p.CreatedBy,
		UpdatedAt:      p.UpdatedAt,
		UpdatedBy:      p.UpdatedBy,
	}
}

func toDomainMariaExpenseClaim(e mariadb.ExpenseClaim) *ExpenseClaim {
	return &ExpenseClaim{
		ID:             e.ID,
		EmployeeID:     e.EmployeeID,
		AccountCode:    e.AccountCode,
		Amount:         e.Amount,
		Description:    e.Description,
		Status:         e.Status,
		JournalEntryID: e.JournalEntryID,
		CreatedAt:      e.CreatedAt,
		CreatedBy:      e.CreatedBy,
		UpdatedAt:      e.UpdatedAt,
		UpdatedBy:      e.UpdatedBy,
	}
}

// --- HRM ---

type mariadbHRMRepo struct {
	router *mariadbRouter
}

func (r *mariadbHRMRepo) GetDepartment(ctx context.Context, id string) (*Department, error) {
	row, err := r.router.readQueries().GetDepartment(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaDepartment(row), nil
}

func (r *mariadbHRMRepo) GetDepartmentByCode(ctx context.Context, code string) (*Department, error) {
	row, err := r.router.readQueries().GetDepartmentByCode(ctx, code)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaDepartment(row), nil
}

func (r *mariadbHRMRepo) ListDepartments(ctx context.Context, limit, offset int32) ([]*Department, int64, error) {
	total, err := r.router.readQueries().CountDepartments(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListDepartments(ctx, mariadb.ListDepartmentsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Department, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaDepartment(row)
	}
	return res, total, nil
}

func (r *mariadbHRMRepo) CreateDepartment(ctx context.Context, dept *Department) error {
	err := r.router.masterQueries.CreateDepartment(ctx, mariadb.CreateDepartmentParams{
		ID:        dept.ID,
		Code:      dept.Code,
		Name:      dept.Name,
		ParentID:  dept.ParentID,
		ManagerID: dept.ManagerID,
		CreatedBy: dept.CreatedBy,
		UpdatedBy: dept.UpdatedBy,
	})
	if err != nil {
		var myErr *mysql.MySQLError
		if errors.As(err, &myErr) && myErr.Number == 1062 {
			return ErrDuplicateKey
		}
		return err
	}
	saved, err := r.GetDepartment(ctx, dept.ID)
	if err != nil {
		return err
	}
	*dept = *saved
	return nil
}

func (r *mariadbHRMRepo) GetEmployee(ctx context.Context, id string) (*Employee, error) {
	row, err := r.router.readQueries().GetEmployee(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaEmployee(row), nil
}

func (r *mariadbHRMRepo) GetEmployeeByNumber(ctx context.Context, number string) (*Employee, error) {
	row, err := r.router.readQueries().GetEmployeeByNumber(ctx, number)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaEmployee(row), nil
}

func (r *mariadbHRMRepo) GetEmployeeByUserID(ctx context.Context, userID string) (*Employee, error) {
	row, err := r.router.readQueries().GetEmployeeByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaEmployee(row), nil
}

func (r *mariadbHRMRepo) ListEmployees(ctx context.Context, departmentID, status string, limit, offset int32) ([]*Employee, int64, error) {
	total, err := r.router.readQueries().CountEmployees(ctx, mariadb.CountEmployeesParams{
		Column1:      departmentID,
		DepartmentID: departmentID,
		Column3:      status,
		Status:       status,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListEmployees(ctx, mariadb.ListEmployeesParams{
		Column1:      departmentID,
		DepartmentID: departmentID,
		Column3:      status,
		Status:       status,
		Limit:        limit,
		Offset:       offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Employee, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaEmployee(row)
	}
	return res, total, nil
}

func (r *mariadbHRMRepo) CreateEmployee(ctx context.Context, emp *Employee) error {
	err := r.router.masterQueries.CreateEmployee(ctx, mariadb.CreateEmployeeParams{
		ID:             emp.ID,
		UserID:         emp.UserID,
		EmployeeNumber: emp.EmployeeNumber,
		Name:           emp.Name,
		Email:          emp.Email,
		Phone:          emp.Phone,
		DepartmentID:   emp.DepartmentID,
		Position:       emp.Position,
		Status:         emp.Status,
		HireDate:       emp.HireDate,
		CreatedBy:      emp.CreatedBy,
		UpdatedBy:      emp.UpdatedBy,
	})
	if err != nil {
		var myErr *mysql.MySQLError
		if errors.As(err, &myErr) && myErr.Number == 1062 {
			return ErrDuplicateKey
		}
		return err
	}
	saved, err := r.GetEmployee(ctx, emp.ID)
	if err != nil {
		return err
	}
	*emp = *saved
	return nil
}

func (r *mariadbHRMRepo) UpdateEmployeeStatus(ctx context.Context, id, status, updatedBy string) (*Employee, error) {
	err := r.router.masterQueries.UpdateEmployeeStatus(ctx, mariadb.UpdateEmployeeStatusParams{
		ID:        id,
		Status:    status,
		UpdatedBy: updatedBy,
	})
	if err != nil {
		return nil, err
	}
	return r.GetEmployee(ctx, id)
}

func (r *mariadbHRMRepo) RecordAttendance(ctx context.Context, att *Attendance) (*Attendance, error) {
	notesVal := sql.NullString{String: att.Notes, Valid: att.Notes != ""}
	err := r.router.masterQueries.RecordAttendance(ctx, mariadb.RecordAttendanceParams{
		ID:         att.ID,
		EmployeeID: att.EmployeeID,
		WorkDate:   att.WorkDate,
		CheckIn:    att.CheckIn,
		CheckOut:   att.CheckOut,
		Status:     att.Status,
		Notes:      notesVal,
		CreatedBy:  att.CreatedBy,
	})
	if err != nil {
		return nil, err
	}
	// Fetch back recorded row
	rows, err := r.router.masterQueries.ListAttendances(ctx, mariadb.ListAttendancesParams{
		Column1:    att.EmployeeID,
		EmployeeID: att.EmployeeID,
		Column3:    att.WorkDate,
		WorkDate:   att.WorkDate,
		Limit:      1,
		Offset:     0,
	})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return att, nil
	}
	return toDomainMariaAttendance(rows[0]), nil
}

func (r *mariadbHRMRepo) ListAttendances(ctx context.Context, employeeID string, workDate *time.Time, limit, offset int32) ([]*Attendance, int64, error) {
	var dateVal time.Time
	var dateObj interface{} = ""
	if workDate != nil && !workDate.IsZero() {
		dateVal = *workDate
		dateObj = *workDate
	}
	var empObj interface{} = employeeID
	total, err := r.router.readQueries().CountAttendances(ctx, mariadb.CountAttendancesParams{
		Column1:    empObj,
		EmployeeID: employeeID,
		Column3:    dateObj,
		WorkDate:   dateVal,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListAttendances(ctx, mariadb.ListAttendancesParams{
		Column1:    empObj,
		EmployeeID: employeeID,
		Column3:    dateObj,
		WorkDate:   dateVal,
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Attendance, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaAttendance(row)
	}
	return res, total, nil
}

func toDomainMariaDepartment(d mariadb.Department) *Department {
	return &Department{
		ID:        d.ID,
		Code:      d.Code,
		Name:      d.Name,
		ParentID:  d.ParentID,
		ManagerID: d.ManagerID,
		CreatedAt: d.CreatedAt,
		CreatedBy: d.CreatedBy,
		UpdatedAt: d.UpdatedAt,
		UpdatedBy: d.UpdatedBy,
	}
}

func toDomainMariaEmployee(e mariadb.Employee) *Employee {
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
		HireDate:       e.HireDate,
		CreatedAt:      e.CreatedAt,
		CreatedBy:      e.CreatedBy,
		UpdatedAt:      e.UpdatedAt,
		UpdatedBy:      e.UpdatedBy,
	}
}

func toDomainMariaAttendance(a mariadb.Attendance) *Attendance {
	notes := ""
	if a.Notes.Valid {
		notes = a.Notes.String
	}
	return &Attendance{
		ID:         a.ID,
		EmployeeID: a.EmployeeID,
		WorkDate:   a.WorkDate,
		CheckIn:    a.CheckIn,
		CheckOut:   a.CheckOut,
		Status:     a.Status,
		Notes:      notes,
		CreatedAt:  a.CreatedAt,
		CreatedBy:  a.CreatedBy,
	}
}

// --- Procurement ---

type mariadbProcurementRepo struct {
	router *mariadbRouter
}

func (r *mariadbProcurementRepo) GetVendor(ctx context.Context, id string) (*Vendor, error) {
	row, err := r.router.readQueries().GetVendor(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaVendor(row), nil
}

func (r *mariadbProcurementRepo) GetVendorByCode(ctx context.Context, code string) (*Vendor, error) {
	row, err := r.router.readQueries().GetVendorByCode(ctx, code)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaVendor(row), nil
}

func (r *mariadbProcurementRepo) ListVendors(ctx context.Context, limit, offset int32) ([]*Vendor, int64, error) {
	total, err := r.router.readQueries().CountVendors(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListVendors(ctx, mariadb.ListVendorsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Vendor, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaVendor(row)
	}
	return res, total, nil
}

func (r *mariadbProcurementRepo) CreateVendor(ctx context.Context, v *Vendor) error {
	err := r.router.masterQueries.CreateVendor(ctx, mariadb.CreateVendorParams{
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
	return err
}

func (r *mariadbProcurementRepo) GetPurchaseOrder(ctx context.Context, id string) (*PurchaseOrder, error) {
	row, err := r.router.readQueries().GetPurchaseOrder(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	items, err := r.router.readQueries().ListPurchaseOrderItems(ctx, id)
	if err != nil {
		return nil, err
	}
	po := toDomainMariaPurchaseOrder(row)
	po.Items = make([]*PurchaseOrderItem, len(items))
	for i, it := range items {
		po.Items[i] = toDomainMariaPurchaseOrderItem(it)
	}
	return po, nil
}

func (r *mariadbProcurementRepo) GetPurchaseOrderByNumber(ctx context.Context, poNumber string) (*PurchaseOrder, error) {
	row, err := r.router.readQueries().GetPurchaseOrderByNumber(ctx, poNumber)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return r.GetPurchaseOrder(ctx, row.ID)
}

func (r *mariadbProcurementRepo) ListPurchaseOrders(ctx context.Context, vendorID, status string, limit, offset int32) ([]*PurchaseOrder, int64, error) {
	total, err := r.router.readQueries().CountPurchaseOrders(ctx, mariadb.CountPurchaseOrdersParams{
		Column1:  vendorID,
		VendorID: vendorID,
		Column3:  status,
		Status:   status,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListPurchaseOrders(ctx, mariadb.ListPurchaseOrdersParams{
		Column1:  vendorID,
		VendorID: vendorID,
		Column3:  status,
		Status:   status,
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*PurchaseOrder, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaPurchaseOrder(row)
	}
	return res, total, nil
}

func (r *mariadbProcurementRepo) CreatePurchaseOrder(ctx context.Context, po *PurchaseOrder, items []*PurchaseOrderItem) error {
	tx, err := r.router.masterDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	qtx := r.router.masterQueries.WithTx(tx)
	err = qtx.CreatePurchaseOrder(ctx, mariadb.CreatePurchaseOrderParams{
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

	for _, it := range items {
		err := qtx.CreatePurchaseOrderItem(ctx, mariadb.CreatePurchaseOrderItemParams{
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
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	po.Items = items
	return nil
}

func (r *mariadbProcurementRepo) UpdatePurchaseOrderStatus(ctx context.Context, id, status, updatedBy string) error {
	return r.router.masterQueries.UpdatePurchaseOrderStatus(ctx, mariadb.UpdatePurchaseOrderStatusParams{
		ID:        id,
		Status:    status,
		UpdatedBy: updatedBy,
	})
}

func (r *mariadbProcurementRepo) CreateGoodsReceipt(ctx context.Context, gr *GoodsReceipt) error {
	return r.router.masterQueries.CreateGoodsReceipt(ctx, mariadb.CreateGoodsReceiptParams{
		ID:             gr.ID,
		PoID:           gr.POID,
		WarehouseID:    gr.WarehouseID,
		Quantity:       gr.Quantity,
		Status:         gr.Status,
		JournalEntryID: gr.JournalEntryID,
		ReceivedBy:     gr.ReceivedBy,
	})
}

func (r *mariadbProcurementRepo) GetGoodsReceipt(ctx context.Context, id string) (*GoodsReceipt, error) {
	row, err := r.router.readQueries().GetGoodsReceipt(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaGoodsReceipt(row), nil
}

func (r *mariadbProcurementRepo) ListGoodsReceipts(ctx context.Context, poID string, limit, offset int32) ([]*GoodsReceipt, int64, error) {
	total, err := r.router.readQueries().CountGoodsReceipts(ctx, mariadb.CountGoodsReceiptsParams{
		Column1: poID,
		PoID:    poID,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListGoodsReceipts(ctx, mariadb.ListGoodsReceiptsParams{
		Column1: poID,
		PoID:    poID,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*GoodsReceipt, len(rows))
	for i, row := range rows {
		res[i] = toDomainMariaGoodsReceipt(row)
	}
	return res, total, nil
}

func toDomainMariaVendor(v mariadb.Vendor) *Vendor {
	return &Vendor{
		ID:           v.ID,
		Code:         v.Code,
		Name:         v.Name,
		ContactEmail: v.ContactEmail,
		ContactPhone: v.ContactPhone,
		PaymentTerms: v.PaymentTerms,
		Status:       v.Status,
		CreatedAt:    v.CreatedAt,
		CreatedBy:    v.CreatedBy,
		UpdatedAt:    v.UpdatedAt,
		UpdatedBy:    v.UpdatedBy,
	}
}

func toDomainMariaPurchaseOrder(po mariadb.PurchaseOrder) *PurchaseOrder {
	return &PurchaseOrder{
		ID:          po.ID,
		PONumber:    po.PoNumber,
		VendorID:    po.VendorID,
		TotalAmount: po.TotalAmount,
		Status:      po.Status,
		CreatedAt:   po.CreatedAt,
		CreatedBy:   po.CreatedBy,
		UpdatedAt:   po.UpdatedAt,
		UpdatedBy:   po.UpdatedBy,
	}
}

func toDomainMariaPurchaseOrderItem(it mariadb.PurchaseOrderItem) *PurchaseOrderItem {
	return &PurchaseOrderItem{
		ID:        it.ID,
		POID:      it.PoID,
		ItemID:    it.ItemID,
		Quantity:  it.Quantity,
		UnitPrice: it.UnitPrice,
		Subtotal:  it.Subtotal,
		CreatedAt: it.CreatedAt,
		CreatedBy: it.CreatedBy,
	}
}

func toDomainMariaGoodsReceipt(gr mariadb.GoodsReceipt) *GoodsReceipt {
	return &GoodsReceipt{
		ID:             gr.ID,
		POID:           gr.PoID,
		WarehouseID:    gr.WarehouseID,
		Quantity:       gr.Quantity,
		Status:         gr.Status,
		JournalEntryID: gr.JournalEntryID,
		ReceivedAt:     gr.ReceivedAt,
		ReceivedBy:     gr.ReceivedBy,
	}
}

func (r *mariadbProcurementRepo) ReceivePOItem(ctx context.Context, poID, itemID string, qty int32, updatedBy string) (*PurchaseOrderItem, string, error) {
	if qty <= 0 {
		return nil, "", ErrInvalidFulfillmentQty
	}
	if updatedBy == "" {
		updatedBy = "system"
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE purchase_order_items SET received_quantity = received_quantity + ?
		 WHERE po_id = ? AND item_id = ? AND received_quantity + ? <= quantity`,
		qty, poID, itemID, qty,
	)
	if err != nil {
		return nil, "", err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		var cnt int
		_ = r.router.masterDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM purchase_order_items WHERE po_id = ? AND item_id = ?`, poID, itemID).Scan(&cnt)
		if cnt == 0 {
			return nil, "", ErrNotFound
		}
		return nil, "", ErrOverFulfillment
	}
	item := &PurchaseOrderItem{}
	err = r.router.masterDB.QueryRowContext(ctx,
		`SELECT id, po_id, item_id, quantity, received_quantity, unit_price, subtotal, created_at, created_by
		 FROM purchase_order_items WHERE po_id = ? AND item_id = ?`, poID, itemID,
	).Scan(&item.ID, &item.POID, &item.ItemID, &item.Quantity, &item.ReceivedQuantity, &item.UnitPrice, &item.Subtotal, &item.CreatedAt, &item.CreatedBy)
	if err != nil {
		return nil, "", err
	}
	var remaining int
	if err := r.router.masterDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM purchase_order_items WHERE po_id = ? AND received_quantity < quantity`, poID).Scan(&remaining); err != nil {
		return nil, "", err
	}
	newStatus := "PARTIALLY_RECEIVED"
	if remaining == 0 {
		newStatus = "RECEIVED"
	}
	if _, err := r.router.masterDB.ExecContext(ctx, `UPDATE purchase_orders SET status = ?, updated_at = CURRENT_TIMESTAMP, updated_by = ? WHERE id = ?`, newStatus, updatedBy, poID); err != nil {
		return nil, "", err
	}
	return item, newStatus, nil
}

func (r *mariadbProcurementRepo) CreateVendorReturn(ctx context.Context, vr *VendorReturn) error {
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO vendor_returns (id, po_id, gr_id, vendor_id, item_id, warehouse_id, quantity, return_amount, reason, status, journal_entry_id, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		vr.ID, vr.POID, vr.GRID, vr.VendorID, vr.ItemID, vr.WarehouseID, vr.Quantity, vr.ReturnAmount, vr.Reason, vr.Status, vr.JournalEntryID, now, vr.CreatedBy, now, vr.UpdatedBy,
	)
	if err != nil {
		return err
	}
	vr.CreatedAt = now
	vr.UpdatedAt = now
	return nil
}

func (r *mariadbProcurementRepo) ListVendorReturns(ctx context.Context, poID string) ([]*VendorReturn, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT id, po_id, gr_id, vendor_id, item_id, warehouse_id, quantity, return_amount, reason, status, journal_entry_id, created_at, created_by, updated_at, updated_by
		 FROM vendor_returns WHERE po_id = ? ORDER BY created_at ASC`, poID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*VendorReturn
	for rows.Next() {
		vr := &VendorReturn{}
		if err := rows.Scan(&vr.ID, &vr.POID, &vr.GRID, &vr.VendorID, &vr.ItemID, &vr.WarehouseID,
			&vr.Quantity, &vr.ReturnAmount, &vr.Reason, &vr.Status, &vr.JournalEntryID,
			&vr.CreatedAt, &vr.CreatedBy, &vr.UpdatedAt, &vr.UpdatedBy); err != nil {
			return nil, err
		}
		res = append(res, vr)
	}
	return res, rows.Err()
}

// --- Payroll ---

type mariadbPayrollRepo struct {
	router *mariadbRouter
}

func (r *mariadbPayrollRepo) CreateSalaryStructure(ctx context.Context, s *SalaryStructure) error {
	now := time.Now()
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	s.UpdatedAt = now
	return r.router.masterQueries.CreateSalaryStructure(ctx, mariadb.CreateSalaryStructureParams{
		ID:                 s.ID,
		EmployeeID:         s.EmployeeID,
		BaseSalary:         s.BaseSalary,
		MealAllowance:      s.MealAllowance,
		TransportAllowance: s.TransportAllowance,
		Status:             s.Status,
		CreatedBy:          s.CreatedBy,
		UpdatedBy:          s.UpdatedBy,
	})
}

func (r *mariadbPayrollRepo) GetSalaryStructureByEmployee(ctx context.Context, employeeID string) (*SalaryStructure, error) {
	row, err := r.router.readQueries().GetSalaryStructureByEmployee(ctx, employeeID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaDBSalaryStructure(row), nil
}

func (r *mariadbPayrollRepo) ListSalaryStructures(ctx context.Context, limit, offset int32) ([]*SalaryStructure, int64, error) {
	total, err := r.router.readQueries().CountSalaryStructures(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListSalaryStructures(ctx, mariadb.ListSalaryStructuresParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	list := make([]*SalaryStructure, len(rows))
	for i, row := range rows {
		list[i] = toDomainMariaDBSalaryStructure(row)
	}
	return list, total, nil
}

func (r *mariadbPayrollRepo) ListActiveSalaryStructures(ctx context.Context) ([]*SalaryStructure, error) {
	rows, err := r.router.readQueries().ListActiveSalaryStructures(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]*SalaryStructure, len(rows))
	for i, row := range rows {
		list[i] = toDomainMariaDBSalaryStructure(row)
	}
	return list, nil
}

func (r *mariadbPayrollRepo) CreatePayrollRun(ctx context.Context, run *PayrollRun) error {
	now := time.Now()
	if run.CreatedAt.IsZero() {
		run.CreatedAt = now
	}
	run.UpdatedAt = now
	return r.router.masterQueries.CreatePayrollRun(ctx, mariadb.CreatePayrollRunParams{
		ID:             run.ID,
		RunNumber:      run.RunNumber,
		PeriodMonth:    run.PeriodMonth,
		TotalGross:     run.TotalGross,
		TotalDeduction: run.TotalDeduction,
		TotalNet:       run.TotalNet,
		Status:         run.Status,
		JournalEntryID: run.JournalEntryID,
		CreatedBy:      run.CreatedBy,
		UpdatedBy:      run.UpdatedBy,
	})
}

func (r *mariadbPayrollRepo) GetPayrollRun(ctx context.Context, id string) (*PayrollRun, error) {
	row, err := r.router.readQueries().GetPayrollRun(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaDBPayrollRun(row), nil
}

func (r *mariadbPayrollRepo) ListPayrollRuns(ctx context.Context, limit, offset int32) ([]*PayrollRun, int64, error) {
	total, err := r.router.readQueries().CountPayrollRuns(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListPayrollRuns(ctx, mariadb.ListPayrollRunsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	list := make([]*PayrollRun, len(rows))
	for i, row := range rows {
		list[i] = toDomainMariaDBPayrollRun(row)
	}
	return list, total, nil
}

func (r *mariadbPayrollRepo) UpdatePayrollRunStatus(ctx context.Context, id, status, journalEntryID, updatedBy string) error {
	return r.router.masterQueries.UpdatePayrollRunStatus(ctx, mariadb.UpdatePayrollRunStatusParams{
		Status:         status,
		JournalEntryID: journalEntryID,
		UpdatedBy:      updatedBy,
		ID:             id,
	})
}

func (r *mariadbPayrollRepo) CreatePayslip(ctx context.Context, p *Payslip) error {
	now := time.Now()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	return r.router.masterQueries.CreatePayslip(ctx, mariadb.CreatePayslipParams{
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
		CreatedBy:           p.CreatedBy,
	})
}

func (r *mariadbPayrollRepo) ListPayslipsByRun(ctx context.Context, runID string) ([]*Payslip, error) {
	rows, err := r.router.readQueries().ListPayslipsByRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	list := make([]*Payslip, len(rows))
	for i, row := range rows {
		list[i] = toDomainMariaDBPayslip(row)
	}
	return list, nil
}

func (r *mariadbPayrollRepo) ListPayslipsByEmployee(ctx context.Context, employeeID string, limit, offset int32) ([]*Payslip, int64, error) {
	total, err := r.router.readQueries().CountPayslipsByEmployee(ctx, employeeID)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListPayslipsByEmployee(ctx, mariadb.ListPayslipsByEmployeeParams{
		EmployeeID: employeeID,
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		return nil, 0, err
	}
	list := make([]*Payslip, len(rows))
	for i, row := range rows {
		list[i] = toDomainMariaDBPayslip(row)
	}
	return list, total, nil
}

func toDomainMariaDBSalaryStructure(s mariadb.SalaryStructure) *SalaryStructure {
	return &SalaryStructure{
		ID:                 s.ID,
		EmployeeID:         s.EmployeeID,
		BaseSalary:         s.BaseSalary,
		MealAllowance:      s.MealAllowance,
		TransportAllowance: s.TransportAllowance,
		Status:             s.Status,
		CreatedAt:          s.CreatedAt,
		CreatedBy:          s.CreatedBy,
		UpdatedAt:          s.UpdatedAt,
		UpdatedBy:          s.UpdatedBy,
	}
}

func toDomainMariaDBPayrollRun(r mariadb.PayrollRun) *PayrollRun {
	return &PayrollRun{
		ID:             r.ID,
		RunNumber:      r.RunNumber,
		PeriodMonth:    r.PeriodMonth,
		TotalGross:     r.TotalGross,
		TotalDeduction: r.TotalDeduction,
		TotalNet:       r.TotalNet,
		Status:         r.Status,
		JournalEntryID: r.JournalEntryID,
		CreatedAt:      r.CreatedAt,
		CreatedBy:      r.CreatedBy,
		UpdatedAt:      r.UpdatedAt,
		UpdatedBy:      r.UpdatedBy,
	}
}

func toDomainMariaDBPayslip(p mariadb.Payslip) *Payslip {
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
		CreatedAt:           p.CreatedAt,
		CreatedBy:           p.CreatedBy,
	}
}







// mariaTx implements Tx for MariaDB transactions.
type mariaTx struct {
	tx       *sql.Tx
	registry *mariadbRegistry
	router   *mariadbRouter
}

func (t *mariaTx) Orders() OrderRepository {
	return &mariadbOrderRepo{router: t.router}
}

func (t *mariaTx) Inventories() InventoryRepository {
	return &mariadbInventoryRepo{router: t.router}
}

func (t *mariaTx) InventoryTransactions() InventoryTransactionRepository {
	return &mariadbInventoryTxRepo{router: t.router}
}

func (t *mariaTx) Billing() BillingRepository {
	return &mariadbBillingRepo{router: t.router}
}

func (t *mariaTx) Finance() FinanceRepository {
	return &mariadbFinanceRepo{router: t.router}
}

func (t *mariaTx) Procurement() ProcurementRepository {
	return &mariadbProcurementRepo{router: t.router}
}

func (t *mariaTx) Payroll() PayrollRepository {
	return &mariadbPayrollRepo{router: t.router}
}

func (t *mariaTx) Customers() CustomerRepository {
	return &mariadbCustomerRepo{router: t.router}
}

// mariaUOW implements UnitOfWork for MariaDB.
type mariaUOW struct {
	db *sql.DB
}

func (u *mariaUOW) Execute(ctx context.Context, fn func(tx Tx) error) error {
	tx, err := u.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin mariadb transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	q := mariadb.New(tx)
	txRouter := &mariadbRouter{
		masterDB:      u.db,
		masterQueries: q,
	}

	txWrapper := &mariaTx{
		tx:     tx,
		router: txRouter,
	}

	if err := fn(txWrapper); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit mariadb transaction: %w", err)
	}
	return nil
}

// UnitOfWork returns the UnitOfWork implementation for mariadbRegistry.
func (r *mariadbRegistry) UnitOfWork() UnitOfWork {
	return &mariaUOW{db: r.router.masterDB}
}
