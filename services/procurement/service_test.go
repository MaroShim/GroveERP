package procurement

import (
	"context"
	"sync"
	"testing"
	"time"

	"grove/internal/db"
	billingv1 "grove/kitex_gen/billing/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	procurementv1 "grove/kitex_gen/procurement/v1"
)

type mockProcRepo struct {
	mu       sync.Mutex
	vendors  map[string]*db.Vendor
	byCode   map[string]*db.Vendor
	orders   map[string]*db.PurchaseOrder
	byPONum  map[string]*db.PurchaseOrder
	receipts map[string]*db.GoodsReceipt
}

func newMockProcRepo() *mockProcRepo {
	return &mockProcRepo{
		vendors:  make(map[string]*db.Vendor),
		byCode:   make(map[string]*db.Vendor),
		orders:   make(map[string]*db.PurchaseOrder),
		byPONum:  make(map[string]*db.PurchaseOrder),
		receipts: make(map[string]*db.GoodsReceipt),
	}
}

func (m *mockProcRepo) GetVendor(_ context.Context, id string) (*db.Vendor, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.vendors[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *v
	return &cp, nil
}

func (m *mockProcRepo) GetVendorByCode(_ context.Context, code string) (*db.Vendor, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.byCode[code]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *v
	return &cp, nil
}

func (m *mockProcRepo) ListVendors(_ context.Context, limit, offset int32) ([]*db.Vendor, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var list []*db.Vendor
	for _, v := range m.vendors {
		cp := *v
		list = append(list, &cp)
	}
	return list, int64(len(list)), nil
}

func (m *mockProcRepo) CreateVendor(_ context.Context, v *db.Vendor) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.byCode[v.Code]; ok {
		return db.ErrDuplicateKey
	}
	cp := *v
	m.vendors[v.ID] = &cp
	m.byCode[v.Code] = &cp
	return nil
}

func (m *mockProcRepo) GetPurchaseOrder(_ context.Context, id string) (*db.PurchaseOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	po, ok := m.orders[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *po
	return &cp, nil
}

func (m *mockProcRepo) GetPurchaseOrderByNumber(_ context.Context, poNumber string) (*db.PurchaseOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	po, ok := m.byPONum[poNumber]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *po
	return &cp, nil
}

func (m *mockProcRepo) ListPurchaseOrders(_ context.Context, vendorID, status string, limit, offset int32) ([]*db.PurchaseOrder, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var list []*db.PurchaseOrder
	for _, po := range m.orders {
		if vendorID != "" && po.VendorID != vendorID {
			continue
		}
		if status != "" && po.Status != status {
			continue
		}
		cp := *po
		list = append(list, &cp)
	}
	return list, int64(len(list)), nil
}

func (m *mockProcRepo) CreatePurchaseOrder(_ context.Context, po *db.PurchaseOrder, items []*db.PurchaseOrderItem) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *po
	cp.Items = items
	m.orders[po.ID] = &cp
	m.byPONum[po.PONumber] = &cp
	return nil
}

func (m *mockProcRepo) UpdatePurchaseOrderStatus(_ context.Context, id, status, updatedBy string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	po, ok := m.orders[id]
	if !ok {
		return db.ErrNotFound
	}
	po.Status = status
	po.UpdatedBy = updatedBy
	return nil
}

func (m *mockProcRepo) CreateGoodsReceipt(_ context.Context, gr *db.GoodsReceipt) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *gr
	m.receipts[gr.ID] = &cp
	return nil
}

func (m *mockProcRepo) GetGoodsReceipt(_ context.Context, id string) (*db.GoodsReceipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	gr, ok := m.receipts[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *gr
	return &cp, nil
}

func (m *mockProcRepo) ListGoodsReceipts(_ context.Context, poID string, limit, offset int32) ([]*db.GoodsReceipt, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var list []*db.GoodsReceipt
	for _, gr := range m.receipts {
		if poID != "" && gr.POID != poID {
			continue
		}
		cp := *gr
		list = append(list, &cp)
	}
	return list, int64(len(list)), nil
}

type mockInvClient struct {
	inventoryv1.UnimplementedInventoryServiceServer
	restockedQty int32
}

func (m *mockInvClient) Restock(_ context.Context, req *inventoryv1.RestockRequest) (*inventoryv1.RestockResponse, error) {
	m.restockedQty += req.Quantity
	return &inventoryv1.RestockResponse{
		Success: true,
		Inventory: &inventoryv1.Inventory{
			ItemId:      req.ItemId,
			Quantity:    100 + m.restockedQty,
			WarehouseId: req.WarehouseId,
		},
	}, nil
}

type mockBillingClient struct {
	billingv1.UnimplementedBillingServiceServer
	paidAmount int64
}

func (m *mockBillingClient) RecordVendorPayment(_ context.Context, req *billingv1.RecordVendorPaymentRequest) (*billingv1.RecordVendorPaymentResponse, error) {
	m.paidAmount += req.Amount
	return &billingv1.RecordVendorPaymentResponse{
		Success:        true,
		JournalEntryId: "je_mock_ap",
		Payment: &billingv1.VendorPayment{
			VendorId: req.VendorId,
			Amount:   req.Amount,
		},
	}, nil
}

func TestProcurementService_3WayMatching(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	repo := newMockProcRepo()
	mockInv := &mockInvClient{}
	mockBill := &mockBillingClient{}

	svc := NewService(repo, WithInventory(mockInv), WithBilling(mockBill))

	// 1. Create Vendor
	vResp, err := svc.CreateVendor(ctx, &procurementv1.CreateVendorRequest{
		Code:         "VND-INTEL",
		Name:         "Intel Semiconductor Inc",
		ContactEmail: "sales@intel.com",
		ContactPhone: "+1-800-555-0199",
		PaymentTerms: "NET30",
	})
	if err != nil {
		t.Fatalf("CreateVendor failed: %v", err)
	}
	if vResp.Vendor.Id == "" || vResp.Vendor.Code != "VND-INTEL" {
		t.Fatalf("unexpected vendor: %+v", vResp.Vendor)
	}

	// 2. Create Purchase Order
	poResp, err := svc.CreatePurchaseOrder(ctx, &procurementv1.CreatePurchaseOrderRequest{
		VendorId: vResp.Vendor.Id,
		Items: []*procurementv1.CreatePOItemRequest{
			{ItemId: "chip_core_i9", Quantity: 50, UnitPrice: 400000},
		},
		Operator: "proc_buyer",
	})
	if err != nil {
		t.Fatalf("CreatePurchaseOrder failed: %v", err)
	}
	if poResp.Order.TotalAmount != 20000000 || poResp.Order.Status != "DRAFT" {
		t.Fatalf("unexpected PO: %+v", poResp.Order)
	}

	// 3. Approve Purchase Order
	appResp, err := svc.ApprovePurchaseOrder(ctx, &procurementv1.ApprovePurchaseOrderRequest{
		Id:       poResp.Order.Id,
		Operator: "proc_manager",
	})
	if err != nil {
		t.Fatalf("ApprovePurchaseOrder failed: %v", err)
	}
	if appResp.Order.Status != "APPROVED" {
		t.Fatalf("expected status APPROVED, got %s", appResp.Order.Status)
	}

	// 4. Inbound Goods Receipt (3-Way Matching)
	rcvResp, err := svc.ReceiveGoods(ctx, &procurementv1.ReceiveGoodsRequest{
		PoId:        poResp.Order.Id,
		WarehouseId: "wh_default",
		Operator:    "wh_clerk",
	})
	if err != nil {
		t.Fatalf("ReceiveGoods failed: %v", err)
	}
	if rcvResp.Order.Status != "RECEIVED" {
		t.Fatalf("expected PO status RECEIVED, got %s", rcvResp.Order.Status)
	}
	if rcvResp.Receipt.Quantity != 50 || rcvResp.Receipt.JournalEntryId != "je_mock_ap" {
		t.Fatalf("unexpected receipt: %+v", rcvResp.Receipt)
	}
	if mockInv.restockedQty != 50 {
		t.Errorf("expected 50 restocked, got %d", mockInv.restockedQty)
	}
	if mockBill.paidAmount != 20000000 {
		t.Errorf("expected 20000000 paid, got %d", mockBill.paidAmount)
	}
}
