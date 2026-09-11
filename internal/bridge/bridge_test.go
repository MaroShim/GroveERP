package bridge

import (
	"context"
	"testing"

	"grove/services/billing"
	billingv1 "grove/kitex_gen/billing/v1"
)

func TestLocalBridgeMonolith(t *testing.T) {
	ctx := context.Background()
	billingSvc := billing.NewService()

	cfg := Config{
		Mode:         ModeMonolith,
		LocalBilling: billingSvc,
	}

	b, err := NewBridge(cfg)
	if err != nil {
		t.Fatalf("failed to create bridge: %v", err)
	}

	if b.Mode() != ModeMonolith {
		t.Errorf("expected mode %s, got %s", ModeMonolith, b.Mode())
	}

	res, err := b.Billing().CreateInvoice(ctx, &billingv1.CreateInvoiceRequest{
		OrderId:    "ord_bridge_1",
		CustomerId: "cust_bridge_1",
		Amount:     12345,
	})
	if err != nil {
		t.Fatalf("failed to create invoice via bridge: %v", err)
	}
	if res.Invoice.Amount != 12345 {
		t.Errorf("expected amount 12345, got %d", res.Invoice.Amount)
	}
}
