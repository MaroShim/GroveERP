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
	ErrInvalidJournal    = errors.New("invalid journal entry: entry must be non-nil with positive amount and at least two valid lines")
	ErrCreditLimitExceeded = errors.New("credit limit exceeded: outstanding balance plus order amount exceeds credit limit")
	ErrCustomerNotFound    = errors.New("customer not found")
	ErrCustomerAlreadyExists = errors.New("customer with given tax_id already exists")
)

// ValidateJournalEntry enforces the fundamental double-entry balancing laws (WORM invariants):
// 1. Header is non-nil and TotalAmount > 0
// 2. Minimum of 2 lines (at least one debit and one credit)
// 3. Each line has a valid account code, non-negative amounts, and is strictly debit-only or credit-only
// 4. Sum(Debits) == Sum(Credits) == TotalAmount
func ValidateJournalEntry(entry *JournalEntry, lines []*JournalLine) error {
	if entry == nil || entry.TotalAmount <= 0 {
		return ErrInvalidJournal
	}
	if len(lines) < 2 {
		return ErrInvalidJournal
	}

	var totalDebit, totalCredit int64
	for _, l := range lines {
		if l == nil || l.AccountCode == "" {
			return ErrInvalidJournal
		}
		if l.DebitAmount < 0 || l.CreditAmount < 0 {
			return ErrInvalidJournal
		}
		if (l.DebitAmount > 0 && l.CreditAmount > 0) || (l.DebitAmount == 0 && l.CreditAmount == 0) {
			return ErrInvalidJournal
		}
		totalDebit += l.DebitAmount
		totalCredit += l.CreditAmount
	}

	if totalDebit != totalCredit || totalDebit != entry.TotalAmount {
		return ErrUnbalancedJournal
	}
	return nil
}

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
	Restore(ctx context.Context, itemID string, qty int32, updatedBy string) error
	Restock(ctx context.Context, itemID, warehouseID string, qty int32, updatedBy string) (*Inventory, error)
}

// WarehouseRepository defines operations for the warehouse master domain.
type WarehouseRepository interface {
	Get(ctx context.Context, id string) (*Warehouse, error)
	GetByCode(ctx context.Context, code string) (*Warehouse, error)
	List(ctx context.Context, limit, offset int32) ([]*Warehouse, error)
	Create(ctx context.Context, warehouse *Warehouse) error
}

// InventoryTransactionRepository defines operations for the immutable inventory transaction log.
type InventoryTransactionRepository interface {
	Create(ctx context.Context, tx *InventoryTransaction) error
	ListByItem(ctx context.Context, itemID string, limit int32) ([]*InventoryTransaction, error)
	// ExistsByReference reports whether a transaction of txType already exists for
	// the item and reference (for example an order ID); used for idempotent processing.
	ExistsByReference(ctx context.Context, itemID, txType, referenceID string) (bool, error)
}

// BillingRepository defines operations for invoices and double-entry accounting ledgers.
// Architectural Guarantee (WORM - Write Once, Read Many):
// Invoices and journal entries are strictly append-only. Modifying or deleting ledger records
// (e.g. UpdateJournalEntry, DeleteJournalEntry) is strictly disallowed by design.
// Any corrective action must be executed by creating an opposing Reversal Journal Entry.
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

// CustomerRepository defines operations for the customer & B2B credit domain.
type CustomerRepository interface {
	Get(ctx context.Context, id string) (*Customer, error)
	GetByTaxID(ctx context.Context, taxID string) (*Customer, error)
	List(ctx context.Context, limit, offset int32) ([]*Customer, error)
	Create(ctx context.Context, customer *Customer) error
	Update(ctx context.Context, customer *Customer) error
	// AdjustBalance atomicaly increases or decreases the customer's outstanding balance.
	AdjustBalance(ctx context.Context, id string, deltaAmount int64, updatedBy string) (*Customer, error)
}

// FinanceRepository defines operations for chart of accounts, AR cash receipts, AP payments, and expense claims.
type FinanceRepository interface {
	GetAccount(ctx context.Context, code string) (*Account, error)
	ListAccounts(ctx context.Context, accountType string, limit, offset int32) ([]*Account, int64, error)
	CreateAccount(ctx context.Context, account *Account) error
	AdjustAccountBalance(ctx context.Context, code string, delta int64, updatedBy string) (*Account, error)

	CreatePaymentReceipt(ctx context.Context, receipt *PaymentReceipt) error
	GetPaymentReceipt(ctx context.Context, id string) (*PaymentReceipt, error)
	ListPaymentReceipts(ctx context.Context, limit, offset int32) ([]*PaymentReceipt, error)

	CreateVendorPayment(ctx context.Context, payment *VendorPayment) error
	GetVendorPayment(ctx context.Context, id string) (*VendorPayment, error)
	ListVendorPayments(ctx context.Context, limit, offset int32) ([]*VendorPayment, error)

	CreateExpenseClaim(ctx context.Context, claim *ExpenseClaim) error
	GetExpenseClaim(ctx context.Context, id string) (*ExpenseClaim, error)
	UpdateExpenseClaimStatus(ctx context.Context, id, status, journalEntryID, updatedBy string) (*ExpenseClaim, error)
	ListExpenseClaims(ctx context.Context, status string, limit, offset int32) ([]*ExpenseClaim, int64, error)
}

// RepositoryRegistry aggregates all domain repository interfaces (SSOT).
type RepositoryRegistry interface {
	Items() ItemRepository
	Inventories() InventoryRepository
	InventoryTransactions() InventoryTransactionRepository
	Warehouses() WarehouseRepository
	Orders() OrderRepository
	Billing() BillingRepository
	Finance() FinanceRepository
	Customers() CustomerRepository
	Outbox() OutboxRepository
	Close() error
}
