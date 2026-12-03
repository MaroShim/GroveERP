package db

import (
	"context"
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

// retryOnConflict executes fn and retries on transient serialization/deadlock conflicts
// using context-cancellable exponential backoff (250µs -> 500µs -> 1ms -> 2ms).
func retryOnConflict(ctx context.Context, maxAttempts int, isRetryable func(error) bool, fn func() error) error {
	if maxAttempts < 1 {
		maxAttempts = 1
	}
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
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		backoff *= 2
	}
	return lastErr
}

