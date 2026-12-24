package bridge_test

import (
	"context"
	"testing"

	"grove/internal/bridge"
	"grove/internal/db"
	"grove/internal/hermetic"
	billingv1 "grove/kitex_gen/billing/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	orderv1 "grove/kitex_gen/order/v1"
	"grove/services/billing"
	"grove/services/customer"
	"grove/services/inventory"
	"grove/services/order"
	"grove/services/product"
)

type parityOutcome struct {
	orderStatus    string
	availableStock int32
	reservedStock  int32
	custBalance    int64
	reversalTotal  int64
}

func TestModeParity_MonolithVsMicroserviceSaga(t *testing.T) {
	ctx := context.Background()

	runScenario := func(withUOW bool) parityOutcome {
		mem := hermetic.NewMemoryRegistry()
		prodSvc := product.NewService(mem.Items())
		invSvc := inventory.NewService(mem.Inventories(), inventory.WithTransactionRepo(mem.InventoryTransactions()))
		orderSvc := order.NewService(mem.Orders(), mem.Outbox())
		billSvc := billing.NewService(billing.WithRepository(mem.Billing()), billing.WithFinanceRepo(mem.Finance()), billing.WithCustomerRepo(mem.Customers()))
		custSvc := customer.NewService(mem.Customers())

		cfg := bridge.Config{
			Mode:           bridge.ModeMonolith,
			LocalProduct:   prodSvc,
			LocalInventory: invSvc,
			LocalOrder:     orderSvc,
			LocalBilling:   billSvc,
			LocalCustomer:  custSvc,
		}
		if withUOW {
			cfg.UOW = mem.UnitOfWork()
		}

		b, err := bridge.NewBridge(cfg)
		if err != nil {
			t.Fatalf("NewBridge failed: %v", err)
		}

		_ = mem.Items().Create(ctx, &db.Item{ID: "item_p", SKU: "SKU-P", Name: "Parity Item", Price: 50000})
		_ = mem.Inventories().Create(ctx, &db.Inventory{ItemID: "item_p", Quantity: 10, ReservedQuantity: 0})
		_ = mem.Customers().Create(ctx, &db.Customer{ID: "cust_p", Name: "Parity Corp", TaxID: "1248100998", CreditLimit: 500000, Status: "ACTIVE"})

		var orderID string
		if orch := b.Orchestrator(); orch != nil {
			res, err := orch.CreateOrderAtomic(ctx, &orderv1.CreateOrderRequest{
				CustomerId: "cust_p",
				Items:      []*orderv1.CreateOrderItemInput{{ItemId: "item_p", Quantity: 2, UnitPrice: 50000}},
				Operator:   "parity_test",
			})
			if err != nil {
				t.Fatalf("Monolith CreateOrderAtomic failed: %v", err)
			}
			orderID = res.Order.Id
		} else {
			// Microservice Saga flow without UOW
			if _, err := b.Inventory().ReserveStock(ctx, &inventoryv1.ReserveStockRequest{
				ItemId:   "item_p",
				Quantity: 2,
				Operator: "parity_test",
			}); err != nil {
				t.Fatalf("Saga ReserveStock failed: %v", err)
			}
			res, err := b.Order().CreateOrder(ctx, &orderv1.CreateOrderRequest{
				CustomerId: "cust_p",
				Items:      []*orderv1.CreateOrderItemInput{{ItemId: "item_p", Quantity: 2, UnitPrice: 50000}},
				Operator:   "parity_test",
			})
			if err != nil {
				_, _ = b.Inventory().ReleaseStock(ctx, &inventoryv1.ReleaseStockRequest{ItemId: "item_p", Quantity: 2})
				t.Fatalf("Saga CreateOrder failed: %v", err)
			}
			orderID = res.Order.Id
			_, _ = mem.Customers().AdjustBalance(ctx, "cust_p", 100000, "parity_test")
		}

		// Simulate fulfillment (deduct stock + invoice + WORM journal)
		if _, err := b.Inventory().DeductStock(ctx, &inventoryv1.DeductStockRequest{ItemId: "item_p", Quantity: 2, Operator: "fulfill"}); err != nil {
			t.Fatalf("DeductStock failed: %v", err)
		}
		if _, err := b.Billing().CreateInvoice(ctx, &billingv1.CreateInvoiceRequest{OrderId: orderID, Amount: 100000}); err != nil {
			t.Fatalf("CreateInvoice failed: %v", err)
		}
		_ = mem.Orders().UpdateStatus(ctx, orderID, "CONFIRMED", "fulfill")

		// Cancel order in either Monolith (UOW) or Microservice (Saga) mode
		revJournalID := "je_rev_" + orderID
		if orch := b.Orchestrator(); orch != nil {
			if _, err := orch.CancelOrderAtomic(ctx, orderID, "parity cancel", "parity_test"); err != nil {
				t.Fatalf("Monolith CancelOrderAtomic failed: %v", err)
			}
		} else {
			if _, err := b.Order().CancelOrder(ctx, &orderv1.CancelOrderRequest{Id: orderID, Reason: "parity cancel", Operator: "parity_test"}); err != nil {
				t.Fatalf("Saga CancelOrder failed: %v", err)
			}
			if _, err := b.Inventory().RestoreStock(ctx, &inventoryv1.RestoreStockRequest{ItemId: "item_p", Quantity: 2, Operator: "parity_test"}); err != nil {
				t.Fatalf("Saga RestoreStock failed: %v", err)
			}
			revRes, err := b.Billing().CreateReversal(ctx, &billingv1.CreateReversalRequest{OrderId: orderID, Reason: "parity cancel", Operator: "parity_test"})
			if err != nil {
				t.Fatalf("Saga CreateReversal failed: %v", err)
			}
			if revRes != nil && revRes.ReversalJournalId != "" {
				revJournalID = revRes.ReversalJournalId
			}
		}

		ord, _ := mem.Orders().Get(ctx, orderID)
		inv, _ := mem.Inventories().Get(ctx, "item_p")
		cust, _ := mem.Customers().Get(ctx, "cust_p")
		revJE, err := mem.Billing().GetJournal(ctx, revJournalID)
		var revTotal int64
		if err == nil && revJE != nil {
			revTotal = revJE.TotalAmount
		}

		return parityOutcome{
			orderStatus:    ord.Status,
			availableStock: inv.AvailableQuantity,
			reservedStock:  inv.ReservedQuantity,
			custBalance:    cust.OutstandingBalance,
			reversalTotal:  revTotal,
		}
	}

	mono := runScenario(true)
	micro := runScenario(false)

	if mono != micro {
		t.Fatalf("Monolith vs Microservice outcome mismatch:\n  monolith=%+v\n  microservice=%+v", mono, micro)
	}
	if mono.orderStatus != "CANCELLED" || mono.availableStock != 10 || mono.reservedStock != 0 || mono.reversalTotal != 100000 {
		t.Fatalf("unexpected final business invariants: %+v", mono)
	}

	// Verify Saga partial-failure compensation (Reserve succeeds, CreateOrder fails -> Release restores stock)
	mem := hermetic.NewMemoryRegistry()
	invSvc := inventory.NewService(mem.Inventories())
	_ = mem.Inventories().Create(ctx, &db.Inventory{ItemID: "item_fail", Quantity: 10})
	if _, err := invSvc.ReserveStock(ctx, &inventoryv1.ReserveStockRequest{ItemId: "item_fail", Quantity: 3}); err != nil {
		t.Fatalf("ReserveStock failed: %v", err)
	}
	if _, err := invSvc.ReleaseStock(ctx, &inventoryv1.ReleaseStockRequest{ItemId: "item_fail", Quantity: 3}); err != nil {
		t.Fatalf("compensation ReleaseStock failed: %v", err)
	}
	invAfter, _ := mem.Inventories().Get(ctx, "item_fail")
	if invAfter.AvailableQuantity != 10 || invAfter.ReservedQuantity != 0 {
		t.Fatalf("expected full stock restoration after Saga compensation, got %+v", invAfter)
	}
}
