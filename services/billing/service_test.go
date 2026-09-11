package billing

import (
	"context"
	"fmt"
	"testing"
	"time"

	"grove/internal/db"
	billingv1 "grove/kitex_gen/billing/v1"
)

func TestBillingService_InMemory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	svc := NewService()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	// 1. Create Invoice
	invReq := &billingv1.CreateInvoiceRequest{
		OrderId:        "ord_" + suffix,
		CustomerId:     "cust_" + suffix,
		Amount:         50000,
		IdempotencyKey: "ik_billing_" + suffix,
	}

	res1, err := svc.CreateInvoice(ctx, invReq)
	if err != nil {
		t.Fatalf("failed to create invoice: %v", err)
	}
	if res1.Invoice.Amount != 50000 || res1.Invoice.Status != "ISSUED" {
		t.Errorf("unexpected invoice: %+v", res1.Invoice)
	}

	// 2. Idempotent Retry with same key
	res2, err := svc.CreateInvoice(ctx, invReq)
	if err != nil {
		t.Fatalf("failed idempotent retry: %v", err)
	}
	if res2.Invoice.Id != res1.Invoice.Id {
		t.Errorf("expected same invoice id %s, got %s", res1.Invoice.Id, res2.Invoice.Id)
	}

	// 3. Get Invoice
	getRes, err := svc.GetInvoice(ctx, &billingv1.GetInvoiceRequest{Id: res1.Invoice.Id})
	if err != nil {
		t.Fatalf("failed to get invoice: %v", err)
	}
	if getRes.Invoice.Amount != 50000 {
		t.Errorf("expected amount 50000, got %d", getRes.Invoice.Amount)
	}
}

func TestBillingService_PersistentLedger(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	dsn := "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable"
	repo, err := db.NewRepository(ctx, db.DriverPostgres, dsn)
	if err != nil {
		t.Skipf("skipping persistent billing test, postgres not available: %v", err)
		return
	}
	defer repo.Close()

	svc := NewService(WithRepository(repo.Billing()))
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	invReq := &billingv1.CreateInvoiceRequest{
		OrderId:        "ord_ledger_" + suffix,
		CustomerId:     "cust_ledger_" + suffix,
		Amount:         750000,
		IdempotencyKey: "ik_ledger_" + suffix,
	}

	// 1. Create Invoice with automated double-entry journal lines
	res, err := svc.CreateInvoice(ctx, invReq)
	if err != nil {
		t.Fatalf("failed to create invoice with ledger: %v", err)
	}
	if res.Invoice.Amount != 750000 {
		t.Fatalf("expected amount 750000, got %d", res.Invoice.Amount)
	}

	// 2. Idempotent query
	getRes, err := svc.GetInvoice(ctx, &billingv1.GetInvoiceRequest{Id: res.Invoice.Id})
	if err != nil {
		t.Fatalf("failed to get persistent invoice: %v", err)
	}
	if getRes.Invoice.Id != res.Invoice.Id {
		t.Errorf("expected invoice id %s, got %s", res.Invoice.Id, getRes.Invoice.Id)
	}

	// 3. Idempotent re-submission
	resDup, err := svc.CreateInvoice(ctx, invReq)
	if err != nil {
		t.Fatalf("idempotent resubmission failed: %v", err)
	}
	if resDup.Invoice.Id != res.Invoice.Id {
		t.Errorf("expected duplicate request to return original id %s, got %s", res.Invoice.Id, resDup.Invoice.Id)
	}
}
