package procurement

import (
	"context"
	"errors"
	"fmt"
	"time"

	"grove/internal/cache"
	"grove/internal/db"
	"grove/internal/id"
	billingv1 "grove/kitex_gen/billing/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	procurementv1 "grove/kitex_gen/procurement/v1"
)

const (
	vendorCachePrefix = "procurement:vendor:"
	poCachePrefix     = "procurement:po:"
	procurementTTL    = 10 * time.Minute
)

// Option configures Service with optional dependencies.
type Option func(*Service)

// WithCache injects L1 Client-Side Caching into ProcurementService.
func WithCache(c cache.Cache) Option {
	return func(s *Service) {
		s.cache = c
	}
}

// WithInventory injects InventoryService client for stock restocking.
func WithInventory(inv inventoryv1.InventoryService) Option {
	return func(s *Service) {
		s.inventory = inv
	}
}

// WithBilling injects BillingService client for 3-way matching AP payments/journals.
func WithBilling(b billingv1.BillingService) Option {
	return func(s *Service) {
		s.billing = b
	}
}

// Service implements ProcurementService for Kitex RPC and monolith dispatch.
type Service struct {
	procurementv1.UnimplementedProcurementServiceServer
	repo      db.ProcurementRepository
	inventory inventoryv1.InventoryService
	billing   billingv1.BillingService
	cache     cache.Cache
}

// NewService creates a new Procurement domain service backed by db.ProcurementRepository.
func NewService(repo db.ProcurementRepository, opts ...Option) *Service {
	s := &Service{
		repo: repo,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// CreateVendor registers a new supplier/vendor.
func (s *Service) CreateVendor(ctx context.Context, req *procurementv1.CreateVendorRequest) (*procurementv1.CreateVendorResponse, error) {
	if req == nil || req.Code == "" || req.Name == "" {
		return nil, errors.New("code and name are required")
	}

	terms := req.PaymentTerms
	if terms == "" {
		terms = "NET30"
	}
	operator := req.Operator
	if operator == "" {
		operator = "system"
	}

	v := &db.Vendor{
		ID:           id.NewWithPrefix("vnd_"),
		Code:         req.Code,
		Name:         req.Name,
		ContactEmail: req.ContactEmail,
		ContactPhone: req.ContactPhone,
		PaymentTerms: terms,
		Status:       "ACTIVE",
		CreatedBy:    operator,
		UpdatedBy:    operator,
	}

	if err := s.repo.CreateVendor(ctx, v); err != nil {
		return nil, fmt.Errorf("failed to create vendor: %w", err)
	}

	return &procurementv1.CreateVendorResponse{
		Vendor: toProtoVendor(v),
	}, nil
}

// GetVendor retrieves a vendor by ID.
func (s *Service) GetVendor(ctx context.Context, req *procurementv1.GetVendorRequest) (*procurementv1.GetVendorResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("id is required")
	}

	v, err := s.repo.GetVendor(ctx, req.Id)
	if err != nil {
		return nil, fmt.Errorf("vendor not found: %w", err)
	}

	return &procurementv1.GetVendorResponse{
		Vendor: toProtoVendor(v),
	}, nil
}

// ListVendors lists vendors with pagination.
func (s *Service) ListVendors(ctx context.Context, req *procurementv1.ListVendorsRequest) (*procurementv1.ListVendorsResponse, error) {
	limit := int32(20)
	offset := int32(0)
	if req != nil {
		if req.Limit > 0 {
			limit = req.Limit
		}
		if req.Offset >= 0 {
			offset = req.Offset
		}
	}

	rows, total, err := s.repo.ListVendors(ctx, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to list vendors: %w", err)
	}

	protoVendors := make([]*procurementv1.Vendor, len(rows))
	for i, r := range rows {
		protoVendors[i] = toProtoVendor(r)
	}

	return &procurementv1.ListVendorsResponse{
		Vendors: protoVendors,
		Total:   total,
	}, nil
}

// CreatePurchaseOrder drafts a new PO with order line items.
func (s *Service) CreatePurchaseOrder(ctx context.Context, req *procurementv1.CreatePurchaseOrderRequest) (*procurementv1.CreatePurchaseOrderResponse, error) {
	if req == nil || req.VendorId == "" {
		return nil, errors.New("vendor_id is required")
	}
	if len(req.Items) == 0 {
		return nil, errors.New("at least one item is required")
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}

	poID := id.NewWithPrefix("po_")
	poNumber := "PO-" + time.Now().Format("20060102") + "-" + poID[len(poID)-4:]

	var totalAmount int64
	var items []*db.PurchaseOrderItem
	for _, it := range req.Items {
		subtotal := int64(it.Quantity) * it.UnitPrice
		totalAmount += subtotal
		items = append(items, &db.PurchaseOrderItem{
			ID:        id.NewWithPrefix("poi_"),
			POID:      poID,
			ItemID:    it.ItemId,
			Quantity:  it.Quantity,
			UnitPrice: it.UnitPrice,
			Subtotal:  subtotal,
			CreatedBy: operator,
		})
	}

	po := &db.PurchaseOrder{
		ID:          poID,
		PONumber:    poNumber,
		VendorID:    req.VendorId,
		TotalAmount: totalAmount,
		Status:      "DRAFT",
		CreatedBy:   operator,
		UpdatedBy:   operator,
	}

	if err := s.repo.CreatePurchaseOrder(ctx, po, items); err != nil {
		return nil, fmt.Errorf("failed to create purchase order: %w", err)
	}
	po.Items = items

	return &procurementv1.CreatePurchaseOrderResponse{
		Order: toProtoPurchaseOrder(po),
	}, nil
}

// GetPurchaseOrder retrieves a PO by ID.
func (s *Service) GetPurchaseOrder(ctx context.Context, req *procurementv1.GetPurchaseOrderRequest) (*procurementv1.GetPurchaseOrderResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("id is required")
	}

	po, err := s.repo.GetPurchaseOrder(ctx, req.Id)
	if err != nil {
		return nil, fmt.Errorf("purchase order not found: %w", err)
	}

	return &procurementv1.GetPurchaseOrderResponse{
		Order: toProtoPurchaseOrder(po),
	}, nil
}

// ListPurchaseOrders lists POs with optional filtering.
func (s *Service) ListPurchaseOrders(ctx context.Context, req *procurementv1.ListPurchaseOrdersRequest) (*procurementv1.ListPurchaseOrdersResponse, error) {
	limit := int32(20)
	offset := int32(0)
	vendorID := ""
	status := ""
	if req != nil {
		if req.Limit > 0 {
			limit = req.Limit
		}
		if req.Offset >= 0 {
			offset = req.Offset
		}
		vendorID = req.VendorId
		status = req.Status
	}

	rows, total, err := s.repo.ListPurchaseOrders(ctx, vendorID, status, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to list purchase orders: %w", err)
	}

	protoOrders := make([]*procurementv1.PurchaseOrder, len(rows))
	for i, r := range rows {
		protoOrders[i] = toProtoPurchaseOrder(r)
	}

	return &procurementv1.ListPurchaseOrdersResponse{
		Orders: protoOrders,
		Total:  total,
	}, nil
}

// ApprovePurchaseOrder transitions a PO from DRAFT to APPROVED.
func (s *Service) ApprovePurchaseOrder(ctx context.Context, req *procurementv1.ApprovePurchaseOrderRequest) (*procurementv1.ApprovePurchaseOrderResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("id is required")
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}

	po, err := s.repo.GetPurchaseOrder(ctx, req.Id)
	if err != nil {
		return nil, fmt.Errorf("purchase order not found: %w", err)
	}
	if po.Status != "DRAFT" {
		return nil, fmt.Errorf("only DRAFT orders can be approved; current status is %s", po.Status)
	}

	if err := s.repo.UpdatePurchaseOrderStatus(ctx, po.ID, "APPROVED", operator); err != nil {
		return nil, fmt.Errorf("failed to approve purchase order: %w", err)
	}

	po.Status = "APPROVED"
	po.UpdatedBy = operator
	po.UpdatedAt = time.Now()

	return &procurementv1.ApprovePurchaseOrderResponse{
		Order: toProtoPurchaseOrder(po),
	}, nil
}

// ReceiveGoods handles inbound fulfillment (3-Way Matching):
// 1. Validates PO is APPROVED
// 2. Increments warehouse stock via InventoryService.Restock
// 3. Books AP Vendor Payment/liability via BillingService
// 4. Marks PO as RECEIVED
func (s *Service) ReceiveGoods(ctx context.Context, req *procurementv1.ReceiveGoodsRequest) (*procurementv1.ReceiveGoodsResponse, error) {
	if req == nil || req.PoId == "" {
		return nil, errors.New("po_id is required")
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}
	whID := req.WarehouseId
	if whID == "" {
		whID = "wh_default"
	}

	po, err := s.repo.GetPurchaseOrder(ctx, req.PoId)
	if err != nil {
		return nil, fmt.Errorf("purchase order not found: %w", err)
	}
	if po.Status != "APPROVED" {
		return nil, fmt.Errorf("only APPROVED purchase orders can be received; status is %s", po.Status)
	}

	var totalReceivedQty int32
	// 1. Restock inventory items
	for _, it := range po.Items {
		totalReceivedQty += it.Quantity
		if s.inventory != nil {
			_, err := s.inventory.Restock(ctx, &inventoryv1.RestockRequest{
				ItemId:      it.ItemID,
				Quantity:    it.Quantity,
				WarehouseId: whID,
				Operator:    operator,
			})
			if err != nil {
				return nil, fmt.Errorf("failed to restock inventory item %s: %w", it.ItemID, err)
			}
		}
	}

	// 2. AP Vendor Payment / Journal Posting
	journalID := ""
	if s.billing != nil && po.TotalAmount > 0 {
		res, err := s.billing.RecordVendorPayment(ctx, &billingv1.RecordVendorPaymentRequest{
			VendorId:      po.VendorID,
			Amount:        po.TotalAmount,
			PaymentMethod: "BANK_TRANSFER",
			Reference:     "Inbound 3-Way Match PO: " + po.PONumber,
		})
		if err == nil && res != nil {
			journalID = res.JournalEntryId
		}
	}

	// 3. Create Goods Receipt record
	gr := &db.GoodsReceipt{
		ID:             id.NewWithPrefix("gr_"),
		POID:           po.ID,
		WarehouseID:    whID,
		Quantity:       totalReceivedQty,
		Status:         "RECEIVED",
		JournalEntryID: journalID,
		ReceivedBy:     operator,
	}
	if err := s.repo.CreateGoodsReceipt(ctx, gr); err != nil {
		return nil, fmt.Errorf("failed to create goods receipt: %w", err)
	}

	// 4. Update PO status to RECEIVED
	if err := s.repo.UpdatePurchaseOrderStatus(ctx, po.ID, "RECEIVED", operator); err != nil {
		return nil, fmt.Errorf("failed to update po status: %w", err)
	}
	po.Status = "RECEIVED"

	return &procurementv1.ReceiveGoodsResponse{
		Receipt: toProtoGoodsReceipt(gr),
		Order:   toProtoPurchaseOrder(po),
	}, nil
}

// Converters

func toProtoVendor(v *db.Vendor) *procurementv1.Vendor {
	if v == nil {
		return nil
	}
	return &procurementv1.Vendor{
		Id:           v.ID,
		Code:         v.Code,
		Name:         v.Name,
		ContactEmail: v.ContactEmail,
		ContactPhone: v.ContactPhone,
		PaymentTerms: v.PaymentTerms,
		Status:       v.Status,
		CreatedAt:    v.CreatedAt.Format(time.RFC3339),
		UpdatedAt:    v.UpdatedAt.Format(time.RFC3339),
	}
}

func toProtoPurchaseOrder(po *db.PurchaseOrder) *procurementv1.PurchaseOrder {
	if po == nil {
		return nil
	}
	var items []*procurementv1.PurchaseOrderItem
	for _, it := range po.Items {
		items = append(items, &procurementv1.PurchaseOrderItem{
			Id:        it.ID,
			PoId:      it.POID,
			ItemId:    it.ItemID,
			Quantity:  it.Quantity,
			UnitPrice: it.UnitPrice,
			Subtotal:  it.Subtotal,
		})
	}
	return &procurementv1.PurchaseOrder{
		Id:          po.ID,
		PoNumber:    po.PONumber,
		VendorId:    po.VendorID,
		TotalAmount: po.TotalAmount,
		Status:      po.Status,
		Items:       items,
		CreatedAt:   po.CreatedAt.Format(time.RFC3339),
		CreatedBy:   po.CreatedBy,
		UpdatedAt:   po.UpdatedAt.Format(time.RFC3339),
		UpdatedBy:   po.UpdatedBy,
	}
}

func toProtoGoodsReceipt(gr *db.GoodsReceipt) *procurementv1.GoodsReceipt {
	if gr == nil {
		return nil
	}
	return &procurementv1.GoodsReceipt{
		Id:             gr.ID,
		PoId:           gr.POID,
		WarehouseId:    gr.WarehouseID,
		Quantity:       gr.Quantity,
		Status:         gr.Status,
		JournalEntryId: gr.JournalEntryID,
		ReceivedAt:     gr.ReceivedAt.Format(time.RFC3339),
		ReceivedBy:     gr.ReceivedBy,
	}
}
