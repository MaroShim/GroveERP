package hermetic

import (
	"context"
	"errors"
	"testing"

	"grove/internal/db"
	"grove/services/billing"
	"grove/services/procurement"
	billingv1 "grove/kitex_gen/billing/v1"
	customerv1 "grove/kitex_gen/customer/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	orderv1 "grove/kitex_gen/order/v1"
	procurementv1 "grove/kitex_gen/procurement/v1"
)

type staticPeriodLockChecker struct {
	closed bool
}

func (c staticPeriodLockChecker) IsPeriodClosed(ctx context.Context, companyID, fiscalPeriod string) (bool, error) {
	return c.closed, nil
}

func setupPhase1Harness(t *testing.T) *Harness {
	t.Helper()
	h, err := NewHarness()
	if err != nil {
		t.Fatalf("NewHarness failed: %v", err)
	}
	if err := h.SeedDemoData(context.Background()); err != nil {
		t.Fatalf("SeedDemoData failed: %v", err)
	}
	return h
}

// Scenario 01 (O2C): Partial Fulfillment & Backorder
func TestPhase1_Scenario01_PartialFulfillmentAndBackorder(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	// Seeded item_hermetic_aeron has 50 available, unit price 1,250,000. Reserve 10 for order.
	res, err := h.Bridge.Inventory().ReserveStock(ctx, &inventoryv1.ReserveStockRequest{
		ItemId:   "item_hermetic_aeron",
		Quantity: 10,
		Operator: "tester",
	})
	if err != nil || !res.Success {
		t.Fatalf("ReserveStock(10) failed: %v", err)
	}

	ordRes, err := h.Bridge.Order().CreateOrder(ctx, &orderv1.CreateOrderRequest{
		CustomerId:     "cust_hermetic_corp",
		IdempotencyKey: "ik_s01_order_1",
		Operator:       "tester",
		Items: []*orderv1.CreateOrderItemInput{
			{ItemId: "item_hermetic_aeron", Quantity: 10, UnitPrice: 1250000},
		},
	})
	if err != nil || ordRes.Order == nil {
		t.Fatalf("CreateOrder(10) failed: %v", err)
	}
	orderID := ordRes.Order.Id

	// Boundary checks before fulfillment
	if _, err := h.Order.FulfillOrderPartial(ctx, orderID, "item_hermetic_aeron", 0, "ship_0", "tester"); !errors.Is(err, db.ErrInvalidFulfillmentQty) {
		t.Fatalf("expected ErrInvalidFulfillmentQty for qty=0, got %v", err)
	}
	if _, err := h.Order.FulfillOrderPartial(ctx, orderID, "item_hermetic_aeron", 11, "ship_11", "tester"); !errors.Is(err, db.ErrOverFulfillment) {
		t.Fatalf("expected ErrOverFulfillment for qty=11, got %v", err)
	}

	// 1st partial shipment: 6 of 10
	part1, err := h.Order.FulfillOrderPartial(ctx, orderID, "item_hermetic_aeron", 6, "ship_1", "tester")
	if err != nil {
		t.Fatalf("FulfillOrderPartial(6) failed: %v", err)
	}
	if part1.OrderStatus != "PARTIALLY_FULFILLED" {
		t.Fatalf("expected PARTIALLY_FULFILLED, got %s", part1.OrderStatus)
	}
	if part1.ShippedAmount != 6*1250000 {
		t.Fatalf("expected shipped amount %d, got %d", 6*1250000, part1.ShippedAmount)
	}
	if part1.Invoice == nil || part1.Invoice.Amount != 6*1250000 {
		t.Fatalf("expected partial invoice of %d, got %+v", 6*1250000, part1.Invoice)
	}

	invAfter1, err := h.Registry.Inventories().Get(ctx, "item_hermetic_aeron")
	if err != nil {
		t.Fatalf("Get inventory failed: %v", err)
	}
	if invAfter1.ReservedQuantity != 4 || invAfter1.Quantity != 994 || invAfter1.AvailableQuantity != 990 {
		t.Fatalf("expected qty=994 reserved=4 available=990, got qty=%d reserved=%d available=%d",
			invAfter1.Quantity, invAfter1.ReservedQuantity, invAfter1.AvailableQuantity)
	}

	// Over-fulfillment on remaining backorder (4 remaining, attempt 5)
	if _, err := h.Order.FulfillOrderPartial(ctx, orderID, "item_hermetic_aeron", 5, "ship_over", "tester"); !errors.Is(err, db.ErrOverFulfillment) {
		t.Fatalf("expected ErrOverFulfillment on remaining 4, got %v", err)
	}

	// 2nd shipment: remaining 4 -> FULFILLED
	part2, err := h.Order.FulfillOrderPartial(ctx, orderID, "item_hermetic_aeron", 4, "ship_2", "tester")
	if err != nil {
		t.Fatalf("FulfillOrderPartial(4) failed: %v", err)
	}
	if part2.OrderStatus != "FULFILLED" {
		t.Fatalf("expected FULFILLED, got %s", part2.OrderStatus)
	}
	invAfter2, _ := h.Registry.Inventories().Get(ctx, "item_hermetic_aeron")
	if invAfter2.ReservedQuantity != 0 || invAfter2.Quantity != 990 {
		t.Fatalf("expected reserved=0 qty=990, got reserved=%d qty=%d", invAfter2.ReservedQuantity, invAfter2.Quantity)
	}

	// Cancelled order cannot be fulfilled
	_, err = h.Order.CancelOrder(ctx, &orderv1.CancelOrderRequest{Id: orderID, Reason: "test", Operator: "tester"})
	if err != nil {
		t.Fatalf("CancelOrder failed: %v", err)
	}
	if _, err := h.Order.FulfillOrderPartial(ctx, orderID, "item_hermetic_aeron", 1, "ship_cancel", "tester"); err == nil {
		t.Fatal("expected error fulfilling cancelled order")
	}
}

// Scenario 02 (O2C): Partial Payment Receipt & Credit Hold
func TestPhase1_Scenario02_PartialPaymentAndCreditHold(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	// Customer cust_hermetic_corp has CreditLimit = 5,000,000, OutstandingBalance = 0.
	// Issue invoice for 3,000,000 (increases OutstandingBalance to 3,000,000).
	invRes, err := h.Billing.CreateInvoice(ctx, &billingv1.CreateInvoiceRequest{
		OrderId:        "ord_s02_1",
		CustomerId:     "cust_hermetic_corp",
		Amount:         3000000,
		IdempotencyKey: "ik_s02_inv_1",
	})
	if err != nil || invRes.Invoice == nil {
		t.Fatalf("CreateInvoice failed: %v", err)
	}
	invID := invRes.Invoice.Id
	if _, err := h.Registry.Customers().AdjustBalance(ctx, "cust_hermetic_corp", 3000000, "tester"); err != nil {
		t.Fatalf("AdjustBalance failed: %v", err)
	}

	// Boundary: zero/negative payment rejected
	if _, err := h.Billing.RecordPaymentReceipt(ctx, &billingv1.RecordPaymentReceiptRequest{
		CustomerId: "cust_hermetic_corp", InvoiceId: invID, Amount: 0,
	}); err == nil {
		t.Fatal("expected error for zero payment amount")
	}

	// Partial payment: 1,000,000 -> PARTIALLY_PAID, balance becomes 2,000,000
	rcpt1, err := h.Billing.RecordPaymentReceipt(ctx, &billingv1.RecordPaymentReceiptRequest{
		CustomerId:    "cust_hermetic_corp",
		InvoiceId:     invID,
		Amount:        1000000,
		PaymentMethod: "BANK_TRANSFER",
		Reference:     "PART-1",
		Operator:      "tester",
	})
	if err != nil || !rcpt1.Success {
		t.Fatalf("partial RecordPaymentReceipt failed: %v", err)
	}

	invAfter1, _ := h.Registry.Billing().GetInvoice(ctx, invID)
	if invAfter1.Status != "PARTIALLY_PAID" || invAfter1.PaidAmount != 1000000 {
		t.Fatalf("expected PARTIALLY_PAID with paid_amount=1000000, got status=%s paid=%d", invAfter1.Status, invAfter1.PaidAmount)
	}
	custAfter1, _ := h.Registry.Customers().Get(ctx, "cust_hermetic_corp")
	if custAfter1.OutstandingBalance != 2000000 {
		t.Fatalf("expected outstanding_balance=2000000, got %d", custAfter1.OutstandingBalance)
	}

	// Credit Hold check: new order 3,500,000 + 2,000,000 = 5,500,000 > 5,000,000 -> blocked!
	creditBlocked, err := h.Bridge.Customer().CheckCreditLimit(ctx, &customerv1.CheckCreditLimitRequest{
		CustomerId:  "cust_hermetic_corp",
		OrderAmount: 3500000,
	})
	if err != nil {
		t.Fatalf("CheckCreditLimit error: %v", err)
	}
	if creditBlocked.Allowed {
		t.Fatalf("expected Credit Hold rejection for 2,000,000 + 3,500,000 > 5,000,000")
	}

	// Boundary: over-payment (2,500,000 on 2,000,000 remaining) must fail with ErrOverPayment
	if _, err := h.Billing.RecordPaymentReceipt(ctx, &billingv1.RecordPaymentReceiptRequest{
		CustomerId: "cust_hermetic_corp", InvoiceId: invID, Amount: 2500000,
	}); !errors.Is(err, db.ErrOverPayment) {
		t.Fatalf("expected ErrOverPayment, got %v", err)
	}

	// Pay remaining 2,000,000 -> PAID, balance = 0
	if _, err := h.Billing.RecordPaymentReceipt(ctx, &billingv1.RecordPaymentReceiptRequest{
		CustomerId: "cust_hermetic_corp", InvoiceId: invID, Amount: 2000000, Reference: "PART-2",
	}); err != nil {
		t.Fatalf("final payment failed: %v", err)
	}
	invAfter2, _ := h.Registry.Billing().GetInvoice(ctx, invID)
	if invAfter2.Status != "PAID" || invAfter2.PaidAmount != 3000000 {
		t.Fatalf("expected PAID with paid_amount=3000000, got status=%s paid=%d", invAfter2.Status, invAfter2.PaidAmount)
	}
	custAfter2, _ := h.Registry.Customers().Get(ctx, "cust_hermetic_corp")
	if custAfter2.OutstandingBalance != 0 {
		t.Fatalf("expected outstanding_balance=0, got %d", custAfter2.OutstandingBalance)
	}

	// Credit check now allows 3,500,000 order
	creditAllowed, err := h.Bridge.Customer().CheckCreditLimit(ctx, &customerv1.CheckCreditLimitRequest{
		CustomerId:  "cust_hermetic_corp",
		OrderAmount: 3500000,
	})
	if err != nil || !creditAllowed.Allowed {
		t.Fatalf("expected credit check to pass after full payment, err=%v allowed=%v", err, creditAllowed.GetAllowed())
	}
}

// Scenario 03 (O2C): RMA Return & Credit Note WORM Reversal
func TestPhase1_Scenario03_RMAAndCreditNoteReversal(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	_, _ = h.Bridge.Inventory().ReserveStock(ctx, &inventoryv1.ReserveStockRequest{
		ItemId: "item_hermetic_aeron", Quantity: 6, Operator: "tester",
	})
	ordRes, err := h.Bridge.Order().CreateOrder(ctx, &orderv1.CreateOrderRequest{
		CustomerId:     "cust_hermetic_corp",
		IdempotencyKey: "ik_s03_order",
		Items:          []*orderv1.CreateOrderItemInput{{ItemId: "item_hermetic_aeron", Quantity: 6, UnitPrice: 1250000}},
	})
	if err != nil {
		t.Fatalf("CreateOrder failed: %v", err)
	}
	orderID := ordRes.Order.Id

	part, err := h.Order.FulfillOrderPartial(ctx, orderID, "item_hermetic_aeron", 6, "ship_s03", "tester")
	if err != nil {
		t.Fatalf("FulfillOrderPartial(6) failed: %v", err)
	}

	// Boundary: returnQty <= 0 rejected
	if _, err := h.Order.ProcessRMA(ctx, orderID, part.Invoice.Id, "item_hermetic_aeron", 0, "bad", "tester"); !errors.Is(err, db.ErrInvalidReturnQty) {
		t.Fatalf("expected ErrInvalidReturnQty, got %v", err)
	}
	// Boundary: returnQty > fulfilled rejected
	if _, err := h.Order.ProcessRMA(ctx, orderID, part.Invoice.Id, "item_hermetic_aeron", 7, "too many", "tester"); !errors.Is(err, db.ErrOverReturn) {
		t.Fatalf("expected ErrOverReturn, got %v", err)
	}

	// Return 2 units via RMA
	rma, err := h.Order.ProcessRMA(ctx, orderID, part.Invoice.Id, "item_hermetic_aeron", 2, "damaged box", "tester")
	if err != nil {
		t.Fatalf("ProcessRMA(2) failed: %v", err)
	}
	if rma.RefundAmount != 2*1250000 || rma.CreditNoteID == "" || rma.JournalEntryID == "" {
		t.Fatalf("unexpected RMA result: %+v", rma)
	}

	// Verify sellable stock restored: 1000 - 6 + 2 = 996
	inv, _ := h.Registry.Inventories().Get(ctx, "item_hermetic_aeron")
	if inv.AvailableQuantity != 996 || inv.Quantity != 996 {
		t.Fatalf("expected available=996 qty=996 after RMA, got avail=%d qty=%d", inv.AvailableQuantity, inv.Quantity)
	}

	// Verify Credit Note negative amount
	cn, err := h.Registry.Billing().GetInvoice(ctx, rma.CreditNoteID)
	if err != nil {
		t.Fatalf("GetInvoice(creditNote) failed: %v", err)
	}
	if cn.Amount != -2*1250000 || cn.InvoiceType != "CREDIT_NOTE" || cn.ParentInvoiceID != part.Invoice.Id {
		t.Fatalf("unexpected Credit Note: %+v", cn)
	}

	// Verify WORM reversal journal balancing (Dr == Cr == 2,500,000)
	je, err := h.Registry.Billing().GetJournal(ctx, rma.JournalEntryID)
	if err != nil {
		t.Fatalf("GetJournal failed: %v", err)
	}
	var dr, cr int64
	for _, l := range je.Lines {
		dr += l.DebitAmount
		cr += l.CreditAmount
	}
	if dr != 2*1250000 || cr != 2*1250000 {
		t.Fatalf("expected balanced Dr=Cr=%d, got Dr=%d Cr=%d", 2*1250000, dr, cr)
	}

	// Verify cumulative RMA return cannot exceed fulfilled (2 already returned, attempt 5 -> ErrOverReturn)
	if _, err := h.Order.ProcessRMA(ctx, orderID, part.Invoice.Id, "item_hermetic_aeron", 5, "second return", "tester"); !errors.Is(err, db.ErrOverReturn) {
		t.Fatalf("expected ErrOverReturn on cumulative 2+5 > 6, got %v", err)
	}

	// Period Lock guardrail: closed period blocks Credit Note journal posting
	lockedPE := db.NewPostingEngine(h.Registry.Billing(), staticPeriodLockChecker{closed: true}, nil)
	lockedBill := billing.NewService(
		billing.WithRepository(h.Registry.Billing()),
		billing.WithPostingEngine(lockedPE),
	)
	if _, _, err := lockedBill.IssueCreditNote(ctx, orderID, part.Invoice.Id, "cust_hermetic_corp", 1000, "closed period", "tester"); !errors.Is(err, db.ErrPeriodClosed) {
		t.Fatalf("expected ErrPeriodClosed from PostingEngine, got %v", err)
	}
}

// Scenario 04 (P2P): 3-Way Matching Tolerance Guard
func TestPhase1_Scenario04_ThreeWayMatchingTolerance(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	poRes, err := h.Procurement.CreatePurchaseOrder(ctx, &procurementv1.CreatePurchaseOrderRequest{
		VendorId: "vnd_hermetic_supply",
		Operator: "buyer",
		Items: []*procurementv1.CreatePOItemRequest{
			{ItemId: "item_hermetic_aeron", Quantity: 100, UnitPrice: 10000},
		},
	})
	if err != nil {
		t.Fatalf("CreatePurchaseOrder failed: %v", err)
	}
	poID := poRes.Order.Id

	// Boundary: DRAFT PO cannot be received
	if _, _, err := h.Procurement.ReceiveGoodsPartial(ctx, poID, "item_hermetic_aeron", "wh_default", 95, "wh_user"); err == nil {
		t.Fatal("expected error receiving DRAFT PO")
	}

	if _, err := h.Procurement.ApprovePurchaseOrder(ctx, &procurementv1.ApprovePurchaseOrderRequest{Id: poID, Operator: "manager"}); err != nil {
		t.Fatalf("ApprovePurchaseOrder failed: %v", err)
	}

	// Boundary: matching before any GRN must fail with ErrMatchToleranceExceeded
	if _, err := h.Procurement.MatchVendorInvoice(ctx, poID, 10, 100000, 0, "ap_clerk"); !errors.Is(err, db.ErrMatchToleranceExceeded) {
		t.Fatalf("expected ErrMatchToleranceExceeded with 0 received, got %v", err)
	}

	// Boundary: invalid qty <= 0 and over-receiving > 100
	if _, _, err := h.Procurement.ReceiveGoodsPartial(ctx, poID, "item_hermetic_aeron", "wh_default", 0, "wh_user"); !errors.Is(err, db.ErrInvalidFulfillmentQty) {
		t.Fatalf("expected ErrInvalidFulfillmentQty, got %v", err)
	}
	if _, _, err := h.Procurement.ReceiveGoodsPartial(ctx, poID, "item_hermetic_aeron", "wh_default", 101, "wh_user"); !errors.Is(err, db.ErrOverFulfillment) {
		t.Fatalf("expected ErrOverFulfillment, got %v", err)
	}

	// Receive 95 of 100 units
	gr, status, err := h.Procurement.ReceiveGoodsPartial(ctx, poID, "item_hermetic_aeron", "wh_default", 95, "wh_user")
	if err != nil {
		t.Fatalf("ReceiveGoodsPartial(95) failed: %v", err)
	}
	if status != "PARTIALLY_RECEIVED" || gr.Quantity != 95 {
		t.Fatalf("expected PARTIALLY_RECEIVED qty=95, got status=%s qty=%d", status, gr.Quantity)
	}

	// Vendor bills 100 units (1,000,000) against GRN 95 with 0% tolerance -> blocked!
	if _, err := h.Procurement.MatchVendorInvoice(ctx, poID, 100, 1000000, 0, "ap_clerk"); !errors.Is(err, db.ErrMatchToleranceExceeded) {
		t.Fatalf("expected ErrMatchToleranceExceeded for 100 billed vs 95 received, got %v", err)
	}

	// Vendor bills 95 units (950,000) -> approved & balanced AP journal booked
	je, err := h.Procurement.MatchVendorInvoice(ctx, poID, 95, 950000, 0, "ap_clerk")
	if err != nil {
		t.Fatalf("MatchVendorInvoice(95) failed: %v", err)
	}
	storedJE, err := h.Registry.Billing().GetJournal(ctx, je.ID)
	if err != nil || storedJE.TotalAmount != 950000 {
		t.Fatalf("expected stored AP journal 950000, err=%v je=%+v", err, storedJE)
	}

	// Period Lock guardrail on MatchVendorInvoice
	lockedPE := db.NewPostingEngine(h.Registry.Billing(), staticPeriodLockChecker{closed: true}, nil)
	lockedProc := procurement.NewService(h.Registry.Procurement(), procurement.WithPostingEngine(lockedPE))
	if _, err := lockedProc.MatchVendorInvoice(ctx, poID, 95, 950000, 0, "ap_clerk"); !errors.Is(err, db.ErrPeriodClosed) {
		t.Fatalf("expected ErrPeriodClosed on MatchVendorInvoice, got %v", err)
	}
}

// Scenario 05 (P2P): Vendor Return & AP Offset Reversal
func TestPhase1_Scenario05_VendorReturnAndAPOffset(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	poRes, err := h.Procurement.CreatePurchaseOrder(ctx, &procurementv1.CreatePurchaseOrderRequest{
		VendorId: "vnd_hermetic_supply",
		Operator: "buyer",
		Items: []*procurementv1.CreatePOItemRequest{
			{ItemId: "item_hermetic_aeron", Quantity: 100, UnitPrice: 10000},
		},
	})
	if err != nil {
		t.Fatalf("CreatePurchaseOrder failed: %v", err)
	}
	poID := poRes.Order.Id
	_, _ = h.Procurement.ApprovePurchaseOrder(ctx, &procurementv1.ApprovePurchaseOrderRequest{Id: poID, Operator: "manager"})

	gr, _, err := h.Procurement.ReceiveGoodsPartial(ctx, poID, "item_hermetic_aeron", "wh_default", 95, "wh_user")
	if err != nil {
		t.Fatalf("ReceiveGoodsPartial(95) failed: %v", err)
	}
	// Stock is now 50 (seeded) + 95 = 145

	// Boundary checks
	if _, err := h.Procurement.CreateVendorReturn(ctx, poID, gr.ID, "item_hermetic_aeron", "wh_default", 0, "bad", "wh_user"); !errors.Is(err, db.ErrInvalidReturnQty) {
		t.Fatalf("expected ErrInvalidReturnQty, got %v", err)
	}
	if _, err := h.Procurement.CreateVendorReturn(ctx, poID, gr.ID, "item_hermetic_aeron", "wh_default", 96, "too many", "wh_user"); !errors.Is(err, db.ErrOverReturn) {
		t.Fatalf("expected ErrOverReturn, got %v", err)
	}

	// Return 10 defective units to vendor
	vr, err := h.Procurement.CreateVendorReturn(ctx, poID, gr.ID, "item_hermetic_aeron", "wh_default", 10, "defective batch", "wh_user")
	if err != nil {
		t.Fatalf("CreateVendorReturn(10) failed: %v", err)
	}
	if vr.ReturnAmount != 100000 || vr.JournalEntryID == "" {
		t.Fatalf("unexpected VendorReturn: %+v", vr)
	}

	// Stock must be 1000 + 95 - 10 = 1085
	inv, _ := h.Registry.Inventories().Get(ctx, "item_hermetic_aeron")
	if inv.AvailableQuantity != 1085 || inv.Quantity != 1085 {
		t.Fatalf("expected stock=1085 after vendor return, got avail=%d qty=%d", inv.AvailableQuantity, inv.Quantity)
	}

	// Verify AP offset reversal journal (Dr. 2100 AP / Cr. 1200 Inventory = 100,000)
	je, err := h.Registry.Billing().GetJournal(ctx, vr.JournalEntryID)
	if err != nil {
		t.Fatalf("GetJournal(vendor return) failed: %v", err)
	}
	if je.TotalAmount != 100000 || len(je.Lines) != 2 || je.Lines[0].AccountCode != "2100" || je.Lines[1].AccountCode != "1200" {
		t.Fatalf("unexpected AP offset journal: %+v", je)
	}

	// Cumulative return > received blocked
	if _, err := h.Procurement.CreateVendorReturn(ctx, poID, gr.ID, "item_hermetic_aeron", "wh_default", 86, "over", "wh_user"); !errors.Is(err, db.ErrOverReturn) {
		t.Fatalf("expected ErrOverReturn on cumulative 10+86 > 95, got %v", err)
	}
}
