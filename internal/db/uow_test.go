package db_test

import (
	"context"
	"errors"
	"testing"

	"grove/internal/db"
	"grove/internal/hermetic"
)

func TestUnitOfWork_HermeticExecution(t *testing.T) {
	mem := hermetic.NewMemoryRegistry()
	uow := mem.UnitOfWork()
	if uow == nil {
		t.Fatal("expected non-nil UnitOfWork from hermetic registry")
	}

	ctx := context.Background()

	// 1. Success case: fn returns nil
	executed := false
	err := uow.Execute(ctx, func(tx db.Tx) error {
		executed = true
		if tx.Orders() == nil {
			return errors.New("nil orders repo in tx")
		}
		if tx.Inventories() == nil {
			return errors.New("nil inventories repo in tx")
		}
		if tx.Billing() == nil {
			return errors.New("nil billing repo in tx")
		}
		if tx.Procurement() == nil {
			return errors.New("nil procurement repo in tx")
		}
		if tx.Payroll() == nil {
			return errors.New("nil payroll repo in tx")
		}
		if tx.Customers() == nil {
			return errors.New("nil customers repo in tx")
		}
		return nil
	})

	if err != nil {
		t.Fatalf("unexpected error executing UOW: %v", err)
	}
	if !executed {
		t.Fatal("expected UOW body to execute")
	}

	// 2. Error case: fn returns error
	expectedErr := errors.New("simulated domain invariant failure")
	err = uow.Execute(ctx, func(tx db.Tx) error {
		return expectedErr
	})

	if !errors.Is(err, expectedErr) {
		t.Fatalf("expected error %v, got %v", expectedErr, err)
	}
}
