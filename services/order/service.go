package order

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bytedance/sonic"
	"grove/internal/db"
	"grove/internal/id"
	orderv1 "grove/kitex_gen/order/v1"
)

// Service implements OrderService for Kitex and gRPC.
type Service struct {
	orderv1.UnimplementedOrderServiceServer
	orderRepo  db.OrderRepository
	outboxRepo db.OutboxRepository
}

// NewService creates a new Order domain service instance.
func NewService(orderRepo db.OrderRepository, outboxRepo db.OutboxRepository) *Service {
	return &Service{
		orderRepo:  orderRepo,
		outboxRepo: outboxRepo,
	}
}

// CreateOrder processes order creation and persists it with an outbox event.
func (s *Service) CreateOrder(ctx context.Context, req *orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error) {
	if req == nil || req.CustomerId == "" || len(req.Items) == 0 {
		return nil, errors.New("customer_id and at least one item are required")
	}

	// Idempotency check if idempotency key is present
	if req.IdempotencyKey != "" {
		existing, err := s.orderRepo.GetByIdempotencyKey(ctx, req.IdempotencyKey)
		if err == nil && existing != nil {
			items, _ := s.orderRepo.ListItems(ctx, existing.ID)
			return &orderv1.CreateOrderResponse{
				Order: toProtoOrder(existing, items),
			}, nil
		}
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
