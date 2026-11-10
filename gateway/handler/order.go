package handler

import (
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"grove/gateway/middleware"
	"grove/internal/apperror"
	"grove/internal/bridge"
	customerv1 "grove/kitex_gen/customer/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	orderv1 "grove/kitex_gen/order/v1"
	productv1 "grove/kitex_gen/product/v1"
)

type OrderHandler struct {
	bridge bridge.BridgeRegistry
}

func NewOrderHandler(b bridge.BridgeRegistry) *OrderHandler {
	return &OrderHandler{bridge: b}
}

type OrderItemInput struct {
	ItemID   string `json:"item_id"`
	Quantity int32  `json:"quantity"`
}

type CreateOrderPayload struct {
	CustomerID string           `json:"customer_id"`
	Items      []OrderItemInput `json:"items"`
}

// CreateOrder handles POST /api/orders (Rule 8: Backbone Transaction Flow).
func (h *OrderHandler) CreateOrder(ctx context.Context, c *app.RequestContext) {
	idempotencyKey := string(c.GetHeader("Idempotency-Key"))
	requestID := middleware.GetRequestID(ctx)

	var payload CreateOrderPayload
	if err := c.BindAndValidate(&payload); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, "malformed order payload", consts.StatusBadRequest, err))
		return
	}

	if payload.CustomerID == "" || len(payload.Items) == 0 {
		c.Error(apperror.New(apperror.ErrInvalidInput, "customer_id and at least one item are required", consts.StatusBadRequest))
		return
	}

	// 1. Fetch products to get pricing and verify existence
	orderItems := make([]*orderv1.CreateOrderItemInput, len(payload.Items))
	var orderTotal int64
	for i, it := range payload.Items {
		prodRes, err := h.bridge.Product().GetProduct(ctx, &productv1.GetProductRequest{Id: it.ItemID})
		if err != nil {
			c.Error(apperror.Wrap(apperror.ErrNotFound, "referenced product not found", consts.StatusNotFound, err))
			return
		}

		orderItems[i] = &orderv1.CreateOrderItemInput{
			ItemId:    it.ItemID,
			Quantity:  it.Quantity,
			UnitPrice: prodRes.Product.Price,
		}
		orderTotal += prodRes.Product.Price * int64(it.Quantity)
	}

	// If running under Modular Monolith with Orchestrator, dispatch via CreateOrderAtomic
	if orch := h.bridge.Orchestrator(); orch != nil {
		orderRes, err := orch.CreateOrderAtomic(ctx, &orderv1.CreateOrderRequest{
			CustomerId:     payload.CustomerID,
			Items:          orderItems,
			IdempotencyKey: idempotencyKey,
			Operator:       "gateway:" + requestID,
		})
		if err != nil {
			if strings.Contains(err.Error(), "credit limit exceeded") {
				c.Error(apperror.New(apperror.ErrInvalidInput, err.Error(), consts.StatusBadRequest))
				return
			}
			if strings.Contains(err.Error(), "insufficient stock") {
				c.Error(apperror.New(apperror.ErrInventoryShortage, err.Error(), consts.StatusConflict))
				return
			}
			c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to process order atomically", consts.StatusInternalServerError, err))
			return
		}
		c.JSON(consts.StatusCreated, orderRes.Order)
		return
	}

	// 2. Validate customer credit limit (Rule: Credit Control B2B)
	if h.bridge.Customer() != nil {
		creditRes, err := h.bridge.Customer().CheckCreditLimit(ctx, &customerv1.CheckCreditLimitRequest{
			CustomerId:  payload.CustomerID,
			OrderAmount: orderTotal,
		})
		if err != nil {
			c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to check customer credit limit", consts.StatusInternalServerError, err))
			return
		}
		if creditRes != nil && !creditRes.Allowed {
			if !strings.Contains(creditRes.Reason, "not found") {
				c.Error(apperror.New(apperror.ErrInvalidInput, "credit limit exceeded: "+creditRes.Reason, consts.StatusBadRequest))
				return
			}
		}
	}

	// 3. Reserve Stock for all items (Compensating transaction pattern if any fails)
	var reservedItems []OrderItemInput
	for _, it := range payload.Items {
		resvRes, err := h.bridge.Inventory().ReserveStock(ctx, &inventoryv1.ReserveStockRequest{
			ItemId:   it.ItemID,
			Quantity: it.Quantity,
			Operator: "gateway:" + requestID,
		})
		if err != nil || !resvRes.Success {
			// Rollback previously reserved items
			for _, r := range reservedItems {
				_, _ = h.bridge.Inventory().ReleaseStock(ctx, &inventoryv1.ReleaseStockRequest{
					ItemId:   r.ItemID,
					Quantity: r.Quantity,
					Operator: "gateway:compensation",
				})
			}
			c.Error(apperror.New(apperror.ErrInventoryShortage, "insufficient stock for item "+it.ItemID, consts.StatusConflict))
			return
		}
		reservedItems = append(reservedItems, it)
	}

	// 3. Persist Order with Outbox Event
	orderRes, err := h.bridge.Order().CreateOrder(ctx, &orderv1.CreateOrderRequest{
		CustomerId:     payload.CustomerID,
		Items:          orderItems,
		IdempotencyKey: idempotencyKey,
		Operator:       "gateway:" + requestID,
	})
	if err != nil {
		// Rollback reservations
		for _, r := range reservedItems {
			_, _ = h.bridge.Inventory().ReleaseStock(ctx, &inventoryv1.ReleaseStockRequest{
				ItemId:   r.ItemID,
				Quantity: r.Quantity,
				Operator: "gateway:compensation",
			})
		}
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to persist order", consts.StatusInternalServerError, err))
		return
	}

	c.JSON(consts.StatusCreated, orderRes.Order)
}

func (h *OrderHandler) GetOrder(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "order id is required", consts.StatusBadRequest))
		return
	}

	res, err := h.bridge.Order().GetOrder(ctx, &orderv1.GetOrderRequest{Id: id})
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrNotFound, "order not found", consts.StatusNotFound, err))
		return
	}

	c.JSON(consts.StatusOK, res.Order)
}

type CancelOrderPayload struct {
	Reason string `json:"reason"`
}

// CancelOrder handles POST /api/orders/:id/cancel (Saga compensation trigger).
func (h *OrderHandler) CancelOrder(ctx context.Context, c *app.RequestContext) {
	orderID := c.Param("id")
	if orderID == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "order id is required", consts.StatusBadRequest))
		return
	}

	var payload CancelOrderPayload
	_ = c.BindAndValidate(&payload)
	if payload.Reason == "" {
		payload.Reason = "customer_request"
	}

	requestID := middleware.GetRequestID(ctx)
	operator := "gateway:" + requestID

	var (
		res *orderv1.CancelOrderResponse
		err error
	)
	if orch := h.bridge.Orchestrator(); orch != nil {
		res, err = orch.CancelOrderAtomic(ctx, orderID, payload.Reason, operator)
	} else {
		res, err = h.bridge.Order().CancelOrder(ctx, &orderv1.CancelOrderRequest{
			Id:       orderID,
			Reason:   payload.Reason,
			Operator: operator,
		})
	}
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInvalidInput, err.Error(), consts.StatusBadRequest, err))
		return
	}

	c.JSON(consts.StatusOK, res.Order)
}
