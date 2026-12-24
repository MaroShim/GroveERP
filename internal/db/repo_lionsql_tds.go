package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/bytedance/sonic"
	mssql "github.com/microsoft/go-mssqldb"
)

// tdsExecer abstracts *sql.DB and *sql.Tx so repository methods work identically
// both standalone and inside a tdsUOW transaction.
type tdsExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// mapTDSError translates LionSQL / T-SQL mssql.Error codes into canonical Grove domain errors.
func mapTDSError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	var sqlErr mssql.Error
	if errors.As(err, &sqlErr) {
		switch sqlErr.Number {
		case 2627, 2601: // Unique / Primary key violation
			return fmt.Errorf("%w: %v", ErrDuplicateKey, sqlErr.Message)
		case 50001:
			return ErrInsufficientStock
		case 50002:
			return ErrCreditLimitExceeded
		case 50003:
			return ErrUnbalancedJournal
		}
	}
	return err
}

// isTDSRetryableConflict returns true if err represents a transient LionSQL/TDS
// optimistic concurrency or deadlock error (e.g. error 1205) that can be safely retried.
func isTDSRetryableConflict(err error) bool {
	if err == nil {
		return false
	}
	var sqlErr mssql.Error
	if errors.As(err, &sqlErr) {
		return sqlErr.Number == 1205
	}
	return false
}

// retryOnTDSConflict retries fn on transient 1205 serialization conflicts with
// context-cancellable exponential backoff (1ms -> 2ms -> 4ms -> 8ms).
func retryOnTDSConflict(ctx context.Context, maxAttempts int, fn func() error) error {
	return retryOnConflict(ctx, maxAttempts, isTDSRetryableConflict, fn)
}

// tdsRegistry implements RepositoryRegistry and UnitOfWorkProvider for LionSQL TDS (Port 1433).
type tdsRegistry struct {
	db         *sql.DB
	pgFallback *postgresRegistry // optional PGWire fallback for low-frequency control-plane CRUD
}

// NewLionSQLTDSRegistry opens a high-throughput 256-connection pool to a LionSQL TDS endpoint.
func NewLionSQLTDSRegistry(ctx context.Context, cfg RepositoryConfig) (RepositoryRegistry, error) {
	dsn := cfg.TDSDSN
	if dsn == "" {
		dsn = cfg.MasterDSN
	}

	dbConn, err := sql.Open("sqlserver", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open lionsql tds connection: %w", err)
	}

	dbConn.SetMaxOpenConns(DefaultTDSMaxOpenConns)
	dbConn.SetMaxIdleConns(DefaultTDSMaxOpenConns)
	dbConn.SetConnMaxLifetime(DefaultTDSConnMaxLife)

	ctxTimeout, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if err := dbConn.PingContext(ctxTimeout); err != nil {
		_ = dbConn.Close()
		return nil, fmt.Errorf("lionsql tds ping failed: %w", err)
	}

	// Pre-warm idle TDS connections so initial concurrent bursts avoid TCP/TDS handshake stalls.
	const warmupConns = 32
	var wgWarmup sync.WaitGroup
	for i := 0; i < warmupConns; i++ {
		wgWarmup.Add(1)
		go func() {
			defer wgWarmup.Done()
			if conn, cErr := dbConn.Conn(ctxTimeout); cErr == nil {
				_ = conn.Close()
			}
		}()
	}
	wgWarmup.Wait()

	return &tdsRegistry{db: dbConn}, nil
}

func (r *tdsRegistry) Close() error {
	var err error
	if r.db != nil {
		err = r.db.Close()
	}
	if r.pgFallback != nil {
		_ = r.pgFallback.Close()
	}
	return err
}

func (r *tdsRegistry) UnitOfWork() UnitOfWork {
	return &tdsUOW{reg: r}
}

func (r *tdsRegistry) Items() ItemRepository {
	if r.pgFallback != nil {
		return r.pgFallback.Items()
	}
	return &tdsItemRepo{exec: r.db}
}

func (r *tdsRegistry) Inventories() InventoryRepository {
	return &tdsInventoryRepo{exec: r.db}
}

func (r *tdsRegistry) InventoryTransactions() InventoryTransactionRepository {
	if r.pgFallback != nil {
		return r.pgFallback.InventoryTransactions()
	}
	return &tdsInventoryTxRepo{exec: r.db}
}

func (r *tdsRegistry) Warehouses() WarehouseRepository {
	if r.pgFallback != nil {
		return r.pgFallback.Warehouses()
	}
	return &tdsWarehouseRepo{exec: r.db}
}

func (r *tdsRegistry) Orders() OrderRepository {
	return &tdsOrderRepo{exec: r.db}
}

func (r *tdsRegistry) Billing() BillingRepository {
	if r.pgFallback != nil {
		return r.pgFallback.Billing()
	}
	return &tdsBillingRepo{exec: r.db}
}

func (r *tdsRegistry) Finance() FinanceRepository {
	if r.pgFallback != nil {
		return r.pgFallback.Finance()
	}
	return nil
}

func (r *tdsRegistry) Customers() CustomerRepository {
	return &tdsCustomerRepo{exec: r.db}
}

func (r *tdsRegistry) HRM() HRMRepository {
	if r.pgFallback != nil {
		return r.pgFallback.HRM()
	}
	return nil
}

func (r *tdsRegistry) Procurement() ProcurementRepository {
	if r.pgFallback != nil {
		return r.pgFallback.Procurement()
	}
	return nil
}

func (r *tdsRegistry) Payroll() PayrollRepository {
	if r.pgFallback != nil {
		return r.pgFallback.Payroll()
	}
	return nil
}

func (r *tdsRegistry) Outbox() OutboxRepository {
	if r.pgFallback != nil {
		return r.pgFallback.Outbox()
	}
	return &tdsOutboxRepo{exec: r.db}
}

// tdsUOW implements UnitOfWork over a LionSQL TDS *sql.Tx.
type tdsUOW struct {
	reg *tdsRegistry
}

func (u *tdsUOW) Execute(ctx context.Context, fn func(tx Tx) error) error {
	return retryOnTDSConflict(ctx, 8, func() error {
		sqlTx, err := u.reg.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("failed to begin lionsql tds tx: %w", err)
		}

		txWrapper := &tdsTx{tx: sqlTx}
		defer func() {
			if p := recover(); p != nil {
				_ = sqlTx.Rollback()
				panic(p)
			}
		}()

		if err := fn(txWrapper); err != nil {
			_ = sqlTx.Rollback()
			return err
		}

		if err := sqlTx.Commit(); err != nil {
			return fmt.Errorf("failed to commit lionsql tds tx: %w", err)
		}
		return nil
	})
}

// AtomicOrderTDSRequest is a backwards-compatible alias for AtomicOrderRequest.
type AtomicOrderTDSRequest = AtomicOrderRequest

// CreateOrderAtomic implements AtomicOrderExecutor via LionSQL sp_CreateOrderAtomic.
func (r *tdsRegistry) CreateOrderAtomic(ctx context.Context, req AtomicOrderRequest) (*Inventory, error) {
	return r.CreateOrderAtomicTDS(ctx, req)
}

// CreateOrderAtomicTDS executes the full E2E order lifecycle in a single TDS RPC roundtrip
// with automatic backoff retry on 1205 concurrent update conflicts.
func (r *tdsRegistry) CreateOrderAtomicTDS(ctx context.Context, req AtomicOrderTDSRequest) (*Inventory, error) {
	whID, payloadStr, err := prepareAtomicOrderRequest(req)
	if err != nil {
		return nil, err
	}

	var inv Inventory
	err = retryOnTDSConflict(ctx, 8, func() error {
		qErr := r.db.QueryRowContext(ctx, "sp_CreateOrderAtomic",
			sql.Named("item_id", req.ItemID),
			sql.Named("qty", req.Quantity),
			sql.Named("warehouse_id", whID),
			sql.Named("inv_tx_id", req.InvTxID),
			sql.Named("order_id", req.OrderID),
			sql.Named("order_item_id", req.OrderItemID),
			sql.Named("customer_id", req.CustomerID),
			sql.Named("unit_price", req.UnitPrice),
			sql.Named("total_amount", req.TotalAmount),
			sql.Named("idempotency_key", req.IdempotencyKey),
			sql.Named("evt_id", req.OutboxEventID),
			sql.Named("payload", payloadStr),
			sql.Named("invoice_id", req.InvoiceID),
			sql.Named("journal_id", req.JournalID),
			sql.Named("debit_line_id", req.DebitLineID),
			sql.Named("credit_line_id", req.CreditLineID),
			sql.Named("operator", req.Operator),
		).Scan(
			&inv.ItemID, &inv.WarehouseID, &inv.Quantity,
			&inv.ReservedQuantity, &inv.SafetyStockThreshold,
		)
		return mapTDSError(qErr)
	})
	if err != nil {
		return nil, err
	}
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	return &inv, nil
}

type tdsTx struct {
	tx *sql.Tx
}

func (t *tdsTx) Orders() OrderRepository         { return &tdsOrderRepo{exec: t.tx} }
func (t *tdsTx) Inventories() InventoryRepository { return &tdsInventoryRepo{exec: t.tx} }
func (t *tdsTx) InventoryTransactions() InventoryTransactionRepository {
	return &tdsInventoryTxRepo{exec: t.tx}
}
func (t *tdsTx) Billing() BillingRepository         { return &tdsBillingRepo{exec: t.tx} }
func (t *tdsTx) Finance() FinanceRepository         { return nil }
func (t *tdsTx) Procurement() ProcurementRepository { return nil }
func (t *tdsTx) Payroll() PayrollRepository         { return nil }
func (t *tdsTx) Customers() CustomerRepository      { return &tdsCustomerRepo{exec: t.tx} }

// --- Hot-Path Inventory Repository (T-SQL SP + OUTPUT inserted.*) ---

type tdsInventoryRepo struct {
	exec tdsExecer
}

// Compile-time check that tdsInventoryRepo implements InventoryReturningRepository.
var _ InventoryReturningRepository = (*tdsInventoryRepo)(nil)

func (r *tdsInventoryRepo) Get(ctx context.Context, itemID string) (*Inventory, error) {
	const q = `SELECT item_id, warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_at, created_by, updated_at, updated_by
               FROM inventories WHERE item_id = @p1`
	var inv Inventory
	err := r.exec.QueryRowContext(ctx, q, itemID).Scan(
		&inv.ItemID, &inv.WarehouseID, &inv.Quantity, &inv.ReservedQuantity,
		&inv.SafetyStockThreshold, &inv.CreatedAt, &inv.CreatedBy, &inv.UpdatedAt, &inv.UpdatedBy,
	)
	if err != nil {
		return nil, mapTDSError(err)
	}
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	return &inv, nil
}

func (r *tdsInventoryRepo) List(ctx context.Context, limit int32) ([]*Inventory, error) {
	const q = `SELECT TOP (@p1) item_id, warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_at, created_by, updated_at, updated_by
               FROM inventories ORDER BY updated_at DESC`
	rows, err := r.exec.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, mapTDSError(err)
	}
	defer rows.Close()

	var list []*Inventory
	for rows.Next() {
		var inv Inventory
		if err := rows.Scan(
			&inv.ItemID, &inv.WarehouseID, &inv.Quantity, &inv.ReservedQuantity,
			&inv.SafetyStockThreshold, &inv.CreatedAt, &inv.CreatedBy, &inv.UpdatedAt, &inv.UpdatedBy,
		); err != nil {
			return nil, err
		}
		inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
		list = append(list, &inv)
	}
	return list, rows.Err()
}

func (r *tdsInventoryRepo) Create(ctx context.Context, inv *Inventory) error {
	const q = `INSERT INTO inventories (item_id, warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_by, updated_by)
               VALUES (@p1, @p2, @p3, @p4, @p5, @p6, @p7)`
	_, err := r.exec.ExecContext(ctx, q,
		inv.ItemID, inv.WarehouseID, inv.Quantity, inv.ReservedQuantity,
		inv.SafetyStockThreshold, inv.CreatedBy, inv.UpdatedBy,
	)
	return mapTDSError(err)
}

func (r *tdsInventoryRepo) Reserve(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	_, err := r.ReserveReturning(ctx, itemID, qty, updatedBy)
	return err
}

func (r *tdsInventoryRepo) ReserveReturning(ctx context.Context, itemID string, qty int32, updatedBy string) (*Inventory, error) {
	return r.ReserveWithTxReturning(ctx, itemID, "wh_default", qty, fmt.Sprintf("tx_%d", time.Now().UnixNano()), updatedBy)
}

func (r *tdsInventoryRepo) ReserveWithTxReturning(ctx context.Context, itemID, warehouseID string, qty int32, txID, updatedBy string) (*Inventory, error) {
	if warehouseID == "" {
		warehouseID = "wh_default"
	}
	const cteSQL = `
		WITH upd_inv AS (
			UPDATE inventories
			SET reserved_quantity = reserved_quantity + @p2,
			    updated_by = @p3,
			    updated_at = CURRENT_TIMESTAMP
			WHERE item_id = @p1
			  AND (quantity - reserved_quantity) >= @p2
			RETURNING item_id, warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_at, created_by, updated_at, updated_by
		), ins_tx AS (
			INSERT INTO inventory_transactions (
				id, item_id, warehouse_id, transaction_type, quantity, balance_after, reference_id, created_by, updated_by
			)
			SELECT @p4, item_id, @p5, 'RESERVE', @p2, (quantity - reserved_quantity), @p3, @p3, @p3
			FROM upd_inv
		)
		SELECT item_id, COALESCE(warehouse_id, 'wh_default') AS warehouse_id, quantity, reserved_quantity, safety_stock_threshold, created_at, created_by, updated_at, updated_by
		FROM upd_inv`

	var inv Inventory
	attempts := 5
	if _, isTx := r.exec.(*sql.Tx); isTx {
		attempts = 1 // Let outer tdsUOW retry the entire transaction
	}
	err := retryOnTDSConflict(ctx, attempts, func() error {
		qErr := r.exec.QueryRowContext(ctx, cteSQL, itemID, qty, updatedBy, txID, warehouseID).Scan(
			&inv.ItemID, &inv.WarehouseID, &inv.Quantity, &inv.ReservedQuantity,
			&inv.SafetyStockThreshold, &inv.CreatedAt, &inv.CreatedBy, &inv.UpdatedAt, &inv.UpdatedBy,
		)
		if qErr != nil {
			if errors.Is(qErr, sql.ErrNoRows) {
				return ErrInsufficientStock
			}
			return mapTDSError(qErr)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	return &inv, nil
}

func (r *tdsInventoryRepo) Deduct(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	_, err := r.DeductReturning(ctx, itemID, qty, updatedBy)
	return err
}

func (r *tdsInventoryRepo) DeductReturning(ctx context.Context, itemID string, qty int32, updatedBy string) (*Inventory, error) {
	var inv Inventory
	err := r.exec.QueryRowContext(ctx, "sp_DeductInventory",
		sql.Named("item_id", itemID),
		sql.Named("qty", qty),
		sql.Named("updated_by", updatedBy),
	).Scan(
		&inv.ItemID, &inv.WarehouseID, &inv.Quantity, &inv.ReservedQuantity,
		&inv.SafetyStockThreshold, &inv.CreatedAt, &inv.CreatedBy, &inv.UpdatedAt, &inv.UpdatedBy,
	)
	if err != nil {
		return nil, mapTDSError(err)
	}
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	return &inv, nil
}

func (r *tdsInventoryRepo) Release(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	const q = `UPDATE inventories SET reserved_quantity = reserved_quantity - @p1, updated_by = @p2, updated_at = CURRENT_TIMESTAMP
               WHERE item_id = @p3 AND reserved_quantity >= @p1`
	res, err := r.exec.ExecContext(ctx, q, qty, updatedBy, itemID)
	if err != nil {
		return mapTDSError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrInsufficientStock
	}
	return nil
}

func (r *tdsInventoryRepo) Restore(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	const q = `UPDATE inventories SET quantity = quantity + @p1, updated_by = @p2, updated_at = CURRENT_TIMESTAMP WHERE item_id = @p3`
	_, err := r.exec.ExecContext(ctx, q, qty, updatedBy, itemID)
	return mapTDSError(err)
}

func (r *tdsInventoryRepo) Restock(ctx context.Context, itemID, warehouseID string, qty int32, updatedBy string) (*Inventory, error) {
	const q = `UPDATE inventories SET quantity = quantity + @p1, updated_by = @p2, updated_at = CURRENT_TIMESTAMP
               OUTPUT inserted.item_id, inserted.warehouse_id, inserted.quantity, inserted.reserved_quantity,
                      inserted.safety_stock_threshold, inserted.created_at, inserted.created_by, inserted.updated_at, inserted.updated_by
               WHERE item_id = @p3`
	var inv Inventory
	err := r.exec.QueryRowContext(ctx, q, qty, updatedBy, itemID).Scan(
		&inv.ItemID, &inv.WarehouseID, &inv.Quantity, &inv.ReservedQuantity,
		&inv.SafetyStockThreshold, &inv.CreatedAt, &inv.CreatedBy, &inv.UpdatedAt, &inv.UpdatedBy,
	)
	if err != nil {
		return nil, mapTDSError(err)
	}
	inv.AvailableQuantity = inv.Quantity - inv.ReservedQuantity
	return &inv, nil
}

// --- Hot-Path Customer Repository (T-SQL SP Credit Adjustment) ---

type tdsCustomerRepo struct {
	exec tdsExecer
}

func (r *tdsCustomerRepo) Get(ctx context.Context, id string) (*Customer, error) {
	const q = `SELECT id, name, tax_id, tier, status, credit_limit, outstanding_balance, payment_terms, contact_email, contact_phone, created_at, created_by, updated_at, updated_by
               FROM customers WHERE id = @p1`
	var c Customer
	err := r.exec.QueryRowContext(ctx, q, id).Scan(
		&c.ID, &c.Name, &c.TaxID, &c.Tier, &c.Status, &c.CreditLimit, &c.OutstandingBalance,
		&c.PaymentTerms, &c.ContactEmail, &c.ContactPhone, &c.CreatedAt, &c.CreatedBy, &c.UpdatedAt, &c.UpdatedBy,
	)
	if err != nil {
		return nil, mapTDSError(err)
	}
	return &c, nil
}

func (r *tdsCustomerRepo) GetByTaxID(ctx context.Context, taxID string) (*Customer, error) {
	const q = `SELECT id, name, tax_id, tier, status, credit_limit, outstanding_balance, payment_terms, contact_email, contact_phone, created_at, created_by, updated_at, updated_by
               FROM customers WHERE tax_id = @p1`
	var c Customer
	err := r.exec.QueryRowContext(ctx, q, taxID).Scan(
		&c.ID, &c.Name, &c.TaxID, &c.Tier, &c.Status, &c.CreditLimit, &c.OutstandingBalance,
		&c.PaymentTerms, &c.ContactEmail, &c.ContactPhone, &c.CreatedAt, &c.CreatedBy, &c.UpdatedAt, &c.UpdatedBy,
	)
	if err != nil {
		return nil, mapTDSError(err)
	}
	return &c, nil
}

func (r *tdsCustomerRepo) List(ctx context.Context, limit, offset int32) ([]*Customer, error) {
	const q = `SELECT id, name, tax_id, tier, status, credit_limit, outstanding_balance, payment_terms, contact_email, contact_phone, created_at, created_by, updated_at, updated_by
               FROM customers ORDER BY created_at DESC OFFSET @p1 ROWS FETCH NEXT @p2 ROWS ONLY`
	rows, err := r.exec.QueryContext(ctx, q, offset, limit)
	if err != nil {
		return nil, mapTDSError(err)
	}
	defer rows.Close()

	var list []*Customer
	for rows.Next() {
		var c Customer
		if err := rows.Scan(
			&c.ID, &c.Name, &c.TaxID, &c.Tier, &c.Status, &c.CreditLimit, &c.OutstandingBalance,
			&c.PaymentTerms, &c.ContactEmail, &c.ContactPhone, &c.CreatedAt, &c.CreatedBy, &c.UpdatedAt, &c.UpdatedBy,
		); err != nil {
			return nil, err
		}
		list = append(list, &c)
	}
	return list, rows.Err()
}

func (r *tdsCustomerRepo) Create(ctx context.Context, c *Customer) error {
	const q = `INSERT INTO customers (id, name, tax_id, tier, status, credit_limit, outstanding_balance, payment_terms, contact_email, contact_phone, created_by, updated_by)
               VALUES (@p1, @p2, @p3, @p4, @p5, @p6, @p7, @p8, @p9, @p10, @p11, @p12)`
	_, err := r.exec.ExecContext(ctx, q,
		c.ID, c.Name, c.TaxID, c.Tier, c.Status, c.CreditLimit, c.OutstandingBalance,
		c.PaymentTerms, c.ContactEmail, c.ContactPhone, c.CreatedBy, c.UpdatedBy,
	)
	return mapTDSError(err)
}

func (r *tdsCustomerRepo) Update(ctx context.Context, c *Customer) error {
	const q = `UPDATE customers SET name=@p1, tier=@p2, status=@p3, credit_limit=@p4, payment_terms=@p5, contact_email=@p6, contact_phone=@p7, updated_by=@p8, updated_at=CURRENT_TIMESTAMP
               WHERE id=@p9`
	_, err := r.exec.ExecContext(ctx, q,
		c.Name, c.Tier, c.Status, c.CreditLimit, c.PaymentTerms, c.ContactEmail, c.ContactPhone, c.UpdatedBy, c.ID,
	)
	return mapTDSError(err)
}

func (r *tdsCustomerRepo) AdjustBalance(ctx context.Context, id string, deltaAmount int64, updatedBy string) (*Customer, error) {
	var c Customer
	err := r.exec.QueryRowContext(ctx, "sp_AdjustCustomerBalance",
		sql.Named("customer_id", id),
		sql.Named("delta", deltaAmount),
		sql.Named("updated_by", updatedBy),
	).Scan(
		&c.ID, &c.CreditLimit, &c.OutstandingBalance,
	)
	if err != nil {
		return nil, mapTDSError(err)
	}
	return &c, nil
}

// --- Hot-Path Order Repository (T-SQL SP Atomic Order + Outbox) ---

type tdsOrderRepo struct {
	exec tdsExecer
}

func (r *tdsOrderRepo) Create(ctx context.Context, order *Order, items []*OrderItem) error {
	const q = `INSERT INTO orders (id, customer_id, total_amount, status, idempotency_key, created_by, updated_by)
               VALUES (@p1, @p2, @p3, @p4, @p5, @p6, @p7)`
	if _, err := r.exec.ExecContext(ctx, q,
		order.ID, order.CustomerID, order.TotalAmount, order.Status, order.IdempotencyKey, order.CreatedBy, order.UpdatedBy,
	); err != nil {
		return mapTDSError(err)
	}
	return r.insertOrderItems(ctx, items)
}

func (r *tdsOrderRepo) CreateWithOutbox(ctx context.Context, order *Order, items []*OrderItem, outbox *OutboxEvent) error {
	payloadStr := string(outbox.Payload)
	if payloadStr == "" {
		b, _ := sonic.Marshal(map[string]any{"order_id": order.ID})
		payloadStr = string(b)
	}

	if len(items) == 1 && items[0] != nil {
		it := items[0]
		if _, err := r.exec.ExecContext(ctx, "sp_CreateOrderWithOutbox",
			sql.Named("order_id", order.ID),
			sql.Named("customer_id", order.CustomerID),
			sql.Named("total_amount", order.TotalAmount),
			sql.Named("status", order.Status),
			sql.Named("idempotency_key", order.IdempotencyKey),
			sql.Named("created_by", order.CreatedBy),
			sql.Named("evt_id", outbox.ID),
			sql.Named("aggregate_type", outbox.AggregateType),
			sql.Named("event_type", outbox.EventType),
			sql.Named("payload", payloadStr),
			sql.Named("order_item_id", it.ID),
			sql.Named("item_id", it.ItemID),
			sql.Named("qty", it.Quantity),
			sql.Named("unit_price", it.UnitPrice),
		); err != nil {
			return mapTDSError(err)
		}
		return nil
	}

	if _, err := r.exec.ExecContext(ctx, "sp_CreateOrderWithOutbox",
		sql.Named("order_id", order.ID),
		sql.Named("customer_id", order.CustomerID),
		sql.Named("total_amount", order.TotalAmount),
		sql.Named("status", order.Status),
		sql.Named("idempotency_key", order.IdempotencyKey),
		sql.Named("created_by", order.CreatedBy),
		sql.Named("evt_id", outbox.ID),
		sql.Named("aggregate_type", outbox.AggregateType),
		sql.Named("event_type", outbox.EventType),
		sql.Named("payload", payloadStr),
		sql.Named("order_item_id", ""),
		sql.Named("item_id", ""),
		sql.Named("qty", int32(0)),
		sql.Named("unit_price", int64(0)),
	); err != nil {
		return mapTDSError(err)
	}
	return r.insertOrderItems(ctx, items)
}

func (r *tdsOrderRepo) insertOrderItems(ctx context.Context, items []*OrderItem) error {
	const qItem = `INSERT INTO order_items (id, order_id, item_id, quantity, unit_price, created_by, updated_by)
                   VALUES (@p1, @p2, @p3, @p4, @p5, @p6, @p7)`
	for _, it := range items {
		if _, err := r.exec.ExecContext(ctx, qItem,
			it.ID, it.OrderID, it.ItemID, it.Quantity, it.UnitPrice, it.CreatedBy, it.UpdatedBy,
		); err != nil {
			return mapTDSError(err)
		}
	}
	return nil
}

func (r *tdsOrderRepo) Get(ctx context.Context, id string) (*Order, error) {
	const q = `SELECT id, customer_id, total_amount, status, COALESCE(idempotency_key, ''), created_at, created_by, updated_at, updated_by FROM orders WHERE id = @p1`
	var o Order
	err := r.exec.QueryRowContext(ctx, q, id).Scan(
		&o.ID, &o.CustomerID, &o.TotalAmount, &o.Status, &o.IdempotencyKey, &o.CreatedAt, &o.CreatedBy, &o.UpdatedAt, &o.UpdatedBy,
	)
	if err != nil {
		return nil, mapTDSError(err)
	}
	return &o, nil
}

func (r *tdsOrderRepo) GetByIdempotencyKey(ctx context.Context, key string) (*Order, error) {
	const q = `SELECT id, customer_id, total_amount, status, COALESCE(idempotency_key, ''), created_at, created_by, updated_at, updated_by FROM orders WHERE idempotency_key = @p1`
	var o Order
	err := r.exec.QueryRowContext(ctx, q, key).Scan(
		&o.ID, &o.CustomerID, &o.TotalAmount, &o.Status, &o.IdempotencyKey, &o.CreatedAt, &o.CreatedBy, &o.UpdatedAt, &o.UpdatedBy,
	)
	if err != nil {
		return nil, mapTDSError(err)
	}
	return &o, nil
}

func (r *tdsOrderRepo) ListRecent(ctx context.Context, limit, offset int32) ([]*Order, error) {
	const q = `SELECT id, customer_id, total_amount, status, COALESCE(idempotency_key, ''), created_at, created_by, updated_at, updated_by
               FROM orders ORDER BY created_at DESC OFFSET @p1 ROWS FETCH NEXT @p2 ROWS ONLY`
	rows, err := r.exec.QueryContext(ctx, q, offset, limit)
	if err != nil {
		return nil, mapTDSError(err)
	}
	defer rows.Close()
	return scanTDSOrders(rows)
}

func (r *tdsOrderRepo) ListByCustomer(ctx context.Context, customerID string, limit, offset int32) ([]*Order, error) {
	const q = `SELECT id, customer_id, total_amount, status, COALESCE(idempotency_key, ''), created_at, created_by, updated_at, updated_by
               FROM orders WHERE customer_id = @p1 ORDER BY created_at DESC OFFSET @p2 ROWS FETCH NEXT @p3 ROWS ONLY`
	rows, err := r.exec.QueryContext(ctx, q, customerID, offset, limit)
	if err != nil {
		return nil, mapTDSError(err)
	}
	defer rows.Close()
	return scanTDSOrders(rows)
}

func scanTDSOrders(rows *sql.Rows) ([]*Order, error) {
	var list []*Order
	for rows.Next() {
		var o Order
		if err := rows.Scan(
			&o.ID, &o.CustomerID, &o.TotalAmount, &o.Status, &o.IdempotencyKey, &o.CreatedAt, &o.CreatedBy, &o.UpdatedAt, &o.UpdatedBy,
		); err != nil {
			return nil, err
		}
		list = append(list, &o)
	}
	return list, rows.Err()
}

func (r *tdsOrderRepo) ListItems(ctx context.Context, orderID string) ([]*OrderItem, error) {
	const q = `SELECT id, order_id, item_id, quantity, unit_price, created_at, created_by, updated_at, updated_by FROM order_items WHERE order_id = @p1`
	rows, err := r.exec.QueryContext(ctx, q, orderID)
	if err != nil {
		return nil, mapTDSError(err)
	}
	defer rows.Close()

	var list []*OrderItem
	for rows.Next() {
		var it OrderItem
		if err := rows.Scan(&it.ID, &it.OrderID, &it.ItemID, &it.Quantity, &it.UnitPrice, &it.CreatedAt, &it.CreatedBy, &it.UpdatedAt, &it.UpdatedBy); err != nil {
			return nil, err
		}
		list = append(list, &it)
	}
	return list, rows.Err()
}

func (r *tdsOrderRepo) UpdateStatus(ctx context.Context, id, status, updatedBy string) error {
	const q = `UPDATE orders SET status = @p1, updated_by = @p2, updated_at = CURRENT_TIMESTAMP WHERE id = @p3`
	_, err := r.exec.ExecContext(ctx, q, status, updatedBy, id)
	return mapTDSError(err)
}

// --- Supporting Core Repositories over TDS ---

type tdsItemRepo struct{ exec tdsExecer }

func (r *tdsItemRepo) Get(ctx context.Context, id string) (*Item, error) {
	const q = `SELECT id, sku, name, price, created_at, created_by, updated_at, updated_by FROM items WHERE id = @p1`
	var it Item
	if err := r.exec.QueryRowContext(ctx, q, id).Scan(&it.ID, &it.SKU, &it.Name, &it.Price, &it.CreatedAt, &it.CreatedBy, &it.UpdatedAt, &it.UpdatedBy); err != nil {
		return nil, mapTDSError(err)
	}
	return &it, nil
}

func (r *tdsItemRepo) GetBySKU(ctx context.Context, sku string) (*Item, error) {
	const q = `SELECT id, sku, name, price, created_at, created_by, updated_at, updated_by FROM items WHERE sku = @p1`
	var it Item
	if err := r.exec.QueryRowContext(ctx, q, sku).Scan(&it.ID, &it.SKU, &it.Name, &it.Price, &it.CreatedAt, &it.CreatedBy, &it.UpdatedAt, &it.UpdatedBy); err != nil {
		return nil, mapTDSError(err)
	}
	return &it, nil
}

func (r *tdsItemRepo) List(ctx context.Context, limit, offset int32) ([]*Item, error) {
	const q = `SELECT id, sku, name, price, created_at, created_by, updated_at, updated_by FROM items ORDER BY created_at DESC OFFSET @p1 ROWS FETCH NEXT @p2 ROWS ONLY`
	rows, err := r.exec.QueryContext(ctx, q, offset, limit)
	if err != nil {
		return nil, mapTDSError(err)
	}
	defer rows.Close()
	var list []*Item
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.SKU, &it.Name, &it.Price, &it.CreatedAt, &it.CreatedBy, &it.UpdatedAt, &it.UpdatedBy); err != nil {
			return nil, err
		}
		list = append(list, &it)
	}
	return list, rows.Err()
}

func (r *tdsItemRepo) Create(ctx context.Context, item *Item) error {
	const q = `INSERT INTO items (id, sku, name, price, created_by, updated_by) VALUES (@p1, @p2, @p3, @p4, @p5, @p6)`
	_, err := r.exec.ExecContext(ctx, q, item.ID, item.SKU, item.Name, item.Price, item.CreatedBy, item.UpdatedBy)
	return mapTDSError(err)
}

func (r *tdsItemRepo) Update(ctx context.Context, id string, name string, price int64, updatedBy string) (*Item, error) {
	const q = `UPDATE items SET name=@p1, price=@p2, updated_by=@p3, updated_at=CURRENT_TIMESTAMP
               OUTPUT inserted.id, inserted.sku, inserted.name, inserted.price, inserted.created_at, inserted.created_by, inserted.updated_at, inserted.updated_by
               WHERE id=@p4`
	var it Item
	if err := r.exec.QueryRowContext(ctx, q, name, price, updatedBy, id).Scan(&it.ID, &it.SKU, &it.Name, &it.Price, &it.CreatedAt, &it.CreatedBy, &it.UpdatedAt, &it.UpdatedBy); err != nil {
		return nil, mapTDSError(err)
	}
	return &it, nil
}

type tdsInventoryTxRepo struct{ exec tdsExecer }

func (r *tdsInventoryTxRepo) Create(ctx context.Context, tx *InventoryTransaction) error {
	const q = `INSERT INTO inventory_transactions (id, item_id, warehouse_id, transaction_type, quantity, balance_after, reference_id, created_by, updated_by)
               VALUES (@p1, @p2, @p3, @p4, @p5, @p6, @p7, @p8, @p9)`
	_, err := r.exec.ExecContext(ctx, q, tx.ID, tx.ItemID, tx.WarehouseID, tx.TransactionType, tx.Quantity, tx.BalanceAfter, tx.ReferenceID, tx.CreatedBy, tx.UpdatedBy)
	return mapTDSError(err)
}

func (r *tdsInventoryTxRepo) ListByItem(ctx context.Context, itemID string, limit int32) ([]*InventoryTransaction, error) {
	const q = `SELECT TOP (@p1) id, item_id, warehouse_id, transaction_type, quantity, balance_after, reference_id, created_at, created_by, updated_at, updated_by
               FROM inventory_transactions WHERE item_id = @p2 ORDER BY created_at DESC`
	rows, err := r.exec.QueryContext(ctx, q, limit, itemID)
	if err != nil {
		return nil, mapTDSError(err)
	}
	defer rows.Close()
	var list []*InventoryTransaction
	for rows.Next() {
		var tx InventoryTransaction
		if err := rows.Scan(&tx.ID, &tx.ItemID, &tx.WarehouseID, &tx.TransactionType, &tx.Quantity, &tx.BalanceAfter, &tx.ReferenceID, &tx.CreatedAt, &tx.CreatedBy, &tx.UpdatedAt, &tx.UpdatedBy); err != nil {
			return nil, err
		}
		list = append(list, &tx)
	}
	return list, rows.Err()
}

func (r *tdsInventoryTxRepo) ExistsByReference(ctx context.Context, itemID, txType, referenceID string) (bool, error) {
	const q = `SELECT TOP 1 1 FROM inventory_transactions WHERE item_id = @p1 AND transaction_type = @p2 AND reference_id = @p3`
	var dummy int
	err := r.exec.QueryRowContext(ctx, q, itemID, txType, referenceID).Scan(&dummy)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapTDSError(err)
	}
	return true, nil
}

type tdsWarehouseRepo struct{ exec tdsExecer }

func (r *tdsWarehouseRepo) Get(ctx context.Context, id string) (*Warehouse, error) {
	const q = `SELECT id, code, name, location, status, created_at, created_by, updated_at, updated_by FROM warehouses WHERE id = @p1`
	var w Warehouse
	if err := r.exec.QueryRowContext(ctx, q, id).Scan(&w.ID, &w.Code, &w.Name, &w.Location, &w.Status, &w.CreatedAt, &w.CreatedBy, &w.UpdatedAt, &w.UpdatedBy); err != nil {
		return nil, mapTDSError(err)
	}
	return &w, nil
}

func (r *tdsWarehouseRepo) GetByCode(ctx context.Context, code string) (*Warehouse, error) {
	const q = `SELECT id, code, name, location, status, created_at, created_by, updated_at, updated_by FROM warehouses WHERE code = @p1`
	var w Warehouse
	if err := r.exec.QueryRowContext(ctx, q, code).Scan(&w.ID, &w.Code, &w.Name, &w.Location, &w.Status, &w.CreatedAt, &w.CreatedBy, &w.UpdatedAt, &w.UpdatedBy); err != nil {
		return nil, mapTDSError(err)
	}
	return &w, nil
}

func (r *tdsWarehouseRepo) List(ctx context.Context, limit, offset int32) ([]*Warehouse, error) {
	const q = `SELECT id, code, name, location, status, created_at, created_by, updated_at, updated_by FROM warehouses ORDER BY created_at DESC OFFSET @p1 ROWS FETCH NEXT @p2 ROWS ONLY`
	rows, err := r.exec.QueryContext(ctx, q, offset, limit)
	if err != nil {
		return nil, mapTDSError(err)
	}
	defer rows.Close()
	var list []*Warehouse
	for rows.Next() {
		var w Warehouse
		if err := rows.Scan(&w.ID, &w.Code, &w.Name, &w.Location, &w.Status, &w.CreatedAt, &w.CreatedBy, &w.UpdatedAt, &w.UpdatedBy); err != nil {
			return nil, err
		}
		list = append(list, &w)
	}
	return list, rows.Err()
}

func (r *tdsWarehouseRepo) Create(ctx context.Context, w *Warehouse) error {
	const q = `INSERT INTO warehouses (id, code, name, location, status, created_by, updated_by) VALUES (@p1, @p2, @p3, @p4, @p5, @p6, @p7)`
	_, err := r.exec.ExecContext(ctx, q, w.ID, w.Code, w.Name, w.Location, w.Status, w.CreatedBy, w.UpdatedBy)
	return mapTDSError(err)
}

type tdsBillingRepo struct{ exec tdsExecer }

func (r *tdsBillingRepo) CreateInvoice(ctx context.Context, inv *Invoice) error {
	const q = `INSERT INTO invoices (id, order_id, idempotency_key, amount, status, created_by, updated_by) VALUES (@p1, @p2, @p3, @p4, @p5, @p6, @p7)`
	_, err := r.exec.ExecContext(ctx, q, inv.ID, inv.OrderID, inv.IdempotencyKey, inv.Amount, inv.Status, inv.CreatedBy, inv.UpdatedBy)
	return mapTDSError(err)
}

func (r *tdsBillingRepo) GetInvoice(ctx context.Context, id string) (*Invoice, error) {
	const q = `SELECT id, order_id, COALESCE(idempotency_key, ''), amount, status, created_at, created_by, updated_at, updated_by FROM invoices WHERE id = @p1`
	var inv Invoice
	if err := r.exec.QueryRowContext(ctx, q, id).Scan(&inv.ID, &inv.OrderID, &inv.IdempotencyKey, &inv.Amount, &inv.Status, &inv.CreatedAt, &inv.CreatedBy, &inv.UpdatedAt, &inv.UpdatedBy); err != nil {
		return nil, mapTDSError(err)
	}
	return &inv, nil
}

func (r *tdsBillingRepo) GetInvoiceByOrderID(ctx context.Context, orderID string) (*Invoice, error) {
	const q = `SELECT TOP 1 id, order_id, COALESCE(idempotency_key, ''), amount, status, created_at, created_by, updated_at, updated_by FROM invoices WHERE order_id = @p1`
	var inv Invoice
	if err := r.exec.QueryRowContext(ctx, q, orderID).Scan(&inv.ID, &inv.OrderID, &inv.IdempotencyKey, &inv.Amount, &inv.Status, &inv.CreatedAt, &inv.CreatedBy, &inv.UpdatedAt, &inv.UpdatedBy); err != nil {
		return nil, mapTDSError(err)
	}
	return &inv, nil
}

func (r *tdsBillingRepo) GetInvoiceByIdempotencyKey(ctx context.Context, key string) (*Invoice, error) {
	const q = `SELECT id, order_id, COALESCE(idempotency_key, ''), amount, status, created_at, created_by, updated_at, updated_by FROM invoices WHERE idempotency_key = @p1`
	var inv Invoice
	if err := r.exec.QueryRowContext(ctx, q, key).Scan(&inv.ID, &inv.OrderID, &inv.IdempotencyKey, &inv.Amount, &inv.Status, &inv.CreatedAt, &inv.CreatedBy, &inv.UpdatedAt, &inv.UpdatedBy); err != nil {
		return nil, mapTDSError(err)
	}
	return &inv, nil
}

func (r *tdsBillingRepo) ListInvoices(ctx context.Context, limit int32) ([]*Invoice, error) {
	const q = `SELECT TOP (@p1) id, order_id, COALESCE(idempotency_key, ''), amount, status, created_at, created_by, updated_at, updated_by FROM invoices ORDER BY created_at DESC`
	rows, err := r.exec.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, mapTDSError(err)
	}
	defer rows.Close()
	var list []*Invoice
	for rows.Next() {
		var inv Invoice
		if err := rows.Scan(&inv.ID, &inv.OrderID, &inv.IdempotencyKey, &inv.Amount, &inv.Status, &inv.CreatedAt, &inv.CreatedBy, &inv.UpdatedAt, &inv.UpdatedBy); err != nil {
			return nil, err
		}
		list = append(list, &inv)
	}
	return list, rows.Err()
}

func (r *tdsBillingRepo) CreateJournal(ctx context.Context, entry *JournalEntry, lines []*JournalLine) error {
	if err := ValidateJournalEntry(entry, lines); err != nil {
		return err
	}
	const qEntry = `INSERT INTO journal_entries (id, invoice_id, description, total_amount, created_by, updated_by)
                    VALUES (@p1, @p2, @p3, @p4, @p5, @p6)`
	if _, err := r.exec.ExecContext(ctx, qEntry, entry.ID, entry.InvoiceID, entry.Description, entry.TotalAmount, entry.CreatedBy, entry.UpdatedBy); err != nil {
		return mapTDSError(err)
	}
	const qLine = `INSERT INTO journal_lines (id, journal_entry_id, account_code, account_name, debit_amount, credit_amount, created_by, updated_by)
                   VALUES (@p1, @p2, @p3, @p4, @p5, @p6, @p7, @p8)`
	for _, l := range lines {
		if _, err := r.exec.ExecContext(ctx, qLine, l.ID, entry.ID, l.AccountCode, l.AccountName, l.DebitAmount, l.CreditAmount, l.CreatedBy, l.UpdatedBy); err != nil {
			return mapTDSError(err)
		}
	}
	return nil
}

func (r *tdsBillingRepo) GetJournal(ctx context.Context, id string) (*JournalEntry, error) {
	const q = `SELECT id, invoice_id, description, total_amount, created_at, created_by, updated_at, updated_by FROM journal_entries WHERE id = @p1`
	var je JournalEntry
	if err := r.exec.QueryRowContext(ctx, q, id).Scan(&je.ID, &je.InvoiceID, &je.Description, &je.TotalAmount, &je.CreatedAt, &je.CreatedBy, &je.UpdatedAt, &je.UpdatedBy); err != nil {
		return nil, mapTDSError(err)
	}
	return &je, nil
}

type tdsOutboxRepo struct{ exec tdsExecer }

func (r *tdsOutboxRepo) Create(ctx context.Context, ev *OutboxEvent) error {
	const q = `INSERT INTO outbox_events (id, aggregate_type, aggregate_id, event_type, payload, status, retry_count, created_by, updated_by)
               VALUES (@p1, @p2, @p3, @p4, @p5, @p6, @p7, @p8, @p9)`
	_, err := r.exec.ExecContext(ctx, q, ev.ID, ev.AggregateType, ev.AggregateID, ev.EventType, string(ev.Payload), ev.Status, ev.RetryCount, ev.CreatedBy, ev.UpdatedBy)
	return mapTDSError(err)
}

func (r *tdsOutboxRepo) ListPending(ctx context.Context, limit int32) ([]*OutboxEvent, error) {
	const q = `SELECT TOP (@p1) id, aggregate_type, aggregate_id, event_type, payload, status, retry_count, created_at, created_by, updated_at, updated_by
               FROM outbox_events WHERE status = 'PENDING' ORDER BY created_at ASC`
	rows, err := r.exec.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, mapTDSError(err)
	}
	defer rows.Close()
	var list []*OutboxEvent
	for rows.Next() {
		var ev OutboxEvent
		var payloadStr string
		if err := rows.Scan(&ev.ID, &ev.AggregateType, &ev.AggregateID, &ev.EventType, &payloadStr, &ev.Status, &ev.RetryCount, &ev.CreatedAt, &ev.CreatedBy, &ev.UpdatedAt, &ev.UpdatedBy); err != nil {
			return nil, err
		}
		ev.Payload = []byte(payloadStr)
		list = append(list, &ev)
	}
	return list, rows.Err()
}

func (r *tdsOutboxRepo) MarkPublished(ctx context.Context, id string, updatedBy string) error {
	const q = `UPDATE outbox_events SET status = 'PUBLISHED', updated_by = @p1, updated_at = CURRENT_TIMESTAMP WHERE id = @p2`
	_, err := r.exec.ExecContext(ctx, q, updatedBy, id)
	return mapTDSError(err)
}

func (r *tdsOutboxRepo) MarkPublishedBatch(ctx context.Context, ids []string, updatedBy string) error {
	for _, id := range ids {
		if err := r.MarkPublished(ctx, id, updatedBy); err != nil {
			return err
		}
	}
	return nil
}

func (r *tdsOutboxRepo) IncrementRetry(ctx context.Context, id string, updatedBy string) error {
	const q = `UPDATE outbox_events SET retry_count = retry_count + 1, updated_by = @p1, updated_at = CURRENT_TIMESTAMP WHERE id = @p2`
	_, err := r.exec.ExecContext(ctx, q, updatedBy, id)
	return mapTDSError(err)
}
