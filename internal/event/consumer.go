package event

import (
	"context"
	"fmt"
	"time"

	"github.com/bytedance/sonic"
	"github.com/nats-io/nats.go"
	"go.uber.org/zap"
	"grove/internal/bridge"
	"grove/internal/logger"
	billingv1 "grove/kitex_gen/billing/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
)

const (
	OrderCreatedSubject = "grove.events.order.created"
	DurableConsumerName = "grove-order-fulfillment-worker"
)

type OrderCreatedPayload struct {
	OrderID     string `json:"order_id"`
	CustomerID  string `json:"customer_id"`
	TotalAmount int64  `json:"total_amount"`
	Status      string `json:"status"`
	Items       []struct {
		ItemID    string `json:"item_id"`
		Quantity  int32  `json:"quantity"`
		UnitPrice int64  `json:"unit_price"`
	} `json:"items"`
}

// OrderFulfillmentConsumer processes order.created events to deduct inventory and issue invoices.
type OrderFulfillmentConsumer struct {
	nc        *nats.Conn
	js        nats.JetStreamContext
	inventory bridge.InventoryBridge
	billing   bridge.BillingBridge
	sub       *nats.Subscription
	stopCh    chan struct{}
}

// NewOrderFulfillmentConsumer creates a new worker for order fulfillment.
func NewOrderFulfillmentConsumer(
	nc *nats.Conn,
	invBridge bridge.InventoryBridge,
	billBridge bridge.BillingBridge,
) (*OrderFulfillmentConsumer, error) {
	js, err := nc.JetStream()
	if err != nil {
		return nil, fmt.Errorf("failed to get jetstream context: %w", err)
	}

	return &OrderFulfillmentConsumer{
		nc:        nc,
		js:        js,
		inventory: invBridge,
		billing:   billBridge,
		stopCh:    make(chan struct{}),
	}, nil
}

// Start initiates the JetStream push subscription.
func (c *OrderFulfillmentConsumer) Start(ctx context.Context) error {
	sub, err := c.js.Subscribe(
		OrderCreatedSubject,
		func(msg *nats.Msg) {
			if err := c.HandleMessage(context.Background(), msg); err != nil {
				logger.Error("[OrderFulfillmentConsumer] message processing failed", zap.Error(err))
				_ = msg.Nak()
				return
			}
			_ = msg.Ack()
		},
		nats.Durable(DurableConsumerName),
		nats.ManualAck(),
		nats.AckWait(5*time.Second),
	)
	if err != nil {
		return fmt.Errorf("failed to subscribe to %s: %w", OrderCreatedSubject, err)
	}

	c.sub = sub
	return nil
}

// Stop unbinds the consumer subscription.
func (c *OrderFulfillmentConsumer) Stop() error {
	close(c.stopCh)
	if c.sub != nil {
		return c.sub.Unsubscribe()
	}
	return nil
}

// HandleMessage parses and executes stock deduction and invoice creation.
func (c *OrderFulfillmentConsumer) HandleMessage(ctx context.Context, msg *nats.Msg) error {
	var payload OrderCreatedPayload
	if err := sonic.Unmarshal(msg.Data, &payload); err != nil {
		return fmt.Errorf("failed to decode order.created payload: %w", err)
	}

	// 1. Deduct inventory for all items
	for _, it := range payload.Items {
		res, err := c.inventory.DeductStock(ctx, &inventoryv1.DeductStockRequest{
			ItemId:   it.ItemID,
			Quantity: it.Quantity,
			OrderId:  payload.OrderID,
			Operator: "worker:nats_fulfillment",
		})
		if err != nil {
			return fmt.Errorf("failed to deduct inventory for %s: %w", it.ItemID, err)
		}
		if !res.Success {
			return fmt.Errorf("deduct stock rejected for %s: %s", it.ItemID, res.ErrorMessage)
		}
	}

	// 2. Generate billing invoice with idempotency key
	idempotencyKey := fmt.Sprintf("inv_auto_%s", payload.OrderID)
	_, err := c.billing.CreateInvoice(ctx, &billingv1.CreateInvoiceRequest{
		OrderId:        payload.OrderID,
		CustomerId:     payload.CustomerID,
		Amount:         payload.TotalAmount,
		IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		return fmt.Errorf("failed to create invoice for order %s: %w", payload.OrderID, err)
	}

	return nil
}
