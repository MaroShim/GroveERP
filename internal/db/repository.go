package db

import (
	"context"
	"errors"
)

var (
	ErrNotFound          = errors.New("record not found")
	ErrDuplicateKey      = errors.New("duplicate key violation")
	ErrInsufficientStock = errors.New("insufficient inventory stock")
)

// ItemRepository defines operations for the items domain.
type ItemRepository interface {
	Get(ctx context.Context, id string) (*Item, error)
	GetBySKU(ctx context.Context, sku string) (*Item, error)
	List(ctx context.Context, limit, offset int32) ([]*Item, error)
	Create(ctx context.Context, item *Item) error
	Update(ctx context.Context, id string, name string, price int64, updatedBy string) (*Item, error)
}

// InventoryRepository defines operations for the inventory domain.
type InventoryRepository interface {
	Get(ctx context.Context, itemID string) (*Inventory, error)
	Create(ctx context.Context, inv *Inventory) error
	Reserve(ctx context.Context, itemID string, qty int32, updatedBy string) error
	Deduct(ctx context.Context, itemID string, qty int32, updatedBy string) error
	Release(ctx context.Context, itemID string, qty int32, updatedBy string) error
}

// OrderRepository defines operations for the order domain.
type OrderRepository interface {
	Create(ctx context.Context, order *Order, items []*OrderItem) error
	Get(ctx context.Context, id string) (*Order, error)
	GetByIdempotencyKey(ctx context.Context, key string) (*Order, error)
	ListByCustomer(ctx context.Context, customerID string, limit, offset int32) ([]*Order, error)
	ListItems(ctx context.Context, orderID string) ([]*OrderItem, error)
	UpdateStatus(ctx context.Context, id string, status string, updatedBy string) error
}

// OutboxRepository defines operations for the transactional outbox pattern.
type OutboxRepository interface {
	Create(ctx context.Context, event *OutboxEvent) error
	ListPending(ctx context.Context, limit int32) ([]*OutboxEvent, error)
	MarkPublished(ctx context.Context, id string, updatedBy string) error
	IncrementRetry(ctx context.Context, id string, updatedBy string) error
}

// RepositoryRegistry aggregates all domain repository interfaces (SSOT).
type RepositoryRegistry interface {
	Items() ItemRepository
	Inventories() InventoryRepository
	Orders() OrderRepository
	Outbox() OutboxRepository
	Close() error
}
