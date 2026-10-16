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

type mariadbRegistry struct {
	db          *sql.DB
	queries     *mariadb.Queries
	items       *mariadbItemRepo
	inventories *mariadbInventoryRepo
	invTx       *mariadbInventoryTxRepo
	orders      *mariadbOrderRepo
	billing     *mariadbBillingRepo
	outbox      *mariadbOutboxRepo
}

func NewMariaDBRegistry(db *sql.DB) RepositoryRegistry {
	q := mariadb.New(db)
	return &mariadbRegistry{
		db:          db,
		queries:     q,
		items:       &mariadbItemRepo{db: db, queries: q},
		inventories: &mariadbInventoryRepo{db: db, queries: q},
		invTx:       &mariadbInventoryTxRepo{db: db, queries: q},
		orders:      &mariadbOrderRepo{db: db, queries: q},
		billing:     &mariadbBillingRepo{db: db, queries: q},
		outbox:      &mariadbOutboxRepo{db: db, queries: q},
	}
}

func (r *mariadbRegistry) Items() ItemRepository                                   { return r.items }
func (r *mariadbRegistry) Inventories() InventoryRepository                         { return r.inventories }
func (r *mariadbRegistry) InventoryTransactions() InventoryTransactionRepository   { return r.invTx }
func (r *mariadbRegistry) Orders() OrderRepository                                 { return r.orders }
func (r *mariadbRegistry) Billing() BillingRepository                               { return r.billing }
func (r *mariadbRegistry) Outbox() OutboxRepository                                 { return r.outbox }
func (r *mariadbRegistry) Close() error {
	return r.db.Close()
}

// --- Items ---

type mariadbItemRepo struct {
	db      *sql.DB
	queries *mariadb.Queries
}

func (r *mariadbItemRepo) Get(ctx context.Context, id string) (*Item, error) {
	row, err := r.queries.GetItem(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaItem(row), nil
}

func (r *mariadbItemRepo) GetBySKU(ctx context.Context, sku string) (*Item, error) {
	row, err := r.queries.GetItemBySKU(ctx, sku)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaItem(row), nil
}

func (r *mariadbItemRepo) List(ctx context.Context, limit, offset int32) ([]*Item, error) {
	rows, err := r.queries.ListItems(ctx, mariadb.ListItemsParams{Limit: limit, Offset: offset})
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
	err := r.queries.CreateItem(ctx, mariadb.CreateItemParams{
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
	err := r.queries.UpdateItem(ctx, mariadb.UpdateItemParams{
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
	db      *sql.DB
	queries *mariadb.Queries
}

func (r *mariadbInventoryRepo) Get(ctx context.Context, itemID string) (*Inventory, error) {
	row, err := r.queries.GetInventory(ctx, itemID)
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
	if r.db == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT item_id, quantity, reserved_quantity, created_at, created_by, updated_at, updated_by
		 FROM inventories ORDER BY item_id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*Inventory
	for rows.Next() {
		var i mariadb.Inventory
		if err := rows.Scan(&i.ItemID, &i.Quantity, &i.ReservedQuantity,
			&i.CreatedAt, &i.CreatedBy, &i.UpdatedAt, &i.UpdatedBy); err != nil {
			continue
		}
		result = append(result, toDomainMariaInventory(i))
	}
	return result, rows.Err()
}

func (r *mariadbInventoryRepo) Create(ctx context.Context, inv *Inventory) error {
	err := r.queries.CreateInventory(ctx, mariadb.CreateInventoryParams{
		ItemID:           inv.ItemID,
		Quantity:         inv.Quantity,
		ReservedQuantity: inv.ReservedQuantity,
		CreatedBy:        inv.CreatedBy,
		UpdatedBy:        inv.UpdatedBy,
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
	res, err := r.queries.ReserveInventory(ctx, mariadb.ReserveInventoryParams{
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
	res, err := r.queries.DeductInventory(ctx, mariadb.DeductInventoryParams{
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
	res, err := r.queries.ReleaseInventory(ctx, mariadb.ReleaseInventoryParams{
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
	res, err := r.queries.RestoreInventory(ctx, mariadb.RestoreInventoryParams{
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

func toDomainMariaInventory(i mariadb.Inventory) *Inventory {
	return &Inventory{
		ItemID:            i.ItemID,
		Quantity:          i.Quantity,
		ReservedQuantity:  i.ReservedQuantity,
		AvailableQuantity: i.Quantity - i.ReservedQuantity,
		CreatedAt:         i.CreatedAt,
		CreatedBy:         i.CreatedBy,
		UpdatedAt:         i.UpdatedAt,
		UpdatedBy:         i.UpdatedBy,
	}
}

// --- Orders ---

type mariadbOrderRepo struct {
	db      *sql.DB
	queries *mariadb.Queries
}

func (r *mariadbOrderRepo) Create(ctx context.Context, order *Order, items []*OrderItem) error {
	return r.CreateWithOutbox(ctx, order, items, nil)
}

func (r *mariadbOrderRepo) CreateWithOutbox(ctx context.Context, order *Order, items []*OrderItem, outbox *OutboxEvent) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin tx: %w", err)
	}
	defer tx.Rollback()

	qtx := r.queries.WithTx(tx)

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
	row, err := r.queries.GetOrder(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainMariaOrder(row), nil
}

func (r *mariadbOrderRepo) GetByIdempotencyKey(ctx context.Context, key string) (*Order, error) {
	row, err := r.queries.GetOrderByIdempotencyKey(ctx, sql.NullString{String: key, Valid: true})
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
	rows, err := r.db.QueryContext(ctx, query, limit, offset)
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
	rows, err := r.queries.ListOrdersByCustomer(ctx, mariadb.ListOrdersByCustomerParams{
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
	rows, err := r.queries.ListOrderItems(ctx, orderID)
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
	return r.queries.UpdateOrderStatus(ctx, mariadb.UpdateOrderStatusParams{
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

// --- Outbox ---

type mariadbOutboxRepo struct {
	db      *sql.DB
	queries *mariadb.Queries
}

func (r *mariadbOutboxRepo) Create(ctx context.Context, event *OutboxEvent) error {
	err := r.queries.CreateOutboxEvent(ctx, mariadb.CreateOutboxEventParams{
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
	rows, err := r.queries.ListPendingOutboxEvents(ctx, limit)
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
	return r.queries.MarkOutboxEventPublished(ctx, mariadb.MarkOutboxEventPublishedParams{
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
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *mariadbOutboxRepo) IncrementRetry(ctx context.Context, id string, updatedBy string) error {
	return r.queries.IncrementOutboxEventRetry(ctx, mariadb.IncrementOutboxEventRetryParams{
		UpdatedBy: updatedBy,
		ID:        id,
	})
}

// --- Inventory Transactions ---

type mariadbInventoryTxRepo struct {
	db      *sql.DB
	queries *mariadb.Queries
}

func (r *mariadbInventoryTxRepo) Create(ctx context.Context, tx *InventoryTransaction) error {
	return r.queries.CreateInventoryTransaction(ctx, mariadb.CreateInventoryTransactionParams{
		ID:              tx.ID,
		ItemID:          tx.ItemID,
		TransactionType: tx.TransactionType,
		Quantity:        tx.Quantity,
		BalanceAfter:    tx.BalanceAfter,
		ReferenceID:     tx.ReferenceID,
		CreatedBy:       tx.CreatedBy,
		UpdatedBy:       tx.UpdatedBy,
	})
}

func (r *mariadbInventoryTxRepo) ListByItem(ctx context.Context, itemID string, limit int32) ([]*InventoryTransaction, error) {
	rows, err := r.queries.ListInventoryTransactionsByItem(ctx, mariadb.ListInventoryTransactionsByItemParams{
		ItemID: itemID,
		Limit:  limit,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*InventoryTransaction, len(rows))
	for i, row := range rows {
		res[i] = &InventoryTransaction{
			ID:              row.ID,
			ItemID:          row.ItemID,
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
	return r.queries.ExistsInventoryTransactionByReference(ctx, mariadb.ExistsInventoryTransactionByReferenceParams{
		ItemID:          itemID,
		TransactionType: txType,
		ReferenceID:     referenceID,
	})
}

// --- Billing & Journal Ledger ---

type mariadbBillingRepo struct {
	db      *sql.DB
	queries *mariadb.Queries
}

func (r *mariadbBillingRepo) CreateInvoice(ctx context.Context, invoice *Invoice) error {
	err := r.queries.CreateInvoice(ctx, mariadb.CreateInvoiceParams{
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
	row, err := r.queries.GetInvoice(ctx, id)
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

func (r *mariadbBillingRepo) GetInvoiceByIdempotencyKey(ctx context.Context, key string) (*Invoice, error) {
	row, err := r.queries.GetInvoiceByIdempotencyKey(ctx, key)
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
	rows, err := r.db.QueryContext(ctx,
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

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	qtx := r.queries.WithTx(tx)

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
	row, err := r.queries.GetJournalEntry(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	lines, err := r.queries.ListJournalLinesByEntry(ctx, id)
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

