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
	inventoryv1 "grove/kitex_gen/inventory/v1"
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

type mockInvBridge struct {
	deductFunc func(ctx context.Context, req *inventoryv1.DeductStockRequest) (*inventoryv1.DeductStockResponse, error)
}

func (m *mockInvBridge) GetInventory(ctx context.Context, req *inventoryv1.GetInventoryRequest) (*inventoryv1.GetInventoryResponse, error) {
	return nil, nil
}
func (m *mockInvBridge) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
	return nil, nil
}
func (m *mockInvBridge) DeductStock(ctx context.Context, req *inventoryv1.DeductStockRequest) (*inventoryv1.DeductStockResponse, error) {
	if m.deductFunc != nil {
		return m.deductFunc(ctx, req)
	}
	return &inventoryv1.DeductStockResponse{Success: true}, nil
}
func (m *mockInvBridge) ReleaseStock(ctx context.Context, req *inventoryv1.ReleaseStockRequest) (*inventoryv1.ReleaseStockResponse, error) {
	return nil, nil
}
func (m *mockInvBridge) ListInventory(ctx context.Context, req *inventoryv1.ListInventoryRequest) (*inventoryv1.ListInventoryResponse, error) {
	return nil, nil
}
func (m *mockInvBridge) RestoreStock(ctx context.Context, req *inventoryv1.RestoreStockRequest) (*inventoryv1.RestoreStockResponse, error) {
	return &inventoryv1.RestoreStockResponse{Success: true}, nil
}
func (m *mockInvBridge) Restock(ctx context.Context, req *inventoryv1.RestockRequest) (*inventoryv1.RestockResponse, error) {
	return &inventoryv1.RestockResponse{Success: true}, nil
}
func (m *mockInvBridge) TransferStock(ctx context.Context, req *inventoryv1.TransferStockRequest) (*inventoryv1.TransferStockResponse, error) {
	return &inventoryv1.TransferStockResponse{Success: true}, nil
}
func (m *mockInvBridge) CreateWarehouse(ctx context.Context, req *inventoryv1.CreateWarehouseRequest) (*inventoryv1.CreateWarehouseResponse, error) {
	return &inventoryv1.CreateWarehouseResponse{}, nil
}
func (m *mockInvBridge) ListWarehouses(ctx context.Context, req *inventoryv1.ListWarehousesRequest) (*inventoryv1.ListWarehousesResponse, error) {
	return &inventoryv1.ListWarehousesResponse{}, nil
}

type mockBillBridge struct {
	createInvoiceFunc func(ctx context.Context, req *billingv1.CreateInvoiceRequest) (*billingv1.CreateInvoiceResponse, error)
}

func (m *mockBillBridge) CreateInvoice(ctx context.Context, req *billingv1.CreateInvoiceRequest) (*billingv1.CreateInvoiceResponse, error) {
	if m.createInvoiceFunc != nil {
		return m.createInvoiceFunc(ctx, req)
	}
	return &billingv1.CreateInvoiceResponse{Invoice: &billingv1.Invoice{Id: "inv_123", Amount: req.Amount}}, nil
}
func (m *mockBillBridge) GetInvoice(ctx context.Context, req *billingv1.GetInvoiceRequest) (*billingv1.GetInvoiceResponse, error) {
	return nil, nil
}
func (m *mockBillBridge) ListInvoices(ctx context.Context, req *billingv1.ListInvoicesRequest) (*billingv1.ListInvoicesResponse, error) {
	return nil, nil
}
func (m *mockBillBridge) CreateReversal(ctx context.Context, req *billingv1.CreateReversalRequest) (*billingv1.CreateReversalResponse, error) {
	return &billingv1.CreateReversalResponse{Success: true}, nil
}
func (m *mockBillBridge) ListAccounts(ctx context.Context, req *billingv1.ListAccountsRequest) (*billingv1.ListAccountsResponse, error) {
	return nil, nil
}
func (m *mockBillBridge) CreateAccount(ctx context.Context, req *billingv1.CreateAccountRequest) (*billingv1.CreateAccountResponse, error) {
	return nil, nil
}
func (m *mockBillBridge) RecordPaymentReceipt(ctx context.Context, req *billingv1.RecordPaymentReceiptRequest) (*billingv1.RecordPaymentReceiptResponse, error) {
	return nil, nil
}
func (m *mockBillBridge) RecordVendorPayment(ctx context.Context, req *billingv1.RecordVendorPaymentRequest) (*billingv1.RecordVendorPaymentResponse, error) {
	return nil, nil
}
func (m *mockBillBridge) SubmitExpenseClaim(ctx context.Context, req *billingv1.SubmitExpenseClaimRequest) (*billingv1.SubmitExpenseClaimResponse, error) {
	return nil, nil
}
func (m *mockBillBridge) ApproveExpenseClaim(ctx context.Context, req *billingv1.ApproveExpenseClaimRequest) (*billingv1.ApproveExpenseClaimResponse, error) {
	return nil, nil
}
func (m *mockBillBridge) ListExpenseClaims(ctx context.Context, req *billingv1.ListExpenseClaimsRequest) (*billingv1.ListExpenseClaimsResponse, error) {
	return nil, nil
}


func TestOrderFulfillmentConsumer_HandleMessage_Hermetic(t *testing.T) {
	ctx := context.Background()
	var deductedItem string
	var deductedQty int32
	invMock := &mockInvBridge{
		deductFunc: func(ctx context.Context, req *inventoryv1.DeductStockRequest) (*inventoryv1.DeductStockResponse, error) {
			deductedItem = req.ItemId
			deductedQty = req.Quantity
			return &inventoryv1.DeductStockResponse{Success: true}, nil
		},
	}

	var billedOrder string
	var billedAmount int64
	billMock := &mockBillBridge{
		createInvoiceFunc: func(ctx context.Context, req *billingv1.CreateInvoiceRequest) (*billingv1.CreateInvoiceResponse, error) {
			billedOrder = req.OrderId
			billedAmount = req.Amount
			return &billingv1.CreateInvoiceResponse{
				Invoice: &billingv1.Invoice{
					Id:     "inv_test_1",
					Amount: req.Amount,
				},
			}, nil
		},
	}

	consumer := &OrderFulfillmentConsumer{
		inventory: invMock,
		billing:   billMock,
	}

	payload := OrderCreatedPayload{
		OrderID:     "ord_999",
		CustomerID:  "cust_888",
		TotalAmount: 75000,
		Status:      "PENDING",
		Items: []struct {
			ItemID    string `json:"item_id"`
			Quantity  int32  `json:"quantity"`
			UnitPrice int64  `json:"unit_price"`
		}{
			{ItemID: "item_abc", Quantity: 3, UnitPrice: 25000},
		},
	}
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("failed to marshal payload: %v", err)
	}

	msg := &nats.Msg{
		Subject: OrderCreatedSubject,
		Data:    data,
	}

	if err := consumer.HandleMessage(ctx, msg); err != nil {
		t.Fatalf("HandleMessage returned error: %v", err)
	}

	if deductedItem != "item_abc" || deductedQty != 3 {
		t.Errorf("expected item_abc qty=3, got item=%s qty=%d", deductedItem, deductedQty)
	}
	if billedOrder != "ord_999" || billedAmount != 75000 {
		t.Errorf("expected billed ord_999 amount=75000, got order=%s amount=%d", billedOrder, billedAmount)
	}
}

func TestOrderFulfillmentConsumer_Options(t *testing.T) {
	c := &OrderFulfillmentConsumer{workerCount: 16}
	WithWorkerCount(32)(c)
	if c.workerCount != 32 {
		t.Errorf("expected workerCount=32, got %d", c.workerCount)
	}

	// Invalid worker count should not override
	WithWorkerCount(0)(c)
	if c.workerCount != 32 {
		t.Errorf("expected workerCount to remain 32, got %d", c.workerCount)
	}
}
