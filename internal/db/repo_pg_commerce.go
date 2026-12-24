package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"grove/internal/db/postgres"
)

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

// --- Billing & Journal Ledger ---

type pgBillingRepo struct {
	router *pgRouter
}

func (r *pgBillingRepo) CreateInvoice(ctx context.Context, invoice *Invoice) error {
	invType := invoice.InvoiceType
	if invType == "" {
		invType = "STANDARD"
	}
	var createdAt, updatedAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO invoices (id, order_id, idempotency_key, amount, paid_amount, invoice_type, parent_invoice_id, status, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		 RETURNING id, order_id, idempotency_key, amount, paid_amount, invoice_type, parent_invoice_id, status, created_at, created_by, updated_at, updated_by`,
		invoice.ID, invoice.OrderID, invoice.IdempotencyKey, invoice.Amount, invoice.PaidAmount,
		invType, invoice.ParentInvoiceID, invoice.Status, invoice.CreatedBy, invoice.UpdatedBy,
	).Scan(
		&invoice.ID, &invoice.OrderID, &invoice.IdempotencyKey, &invoice.Amount, &invoice.PaidAmount,
		&invoice.InvoiceType, &invoice.ParentInvoiceID, &invoice.Status,
		&createdAt, &invoice.CreatedBy, &updatedAt, &invoice.UpdatedBy,
	)
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	invoice.CreatedAt = createdAt.Time
	invoice.UpdatedAt = updatedAt.Time
	return nil
}

func (r *pgBillingRepo) GetInvoice(ctx context.Context, id string) (*Invoice, error) {
	inv := &Invoice{}
	var createdAt, updatedAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, order_id, idempotency_key, amount, paid_amount, invoice_type, parent_invoice_id, status, created_at, created_by, updated_at, updated_by
		 FROM invoices WHERE id = $1`, id,
	).Scan(
		&inv.ID, &inv.OrderID, &inv.IdempotencyKey, &inv.Amount, &inv.PaidAmount,
		&inv.InvoiceType, &inv.ParentInvoiceID, &inv.Status,
		&createdAt, &inv.CreatedBy, &updatedAt, &inv.UpdatedBy,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	inv.CreatedAt = createdAt.Time
	inv.UpdatedAt = updatedAt.Time
	return inv, nil
}

func (r *pgBillingRepo) GetInvoiceByOrderID(ctx context.Context, orderID string) (*Invoice, error) {
	var inv Invoice
	var ik pgtype.Text
	var cAt, uAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, order_id, idempotency_key, amount, status, created_at, created_by, updated_at, updated_by
		 FROM invoices WHERE order_id = $1 LIMIT 1`, orderID).
		Scan(&inv.ID, &inv.OrderID, &ik, &inv.Amount, &inv.Status, &cAt, &inv.CreatedBy, &uAt, &inv.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	inv.IdempotencyKey = ik.String
	inv.CreatedAt = cAt.Time
	inv.UpdatedAt = uAt.Time
	return &inv, nil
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

func (r *pgOrderRepo) ListByCursor(ctx context.Context, cursorID string, limit int32) ([]*Order, error) {
	rows, err := r.router.readQueries().ListOrdersByCursor(ctx, postgres.ListOrdersByCursorParams{
		Limit:    normalizeCursorLimit(limit),
		CursorID: cursorID,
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

func (r *pgBillingRepo) ListJournalEntriesByCursor(ctx context.Context, cursorID string, limit int32) ([]*JournalEntry, error) {
	rows, err := r.router.readQueries().ListJournalEntriesByCursor(ctx, postgres.ListJournalEntriesByCursorParams{
		Limit:    normalizeCursorLimit(limit),
		CursorID: cursorID,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*JournalEntry, len(rows))
	for i, row := range rows {
		res[i] = toDomainJournalEntry(row)
	}
	return res, nil
}

func (r *pgOrderRepo) FulfillOrderItem(ctx context.Context, orderID, itemID string, fulfillQty int32, updatedBy string) (*OrderItem, string, error) {
	if fulfillQty <= 0 {
		return nil, "", ErrInvalidFulfillmentQty
	}
	if updatedBy == "" {
		updatedBy = "system"
	}
	item := &OrderItem{}
	var createdAt, updatedAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE order_items
			SET fulfilled_quantity = fulfilled_quantity + $3, updated_at = CURRENT_TIMESTAMP, updated_by = $4
			WHERE order_id = $1 AND item_id = $2 AND fulfilled_quantity + $3 <= quantity
			RETURNING id, order_id, item_id, quantity, fulfilled_quantity, unit_price, created_at, created_by, updated_at, updated_by
		)
		SELECT id, order_id, item_id, quantity, fulfilled_quantity, unit_price, created_at, created_by, updated_at, updated_by
		FROM upd`,
		orderID, itemID, fulfillQty, updatedBy,
	).Scan(&item.ID, &item.OrderID, &item.ItemID, &item.Quantity, &item.FulfilledQuantity, &item.UnitPrice,
		&createdAt, &item.CreatedBy, &updatedAt, &item.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			var cnt int
			_ = r.router.masterPool.QueryRow(ctx, `SELECT COUNT(*) FROM order_items WHERE order_id = $1 AND item_id = $2`, orderID, itemID).Scan(&cnt)
			if cnt == 0 {
				return nil, "", ErrNotFound
			}
			return nil, "", ErrOverFulfillment
		}
		return nil, "", err
	}
	item.CreatedAt = createdAt.Time
	item.UpdatedAt = updatedAt.Time

	var remaining int
	if err := r.router.masterPool.QueryRow(ctx, `SELECT COUNT(*) FROM order_items WHERE order_id = $1 AND fulfilled_quantity < quantity`, orderID).Scan(&remaining); err != nil {
		return nil, "", err
	}
	newStatus := "PARTIALLY_FULFILLED"
	if remaining == 0 {
		newStatus = "FULFILLED"
	}
	if _, err := r.router.masterPool.Exec(ctx, `UPDATE orders SET status = $2, updated_at = CURRENT_TIMESTAMP, updated_by = $3 WHERE id = $1`, orderID, newStatus, updatedBy); err != nil {
		return nil, "", err
	}
	return item, newStatus, nil
}

func (r *pgOrderRepo) CreateReturnAuthorization(ctx context.Context, rma *ReturnAuthorization) error {
	var createdAt, updatedAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO return_authorizations (id, order_id, invoice_id, credit_note_id, item_id, quantity, refund_amount, reason, status, journal_entry_id, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		 RETURNING created_at, updated_at`,
		rma.ID, rma.OrderID, rma.InvoiceID, rma.CreditNoteID, rma.ItemID, rma.Quantity, rma.RefundAmount, rma.Reason, rma.Status, rma.JournalEntryID, rma.CreatedBy, rma.UpdatedBy,
	).Scan(&createdAt, &updatedAt)
	if err != nil {
		return err
	}
	rma.CreatedAt = createdAt.Time
	rma.UpdatedAt = updatedAt.Time
	return nil
}

func (r *pgOrderRepo) ListReturnAuthorizations(ctx context.Context, orderID string) ([]*ReturnAuthorization, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, order_id, invoice_id, credit_note_id, item_id, quantity, refund_amount, reason, status, journal_entry_id, created_at, created_by, updated_at, updated_by
		 FROM return_authorizations WHERE order_id = $1 ORDER BY created_at ASC`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*ReturnAuthorization
	for rows.Next() {
		rma := &ReturnAuthorization{}
		var createdAt, updatedAt pgtype.Timestamptz
		if err := rows.Scan(&rma.ID, &rma.OrderID, &rma.InvoiceID, &rma.CreditNoteID, &rma.ItemID,
			&rma.Quantity, &rma.RefundAmount, &rma.Reason, &rma.Status, &rma.JournalEntryID,
			&createdAt, &rma.CreatedBy, &updatedAt, &rma.UpdatedBy); err != nil {
			return nil, err
		}
		rma.CreatedAt = createdAt.Time
		rma.UpdatedAt = updatedAt.Time
		res = append(res, rma)
	}
	return res, rows.Err()
}

func (r *pgBillingRepo) ApplyInvoicePayment(ctx context.Context, invoiceID string, amount int64, updatedBy string) (*Invoice, error) {
	if amount <= 0 {
		return nil, errors.New("payment amount must be positive")
	}
	if updatedBy == "" {
		updatedBy = "system"
	}
	inv := &Invoice{}
	var createdAt, updatedAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE invoices
			SET paid_amount = paid_amount + $2,
			    status = CASE WHEN paid_amount + $2 >= amount THEN 'PAID' ELSE 'PARTIALLY_PAID' END,
			    updated_at = CURRENT_TIMESTAMP,
			    updated_by = $3
			WHERE id = $1 AND paid_amount + $2 <= amount
			RETURNING id, order_id, idempotency_key, amount, paid_amount, invoice_type, parent_invoice_id, status, created_at, created_by, updated_at, updated_by
		)
		SELECT id, order_id, idempotency_key, amount, paid_amount, invoice_type, parent_invoice_id, status, created_at, created_by, updated_at, updated_by
		FROM upd`,
		invoiceID, amount, updatedBy,
	).Scan(&inv.ID, &inv.OrderID, &inv.IdempotencyKey, &inv.Amount, &inv.PaidAmount,
		&inv.InvoiceType, &inv.ParentInvoiceID, &inv.Status,
		&createdAt, &inv.CreatedBy, &updatedAt, &inv.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			var cnt int
			_ = r.router.masterPool.QueryRow(ctx, `SELECT COUNT(*) FROM invoices WHERE id = $1`, invoiceID).Scan(&cnt)
			if cnt == 0 {
				return nil, ErrNotFound
			}
			return nil, ErrOverPayment
		}
		return nil, err
	}
	inv.CreatedAt = createdAt.Time
	inv.UpdatedAt = updatedAt.Time
	return inv, nil
}
