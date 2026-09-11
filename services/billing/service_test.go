package billing

import (
	"context"
	"fmt"
	"testing"
	"time"

	billingv1 "grove/kitex_gen/billing/v1"
)

func TestBillingService(t *testing.T) {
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
