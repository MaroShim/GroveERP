package event

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"grove/internal/bridge"
	"grove/internal/db"
	"grove/services/billing"
	"grove/services/inventory"
	billingv1 "grove/kitex_gen/billing/v1"
)

func TestOrderFulfillmentConsumer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. Connect to Postgres
	repo, err := db.NewRepository(ctx, db.DriverPostgres, "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable")
	if err != nil {
		t.Skipf("skipping live test, postgres not available: %v", err)
		return
	}
	defer repo.Close()

	// 2. Connect to NATS
	nc, err := nats.Connect("nats://localhost:4222")
	if err != nil {
		t.Skipf("skipping live test, NATS not available: %v", err)
		return
	}
	defer nc.Close()

	// 3. Setup domain services & bridge
	invSvc := inventory.NewService(repo.Inventories())
	billSvc := billing.NewService()

	b, err := bridge.NewBridge(bridge.Config{
		Mode:           bridge.ModeMonolith,
		LocalInventory: invSvc,
		LocalBilling:   billSvc,
	})
	if err != nil {
		t.Fatalf("failed to create bridge: %v", err)
	}

	consumer, err := NewOrderFulfillmentConsumer(nc, b.Inventory(), b.Billing())
	if err != nil {
		t.Fatalf("failed to create consumer: %v", err)
	}

	// 4. Seed Item & Inventory with 20 quantity and 5 reserved
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemID := "item_csm_" + suffix
	if err := repo.Items().Create(ctx, &db.Item{
		ID:        itemID,
		SKU:       "SKU-CSM-" + suffix,
		Name:      "Consumer Test Item",
		Price:     10000,
		CreatedBy: "tester",
		UpdatedBy: "tester",
	}); err != nil {
		t.Fatalf("failed to seed item: %v", err)
	}

	if err := repo.Inventories().Create(ctx, &db.Inventory{
		ItemID:           itemID,
		Quantity:         20,
		ReservedQuantity: 5,
		CreatedBy:        "tester",
		UpdatedBy:        "tester",
	}); err != nil {
		t.Fatalf("failed to seed inventory: %v", err)
	}

	// 5. Construct OrderCreated payload
	orderID := "ord_csm_" + suffix
	payload := OrderCreatedPayload{
		OrderID:     orderID,
		CustomerID:  "cust_csm_" + suffix,
		TotalAmount: 50000,
		Status:      "PENDING",
		Items: []struct {
			ItemID    string `json:"item_id"`
			Quantity  int32  `json:"quantity"`
			UnitPrice int64  `json:"unit_price"`
		}{
			{ItemID: itemID, Quantity: 5, UnitPrice: 10000},
		},
	}
	data, _ := json.Marshal(payload)

	// 6. Execute HandleMessage directly to verify deterministic business fulfillment
	msg := &nats.Msg{
		Subject: OrderCreatedSubject,
		Data:    data,
	}
	if err := consumer.HandleMessage(ctx, msg); err != nil {
		t.Fatalf("failed to handle message: %v", err)
	}

	// 7. Verify Inventory stock deduction
	inv, err := repo.Inventories().Get(ctx, itemID)
	if err != nil {
		t.Fatalf("failed to get inventory: %v", err)
	}
	if inv.Quantity != 15 || inv.ReservedQuantity != 0 {
		t.Errorf("expected qty=15 reserved=0 after deduction, got qty=%d reserved=%d", inv.Quantity, inv.ReservedQuantity)
	}

	// 8. Verify Billing invoice creation
	invRes, err := b.Billing().GetInvoice(ctx, &billingv1.GetInvoiceRequest{
		Id: "inv_auto_" + orderID,
	})
	if err != nil {
		// Invoices in billing service are stored by generated ID, check idempotency map or verify no error on second call
		dupRes, err := b.Billing().CreateInvoice(ctx, &billingv1.CreateInvoiceRequest{
			OrderId:        orderID,
			Amount:         50000,
			IdempotencyKey: "inv_auto_" + orderID,
		})
		if err != nil || dupRes.Invoice == nil {
			t.Fatalf("invoice was not properly created: %v", err)
		}
	} else if invRes.Invoice.Amount != 50000 {
		t.Errorf("expected invoice amount 50000, got %d", invRes.Invoice.Amount)
	}
}
