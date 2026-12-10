package db

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"
)

// Tx represents an active database transaction.
// It provides scoped, transactional access to domain repositories.
type Tx interface {
	// Orders returns the OrderRepository bound to this transaction.
	Orders() OrderRepository
	// Inventories returns the InventoryRepository bound to this transaction.
	Inventories() InventoryRepository
	// InventoryTransactions returns the InventoryTransactionRepository bound to this transaction.
	InventoryTransactions() InventoryTransactionRepository
	// Billing returns the BillingRepository bound to this transaction.
	Billing() BillingRepository
	// Finance returns the FinanceRepository bound to this transaction.
	Finance() FinanceRepository
	// Procurement returns the ProcurementRepository bound to this transaction.
	Procurement() ProcurementRepository
	// Payroll returns the PayrollRepository bound to this transaction.
	Payroll() PayrollRepository
	// Customers returns the CustomerRepository bound to this transaction.
	Customers() CustomerRepository
}

// UnitOfWork coordinates atomic, multi-repository business transactions.
// It enforces the ACID invariant across domain operations in modular monolith mode.
type UnitOfWork interface {
	// Execute executes the given function within an atomic transaction.
	// If fn returns an error or panics, the transaction is automatically rolled back.
	// If fn returns nil, the transaction is committed.
	Execute(ctx context.Context, fn func(tx Tx) error) error
}

// UnitOfWorkProvider is optionally implemented by RepositoryRegistry to expose UnitOfWork.
type UnitOfWorkProvider interface {
	UnitOfWork() UnitOfWork
}

// AtomicOrderRequest encapsulates all parameters for single-roundtrip E2E order execution
// (stock reservation + inventory tx + order + order item + outbox + invoice + double-entry journal).
type AtomicOrderRequest struct {
	ItemID         string
	Quantity       int32
	WarehouseID    string
	InvTxID        string
	OrderID        string
	OrderItemID    string
	CustomerID     string
	UnitPrice      int64
	TotalAmount    int64
	IdempotencyKey string
	OutboxEventID  string
	OutboxPayload  []byte
	InvoiceID      string
	JournalID      string
	DebitLineID    string
	CreditLineID   string
	Operator       string
}

// AtomicOrderExecutor is optionally implemented by RepositoryRegistry (PostgreSQL/PGWire CTE & LionSQL TDS SP)
// to execute the full E2E order lifecycle in a single database roundtrip.
type AtomicOrderExecutor interface {
	CreateOrderAtomic(ctx context.Context, req AtomicOrderRequest) (*Inventory, error)
}

// prepareAtomicOrderRequest validates invariants and normalizes defaults for atomic E2E order execution.
func prepareAtomicOrderRequest(req AtomicOrderRequest) (whID, payloadStr string, err error) {
	if req.Quantity <= 0 || req.TotalAmount <= 0 || req.UnitPrice <= 0 {
		return "", "", ErrInvalidJournal
	}
	whID = req.WarehouseID
	if whID == "" {
		whID = "wh_default"
	}
	payloadStr = string(req.OutboxPayload)
	if payloadStr == "" {
		payloadStr = fmt.Sprintf("{\"order_id\":%q}", req.OrderID)
	}
	return whID, payloadStr, nil
}

// retryOnConflict executes fn and retries on transient serialization/deadlock conflicts
// using context-cancellable exponential backoff with Equal Jitter (capped at 10ms) to
// prevent thundering-herd retry collisions across concurrent workers.
func retryOnConflict(ctx context.Context, maxAttempts int, isRetryable func(error) bool, fn func() error) error {
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	const maxRetryBackoff = 10 * time.Millisecond
	backoff := 250 * time.Microsecond
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		lastErr = fn()
		if lastErr == nil || isRetryable == nil || !isRetryable(lastErr) {
			return lastErr
		}
		if attempt == maxAttempts-1 {
			break
		}
		wait := backoff/2 + rand.N(backoff/2+1)
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		backoff *= 2
		if backoff > maxRetryBackoff {
			backoff = maxRetryBackoff
		}
	}
	return lastErr
}

