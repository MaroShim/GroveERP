package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"grove/internal/db/postgres"
)

type pgRouter struct {
	masterPool     *pgxpool.Pool
	masterTx       pgx.Tx
	replicaPools   []*pgxpool.Pool
	masterQueries  *postgres.Queries
	replicaQueries []*postgres.Queries
	replicaHealth  *replicaHealthRing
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
		replicaHealth:  newReplicaHealthRing(len(replicaPools)),
	}
}

func (r *pgRouter) readPool() *pgxpool.Pool {
	return r.readPoolFor(context.Background())
}

func (r *pgRouter) readPoolFor(ctx context.Context) *pgxpool.Pool {
	if len(r.replicaPools) == 0 || ShouldReadFromMaster(ctx) || r.replicaHealth == nil {
		return r.masterPool
	}
	idx := r.replicaHealth.Next(func(i int) bool { return r.replicaPools[i] == nil })
	if idx < 0 {
		return r.masterPool
	}
	return r.replicaPools[idx]
}

func (r *pgRouter) readQueries() *postgres.Queries {
	return r.readQueriesFor(context.Background())
}

func (r *pgRouter) readQueriesFor(ctx context.Context) *postgres.Queries {
	if len(r.replicaQueries) == 0 || ShouldReadFromMaster(ctx) || r.replicaHealth == nil {
		return r.masterQueries
	}
	idx := r.replicaHealth.Next(func(i int) bool { return r.replicaQueries[i] == nil })
	if idx < 0 {
		return r.masterQueries
	}
	return r.replicaQueries[idx]
}

// execReadWithFallback runs a read query on a healthy replica and retries on master if the replica errors.
func execPGRead[T any](r *pgRouter, ctx context.Context, fn func(q *postgres.Queries) (T, error)) (T, error) {
	return ExecWithMasterFallback(
		ctx,
		r.replicaHealth,
		func(i int) bool { return i >= len(r.replicaQueries) || r.replicaQueries[i] == nil },
		func(err error) bool { return errors.Is(err, pgx.ErrNoRows) || errors.Is(err, ErrNotFound) },
		func(i int) (T, error) { return fn(r.replicaQueries[i]) },
		func() (T, error) { return fn(r.masterQueries) },
	)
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

func (r *postgresRegistry) Items() ItemRepository                                 { return r.items }
func (r *postgresRegistry) Inventories() InventoryRepository                      { return r.inventories }
func (r *postgresRegistry) InventoryTransactions() InventoryTransactionRepository { return r.invTx }
func (r *postgresRegistry) Warehouses() WarehouseRepository                       { return r.warehouses }
func (r *postgresRegistry) Orders() OrderRepository                               { return r.orders }
func (r *postgresRegistry) Billing() BillingRepository                            { return r.billing }
func (r *postgresRegistry) Finance() FinanceRepository                            { return r.finance }
func (r *postgresRegistry) Customers() CustomerRepository                         { return r.customers }
func (r *postgresRegistry) HRM() HRMRepository                                    { return r.hrm }
func (r *postgresRegistry) Procurement() ProcurementRepository                    { return r.procurement }
func (r *postgresRegistry) Payroll() PayrollRepository                            { return r.payroll }
func (r *postgresRegistry) Outbox() OutboxRepository                              { return r.outbox }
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
	return retryOnConflict(ctx, 8, isPGRetryableConflict, func() error {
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
