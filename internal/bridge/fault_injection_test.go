package bridge_test

import (
	"context"
	"errors"
	"testing"

	"grove/internal/bridge"
	"grove/internal/db"
	"grove/internal/hermetic"
	orderv1 "grove/kitex_gen/order/v1"
	"grove/services/billing"
	"grove/services/inventory"
	"grove/services/order"
	"grove/services/payroll"
	"grove/services/procurement"
	"grove/services/product"
)

var errInjectedFault = errors.New("injected fault")

type faultPoint string

const (
	faultInvTxCreate     faultPoint = "inv_tx_create"
	faultBillingJournal  faultPoint = "billing_create_journal"
	faultOrderUpdateStat faultPoint = "order_update_status"
)

type faultUOW struct {
	inner db.UnitOfWork
	fault faultPoint
}

func (u *faultUOW) Execute(ctx context.Context, fn func(tx db.Tx) error) error {
	return u.inner.Execute(ctx, func(tx db.Tx) error {
		return fn(&faultTx{Tx: tx, fault: u.fault})
	})
}

type faultTx struct {
	db.Tx
	fault faultPoint
}

func (t *faultTx) InventoryTransactions() db.InventoryTransactionRepository {
	if t.fault == faultInvTxCreate {
		return &faultInvTxRepo{InventoryTransactionRepository: t.Tx.InventoryTransactions()}
	}
	return t.Tx.InventoryTransactions()
}

func (t *faultTx) Billing() db.BillingRepository {
	if t.fault == faultBillingJournal {
		return &faultBillingRepo{BillingRepository: t.Tx.Billing()}
	}
	return t.Tx.Billing()
}

func (t *faultTx) Orders() db.OrderRepository {
	if t.fault == faultOrderUpdateStat {
		return &faultOrderRepo{OrderRepository: t.Tx.Orders()}
	}
	return t.Tx.Orders()
}

type faultInvTxRepo struct{ db.InventoryTransactionRepository }

func (f *faultInvTxRepo) Create(context.Context, *db.InventoryTransaction) error {
	return errInjectedFault
}

type faultBillingRepo struct{ db.BillingRepository }

func (f *faultBillingRepo) CreateJournal(context.Context, *db.JournalEntry, []*db.JournalLine) error {
	return errInjectedFault
}

type faultOrderRepo struct{ db.OrderRepository }

func (f *faultOrderRepo) UpdateStatus(context.Context, string, string, string) error {
	return errInjectedFault
}

func TestFaultInjectionMatrix_OrchestratorZeroPartialCommits(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name  string
		fault faultPoint
	}{
		{name: "InjectFault_InventoryTxCreate", fault: faultInvTxCreate},
		{name: "InjectFault_BillingCreateJournal", fault: faultBillingJournal},
		{name: "InjectFault_OrderUpdateStatus", fault: faultOrderUpdateStat},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mem := hermetic.NewMemoryRegistry()
			prodSvc := product.NewService(mem.Items())
			invSvc := inventory.NewService(mem.Inventories(), inventory.WithTransactionRepo(mem.InventoryTransactions()))
			orderSvc := order.NewService(mem.Orders(), mem.Outbox())
			billSvc := billing.NewService(billing.WithRepository(mem.Billing()), billing.WithFinanceRepo(mem.Finance()))
			procSvc := procurement.NewService(mem.Procurement())
			paySvc := payroll.NewService(mem.Payroll(), payroll.WithBillingRepo(mem.Billing()))

			b, err := bridge.NewBridge(bridge.Config{
				Mode:             bridge.ModeMonolith,
				UOW:              &faultUOW{inner: mem.UnitOfWork(), fault: tc.fault},
				LocalProduct:     prodSvc,
				LocalInventory:   invSvc,
				LocalOrder:       orderSvc,
				LocalBilling:     billSvc,
				LocalProcurement: procSvc,
				LocalPayroll:     paySvc,
			})
			if err != nil {
				t.Fatalf("NewBridge failed: %v", err)
			}

			_ = mem.Items().Create(ctx, &db.Item{ID: "item_fi", SKU: "SKU-FI", Name: "Fault Item", Price: 10000})
			_ = mem.Inventories().Create(ctx, &db.Inventory{ItemID: "item_fi", Quantity: 10})

			ordRes, err := b.Order().CreateOrder(ctx, &orderv1.CreateOrderRequest{
				CustomerId: "cust_fi",
				Items:      []*orderv1.CreateOrderItemInput{{ItemId: "item_fi", Quantity: 2, UnitPrice: 10000}},
				Operator:   "fi_test",
			})
			if err != nil {
				t.Fatalf("CreateOrder failed: %v", err)
			}
			ordID := ordRes.Order.Id

			// Fulfill order so CancelOrderAtomic exercises inventory restore + tx log + reversal journal
			_ = mem.Inventories().Reserve(ctx, "item_fi", 2, "fi_test")
			_ = mem.Inventories().Deduct(ctx, "item_fi", 2, "fi_test")
			_ = mem.Orders().UpdateStatus(ctx, ordID, "CONFIRMED", "fi_test")
			inv := &db.Invoice{ID: "inv_fi_" + ordID, OrderID: ordID, Amount: 20000, Status: "ISSUED"}
			_ = mem.Billing().CreateInvoice(ctx, inv)
			_ = mem.Billing().CreateJournal(ctx, &db.JournalEntry{
				ID:          "je_" + inv.ID,
				InvoiceID:   inv.ID,
				TotalAmount: 20000,
			}, []*db.JournalLine{
				{ID: "jl_dr_" + ordID, JournalEntryID: "je_" + inv.ID, AccountCode: "1100", DebitAmount: 20000},
				{ID: "jl_cr_" + ordID, JournalEntryID: "je_" + inv.ID, AccountCode: "4100", CreditAmount: 20000},
			})

			// Inject fault during CancelOrderAtomic -> must fail, never succeed silently
			_, cancelErr := b.Orchestrator().CancelOrderAtomic(ctx, ordID, "fault injection", "fi_test")
			if !errors.Is(cancelErr, errInjectedFault) {
				t.Fatalf("expected injected fault error for %s, got %v", tc.fault, cancelErr)
			}

			// Reversal journal must NOT exist as an orphan
			if _, jErr := mem.Billing().GetJournal(ctx, "je_rev_"+ordID); !errors.Is(jErr, db.ErrNotFound) {
				t.Fatalf("expected no orphan reversal journal on %s fault, got err=%v", tc.fault, jErr)
			}
		})
	}
}
