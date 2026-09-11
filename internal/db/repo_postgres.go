package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"grove/internal/db/postgres"
)

type postgresRegistry struct {
	pool        *pgxpool.Pool
	queries     *postgres.Queries
	items       *pgItemRepo
	inventories *pgInventoryRepo
	orders      *pgOrderRepo
	outbox      *pgOutboxRepo
}

func NewPostgresRegistry(pool *pgxpool.Pool) RepositoryRegistry {
	q := postgres.New(pool)
	return &postgresRegistry{
		pool:        pool,
		queries:     q,
		items:       &pgItemRepo{queries: q},
		inventories: &pgInventoryRepo{queries: q},
		orders:      &pgOrderRepo{pool: pool, queries: q},
		outbox:      &pgOutboxRepo{queries: q},
	}
}

func (r *postgresRegistry) Items() ItemRepository           { return r.items }
func (r *postgresRegistry) Inventories() InventoryRepository { return r.inventories }
func (r *postgresRegistry) Orders() OrderRepository         { return r.orders }
func (r *postgresRegistry) Outbox() OutboxRepository         { return r.outbox }
func (r *postgresRegistry) Close() error {
	r.pool.Close()
	return nil
}

// --- Items ---

type pgItemRepo struct {
	queries *postgres.Queries
}

func (r *pgItemRepo) Get(ctx context.Context, id string) (*Item, error) {
	row, err := r.queries.GetItem(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainItem(row), nil
}

func (r *pgItemRepo) GetBySKU(ctx context.Context, sku string) (*Item, error) {
	row, err := r.queries.GetItemBySKU(ctx, sku)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainItem(row), nil
}

func (r *pgItemRepo) List(ctx context.Context, limit, offset int32) ([]*Item, error) {
	rows, err := r.queries.ListItems(ctx, postgres.ListItemsParams{Limit: limit, Offset: offset})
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
	row, err := r.queries.CreateItem(ctx, postgres.CreateItemParams{
		ID:        item.ID,
		Sku:       item.SKU,
		Name:      item.Name,
		Price:     item.Price,
		CreatedBy: item.CreatedBy,
		UpdatedBy: item.UpdatedBy,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrDuplicateKey
		}
		return err
	}
	*item = *toDomainItem(row)
	return nil
}

func (r *pgItemRepo) Update(ctx context.Context, id string, name string, price int64, updatedBy string) (*Item, error) {
	row, err := r.queries.UpdateItem(ctx, postgres.UpdateItemParams{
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
	queries *postgres.Queries
}

func (r *pgInventoryRepo) Get(ctx context.Context, itemID string) (*Inventory, error) {
	row, err := r.queries.GetInventory(ctx, itemID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainInventory(row), nil
}

func (r *pgInventoryRepo) Create(ctx context.Context, inv *Inventory) error {
	row, err := r.queries.CreateInventory(ctx, postgres.CreateInventoryParams{
		ItemID:           inv.ItemID,
		Quantity:         inv.Quantity,
		ReservedQuantity: inv.ReservedQuantity,
		CreatedBy:        inv.CreatedBy,
		UpdatedBy:        inv.UpdatedBy,
	})
	if err != nil {
		return err
	}
	*inv = *toDomainInventory(row)
	return nil
}

func (r *pgInventoryRepo) Reserve(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	_, err := r.queries.ReserveInventory(ctx, postgres.ReserveInventoryParams{
		ItemID:           itemID,
		ReservedQuantity: qty,
		UpdatedBy:        updatedBy,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInsufficientStock
		}
		return err
	}
	return nil
}

func (r *pgInventoryRepo) Deduct(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	_, err := r.queries.DeductInventory(ctx, postgres.DeductInventoryParams{
		ItemID:    itemID,
		Quantity:  qty,
		UpdatedBy: updatedBy,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInsufficientStock
		}
		return err
	}
	return nil
}

func (r *pgInventoryRepo) Release(ctx context.Context, itemID string, qty int32, updatedBy string) error {
	_, err := r.queries.ReleaseInventory(ctx, postgres.ReleaseInventoryParams{
		ItemID:           itemID,
		ReservedQuantity: qty,
		UpdatedBy:        updatedBy,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

func toDomainInventory(i postgres.Inventory) *Inventory {
	return &Inventory{
		ItemID:            i.ItemID,
		Quantity:          i.Quantity,
		ReservedQuantity:  i.ReservedQuantity,
		AvailableQuantity: i.Quantity - i.ReservedQuantity,
		CreatedAt:         i.CreatedAt.Time,
		CreatedBy:         i.CreatedBy,
		UpdatedAt:         i.UpdatedAt.Time,
		UpdatedBy:         i.UpdatedBy,
	}
}

// --- Orders ---

type pgOrderRepo struct {
	pool    *pgxpool.Pool
	queries *postgres.Queries
}

func (r *pgOrderRepo) Create(ctx context.Context, order *Order, items []*OrderItem) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := r.queries.WithTx(tx)

	var ik pgtype.Text
	if order.IdempotencyKey != "" {
		ik = pgtype.Text{String: order.IdempotencyKey, Valid: true}
	}

	createdOrder, err := qtx.CreateOrder(ctx, postgres.CreateOrderParams{
		ID:             order.ID,
		CustomerID:     order.CustomerID,
		TotalAmount:    order.TotalAmount,
		Status:         order.Status,
		IdempotencyKey: ik,
		CreatedBy:      order.CreatedBy,
		UpdatedBy:      order.UpdatedBy,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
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

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit tx: %w", err)
	}

	*order = *toDomainOrder(createdOrder)
	return nil
}

func (r *pgOrderRepo) Get(ctx context.Context, id string) (*Order, error) {
	row, err := r.queries.GetOrder(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainOrder(row), nil
}

func (r *pgOrderRepo) GetByIdempotencyKey(ctx context.Context, key string) (*Order, error) {
	row, err := r.queries.GetOrderByIdempotencyKey(ctx, pgtype.Text{String: key, Valid: true})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainOrder(row), nil
}

func (r *pgOrderRepo) ListByCustomer(ctx context.Context, customerID string, limit, offset int32) ([]*Order, error) {
	rows, err := r.queries.ListOrdersByCustomer(ctx, postgres.ListOrdersByCustomerParams{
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
	rows, err := r.queries.ListOrderItems(ctx, orderID)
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
	_, err := r.queries.UpdateOrderStatus(ctx, postgres.UpdateOrderStatusParams{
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
	queries *postgres.Queries
}

func (r *pgOutboxRepo) Create(ctx context.Context, event *OutboxEvent) error {
	row, err := r.queries.CreateOutboxEvent(ctx, postgres.CreateOutboxEventParams{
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
	rows, err := r.queries.ListPendingOutboxEvents(ctx, limit)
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
	_, err := r.queries.MarkOutboxEventPublished(ctx, postgres.MarkOutboxEventPublishedParams{
		ID:        id,
		UpdatedBy: updatedBy,
	})
	return err
}

func (r *pgOutboxRepo) IncrementRetry(ctx context.Context, id string, updatedBy string) error {
	_, err := r.queries.IncrementOutboxEventRetry(ctx, postgres.IncrementOutboxEventRetryParams{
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
