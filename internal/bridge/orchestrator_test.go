package bridge_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"grove/internal/bridge"
	"grove/internal/db"
	"grove/internal/hermetic"
	billingv1 "grove/kitex_gen/billing/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	orderv1 "grove/kitex_gen/order/v1"
	procurementv1 "grove/kitex_gen/procurement/v1"
	payrollv1 "grove/kitex_gen/payroll/v1"
	"grove/services/billing"
	"grove/services/inventory"
	"grove/services/order"
	"grove/services/payroll"
	"grove/services/procurement"
	"grove/services/product"
)

func TestOrchestrator_CancelOrderAtomic(t *testing.T) {
	ctx := context.Background()
	mem := hermetic.NewMemoryRegistry()

	prodSvc := product.NewService(mem.Items())
	invSvc := inventory.NewService(mem.Inventories(),
		inventory.WithTransactionRepo(mem.InventoryTransactions()),
		inventory.WithWarehouseRepo(mem.Warehouses()),
	)
	billSvc := billing.NewService(
		billing.WithRepository(mem.Billing()),
		billing.WithFinanceRepo(mem.Finance()),
		billing.WithCustomerRepo(mem.Customers()),
	)
	orderSvc := order.NewService(mem.Orders(), mem.Outbox())
	procSvc := procurement.NewService(mem.Procurement(),
		procurement.WithInventory(invSvc),
		procurement.WithBilling(billSvc),
	)
	paySvc := payroll.NewService(mem.Payroll(),
		payroll.WithBillingRepo(mem.Billing()),
	)

	b, err := bridge.NewBridge(bridge.Config{
		Mode:             bridge.ModeMonolith,
		UOW:              mem.UnitOfWork(),
		LocalProduct:     prodSvc,
		LocalInventory:   invSvc,
		LocalOrder:       orderSvc,
		LocalBilling:     billSvc,
		LocalProcurement: procSvc,
		LocalPayroll:     paySvc,
	})
	if err != nil {
		t.Fatalf("failed to create bridge: %v", err)
	}

	orch := b.Orchestrator()
	if orch == nil {
		t.Fatal("expected non-nil orchestrator")
	}

	// 1. Seed item & inventory
	itemID := "item_orch_test_01"
	_ = mem.Items().Create(ctx, &db.Item{
		ID:        itemID,
		SKU:       "SKU-ORCH-01",
		Name:      "Orchestrator Test Item",
		Price:     50000,
		CreatedAt: time.Now(),
		CreatedBy: "test",
		UpdatedAt: time.Now(),
		UpdatedBy: "test",
	})
	_ = mem.Inventories().Create(ctx, &db.Inventory{
		ItemID:               itemID,
		WarehouseID:          "wh_default",
		Quantity:             100,
		ReservedQuantity:     0,
		AvailableQuantity:    100,
		SafetyStockThreshold: 10,
		CreatedAt:            time.Now(),
		CreatedBy:            "test",
		UpdatedAt:            time.Now(),
		UpdatedBy:            "test",
	})

	// 2. Reserve stock, Create Order & Confirm
	_, err = b.Inventory().ReserveStock(ctx, &inventoryv1.ReserveStockRequest{
		ItemId:   itemID,
		Quantity: 2,
		Operator: "test",
	})
	if err != nil {
		t.Fatalf("failed to reserve stock: %v", err)
	}

	orderRes, err := b.Order().CreateOrder(ctx, &orderv1.CreateOrderRequest{
		CustomerId: "cust_orch_1",
		Items: []*orderv1.CreateOrderItemInput{
			{ItemId: itemID, Quantity: 2, UnitPrice: 50000},
		},
		Operator: "test",
	})
	if err != nil {
		t.Fatalf("failed to create order: %v", err)
	}
	orderID := orderRes.Order.Id

	// Deduct stock & create invoice to simulate confirmed state
	_, _ = b.Inventory().DeductStock(ctx, &inventoryv1.DeductStockRequest{
		ItemId:   itemID,
		Quantity: 2,
		OrderId:  orderID,
		Operator: "test",
	})
	_, _ = b.Billing().CreateInvoice(ctx, &billingv1.CreateInvoiceRequest{
		OrderId:        orderID,
		CustomerId:     "cust_orch_1",
		Amount:         100000,
		IdempotencyKey: "inv_ik_" + orderID,
	})
	_ = mem.Orders().UpdateStatus(ctx, orderID, "CONFIRMED", "test")

	invBefore, _ := mem.Inventories().Get(ctx, itemID)
	if invBefore.Quantity != 98 {
		t.Fatalf("expected quantity 98 before cancellation, got %d", invBefore.Quantity)
	}

	// 3. Execute CancelOrderAtomic (Order Cancel + Stock Restore + Reversal Journal)
	cancelRes, err := orch.CancelOrderAtomic(ctx, orderID, "Customer changed mind", "tester")
	if err != nil {
		t.Fatalf("CancelOrderAtomic failed: %v", err)
	}
	if cancelRes.Order.Status != "CANCELLED" {
		t.Fatalf("expected order status CANCELLED, got %s", cancelRes.Order.Status)
	}

	// 4. Invariant checks
	// A) Order status
	ordAfter, _ := mem.Orders().Get(ctx, orderID)
	if ordAfter.Status != "CANCELLED" {
		t.Fatalf("expected DB order status CANCELLED, got %s", ordAfter.Status)
	}

	// B) Stock restored
	invAfter, _ := mem.Inventories().Get(ctx, itemID)
	if invAfter.Quantity != 100 {
		t.Fatalf("expected stock restored to 100, got %d", invAfter.Quantity)
	}

	// C) Reversal journal entry created
	revJournal, err := mem.Billing().GetJournal(ctx, "je_rev_"+orderID)
	if err != nil || revJournal == nil {
		t.Fatalf("expected reversal journal je_rev_%s: %v", orderID, err)
	}
	if revJournal.TotalAmount != 100000 {
		t.Fatalf("expected reversal total 100000, got %d", revJournal.TotalAmount)
	}
}

func TestOrchestrator_ReceiveGoodsAtomic(t *testing.T) {
	ctx := context.Background()
	mem := hermetic.NewMemoryRegistry()

	prodSvc := product.NewService(mem.Items())
	invSvc := inventory.NewService(mem.Inventories(),
		inventory.WithTransactionRepo(mem.InventoryTransactions()),
		inventory.WithWarehouseRepo(mem.Warehouses()),
	)
	billSvc := billing.NewService(
		billing.WithRepository(mem.Billing()),
		billing.WithFinanceRepo(mem.Finance()),
		billing.WithCustomerRepo(mem.Customers()),
	)
	orderSvc := order.NewService(mem.Orders(), mem.Outbox())
	procSvc := procurement.NewService(mem.Procurement(),
		procurement.WithInventory(invSvc),
		procurement.WithBilling(billSvc),
	)
	paySvc := payroll.NewService(mem.Payroll(),
		payroll.WithBillingRepo(mem.Billing()),
	)

	b, _ := bridge.NewBridge(bridge.Config{
		Mode:             bridge.ModeMonolith,
		UOW:              mem.UnitOfWork(),
		LocalProduct:     prodSvc,
		LocalInventory:   invSvc,
		LocalOrder:       orderSvc,
		LocalBilling:     billSvc,
		LocalProcurement: procSvc,
		LocalPayroll:     paySvc,
	})
	orch := b.Orchestrator()

	itemID := "item_po_orch_01"
	_ = mem.Items().Create(ctx, &db.Item{
		ID:        itemID,
		SKU:       "SKU-PO-01",
		Name:      "Inbound PO Item",
		Price:     20000,
		CreatedAt: time.Now(),
		CreatedBy: "test",
		UpdatedAt: time.Now(),
		UpdatedBy: "test",
	})
	_ = mem.Inventories().Create(ctx, &db.Inventory{
		ItemID:      itemID,
		WarehouseID: "wh_default",
		Quantity:    10,
		CreatedAt:   time.Now(),
		CreatedBy:   "test",
		UpdatedAt:   time.Now(),
		UpdatedBy:   "test",
	})

	// Create PO
	poRes, err := b.Procurement().CreatePurchaseOrder(ctx, &procurementv1.CreatePurchaseOrderRequest{
		VendorId: "vnd_orch_1",
		Items: []*procurementv1.CreatePOItemRequest{
			{ItemId: itemID, Quantity: 50, UnitPrice: 15000},
		},
		Operator: "tester",
	})
	if err != nil {
		t.Fatalf("failed to create PO: %v", err)
	}
	poID := poRes.Order.Id

	// Approve PO
	_, err = b.Procurement().ApprovePurchaseOrder(ctx, &procurementv1.ApprovePurchaseOrderRequest{
		Id:       poID,
		Operator: "tester",
	})
	if err != nil {
		t.Fatalf("failed to approve PO: %v", err)
	}

	// ReceiveGoodsAtomic (Inbound stock + AP journal + Goods Receipt)
	rcvRes, err := orch.ReceiveGoodsAtomic(ctx, poID, "wh_default", "tester")
	if err != nil {
		t.Fatalf("ReceiveGoodsAtomic failed: %v", err)
	}
	if rcvRes.Order.Status != "RECEIVED" {
		t.Fatalf("expected PO status RECEIVED, got %s", rcvRes.Order.Status)
	}

	// Verify inventory increased (10 + 50 = 60)
	invAfter, _ := mem.Inventories().Get(ctx, itemID)
	if invAfter.Quantity != 60 {
		t.Fatalf("expected stock 60, got %d", invAfter.Quantity)
	}

	// Verify AP journal
	poJournal, err := mem.Billing().GetJournal(ctx, "je_po_"+poID)
	if err != nil || poJournal == nil {
		t.Fatalf("expected PO AP journal: %v", err)
	}
	if poJournal.TotalAmount != 750000 {
		t.Fatalf("expected AP total 750000, got %d", poJournal.TotalAmount)
	}
}

func TestOrchestrator_ApprovePayrollAtomic(t *testing.T) {
	ctx := context.Background()
	mem := hermetic.NewMemoryRegistry()

	prodSvc := product.NewService(mem.Items())
	invSvc := inventory.NewService(mem.Inventories())
	billSvc := billing.NewService(
		billing.WithRepository(mem.Billing()),
		billing.WithFinanceRepo(mem.Finance()),
		billing.WithCustomerRepo(mem.Customers()),
	)
	orderSvc := order.NewService(mem.Orders(), mem.Outbox())
	procSvc := procurement.NewService(mem.Procurement())
	paySvc := payroll.NewService(mem.Payroll(),
		payroll.WithBillingRepo(mem.Billing()),
	)

	b, _ := bridge.NewBridge(bridge.Config{
		Mode:             bridge.ModeMonolith,
		UOW:              mem.UnitOfWork(),
		LocalProduct:     prodSvc,
		LocalInventory:   invSvc,
		LocalOrder:       orderSvc,
		LocalBilling:     billSvc,
		LocalProcurement: procSvc,
		LocalPayroll:     paySvc,
	})
	orch := b.Orchestrator()

	// Create salary structure and payroll run
	empID := "emp_orch_01"
	_ = mem.Payroll().CreateSalaryStructure(ctx, &db.SalaryStructure{
		ID:         "sal_orch_01",
		EmployeeID: empID,
		BaseSalary: 4000000,
		Status:     "ACTIVE",
		CreatedBy:  "test",
		UpdatedBy:  "test",
	})

	runRes, err := b.Payroll().CreatePayrollRun(ctx, &payrollv1.CreatePayrollRunRequest{
		PeriodMonth: "2026-11",
		Operator:    "tester",
	})
	if err != nil {
		t.Fatalf("failed to create payroll run: %v", err)
	}
	runID := runRes.Run.Id

	// ApprovePayrollAtomic (Payroll Run status APPROVED + Withholding Tax Journal Entry)
	appRes, err := orch.ApprovePayrollAtomic(ctx, runID, "tester")
	if err != nil {
		t.Fatalf("ApprovePayrollAtomic failed: %v", err)
	}
	if appRes.Run.Status != "APPROVED" {
		t.Fatalf("expected run status APPROVED, got %s", appRes.Run.Status)
	}

	// Verify journal entry
	journalID := "je_payroll_" + runID
	journal, err := mem.Billing().GetJournal(ctx, journalID)
	if err != nil || journal == nil {
		t.Fatalf("expected payroll journal %s: %v", journalID, err)
	}
	if journal.TotalAmount != appRes.Run.TotalGross {
		t.Fatalf("expected journal total %d, got %d", appRes.Run.TotalGross, journal.TotalAmount)
	}
}

func TestOrchestrator_CreateOrderAtomic(t *testing.T) {
	ctx := context.Background()
	mem := hermetic.NewMemoryRegistry()

	prodSvc := product.NewService(mem.Items())
	invSvc := inventory.NewService(mem.Inventories(),
		inventory.WithTransactionRepo(mem.InventoryTransactions()),
		inventory.WithWarehouseRepo(mem.Warehouses()),
	)
	billSvc := billing.NewService(
		billing.WithRepository(mem.Billing()),
		billing.WithFinanceRepo(mem.Finance()),
		billing.WithCustomerRepo(mem.Customers()),
	)
	orderSvc := order.NewService(mem.Orders(), mem.Outbox())
	procSvc := procurement.NewService(mem.Procurement(),
		procurement.WithInventory(invSvc),
		procurement.WithBilling(billSvc),
	)
	paySvc := payroll.NewService(mem.Payroll(),
		payroll.WithBillingRepo(mem.Billing()),
	)

	b, err := bridge.NewBridge(bridge.Config{
		Mode:             bridge.ModeMonolith,
		UOW:              mem.UnitOfWork(),
		LocalProduct:     prodSvc,
		LocalInventory:   invSvc,
		LocalOrder:       orderSvc,
		LocalBilling:     billSvc,
		LocalProcurement: procSvc,
		LocalPayroll:     paySvc,
	})
	if err != nil {
		t.Fatalf("failed to create bridge: %v", err)
	}
	orch := b.Orchestrator()

	// Seed customer with credit limit 500,000 KRW
	_ = mem.Customers().Create(ctx, &db.Customer{
		ID:                 "cust_orch_01",
		Name:               "Test Corp",
		TaxID:              "123-45-67890",
		Tier:               "VIP",
		Status:             "ACTIVE",
		CreditLimit:        500000,
		OutstandingBalance: 100000,
	})

	// Seed item inventory
	_ = mem.Inventories().Create(ctx, &db.Inventory{
		ItemID:            "prod_orch_01",
		WarehouseID:       "wh_default",
		Quantity:          50,
		AvailableQuantity: 50,
	})

	// 1. Order exceeding credit limit -> Must fail
	_, err = orch.CreateOrderAtomic(ctx, &orderv1.CreateOrderRequest{
		CustomerId: "cust_orch_01",
		Items: []*orderv1.CreateOrderItemInput{
			{ItemId: "prod_orch_01", Quantity: 5, UnitPrice: 100000}, // 500,000 + 100,000 > 500,000
		},
		Operator: "tester",
	})
	if err == nil {
		t.Fatal("expected credit limit exceeded error")
	}

	// 2. Order exceeding stock -> Must fail
	_, err = orch.CreateOrderAtomic(ctx, &orderv1.CreateOrderRequest{
		CustomerId: "cust_orch_01",
		Items: []*orderv1.CreateOrderItemInput{
			{ItemId: "prod_orch_01", Quantity: 100, UnitPrice: 1000}, // 100 > 50 stock
		},
		Operator: "tester",
	})
	if err == nil {
		t.Fatal("expected stock shortage error")
	}

	// 3. Valid order -> Must succeed atomically
	orderRes, err := orch.CreateOrderAtomic(ctx, &orderv1.CreateOrderRequest{
		CustomerId: "cust_orch_01",
		Items: []*orderv1.CreateOrderItemInput{
			{ItemId: "prod_orch_01", Quantity: 2, UnitPrice: 50000}, // 100,000 KRW
		},
		Operator: "tester",
	})
	if err != nil || orderRes.Order == nil {
		t.Fatalf("CreateOrderAtomic failed: %v", err)
	}

	// Verify customer balance increased to 200,000 KRW
	cust, _ := mem.Customers().Get(ctx, "cust_orch_01")
	if cust.OutstandingBalance != 200000 {
		t.Errorf("expected customer balance 200000, got %d", cust.OutstandingBalance)
	}

	// Verify stock reserved
	inv, _ := mem.Inventories().Get(ctx, "prod_orch_01")
	if inv.ReservedQuantity != 2 {
		t.Errorf("expected reserved quantity 2, got %d", inv.ReservedQuantity)
	}
}

func TestOrchestrator_CancelOrderDirectInvoiceLookupAndErrorPropagation(t *testing.T) {
	ctx := context.Background()
	mem := hermetic.NewMemoryRegistry()

	prodSvc := product.NewService(mem.Items())
	invSvc := inventory.NewService(mem.Inventories(), inventory.WithTransactionRepo(mem.InventoryTransactions()))
	orderSvc := order.NewService(mem.Orders(), mem.Outbox())
	billSvc := billing.NewService(billing.WithRepository(mem.Billing()), billing.WithFinanceRepo(mem.Finance()), billing.WithCustomerRepo(mem.Customers()))

	b, err := bridge.NewBridge(bridge.Config{
		Mode:           bridge.ModeMonolith,
		UOW:            mem.UnitOfWork(),
		LocalProduct:   prodSvc,
		LocalInventory: invSvc,
		LocalOrder:     orderSvc,
		LocalBilling:   billSvc,
	})
	if err != nil {
		t.Fatalf("failed to create bridge: %v", err)
	}
	orch := b.Orchestrator()

	_ = mem.Items().Create(ctx, &db.Item{ID: "item_rev_01", SKU: "SKU-REV-01", Name: "Rev Item", Price: 10000})
	_ = mem.Inventories().Create(ctx, &db.Inventory{ItemID: "item_rev_01", Quantity: 10})

	// 1. Seed >100 unrelated invoices so a 100-row ListInvoices scan would miss the target invoice.
	for i := 0; i < 120; i++ {
		_ = mem.Billing().CreateInvoice(ctx, &db.Invoice{
			ID:      fmt.Sprintf("inv_noise_%03d", i),
			OrderID: fmt.Sprintf("ord_noise_%03d", i),
			Amount:  1000,
			Status:  "ISSUED",
		})
	}

	// 2. Create a confirmed order whose invoice exists without a journal (to verify error propagation)
	orderRes, err := b.Order().CreateOrder(ctx, &orderv1.CreateOrderRequest{
		CustomerId: "cust_rev_01",
		Items:      []*orderv1.CreateOrderItemInput{{ItemId: "item_rev_01", Quantity: 1, UnitPrice: 10000}},
		Operator:   "tester",
	})
	if err != nil {
		t.Fatalf("CreateOrder failed: %v", err)
	}
	ordID := orderRes.Order.Id
	_ = mem.Orders().UpdateStatus(ctx, ordID, "CONFIRMED", "tester")
	_ = mem.Billing().CreateInvoice(ctx, &db.Invoice{
		ID:      "inv_missing_je_" + ordID,
		OrderID: ordID,
		Amount:  10000,
		Status:  "ISSUED",
	})

	// 3. CancelOrderAtomic must find the invoice directly by order_id and propagate the missing-journal error (no silent swallow)
	if _, err := orch.CancelOrderAtomic(ctx, ordID, "missing journal check", "tester"); err == nil {
		t.Fatal("expected CancelOrderAtomic to fail and roll back when original journal is missing")
	}
}
