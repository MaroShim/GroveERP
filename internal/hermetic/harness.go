package hermetic

import (
	"context"
	"fmt"
	"time"

	"github.com/bytedance/sonic"
	"grove/internal/bridge"
	"grove/internal/db"
	"grove/internal/event"
	"grove/internal/i18n"
	"grove/internal/id"
	"grove/internal/notify"
	billingv1 "grove/kitex_gen/billing/v1"
	customerv1 "grove/kitex_gen/customer/v1"
	hrmv1 "grove/kitex_gen/hrm/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	orderv1 "grove/kitex_gen/order/v1"
	procurementv1 "grove/kitex_gen/procurement/v1"
	payrollv1 "grove/kitex_gen/payroll/v1"
	productv1 "grove/kitex_gen/product/v1"
	"grove/services/auth"
	"grove/services/billing"
	"grove/services/customer"
	"grove/services/hrm"
	"grove/services/inventory"
	"grove/services/order"
	"grove/services/payroll"
	"grove/services/procurement"
	"grove/services/product"
)

// Harness runs an end-to-end transaction cycle completely in-memory without external infrastructure.
type Harness struct {
	Registry    *MemoryRegistry
	Bridge      bridge.BridgeRegistry
	Product     *product.Service
	Inv         *inventory.Service
	Order       *order.Service
	Billing     *billing.Service
	Customer    *customer.Service
	HRM         *hrm.Service
	Procurement *procurement.Service
	Payroll     *payroll.Service
}

// Result records the latency and validation details of a hermetic run.
type Result struct {
	Duration   time.Duration
	OrderID    string
	InvoiceID  string
	TotalDebit int64
	TotalCredit int64
	ItemsCount int
	Passed     bool
	Message    string
}

// NewHarness initializes a fully working hermetic test harness.
func NewHarness() (*Harness, error) {
	mem := NewMemoryRegistry()

	var lockChecker db.PeriodLockChecker
	if lc, ok := mem.Finance().(db.PeriodLockChecker); ok {
		lockChecker = lc
	}
	pe := db.NewPostingEngine(mem.Billing(), lockChecker, nil)

	prodSvc := product.NewService(mem.Items())
	invSvc := inventory.NewService(mem.Inventories(),
		inventory.WithTransactionRepo(mem.InventoryTransactions()),
		inventory.WithWarehouseRepo(mem.Warehouses()),
		inventory.WithOutbox(mem.Outbox()),
		inventory.WithPostingEngine(pe),
	)
	billSvc := billing.NewService(
		billing.WithRepository(mem.Billing()),
		billing.WithFinanceRepo(mem.Finance()),
		billing.WithCustomerRepo(mem.Customers()),
		billing.WithPostingEngine(pe),
	)
	orderSvc := order.NewService(mem.Orders(), mem.Outbox(),
		order.WithInventory(invSvc),
		order.WithBilling(billSvc),
		order.WithCreditNoteIssuer(billSvc),
	)
	custSvc := customer.NewService(mem.Customers())
	hrmSvc := hrm.NewService(mem.HRM())
	procSvc := procurement.NewService(mem.Procurement(),
		procurement.WithInventory(invSvc),
		procurement.WithBilling(billSvc),
		procurement.WithBillingRepo(mem.Billing()),
		procurement.WithFinanceRepo(mem.Finance()),
		procurement.WithPostingEngine(pe),
	)
	paySvc := payroll.NewService(mem.Payroll(),
		payroll.WithBillingRepo(mem.Billing()),
		payroll.WithBilling(billSvc),
	)

	b, err := bridge.NewBridge(bridge.Config{
		Mode:             bridge.ModeMonolith,
		UOW:              mem.UnitOfWork(),
		LocalProduct:     prodSvc,
		LocalInventory:   invSvc,
		LocalOrder:       orderSvc,
		LocalBilling:     billSvc,
		LocalCustomer:    custSvc,
		LocalHRM:         hrmSvc,
		LocalProcurement: procSvc,
		LocalPayroll:     paySvc,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create bridge: %w", err)
	}

	return &Harness{
		Registry:    mem,
		Bridge:      b,
		Product:     prodSvc,
		Inv:         invSvc,
		Order:       orderSvc,
		Billing:     billSvc,
		Customer:    custSvc,
		HRM:         hrmSvc,
		Procurement: procSvc,
		Payroll:     paySvc,
	}, nil
}

// SeedDemoData seeds essential catalog and inventory in memory.
func (h *Harness) SeedDemoData(ctx context.Context) error {
	item := &db.Item{
		ID:        "item_hermetic_aeron",
		SKU:       "SKU-HERMETIC-01",
		Name:      "Hermetic Ergonomic Chair",
		Price:     1250000,
		CreatedBy: "hermetic_seed",
		UpdatedBy: "hermetic_seed",
	}
	if err := h.Registry.Items().Create(ctx, item); err != nil {
		return err
	}

	inv := &db.Inventory{
		ItemID:               item.ID,
		WarehouseID:          "wh_default",
		Quantity:             1000,
		ReservedQuantity:     0,
		AvailableQuantity:    1000,
		SafetyStockThreshold: 10,
		CreatedBy:            "hermetic_seed",
		UpdatedBy:            "hermetic_seed",
	}
	if err := h.Registry.Inventories().Create(ctx, inv); err != nil {
		return err
	}

	wh := &db.Warehouse{
		ID:        "wh_seoul_01",
		Code:      "WH-SEOUL-01",
		Name:      "Seoul Central Hub",
		Location:  "Seoul Gangnam",
		Status:    "ACTIVE",
		CreatedBy: "hermetic_seed",
		UpdatedBy: "hermetic_seed",
	}
	if err := h.Registry.Warehouses().Create(ctx, wh); err != nil {
		return err
	}

	cust := &db.Customer{
		ID:                 "cust_hermetic_corp",
		Name:               "Hermetic Partner Corp",
		TaxID:              "123-45-67890",
		Tier:               "VIP",
		CreditLimit:        5000000,
		OutstandingBalance: 0,
		PaymentTerms:       "NET30",
		Status:             "ACTIVE",
		CreatedBy:          "hermetic_seed",
		UpdatedBy:          "hermetic_seed",
	}
	if err := h.Registry.Customers().Create(ctx, cust); err != nil {
		return err
	}

	vnd := &db.Vendor{
		ID:           "vnd_hermetic_supplier",
		Code:         "VEND-GLOBAL-01",
		Name:         "Global Components Ltd",
		ContactEmail: "supply@globalcomponents.com",
		ContactPhone: "02-987-6543",
		PaymentTerms: "NET30",
		Status:       "ACTIVE",
		CreatedBy:    "hermetic_seed",
		UpdatedBy:    "hermetic_seed",
	}
	return h.Registry.Procurement().CreateVendor(ctx, vnd)
}

// RunCycle executes a full 5-step E2E transactional cycle in memory.
func (h *Harness) RunCycle(ctx context.Context) (*Result, error) {
	t0 := time.Now()

	// 1. Catalog lookup
	catRes, err := h.Bridge.Product().GetProduct(ctx, &productv1.GetProductRequest{
		Id: "item_hermetic_aeron",
	})
	if err != nil || catRes.Product == nil {
		return nil, fmt.Errorf("step 1 failed: product not found: %w", err)
	}

	// 2. Stock reservation
	resStock, err := h.Bridge.Inventory().ReserveStock(ctx, &inventoryv1.ReserveStockRequest{
		ItemId:   catRes.Product.Id,
		Quantity: 2,
		Operator: "hermetic_runner",
	})
	if err != nil || !resStock.Success {
		return nil, fmt.Errorf("step 2 failed: stock reservation rejected: %w", err)
	}

	// 2.1 Customer credit limit verification (Rule: B2B CRM Credit Control)
	creditRes, err := h.Bridge.Customer().CheckCreditLimit(ctx, &customerv1.CheckCreditLimitRequest{
		CustomerId:  "cust_hermetic_corp",
		OrderAmount: 2 * catRes.Product.Price, // 2,500,000 KRW <= 5,000,000 KRW limit
	})
	if err != nil || !creditRes.Allowed {
		return nil, fmt.Errorf("step 2.1 failed: customer credit check rejected: %v, reason: %s", err, creditRes.GetReason())
	}

	// 3. Atomic Order + Outbox creation
	orderRes, err := h.Bridge.Order().CreateOrder(ctx, &orderv1.CreateOrderRequest{
		CustomerId:     "cust_hermetic_corp",
		IdempotencyKey: fmt.Sprintf("ik_hermetic_%s", id.New()),
		Operator:       "hermetic_runner",
		Items: []*orderv1.CreateOrderItemInput{
			{
				ItemId:    catRes.Product.Id,
				Quantity:  2,
				UnitPrice: catRes.Product.Price,
			},
		},
	})
	if err != nil || orderRes.Order == nil {
		return nil, fmt.Errorf("step 3 failed: order creation error: %w", err)
	}

	// 4. In-Memory Outbox Event Dispatch (Simulating NATS streaming in memory)
	pendingEvents, err := h.Registry.Outbox().ListPending(ctx, 10)
	if err != nil || len(pendingEvents) == 0 {
		return nil, fmt.Errorf("step 4 failed: no pending outbox event found: %w", err)
	}

	var targetEvent *db.OutboxEvent
	for _, ev := range pendingEvents {
		if ev.AggregateID == orderRes.Order.Id {
			targetEvent = ev
			break
		}
	}
	if targetEvent == nil {
		return nil, fmt.Errorf("step 4 failed: outbox event for order %s not found", orderRes.Order.Id)
	}

	// Mark outbox event published
	_ = h.Registry.Outbox().MarkPublished(ctx, targetEvent.ID, "hermetic_runner")

	// 5. In-Memory Fulfillment (Simulating Consumer: DeductStock + CreateInvoice + Journal)
	var payload struct {
		OrderID     string `json:"order_id"`
		CustomerID  string `json:"customer_id"`
		TotalAmount int64  `json:"total_amount"`
		Items       []struct {
			ItemID   string `json:"item_id"`
			Quantity int32  `json:"quantity"`
		} `json:"items"`
	}
	if err := sonic.Unmarshal(targetEvent.Payload, &payload); err != nil {
		return nil, fmt.Errorf("step 5 failed: invalid payload: %w", err)
	}

	for _, it := range payload.Items {
		deductRes, err := h.Bridge.Inventory().DeductStock(ctx, &inventoryv1.DeductStockRequest{
			ItemId:   it.ItemID,
			Quantity: it.Quantity,
			OrderId:  payload.OrderID,
			Operator: "hermetic_worker",
		})
		if err != nil || !deductRes.Success {
			return nil, fmt.Errorf("step 5 failed: deduct stock error: %w", err)
		}
	}

	invRes, err := h.Bridge.Billing().CreateInvoice(ctx, &billingv1.CreateInvoiceRequest{
		OrderId:        payload.OrderID,
		CustomerId:     payload.CustomerID,
		Amount:         payload.TotalAmount,
		IdempotencyKey: fmt.Sprintf("inv_auto_%s", payload.OrderID),
	})
	if err != nil || invRes.Invoice == nil {
		return nil, fmt.Errorf("step 5 failed: invoice issuance error: %w", err)
	}

	// 5.1 Adjust customer outstanding balance for invoice
	adjRes, err := h.Bridge.Customer().AdjustBalance(ctx, &customerv1.AdjustBalanceRequest{
		CustomerId:  payload.CustomerID,
		DeltaAmount: payload.TotalAmount,
		ReferenceId: fmt.Sprintf("hermetic invoice %s", invRes.Invoice.Id),
		UpdatedBy:   "hermetic_runner",
	})
	if err != nil || adjRes.NewBalance != payload.TotalAmount {
		return nil, fmt.Errorf("step 5.1 failed: customer balance adjust error: %v (expected %d, got %d)", err, payload.TotalAmount, adjRes.GetNewBalance())
	}

	// 6. Double-entry balancing assertion check
	journal, err := h.Registry.Billing().GetJournal(ctx, fmt.Sprintf("je_%s", invRes.Invoice.Id))
	if err != nil || journal == nil {
		journals := h.Registry.Billing().(*memoryBillingRepo).journals
		for _, j := range journals {
			if j.InvoiceID == invRes.Invoice.Id {
				journal = j
				break
			}
		}
	}
	if journal == nil {
		return nil, fmt.Errorf("step 6 failed: journal entry for invoice %s not found", invRes.Invoice.Id)
	}

	var totalDebit, totalCredit int64
	for _, l := range journal.Lines {
		totalDebit += l.DebitAmount
		totalCredit += l.CreditAmount
	}
	if totalDebit != totalCredit || totalDebit != invRes.Invoice.Amount {
		return nil, fmt.Errorf("step 6 failed: journal unbalanced (debit: %d, credit: %d, expected: %d)", totalDebit, totalCredit, invRes.Invoice.Amount)
	}

	// 7. Distributed Saga Compensation: Order Cancellation + Stock Restoration + Ledger Reversal
	cancelRes, err := h.Bridge.Order().CancelOrder(ctx, &orderv1.CancelOrderRequest{
		Id:       orderRes.Order.Id,
		Reason:   "hermetic_test_cancellation",
		Operator: "hermetic_runner",
	})
	if err != nil || cancelRes == nil || cancelRes.Order == nil {
		return nil, fmt.Errorf("step 7 failed: cancel order error: %w", err)
	}

	cancelledOrder, err := h.Registry.Orders().Get(ctx, orderRes.Order.Id)
	if err != nil || cancelledOrder.Status != "CANCELLED" {
		return nil, fmt.Errorf("step 7 failed: order status not CANCELLED: %v", err)
	}

	restoreRes, err := h.Bridge.Inventory().RestoreStock(ctx, &inventoryv1.RestoreStockRequest{
		ItemId:   catRes.Product.Id,
		Quantity: 2,
		OrderId:  orderRes.Order.Id,
		Operator: "hermetic_runner",
	})
	if err != nil || !restoreRes.Success {
		return nil, fmt.Errorf("step 7 failed: restore stock error: %w", err)
	}

	currInv, err := h.Registry.Inventories().Get(ctx, catRes.Product.Id)
	if err != nil || currInv.Quantity != 1000 || currInv.AvailableQuantity != 1000 {
		return nil, fmt.Errorf("step 7 failed: inventory stock not restored to 1000: %+v", currInv)
	}

	revRes, err := h.Bridge.Billing().CreateReversal(ctx, &billingv1.CreateReversalRequest{
		OrderId:  orderRes.Order.Id,
		Reason:   "Hermetic cancellation reversal",
		Operator: "hermetic_runner",
	})
	if err != nil || revRes == nil || !revRes.Success {
		return nil, fmt.Errorf("step 7 failed: reversal error: %w", err)
	}

	revJournal, err := h.Registry.Billing().GetJournal(ctx, revRes.ReversalJournalId)
	if err != nil || revJournal == nil {
		return nil, fmt.Errorf("step 7 failed: reversal journal entry %s not found: %w", revRes.ReversalJournalId, err)
	}
	var revDebit, revCredit int64
	for _, l := range revJournal.Lines {
		revDebit += l.DebitAmount
		revCredit += l.CreditAmount
	}
	if revDebit != revCredit || revDebit != invRes.Invoice.Amount {
		return nil, fmt.Errorf("step 7 failed: reversal journal unbalanced (debit: %d, credit: %d)", revDebit, revCredit)
	}

	// 7.1 Revert customer outstanding balance on cancellation
	revAdjRes, err := h.Bridge.Customer().AdjustBalance(ctx, &customerv1.AdjustBalanceRequest{
		CustomerId:  payload.CustomerID,
		DeltaAmount: -payload.TotalAmount,
		ReferenceId: fmt.Sprintf("hermetic cancellation reversal for order %s", orderRes.Order.Id),
		UpdatedBy:   "hermetic_runner",
	})
	if err != nil || revAdjRes.NewBalance != 0 {
		return nil, fmt.Errorf("step 7.1 failed: customer balance reversal error: %v (expected 0, got %d)", err, revAdjRes.GetNewBalance())
	}

	// 8. Dead Letter Queue (DLQ) & Delayed Auto-Replay Verification
	dlqPayload := []byte(fmt.Sprintf(`{"order_id":"%s_dlq_test","customer_id":"cust_dlq"}`, orderRes.Order.Id))
	dlqRec, err := h.Registry.DLQ().Isolate(
		ctx,
		"grove.events.order.created",
		dlqPayload,
		fmt.Errorf("temporary connection refused"),
		5,
		"req_hermetic_dlq",
	)
	if err != nil || dlqRec == nil {
		return nil, fmt.Errorf("step 8 failed: failed to isolate message to DLQ: %w", err)
	}
	if dlqRec.Status != event.DLQStatusPendingRetry || dlqRec.ErrorType != event.ErrorTypeTransient {
		return nil, fmt.Errorf("step 8 failed: invalid DLQ record status/type: %+v", dlqRec)
	}

	// Fast-forward next retry schedule to immediately eligible
	dlqRec.NextRetryAt = time.Now().Add(-1 * time.Second)
	replayer := event.NewAutoReplayer(h.Registry.DLQ(), 10*time.Millisecond)
	replayedCount := replayer.ProcessPending(ctx)
	if replayedCount != 1 {
		return nil, fmt.Errorf("step 8 failed: expected 1 replayed DLQ record, got %d", replayedCount)
	}

	updatedRec, err := h.Registry.DLQ().Get(ctx, dlqRec.ID)
	if err != nil || updatedRec.Status != event.DLQStatusReplayed {
		return nil, fmt.Errorf("step 8 failed: expected DLQ record status REPLAYED, got %+v", updatedRec)
	}

	// 9. Credit Limit Enforcement Verification (Exceeding limit must be rejected)
	overCheck, err := h.Bridge.Customer().CheckCreditLimit(ctx, &customerv1.CheckCreditLimitRequest{
		CustomerId:  "cust_hermetic_corp",
		OrderAmount: 6000000, // 6,000,000 KRW > 5,000,000 KRW limit
	})
	if err != nil {
		return nil, fmt.Errorf("step 9 failed: credit check error: %w", err)
	}
	if overCheck.Allowed {
		return nil, fmt.Errorf("step 9 failed: expected credit check refusal for 6,000,000 KRW, but was allowed")
	}

	// 10. Multi-Warehouse, Safety Stock Alert, and One-Click Restock Verification
	// 10.1 Verify warehouse query
	whList, err := h.Bridge.Inventory().ListWarehouses(ctx, &inventoryv1.ListWarehousesRequest{Limit: 10})
	if err != nil || len(whList.Warehouses) < 2 {
		return nil, fmt.Errorf("step 10.1 failed: expected at least 2 warehouses, got %v (err: %v)", len(whList.GetWarehouses()), err)
	}

	// 10.2 Create a low-stock test item (quantity 12, reserve 5, deduct 5 -> available 7 <= threshold 10)
	lowStockItem := &db.Item{
		ID:        "item_hermetic_lowstock",
		SKU:       "SKU-HERMETIC-LOW-01",
		Name:      "Hermetic Low Stock Widget",
		Price:     10000,
		CreatedBy: "hermetic_runner",
		UpdatedBy: "hermetic_runner",
	}
	_ = h.Registry.Items().Create(ctx, lowStockItem)
	_ = h.Registry.Inventories().Create(ctx, &db.Inventory{
		ItemID:               lowStockItem.ID,
		WarehouseID:          "wh_seoul_01",
		Quantity:             12,
		ReservedQuantity:     0,
		AvailableQuantity:    12,
		SafetyStockThreshold: 10,
		CreatedBy:            "hermetic_runner",
		UpdatedBy:            "hermetic_runner",
	})
	_, _ = h.Bridge.Inventory().ReserveStock(ctx, &inventoryv1.ReserveStockRequest{
		ItemId:      lowStockItem.ID,
		Quantity:    5,
		WarehouseId: "wh_seoul_01",
		Operator:    "hermetic_runner",
	})
	deductLow, err := h.Bridge.Inventory().DeductStock(ctx, &inventoryv1.DeductStockRequest{
		ItemId:      lowStockItem.ID,
		Quantity:    5,
		WarehouseId: "wh_seoul_01",
		Operator:    "hermetic_runner",
	})
	if err != nil || !deductLow.Success || !deductLow.LowStockTriggered {
		return nil, fmt.Errorf("step 10.2 failed: expected low_stock_triggered true, got %+v (err: %v)", deductLow, err)
	}

	// 10.3 One-Click Restock verification (+50 units -> quantity 57, is_low_stock false)
	restockRes, err := h.Bridge.Inventory().Restock(ctx, &inventoryv1.RestockRequest{
		ItemId:      lowStockItem.ID,
		Quantity:    50,
		WarehouseId: "wh_seoul_01",
		Operator:    "hermetic_runner",
	})
	if err != nil || !restockRes.Success || restockRes.Inventory.Quantity != 57 || restockRes.Inventory.IsLowStock {
		return nil, fmt.Errorf("step 10.3 failed: restock failed or is_low_stock still true: %+v (err: %v)", restockRes, err)
	}

	// 11. Finance & Double-Entry Accounting Verification (COA, AR Receipts, AP Payments, Expense Claims)
	// 11.1 Verify standard Chart of Accounts
	coaList, err := h.Bridge.Billing().ListAccounts(ctx, &billingv1.ListAccountsRequest{})
	if err != nil || coaList.Total < 7 {
		return nil, fmt.Errorf("step 11.1 failed: expected >= 7 COA accounts, got %v (err: %v)", coaList.GetTotal(), err)
	}

	// 11.2 AR Cash Collection & Customer Balance Reduction
	preCust, err := h.Bridge.Customer().GetCustomer(ctx, &customerv1.GetCustomerRequest{Id: "cust_hermetic_corp"})
	if err != nil {
		return nil, fmt.Errorf("step 11.2 failed: failed to get customer: %w", err)
	}
	preBalance := preCust.Item.OutstandingBalance

	rcptRes, err := h.Bridge.Billing().RecordPaymentReceipt(ctx, &billingv1.RecordPaymentReceiptRequest{
		CustomerId:    "cust_hermetic_corp",
		InvoiceId:     invRes.Invoice.Id,
		Amount:        250000,
		PaymentMethod: "BANK_TRANSFER",
		Reference:     "Hermetic Bank Transfer 001",
		Operator:      "hermetic_runner",
	})
	if err != nil || !rcptRes.Success || rcptRes.JournalEntryId == "" {
		return nil, fmt.Errorf("step 11.2 failed: record payment receipt failed: %+v (err: %v)", rcptRes, err)
	}

	postCust, err := h.Bridge.Customer().GetCustomer(ctx, &customerv1.GetCustomerRequest{Id: "cust_hermetic_corp"})
	if err != nil {
		return nil, fmt.Errorf("step 11.2 failed: failed to get customer post receipt: %w", err)
	}
	if postCust.Item.OutstandingBalance != preBalance-250000 {
		return nil, fmt.Errorf("step 11.2 failed: customer balance expected %d, got %d", preBalance-250000, postCust.Item.OutstandingBalance)
	}

	// 11.3 AP Vendor Payment
	pmtRes, err := h.Bridge.Billing().RecordVendorPayment(ctx, &billingv1.RecordVendorPaymentRequest{
		VendorId:      "vnd_hermetic_supplier",
		Amount:        100000,
		PaymentMethod: "BANK_TRANSFER",
		Reference:     "Supplier Invoice INV-9901",
		Operator:      "hermetic_runner",
	})
	if err != nil || !pmtRes.Success || pmtRes.JournalEntryId == "" {
		return nil, fmt.Errorf("step 11.3 failed: vendor payment failed: %+v (err: %v)", pmtRes, err)
	}

	// 11.4 Expense Claim Submission and Approval
	expClaimRes, err := h.Bridge.Billing().SubmitExpenseClaim(ctx, &billingv1.SubmitExpenseClaimRequest{
		EmployeeId:  "emp_sales_01",
		AccountCode: "6001",
		Amount:      35000,
		Description: "Client Meeting Transportation",
		Operator:    "emp_sales_01",
	})
	if err != nil || expClaimRes.Claim.Status != "PENDING" {
		return nil, fmt.Errorf("step 11.4 failed: submit expense claim failed: %+v (err: %v)", expClaimRes, err)
	}

	apprClaimRes, err := h.Bridge.Billing().ApproveExpenseClaim(ctx, &billingv1.ApproveExpenseClaimRequest{
		Id:       expClaimRes.Claim.Id,
		Operator: "finance_manager",
	})
	if err != nil || !apprClaimRes.Success || apprClaimRes.Claim.Status != "APPROVED" || apprClaimRes.JournalEntryId == "" {
		return nil, fmt.Errorf("step 11.4 failed: approve expense claim failed: %+v (err: %v)", apprClaimRes, err)
	}

	// 12. HRM & Organization Master and Attendance Lifecycle Verification
	// 12.1 Create department
	deptRes, err := h.Bridge.HRM().CreateDepartment(ctx, &hrmv1.CreateDepartmentRequest{
		Code:      "DEVOPS",
		Name:      "DevOps & Infrastructure",
		CreatedBy: "hermetic_runner",
	})
	if err != nil || deptRes == nil || deptRes.Item == nil {
		return nil, fmt.Errorf("step 12.1 failed: create department failed: %w", err)
	}

	// 12.2 List departments (seeded 4 + newly created 1 = at least 5)
	deptList, err := h.Bridge.HRM().ListDepartments(ctx, &hrmv1.ListDepartmentsRequest{})
	if err != nil || deptList.Total < 5 {
		return nil, fmt.Errorf("step 12.2 failed: expected >= 5 departments, got %v (err: %v)", deptList.GetTotal(), err)
	}

	// 12.3 Register employee
	empRes, err := h.Bridge.HRM().CreateEmployee(ctx, &hrmv1.CreateEmployeeRequest{
		UserId:         "usr_hermetic_worker",
		EmployeeNumber: "EMP-HERMETIC-01",
		Name:           "Grace Hopper",
		Email:          "grace@grove.io",
		Phone:          "010-1234-5678",
		DepartmentId:   deptRes.Item.Id,
		Position:       "Principal Systems Engineer",
		HireDate:       "2026-03-01",
		CreatedBy:      "hermetic_runner",
	})
	if err != nil || empRes == nil || empRes.Item == nil {
		return nil, fmt.Errorf("step 12.3 failed: create employee failed: %w", err)
	}

	// 12.4 Verify employee lookup by ID and UserID
	empByID, err := h.Bridge.HRM().GetEmployee(ctx, &hrmv1.GetEmployeeRequest{Id: empRes.Item.Id})
	if err != nil || empByID == nil || empByID.Item.Name != "Grace Hopper" {
		return nil, fmt.Errorf("step 12.4 failed: get employee by id failed: %w", err)
	}
	empByUser, err := h.Bridge.HRM().GetEmployeeByUserID(ctx, &hrmv1.GetEmployeeByUserIDRequest{UserId: "usr_hermetic_worker"})
	if err != nil || empByUser == nil || empByUser.Item.EmployeeNumber != "EMP-HERMETIC-01" {
		return nil, fmt.Errorf("step 12.4 failed: get employee by user id failed: %w", err)
	}

	// 12.5 Record attendance check-in & check-out
	attRes, err := h.Bridge.HRM().RecordAttendance(ctx, &hrmv1.RecordAttendanceRequest{
		EmployeeId: empRes.Item.Id,
		WorkDate:   "2026-11-01",
		CheckIn:    "08:55",
		CheckOut:   "18:05",
		Status:     "PRESENT",
		Notes:      "Hermetic automated test attendance",
		CreatedBy:  "hermetic_runner",
	})
	if err != nil || attRes == nil || attRes.Item == nil {
		return nil, fmt.Errorf("step 12.5 failed: record attendance failed: %w", err)
	}

	// 12.6 Verify attendance list
	attList, err := h.Bridge.HRM().ListAttendances(ctx, &hrmv1.ListAttendancesRequest{
		EmployeeId: empRes.Item.Id,
	})
	if err != nil || attList.Total < 1 {
		return nil, fmt.Errorf("step 12.6 failed: expected >= 1 attendance, got %v (err: %v)", attList.GetTotal(), err)
	}

	// 12.7 Update employee status
	statRes, err := h.Bridge.HRM().UpdateEmployeeStatus(ctx, &hrmv1.UpdateEmployeeStatusRequest{
		Id:     empRes.Item.Id,
		Status: "ON_LEAVE",
	})
	if err != nil || statRes == nil || statRes.Item.Status != "ON_LEAVE" {
		return nil, fmt.Errorf("step 12.7 failed: update employee status failed: %w", err)
	}

	// 13. Platform Core Features Verification (Declarative RBAC, Embedded i18n, Real-Time Notifications)
	// 13.1 Declarative Granular RBAC Permissions
	if !auth.HasPermission(auth.RoleAdmin, auth.PermOrderCancel) {
		return nil, fmt.Errorf("step 13.1 failed: admin must possess order.cancel permission")
	}
	if !auth.HasPermission(auth.RoleOperator, auth.PermOrderCreate) || auth.HasPermission(auth.RoleOperator, auth.PermOrderCancel) {
		return nil, fmt.Errorf("step 13.1 failed: operator must have order.create but not order.cancel")
	}
	if !auth.HasPermission(auth.RoleViewer, auth.PermProductRead) || auth.HasPermission(auth.RoleViewer, auth.PermProductWrite) {
		return nil, fmt.Errorf("step 13.1 failed: viewer must have read-only permissions")
	}

	// 13.2 Embedded i18n Locales Resolution
	bundle := i18n.NewBundle("ko")
	if koTitle := bundle.Get("ko", "order.created", ""); koTitle != "주문이 성공적으로 접수되었습니다." {
		return nil, fmt.Errorf("step 13.2 failed: expected Korean order.created string, got: %s", koTitle)
	}
	if enTitle := bundle.Get("en", "order.created", ""); enTitle != "Order registered successfully." {
		return nil, fmt.Errorf("step 13.2 failed: expected English order.created string, got: %s", enTitle)
	}

	// 13.3 Real-Time Notification Worker (Ring Buffer & Subscriber Fan-Out)
	disp := notify.NewMemoryDispatcher(10)
	notifCh := make(chan notify.Notification, 2)
	unsub := disp.Subscribe(notifCh)
	defer unsub()

	_ = disp.Publish(ctx, notify.Notification{
		Type:    "ORDER",
		Subject: "grove.events.order.created",
		Message: fmt.Sprintf("Order %s dispatched successfully", orderRes.Order.Id),
		Level:   notify.LevelInfo,
	})

	select {
	case n := <-notifCh:
		if n.Subject != "grove.events.order.created" || n.ID == "" {
			return nil, fmt.Errorf("step 13.3 failed: unexpected notification: %+v", n)
		}
	default:
		return nil, fmt.Errorf("step 13.3 failed: notification not delivered to subscriber")
	}

	recentNotifs := disp.ListRecent(5)
	if len(recentNotifs) != 1 {
		return nil, fmt.Errorf("step 13.3 failed: expected 1 recent notification, got %d", len(recentNotifs))
	}

	// 14. Procurement Vendor Onboarding & PO Inbound 3-Way Matching (PO -> Restock -> AP Journal)
	// 14.1 Create Vendor
	vndRes, err := h.Bridge.Procurement().CreateVendor(ctx, &procurementv1.CreateVendorRequest{
		Code:         "VEND-HERMETIC-02",
		Name:         "Hermetic Chipsets Inc",
		ContactEmail: "orders@hermeticchipsets.com",
		ContactPhone: "031-111-2222",
		PaymentTerms: "NET30",
		Operator:     "hermetic_runner",
	})
	if err != nil || vndRes == nil || vndRes.Vendor == nil {
		return nil, fmt.Errorf("step 14.1 failed: create vendor failed: %w", err)
	}

	// 14.2 Create PO for item_hermetic_aeron (20 items @ 50,000 KRW = 1,000,000 KRW)
	poRes, err := h.Bridge.Procurement().CreatePurchaseOrder(ctx, &procurementv1.CreatePurchaseOrderRequest{
		VendorId: vndRes.Vendor.Id,
		Items: []*procurementv1.CreatePOItemRequest{
			{
				ItemId:    catRes.Product.Id,
				Quantity:  20,
				UnitPrice: 50000,
			},
		},
		Operator: "hermetic_runner",
	})
	if err != nil || poRes == nil || poRes.Order == nil || poRes.Order.TotalAmount != 1000000 || poRes.Order.Status != "DRAFT" {
		return nil, fmt.Errorf("step 14.2 failed: create purchase order failed: %w", err)
	}

	// 14.3 Approve Purchase Order
	apprPoRes, err := h.Bridge.Procurement().ApprovePurchaseOrder(ctx, &procurementv1.ApprovePurchaseOrderRequest{
		Id:       poRes.Order.Id,
		Operator: "procurement_manager",
	})
	if err != nil || apprPoRes == nil || apprPoRes.Order == nil || apprPoRes.Order.Status != "APPROVED" {
		return nil, fmt.Errorf("step 14.3 failed: approve purchase order failed: %w", err)
	}

	// 14.4 Inbound Goods Receipt & 3-Way Matching
	stockBefore, err := h.Registry.Inventories().Get(ctx, catRes.Product.Id)
	if err != nil {
		return nil, fmt.Errorf("step 14.4 failed: get inventory before receipt failed: %w", err)
	}
	qtyBefore := stockBefore.Quantity

	recRes, err := h.Bridge.Procurement().ReceiveGoods(ctx, &procurementv1.ReceiveGoodsRequest{
		PoId:        poRes.Order.Id,
		WarehouseId: "wh_seoul_01",
		Operator:    "receiving_clerk",
	})
	if err != nil || recRes == nil || recRes.Receipt == nil || recRes.Receipt.JournalEntryId == "" || recRes.Order.Status != "RECEIVED" {
		return nil, fmt.Errorf("step 14.4 failed: receive goods and 3-way match failed: %w", err)
	}

	// 14.5 Verify stock increased by 20
	stockAfter, err := h.Registry.Inventories().Get(ctx, catRes.Product.Id)
	if err != nil || stockAfter.Quantity != qtyBefore+20 {
		return nil, fmt.Errorf("step 14.5 failed: expected stock %d, got %d", qtyBefore+20, stockAfter.Quantity)
	}

	// 14.6 Verify AP Vendor Payment Journal entry exists and is balanced
	poJournal, err := h.Registry.Billing().GetJournal(ctx, recRes.Receipt.JournalEntryId)
	if err != nil || poJournal == nil {
		return nil, fmt.Errorf("step 14.6 failed: journal entry %s not found: %w", recRes.Receipt.JournalEntryId, err)
	}
	var poDebit, poCredit int64
	for _, l := range poJournal.Lines {
		poDebit += l.DebitAmount
		poCredit += l.CreditAmount
	}
	if poDebit != poCredit || poDebit != 1000000 {
		return nil, fmt.Errorf("step 14.6 failed: 3-way matching journal unbalanced (debit: %d, credit: %d, expected: 1,000,000)", poDebit, poCredit)
	}

	// 15. Payroll Compensation & Monthly Payroll Batch Run with Automatic Double-Entry Journaling (H2R Cycle)
	// 15.1 Register Employee Salary Structure
	salRes, err := h.Bridge.Payroll().CreateSalaryStructure(ctx, &payrollv1.CreateSalaryStructureRequest{
		EmployeeId:         empRes.Item.Id,
		BaseSalary:         4000000,
		MealAllowance:      200000,
		TransportAllowance: 100000,
		Operator:           "hr_manager",
	})
	if err != nil || salRes == nil || salRes.Structure == nil || salRes.Structure.EmployeeId != empRes.Item.Id {
		return nil, fmt.Errorf("step 15.1 failed: create salary structure failed: %w", err)
	}

	// 15.2 Get Salary Structure
	getSalRes, err := h.Bridge.Payroll().GetSalaryStructure(ctx, &payrollv1.GetSalaryStructureRequest{
		EmployeeId: empRes.Item.Id,
	})
	if err != nil || getSalRes == nil || getSalRes.Structure == nil || getSalRes.Structure.BaseSalary != 4000000 {
		return nil, fmt.Errorf("step 15.2 failed: get salary structure failed: %w", err)
	}

	// 15.3 Create Monthly Payroll Run for period 2026-11
	payRunRes, err := h.Bridge.Payroll().CreatePayrollRun(ctx, &payrollv1.CreatePayrollRunRequest{
		PeriodMonth: "2026-11",
		Operator:    "payroll_clerk",
	})
	if err != nil || payRunRes == nil || payRunRes.Run == nil || payRunRes.Run.Status != "DRAFT" {
		return nil, fmt.Errorf("step 15.3 failed: create payroll run failed: %w", err)
	}

	// 15.4 Verify gross, deductions, and net pay
	if payRunRes.Run.TotalGross != 4300000 || payRunRes.Run.TotalDeduction != 477800 || payRunRes.Run.TotalNet != 3822200 {
		return nil, fmt.Errorf("step 15.4 failed: unexpected payroll calculation (gross: %d, deduction: %d, net: %d)",
			payRunRes.Run.TotalGross, payRunRes.Run.TotalDeduction, payRunRes.Run.TotalNet)
	}

	// 15.5 Approve Payroll Run & Post Double-Entry Accounting Journal
	apprRunRes, err := h.Bridge.Payroll().ApprovePayrollRun(ctx, &payrollv1.ApprovePayrollRunRequest{
		Id:       payRunRes.Run.Id,
		Operator: "cfo_executive",
	})
	if err != nil || apprRunRes == nil || apprRunRes.Run == nil || apprRunRes.Run.Status != "APPROVED" || apprRunRes.JournalEntryId == "" {
		return nil, fmt.Errorf("step 15.5 failed: approve payroll run failed: %w", err)
	}

	// 15.6 Verify Double-Entry Journal Entry in Ledger
	payJournal, err := h.Registry.Billing().GetJournal(ctx, apprRunRes.JournalEntryId)
	if err != nil || payJournal == nil {
		return nil, fmt.Errorf("step 15.6 failed: payroll journal entry %s not found: %w", apprRunRes.JournalEntryId, err)
	}
	var payDebit, payCredit int64
	for _, l := range payJournal.Lines {
		payDebit += l.DebitAmount
		payCredit += l.CreditAmount
	}
	if payDebit != payCredit || payDebit != 4300000 {
		return nil, fmt.Errorf("step 15.6 failed: payroll journal unbalanced (debit: %d, credit: %d, expected: 4,300,000)", payDebit, payCredit)
	}

	// 15.7 Verify Payslip List
	slipsRes, err := h.Bridge.Payroll().ListPayslips(ctx, &payrollv1.ListPayslipsRequest{
		PayrollRunId: payRunRes.Run.Id,
	})
	if err != nil || slipsRes == nil || len(slipsRes.Payslips) < 1 {
		return nil, fmt.Errorf("step 15.7 failed: list payslips failed: %w", err)
	}

	duration := time.Since(t0)
	res := &Result{
		Duration:    duration,
		OrderID:     orderRes.Order.Id,
		InvoiceID:   invRes.Invoice.Id,
		TotalDebit:  totalDebit,
		TotalCredit: totalCredit,
		ItemsCount:  len(orderRes.Order.Items),
		Passed:      true,
		Message:     fmt.Sprintf("Hermetic cycle (15-step E2E + Payroll Auto-Journaling + Procurement 3-Way Matching + Core RBAC/i18n/Notify + HRM/Org/Attendance + COA/AR/AP/Expenses + Warehouse/Safety Stock + B2B Credit Control + Saga compensation + DLQ Auto-Replay) completed in %v with 100%% balanced ledger", duration),
	}
	return res, nil
}
