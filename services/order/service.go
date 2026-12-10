package order

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bytedance/sonic"
	"grove/internal/db"
	"grove/internal/id"
	billingv1 "grove/kitex_gen/billing/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	orderv1 "grove/kitex_gen/order/v1"
)

// CreditNoteIssuer abstracts credit note & WORM reversal journal issuance without coupling services/order to services/billing.
type CreditNoteIssuer interface {
	IssueCreditNote(ctx context.Context, orderID, parentInvoiceID, customerID string, refundAmount int64, reason, operator string) (*db.Invoice, *db.JournalEntry, error)
}

// Option configures optional dependencies on Order Service.
type Option func(*Service)

// WithInventory injects InventoryService for partial fulfillment and RMA restocking.
func WithInventory(inv inventoryv1.InventoryService) Option {
	return func(s *Service) {
		s.inventory = inv
	}
}

// WithBilling injects BillingService for partial invoice issuance.
func WithBilling(b billingv1.BillingService) Option {
	return func(s *Service) {
		s.billing = b
	}
}

// WithCreditNoteIssuer injects CreditNoteIssuer for RMA credit notes & WORM reversals.
func WithCreditNoteIssuer(c CreditNoteIssuer) Option {
	return func(s *Service) {
		s.creditNoteIssuer = c
	}
}

// Service implements OrderService for Kitex and gRPC.
type Service struct {
	orderv1.UnimplementedOrderServiceServer
	orderRepo        db.OrderRepository
	outboxRepo       db.OutboxRepository
	inventory        inventoryv1.InventoryService
	billing          billingv1.BillingService
	creditNoteIssuer CreditNoteIssuer
}

// NewService creates a new Order domain service instance.
func NewService(orderRepo db.OrderRepository, outboxRepo db.OutboxRepository, opts ...Option) *Service {
	s := &Service{
		orderRepo:  orderRepo,
		outboxRepo: outboxRepo,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// CreateOrder processes order creation and persists it with an outbox event.
func (s *Service) CreateOrder(ctx context.Context, req *orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error) {
	if req == nil || req.CustomerId == "" || len(req.Items) == 0 {
		return nil, errors.New("customer_id and at least one item are required")
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}

	orderID := id.NewWithPrefix("ord_")
	var totalAmount int64 = 0

	dbItems := make([]*db.OrderItem, len(req.Items))
	for i, it := range req.Items {
		lineTotal := int64(it.Quantity) * it.UnitPrice
		totalAmount += lineTotal

		dbItems[i] = &db.OrderItem{
			ID:        id.NewWithPrefix("oi_"),
			OrderID:   orderID,
			ItemID:    it.ItemId,
			Quantity:  it.Quantity,
			UnitPrice: it.UnitPrice,
			CreatedBy: operator,
			UpdatedBy: operator,
		}
	}

	order := &db.Order{
		ID:             orderID,
		CustomerID:     req.CustomerId,
		TotalAmount:    totalAmount,
		Status:         "PENDING",
		IdempotencyKey: req.IdempotencyKey,
		CreatedBy:      operator,
		UpdatedBy:      operator,
	}

	itemsPayload := make([]map[string]any, len(req.Items))
	for i, it := range req.Items {
		itemsPayload[i] = map[string]any{
			"item_id":    it.ItemId,
			"quantity":   it.Quantity,
			"unit_price": it.UnitPrice,
		}
	}

	// Prepare Transactional Outbox payload for NATS JetStream propagation
	payloadBytes, _ := sonic.Marshal(map[string]any{
		"order_id":     order.ID,
		"customer_id":  order.CustomerID,
		"total_amount": order.TotalAmount,
		"status":       order.Status,
		"items":        itemsPayload,
	})

	outboxEvent := &db.OutboxEvent{
		ID:            id.NewWithPrefix("evt_"),
		AggregateType: "order",
		AggregateID:   order.ID,
		EventType:     "order.created",
		Payload:       payloadBytes,
		Status:        "PENDING",
		RetryCount:    0,
		CreatedBy:     operator,
		UpdatedBy:     operator,
	}

	// Atomically persist Order + OrderItems + OutboxEvent in single DB transaction (P1)
	if err := s.orderRepo.CreateWithOutbox(ctx, order, dbItems, outboxEvent); err != nil {
		if errors.Is(err, db.ErrDuplicateKey) && req.IdempotencyKey != "" {
			if existing, getErr := s.orderRepo.GetByIdempotencyKey(ctx, req.IdempotencyKey); getErr == nil && existing != nil {
				items, _ := s.orderRepo.ListItems(ctx, existing.ID)
				return &orderv1.CreateOrderResponse{
					Order: toProtoOrder(existing, items),
				}, nil
			}
		}
		return nil, fmt.Errorf("failed to persist order and outbox event: %w", err)
	}

	return &orderv1.CreateOrderResponse{
		Order: toProtoOrder(order, dbItems),
	}, nil
}

func (s *Service) GetOrder(ctx context.Context, req *orderv1.GetOrderRequest) (*orderv1.GetOrderResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("order id is required")
	}

	order, err := s.orderRepo.Get(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	items, err := s.orderRepo.ListItems(ctx, order.ID)
	if err != nil {
		return nil, err
	}

	return &orderv1.GetOrderResponse{
		Order: toProtoOrder(order, items),
	}, nil
}

func (s *Service) ListOrders(ctx context.Context, req *orderv1.ListOrdersRequest) (*orderv1.ListOrdersResponse, error) {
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

	var orders []*db.Order
	var err error
	if req != nil && req.CustomerId != "" {
		orders, err = s.orderRepo.ListByCustomer(ctx, req.CustomerId, limit, offset)
	} else {
		orders, err = s.orderRepo.ListRecent(ctx, limit, offset)
	}
	if err != nil {
		return nil, err
	}

	protoOrders := make([]*orderv1.Order, len(orders))
	for i, o := range orders {
		items, _ := s.orderRepo.ListItems(ctx, o.ID)
		protoOrders[i] = toProtoOrder(o, items)
	}

	return &orderv1.ListOrdersResponse{
		Orders: protoOrders,
		Total:  int64(len(protoOrders)),
	}, nil
}

// CancelOrder transitions order status from PENDING or CONFIRMED to CANCELLED and creates an outbox event.
func (s *Service) CancelOrder(ctx context.Context, req *orderv1.CancelOrderRequest) (*orderv1.CancelOrderResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("order id is required")
	}

	order, err := s.orderRepo.Get(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	if order.Status == "CANCELLED" {
		return nil, errors.New("order is already cancelled")
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}

	items, err := s.orderRepo.ListItems(ctx, order.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to list order items: %w", err)
	}

	// 1. Update order status in DB
	if err := s.orderRepo.UpdateStatus(ctx, order.ID, "CANCELLED", operator); err != nil {
		return nil, fmt.Errorf("failed to update order status: %w", err)
	}

	// 2. Prepare Outbox Event (order.cancelled)
	itemsPayload := make([]map[string]any, len(items))
	for i, it := range items {
		itemsPayload[i] = map[string]any{
			"item_id":    it.ItemID,
			"quantity":   it.Quantity,
			"unit_price": it.UnitPrice,
		}
	}

	payloadBytes, _ := sonic.Marshal(map[string]any{
		"order_id":        order.ID,
		"customer_id":     order.CustomerID,
		"total_amount":    order.TotalAmount,
		"previous_status": order.Status,
		"status":          "CANCELLED",
		"reason":          req.Reason,
		"items":           itemsPayload,
	})

	outboxEvent := &db.OutboxEvent{
		ID:            id.NewWithPrefix("evt_"),
		AggregateType: "order",
		AggregateID:   order.ID,
		EventType:     "order.cancelled",
		Payload:       payloadBytes,
		Status:        "PENDING",
		RetryCount:    0,
		CreatedBy:     operator,
		UpdatedBy:     operator,
	}

	if s.outboxRepo != nil {
		if err := s.outboxRepo.Create(ctx, outboxEvent); err != nil {
			return nil, fmt.Errorf("failed to create cancellation outbox event: %w", err)
		}
	}

	order.Status = "CANCELLED"
	order.UpdatedBy = operator
	return &orderv1.CancelOrderResponse{
		Order: toProtoOrder(order, items),
	}, nil
}

// PartialFulfillmentResult captures the outcome of a partial shipment and backorder step.
type PartialFulfillmentResult struct {
	OrderItem     *db.OrderItem
	OrderStatus   string
	Invoice       *billingv1.Invoice
	ShippedAmount int64
}

// FulfillOrderPartial ships qty units of itemID for orderID, deducts reserved stock,
// issues a partial invoice for the shipped amount, and transitions order status
// between PARTIALLY_FULFILLED and FULFILLED (Scenario 01: Partial Fulfillment & Backorder).
func (s *Service) FulfillOrderPartial(ctx context.Context, orderID, itemID string, qty int32, idempotencyKey, operator string) (*PartialFulfillmentResult, error) {
	if orderID == "" || itemID == "" {
		return nil, errors.New("order_id and item_id are required")
	}
	if qty <= 0 {
		return nil, db.ErrInvalidFulfillmentQty
	}
	if operator == "" {
		operator = "system"
	}

	fulfillRepo, ok := s.orderRepo.(db.OrderFulfillmentRepository)
	if !ok {
		return nil, errors.New("order repository does not support partial fulfillment")
	}

	ord, err := s.orderRepo.Get(ctx, orderID)
	if err != nil {
		return nil, err
	}
	if ord.Status == "CANCELLED" {
		return nil, errors.New("cannot fulfill a cancelled order")
	}

	updatedItem, newStatus, err := fulfillRepo.FulfillOrderItem(ctx, orderID, itemID, qty, operator)
	if err != nil {
		return nil, err
	}

	if s.inventory != nil {
		refKey := orderID
		if idempotencyKey != "" {
			refKey = orderID + ":" + idempotencyKey
		}
		if _, err := s.inventory.DeductStock(ctx, &inventoryv1.DeductStockRequest{
			ItemId:   itemID,
			Quantity: qty,
			OrderId:  refKey,
			Operator: operator,
		}); err != nil {
			return nil, fmt.Errorf("deduct stock for partial fulfillment: %w", err)
		}
	}

	shippedAmount := int64(qty) * updatedItem.UnitPrice
	var issuedInv *billingv1.Invoice
	if s.billing != nil && shippedAmount > 0 {
		ik := idempotencyKey
		if ik == "" {
			ik = fmt.Sprintf("inv_part_%s_%s", orderID, id.New())
		}
		invRes, err := s.billing.CreateInvoice(ctx, &billingv1.CreateInvoiceRequest{
			OrderId:        orderID,
			CustomerId:     ord.CustomerID,
			Amount:         shippedAmount,
			IdempotencyKey: ik,
		})
		if err != nil {
			return nil, fmt.Errorf("issue partial invoice: %w", err)
		}
		issuedInv = invRes.Invoice
	}

	return &PartialFulfillmentResult{
		OrderItem:     updatedItem,
		OrderStatus:   newStatus,
		Invoice:       issuedInv,
		ShippedAmount: shippedAmount,
	}, nil
}

// ProcessRMA handles customer returns for previously fulfilled order items:
// validates returnQty <= (fulfilled_quantity - already_returned), restores sellable inventory,
// issues a negative Credit Note + WORM reversal journal, and records the RMA (Scenario 03).
func (s *Service) ProcessRMA(ctx context.Context, orderID, invoiceID, itemID string, returnQty int32, reason, operator string) (*db.ReturnAuthorization, error) {
	if orderID == "" || itemID == "" {
		return nil, errors.New("order_id and item_id are required")
	}
	if returnQty <= 0 {
		return nil, db.ErrInvalidReturnQty
	}
	if operator == "" {
		operator = "system"
	}

	fulfillRepo, ok := s.orderRepo.(db.OrderFulfillmentRepository)
	if !ok {
		return nil, errors.New("order repository does not support RMA")
	}

	ord, err := s.orderRepo.Get(ctx, orderID)
	if err != nil {
		return nil, err
	}
	items, err := s.orderRepo.ListItems(ctx, orderID)
	if err != nil {
		return nil, err
	}

	var target *db.OrderItem
	for _, it := range items {
		if it.ItemID == itemID {
			target = it
			break
		}
	}
	if target == nil {
		return nil, db.ErrNotFound
	}

	existingRMAs, err := fulfillRepo.ListReturnAuthorizations(ctx, orderID)
	if err != nil {
		return nil, err
	}
	var alreadyReturned int32
	for _, r := range existingRMAs {
		if r.ItemID == itemID {
			alreadyReturned += r.Quantity
		}
	}
	if alreadyReturned+returnQty > target.FulfilledQuantity {
		return nil, db.ErrOverReturn
	}

	if s.inventory != nil {
		if _, err := s.inventory.Restock(ctx, &inventoryv1.RestockRequest{
			ItemId:   itemID,
			Quantity: returnQty,
			Operator: operator,
		}); err != nil {
			return nil, fmt.Errorf("restock returned item: %w", err)
		}
	}

	refundAmount := int64(returnQty) * target.UnitPrice
	var creditNoteID, journalID string
	if s.creditNoteIssuer != nil && refundAmount > 0 {
		cn, je, err := s.creditNoteIssuer.IssueCreditNote(ctx, orderID, invoiceID, ord.CustomerID, refundAmount, reason, operator)
		if err != nil {
			return nil, fmt.Errorf("issue credit note for RMA: %w", err)
		}
		if cn != nil {
			creditNoteID = cn.ID
		}
		if je != nil {
			journalID = je.ID
		}
	}

	rma := &db.ReturnAuthorization{
		ID:             id.NewWithPrefix("rma_"),
		OrderID:        orderID,
		InvoiceID:      invoiceID,
		CreditNoteID:   creditNoteID,
		ItemID:         itemID,
		Quantity:       returnQty,
		RefundAmount:   refundAmount,
		Reason:         reason,
		Status:         "COMPLETED",
		JournalEntryID: journalID,
		CreatedBy:      operator,
		UpdatedBy:      operator,
	}
	if err := fulfillRepo.CreateReturnAuthorization(ctx, rma); err != nil {
		return nil, fmt.Errorf("persist RMA record: %w", err)
	}
	return rma, nil
}

func toProtoOrder(o *db.Order, items []*db.OrderItem) *orderv1.Order {
	if o == nil {
		return nil
	}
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

	return &orderv1.Order{
		Id:             o.ID,
		CustomerId:     o.CustomerID,
		TotalAmount:    o.TotalAmount,
		Status:         o.Status,
		IdempotencyKey: o.IdempotencyKey,
		Items:          protoItems,
		CreatedAt:      o.CreatedAt.Format(time.RFC3339),
		UpdatedAt:      o.UpdatedAt.Format(time.RFC3339),
	}
}
