package db

import (
	"context"
	"errors"
)

var (
	ErrNotFound          = errors.New("record not found")
	ErrDuplicateKey      = errors.New("duplicate key violation")
	ErrInsufficientStock = errors.New("insufficient inventory stock")
	ErrUnbalancedJournal = errors.New("unbalanced journal entry: total debits must equal total credits")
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
	List(ctx context.Context, limit int32) ([]*Inventory, error)
	Create(ctx context.Context, inv *Inventory) error
	Reserve(ctx context.Context, itemID string, qty int32, updatedBy string) error
	Deduct(ctx context.Context, itemID string, qty int32, updatedBy string) error
	Release(ctx context.Context, itemID string, qty int32, updatedBy string) error
}

// InventoryTransactionRepository defines operations for the immutable inventory transaction log.
type InventoryTransactionRepository interface {
	Create(ctx context.Context, tx *InventoryTransaction) error
	ListByItem(ctx context.Context, itemID string, limit int32) ([]*InventoryTransaction, error)
	// ExistsByReference reports whether a transaction of txType already exists for
	// the item and reference (for example an order ID); used for idempotent processing.
	ExistsByReference(ctx context.Context, itemID, txType, referenceID string) (bool, error)
}

// BillingRepository defines operations for the invoices and double-entry ledger.
type BillingRepository interface {
	CreateInvoice(ctx context.Context, invoice *Invoice) error
	GetInvoice(ctx context.Context, id string) (*Invoice, error)
	GetInvoiceByIdempotencyKey(ctx context.Context, key string) (*Invoice, error)
	ListInvoices(ctx context.Context, limit int32) ([]*Invoice, error)
	CreateJournal(ctx context.Context, entry *JournalEntry, lines []*JournalLine) error
	GetJournal(ctx context.Context, id string) (*JournalEntry, error)
}

// OrderRepository defines operations for the order domain.
type OrderRepository interface {
	Create(ctx context.Context, order *Order, items []*OrderItem) error
	CreateWithOutbox(ctx context.Context, order *Order, items []*OrderItem, outbox *OutboxEvent) error
	Get(ctx context.Context, id string) (*Order, error)
	GetByIdempotencyKey(ctx context.Context, key string) (*Order, error)
	ListRecent(ctx context.Context, limit, offset int32) ([]*Order, error)
	ListByCustomer(ctx context.Context, customerID string, limit, offset int32) ([]*Order, error)
	ListItems(ctx context.Context, orderID string) ([]*OrderItem, error)
	UpdateStatus(ctx context.Context, id string, status string, updatedBy string) error
}

// OutboxRepository defines operations for the transactional outbox pattern.
type OutboxRepository interface {
	Create(ctx context.Context, event *OutboxEvent) error
	ListPending(ctx context.Context, limit int32) ([]*OutboxEvent, error)
	MarkPublished(ctx context.Context, id string, updatedBy string) error
	MarkPublishedBatch(ctx context.Context, ids []string, updatedBy string) error
	IncrementRetry(ctx context.Context, id string, updatedBy string) error
}

// RepositoryRegistry aggregates all domain repository interfaces (SSOT).
type RepositoryRegistry interface {
	Items() ItemRepository
	Inventories() InventoryRepository
	InventoryTransactions() InventoryTransactionRepository
	Orders() OrderRepository
	Billing() BillingRepository
	Outbox() OutboxRepository
	Close() error
}
