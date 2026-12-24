package bridge

import (
	"context"
	"errors"
	"fmt"

	"grove/internal/db"
	orderv1 "grove/kitex_gen/order/v1"
	procurementv1 "grove/kitex_gen/procurement/v1"
	payrollv1 "grove/kitex_gen/payroll/v1"
)

// Orchestrator coordinates cross-domain atomic transactions using db.UnitOfWork.
// It eliminates split-brain anomalies by binding multi-service workflows into a single ACID commit.
type Orchestrator struct {
	uow   db.UnitOfWork
	order OrderBridge
	inv   InventoryBridge
	bill  BillingBridge
	cust  CustomerBridge
	proc  ProcurementBridge
	pay   PayrollBridge
}

// NewOrchestrator creates a new cross-domain transaction orchestrator.
func NewOrchestrator(
	uow db.UnitOfWork,
	order OrderBridge,
	inv InventoryBridge,
	bill BillingBridge,
	cust CustomerBridge,
	proc ProcurementBridge,
	pay PayrollBridge,
) *Orchestrator {
	return &Orchestrator{
		uow:   uow,
		order: order,
		inv:   inv,
		bill:  bill,
		cust:  cust,
		proc:  proc,
		pay:   pay,
	}
}

// CancelOrderAtomic executes Order Cancellation + Stock Restoration + Ledger Reversal
// inside a single RDBMS transaction, eliminating split-brain anomalies (P1).
func (o *Orchestrator) CancelOrderAtomic(ctx context.Context, orderID, reason, operator string) (*orderv1.CancelOrderResponse, error) {
	if o.uow == nil {
		// Fallback to bridge call if UOW is unconfigured (e.g. pure microservice mode)
		return o.order.CancelOrder(ctx, &orderv1.CancelOrderRequest{
			Id:       orderID,
			Reason:   reason,
			Operator: operator,
		})
	}

	var res *orderv1.CancelOrderResponse
	err := o.uow.Execute(ctx, func(tx db.Tx) error {
		// 1. Fetch current order
		ord, err := tx.Orders().Get(ctx, orderID)
		if err != nil {
			return err
		}
		if ord.Status == "CANCELLED" {
			return fmt.Errorf("order %s is already cancelled", orderID)
		}
		if ord.Status == "SHIPPED" || ord.Status == "DELIVERED" || ord.Status == "COMPLETED" {
			return fmt.Errorf("order %s with status %s cannot be cancelled", orderID, ord.Status)
		}

		isFulfilled := ord.Status == "CONFIRMED"

		// 2. Fetch order items
		items, err := tx.Orders().ListItems(ctx, orderID)
		if err != nil {
			return fmt.Errorf("failed to list items for order %s: %w", orderID, err)
		}

		// 3. Atomically transition order status to CANCELLED (CAS)
		if err := tx.Orders().UpdateStatus(ctx, orderID, "CANCELLED", operator); err != nil {
			return fmt.Errorf("failed to update order status: %w", err)
		}

		// 4. Atomically restore stock in inventory
		for _, it := range items {
			if isFulfilled {
				// Fulfilled order: restore physically deducted quantity
				if err := tx.Inventories().Restore(ctx, it.ItemID, it.Quantity, operator); err != nil {
					return fmt.Errorf("failed to restore stock for item %s: %w", it.ItemID, err)
				}
				// Log inbound transaction
				if tx.InventoryTransactions() != nil {
					if err := tx.InventoryTransactions().Create(ctx, &db.InventoryTransaction{
						ID:              "itx_rev_" + orderID + "_" + it.ItemID,
						ItemID:          it.ItemID,
						WarehouseID:     "wh_default",
						TransactionType: db.TxTypeInbound,
						Quantity:        it.Quantity,
						BalanceAfter:    0,
						ReferenceID:     orderID,
						CreatedBy:       operator,
						UpdatedBy:       operator,
					}); err != nil {
						return fmt.Errorf("failed to record reversal inventory transaction for item %s: %w", it.ItemID, err)
					}
				}
			} else {
				// Reserved order: release reservation
				if err := tx.Inventories().Release(ctx, it.ItemID, it.Quantity, operator); err != nil {
					return fmt.Errorf("failed to release stock for item %s: %w", it.ItemID, err)
				}
			}
		}

		// 5. Atomically post reversal journal entry in billing
		if isFulfilled && tx.Billing() != nil {
			targetInv, err := tx.Billing().GetInvoiceByOrderID(ctx, orderID)
			if err != nil && !errors.Is(err, db.ErrNotFound) {
				return fmt.Errorf("failed to lookup invoice for order %s: %w", orderID, err)
			}
			if targetInv != nil {
				origEntry, err := tx.Billing().GetJournal(ctx, "je_"+targetInv.ID)
				if err != nil {
					return fmt.Errorf("failed to load original journal for invoice %s: %w", targetInv.ID, err)
				}
				if origEntry != nil {
					revEntry := &db.JournalEntry{
						ID:          "je_rev_" + orderID,
						InvoiceID:   origEntry.InvoiceID,
						Description: fmt.Sprintf("Reversal for Order %s: %s", orderID, reason),
						TotalAmount: origEntry.TotalAmount,
						CreatedBy:   operator,
						UpdatedBy:   operator,
					}
					revLines := make([]*db.JournalLine, len(origEntry.Lines))
					for i, ol := range origEntry.Lines {
						revLines[i] = &db.JournalLine{
							ID:             fmt.Sprintf("jl_rev_%s_%d", orderID, i),
							JournalEntryID: revEntry.ID,
							AccountCode:    ol.AccountCode,
							AccountName:    ol.AccountName,
							DebitAmount:    ol.CreditAmount, // Inverted: Dr -> Cr
							CreditAmount:   ol.DebitAmount,  // Inverted: Cr -> Dr
							CreatedBy:      operator,
							UpdatedBy:      operator,
						}
					}
					if err := db.ValidateJournalEntry(revEntry, revLines); err != nil {
						return fmt.Errorf("reversal journal validation failed: %w", err)
					}
					if err := tx.Billing().CreateJournal(ctx, revEntry, revLines); err != nil {
						return fmt.Errorf("failed to post reversal journal entry: %w", err)
					}
				}
			}
		}

		// 6. Build response
		ord.Status = "CANCELLED"
		ord.UpdatedBy = operator
		protoItems := make([]*orderv1.OrderItem, len(items))
		for i, it := range items {
			protoItems[i] = &orderv1.OrderItem{
				Id:        it.ID,
				OrderId:   it.OrderID,
				ItemId:    it.ItemID,
				Quantity:  it.Quantity,
				UnitPrice: it.UnitPrice,
			}
		}

		res = &orderv1.CancelOrderResponse{
			Order: &orderv1.Order{
				Id:             ord.ID,
				CustomerId:     ord.CustomerID,
				TotalAmount:    ord.TotalAmount,
				Status:         ord.Status,
				IdempotencyKey: ord.IdempotencyKey,
				Items:          protoItems,
			},
		}
		return nil
	})

	if err != nil {
		return nil, err
	}
	return res, nil
}

// ReceiveGoodsAtomic executes Inbound Stock Restock + AP Journal Posting + Goods Receipt Creation
// inside a single RDBMS transaction (3-Way Matching).
func (o *Orchestrator) ReceiveGoodsAtomic(ctx context.Context, poID, whID, operator string) (*procurementv1.ReceiveGoodsResponse, error) {
	if o.uow == nil {
		return o.proc.ReceiveGoods(ctx, &procurementv1.ReceiveGoodsRequest{
			PoId:        poID,
			WarehouseId: whID,
			Operator:    operator,
		})
	}

	if whID == "" {
		whID = "wh_default"
	}
	if operator == "" {
		operator = "system"
	}

	var res *procurementv1.ReceiveGoodsResponse
	err := o.uow.Execute(ctx, func(tx db.Tx) error {
		// 1. Fetch Purchase Order
		po, err := tx.Procurement().GetPurchaseOrder(ctx, poID)
		if err != nil {
			return fmt.Errorf("purchase order not found: %w", err)
		}
		if po.Status != "APPROVED" {
			return fmt.Errorf("only APPROVED purchase orders can be received; status is %s", po.Status)
		}

		// 2. Atomically restock all items in inventory
		var totalQty int32
		for _, it := range po.Items {
			totalQty += it.Quantity
			if _, err := tx.Inventories().Restock(ctx, it.ItemID, whID, it.Quantity, operator); err != nil {
				return fmt.Errorf("failed to restock inventory item %s: %w", it.ItemID, err)
			}
			if tx.InventoryTransactions() != nil {
				if err := tx.InventoryTransactions().Create(ctx, &db.InventoryTransaction{
					ID:              "itx_po_" + poID + "_" + it.ItemID,
					ItemID:          it.ItemID,
					WarehouseID:     whID,
					TransactionType: db.TxTypeInbound,
					Quantity:        it.Quantity,
					BalanceAfter:    0,
					ReferenceID:     po.PONumber,
					CreatedBy:       operator,
					UpdatedBy:       operator,
				}); err != nil {
					return fmt.Errorf("failed to record inbound inventory transaction for item %s: %w", it.ItemID, err)
				}
			}
		}

		// 3. Atomically record AP Vendor Payment / Journal Entry
		journalID := "je_po_" + poID
		if tx.Billing() != nil && po.TotalAmount > 0 {
			entry := &db.JournalEntry{
				ID:          journalID,
				InvoiceID:   po.PONumber,
				Description: fmt.Sprintf("Inbound 3-Way Match PO: %s", po.PONumber),
				TotalAmount: po.TotalAmount,
				CreatedBy:   operator,
				UpdatedBy:   operator,
			}
			lines := []*db.JournalLine{
				{
					ID:             "jl_po_dr_" + poID,
					JournalEntryID: entry.ID,
					AccountCode:    "5001",
					AccountName:    "매출원가/매입",
					DebitAmount:    po.TotalAmount,
					CreditAmount:   0,
					CreatedBy:      operator,
					UpdatedBy:      operator,
				},
				{
					ID:             "jl_po_cr_" + poID,
					JournalEntryID: entry.ID,
					AccountCode:    "2100",
					AccountName:    "외상매입금",
					DebitAmount:    0,
					CreditAmount:   po.TotalAmount,
					CreatedBy:      operator,
					UpdatedBy:      operator,
				},
			}
			if err := db.ValidateJournalEntry(entry, lines); err != nil {
				return fmt.Errorf("goods receipt journal validation failed: %w", err)
			}
			if err := tx.Billing().CreateJournal(ctx, entry, lines); err != nil {
				return fmt.Errorf("failed to post goods receipt journal entry: %w", err)
			}
		}

		// 4. Create Goods Receipt
		grID := "gr_" + poID
		gr := &db.GoodsReceipt{
			ID:             grID,
			POID:           po.ID,
			WarehouseID:    whID,
			Quantity:       totalQty,
			Status:         "RECEIVED",
			JournalEntryID: journalID,
			ReceivedBy:     operator,
		}
		if err := tx.Procurement().CreateGoodsReceipt(ctx, gr); err != nil {
			return fmt.Errorf("failed to create goods receipt: %w", err)
		}

		// 5. Atomically update PO status to RECEIVED (CAS)
		if err := tx.Procurement().UpdatePurchaseOrderStatus(ctx, po.ID, "RECEIVED", operator); err != nil {
			return fmt.Errorf("failed to update po status: %w", err)
		}

		po.Status = "RECEIVED"
		res = &procurementv1.ReceiveGoodsResponse{
			Receipt: &procurementv1.GoodsReceipt{
				Id:             gr.ID,
				PoId:           gr.POID,
				WarehouseId:    gr.WarehouseID,
				Quantity:       gr.Quantity,
				Status:         gr.Status,
				JournalEntryId: gr.JournalEntryID,
				ReceivedBy:     gr.ReceivedBy,
			},
			Order: &procurementv1.PurchaseOrder{
				Id:          po.ID,
				PoNumber:    po.PONumber,
				VendorId:    po.VendorID,
				TotalAmount: po.TotalAmount,
				Status:      po.Status,
			},
		}
		return nil
	})

	if err != nil {
		return nil, err
	}
	return res, nil
}

// ApprovePayrollAtomic executes Payroll Run status transition + Withholding Tax & Net Pay Journal
// inside a single RDBMS transaction, eliminating orphan journal risk (P1).
func (o *Orchestrator) ApprovePayrollAtomic(ctx context.Context, runID, operator string) (*payrollv1.ApprovePayrollRunResponse, error) {
	if o.uow == nil {
		return o.pay.ApprovePayrollRun(ctx, &payrollv1.ApprovePayrollRunRequest{
			Id:       runID,
			Operator: operator,
		})
	}

	if operator == "" {
		operator = "system"
	}

	var res *payrollv1.ApprovePayrollRunResponse
	err := o.uow.Execute(ctx, func(tx db.Tx) error {
		// 1. Fetch Payroll Run
		run, err := tx.Payroll().GetPayrollRun(ctx, runID)
		if err != nil {
			return fmt.Errorf("payroll run not found: %w", err)
		}
		if run.Status != "DRAFT" {
			return fmt.Errorf("only DRAFT payroll runs can be approved; current status is %s", run.Status)
		}

		// 2. Post Double-Entry Journal Entry
		journalID := "je_payroll_" + runID
		if tx.Billing() != nil && run.TotalGross > 0 {
			entry := &db.JournalEntry{
				ID:          journalID,
				InvoiceID:   run.RunNumber,
				Description: fmt.Sprintf("Payroll Disbursement Run %s (%s)", run.RunNumber, run.PeriodMonth),
				TotalAmount: run.TotalGross,
				CreatedBy:   operator,
				UpdatedBy:   operator,
			}
			lines := []*db.JournalLine{
				{
					ID:             "jl_pay_dr_" + runID,
					JournalEntryID: entry.ID,
					AccountCode:    "6003",
					AccountName:    "급여 (Payroll Expense)",
					DebitAmount:    run.TotalGross,
					CreditAmount:   0,
					CreatedBy:      operator,
					UpdatedBy:      operator,
				},
				{
					ID:             "jl_pay_cr_ded_" + runID,
					JournalEntryID: entry.ID,
					AccountCode:    "2200",
					AccountName:    "예수금 (Withholding Tax & Insurance)",
					DebitAmount:    0,
					CreditAmount:   run.TotalDeduction,
					CreatedBy:      operator,
					UpdatedBy:      operator,
				},
				{
					ID:             "jl_pay_cr_net_" + runID,
					JournalEntryID: entry.ID,
					AccountCode:    "1001",
					AccountName:    "보통예금 (Net Payroll Bank Transfer)",
					DebitAmount:    0,
					CreditAmount:   run.TotalNet,
					CreatedBy:      operator,
					UpdatedBy:      operator,
				},
			}
			if err := db.ValidateJournalEntry(entry, lines); err != nil {
				return fmt.Errorf("payroll journal validation failed: %w", err)
			}
			if err := tx.Billing().CreateJournal(ctx, entry, lines); err != nil {
				return fmt.Errorf("failed to post payroll journal entry: %w", err)
			}
		}

		// 3. Atomically transition Payroll Run status to APPROVED
		if err := tx.Payroll().UpdatePayrollRunStatus(ctx, run.ID, "APPROVED", journalID, operator); err != nil {
			return fmt.Errorf("failed to update payroll run status: %w", err)
		}

		run.Status = "APPROVED"
		run.JournalEntryID = journalID
		res = &payrollv1.ApprovePayrollRunResponse{
			Run: &payrollv1.PayrollRun{
				Id:             run.ID,
				RunNumber:      run.RunNumber,
				PeriodMonth:    run.PeriodMonth,
				TotalGross:     run.TotalGross,
				TotalDeduction: run.TotalDeduction,
				TotalNet:       run.TotalNet,
				Status:         run.Status,
				JournalEntryId: run.JournalEntryID,
			},
		}
		return nil
	})

	if err != nil {
		return nil, err
	}
	return res, nil
}

// CreateOrderAtomic handles atomic customer credit check, stock reservation, order creation,
// and customer balance update in a single ACID transaction (Phase 3).
func (o *Orchestrator) CreateOrderAtomic(
	ctx context.Context,
	req *orderv1.CreateOrderRequest,
) (*orderv1.CreateOrderResponse, error) {
	if o.uow == nil {
		// Fallback to bridge call if UOW is not configured
		return o.order.CreateOrder(ctx, req)
	}

	var res *orderv1.CreateOrderResponse
	err := o.uow.Execute(ctx, func(tx db.Tx) error {
		var orderTotal int64
		for _, it := range req.Items {
			orderTotal += it.UnitPrice * int64(it.Quantity)
		}

		// 1. Atomically check customer credit limit
		var cust *db.Customer
		if tx.Customers() != nil && req.CustomerId != "" {
			var err error
			cust, err = tx.Customers().Get(ctx, req.CustomerId)
			if err != nil && !errors.Is(err, db.ErrNotFound) {
				return fmt.Errorf("failed to fetch customer %s: %w", req.CustomerId, err)
			}
			if cust != nil {
				if cust.CreditLimit > 0 && cust.OutstandingBalance+orderTotal > cust.CreditLimit {
					return fmt.Errorf("credit limit exceeded: balance %d + order %d > limit %d", cust.OutstandingBalance, orderTotal, cust.CreditLimit)
				}
			}
		}

		// 2. Atomically reserve inventory
		if tx.Inventories() != nil {
			for _, it := range req.Items {
				if err := tx.Inventories().Reserve(ctx, it.ItemId, it.Quantity, req.Operator); err != nil {
					return fmt.Errorf("insufficient stock for item %s: %w", it.ItemId, err)
				}
			}
		}

		// 3. Atomically adjust customer balance upon successful order placement
		if cust != nil && tx.Customers() != nil && req.CustomerId != "" {
			if _, err := tx.Customers().AdjustBalance(ctx, req.CustomerId, orderTotal, req.Operator); err != nil {
				return fmt.Errorf("failed to adjust customer balance: %w", err)
			}
		}

		// 4. Atomically persist order
		orderRes, err := o.order.CreateOrder(ctx, req)
		if err != nil {
			return fmt.Errorf("failed to create order: %w", err)
		}
		res = orderRes
		return nil
	})

	if err != nil {
		return nil, err
	}
	return res, nil
}
