package event

import (
	"context"
	"errors"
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

const (
	// MaxDeliverAttempts bounds redelivery so a permanently failing message
	// cannot occupy the max_ack_pending window forever (poison pill).
	MaxDeliverAttempts = 5
	baseRetryDelay     = 200 * time.Millisecond
	maxRetryDelay      = 5 * time.Second

	// The push callback runs messages serially, so queue wait is roughly
	// maxAckPending x per-message latency. It must stay far below ackWait, otherwise
	// queued messages expire and are redelivered while their first copy is still waiting.
	maxAckPending = 256
	ackWait       = 30 * time.Second
)

// retryDelay returns the exponential backoff delay for the given delivery attempt (1-based).
func retryDelay(attempt uint64) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := baseRetryDelay
	for i := uint64(1); i < attempt; i++ {
		d *= 2
		if d >= maxRetryDelay {
			return maxRetryDelay
		}
	}
	return d
}

// settleFailure terminates a message that exhausted its attempts, otherwise
// schedules a delayed redelivery. It reports whether the message was terminated.
func settleFailure(msg *nats.Msg) (terminated bool) {
	var delivered uint64 = 1
	if md, err := msg.Metadata(); err == nil {
		delivered = md.NumDelivered
	}
	if delivered >= MaxDeliverAttempts {
		if err := msg.Term(); err != nil {
			logger.Error("[OrderFulfillmentConsumer] failed to terminate exhausted message", zap.Error(err))
		}
		return true
	}
	if err := msg.NakWithDelay(retryDelay(delivered)); err != nil {
		logger.Error("[OrderFulfillmentConsumer] failed to nak message", zap.Error(err))
	}
	return false
}

// ensureConsumerPolicy updates a pre-existing durable consumer created before
// the bounded policy (max_deliver=-1, ack_wait=5s, max_ack_pending=1000) so
// that subscribing does not fail on a configuration mismatch. A missing
// consumer is not an error.
func (c *OrderFulfillmentConsumer) ensureConsumerPolicy() error {
	stream, err := c.js.StreamNameBySubject(OrderCreatedSubject)
	if err != nil {
		return nil // stream not created yet; Subscribe will create the consumer with the new policy
	}
	info, err := c.js.ConsumerInfo(stream, DurableConsumerName)
	if err != nil {
		if errors.Is(err, nats.ErrConsumerNotFound) {
			return nil
		}
		return fmt.Errorf("failed to inspect consumer %s: %w", DurableConsumerName, err)
	}
	cfg := info.Config
	if cfg.MaxDeliver == MaxDeliverAttempts && cfg.AckWait == ackWait && cfg.MaxAckPending == maxAckPending {
		return nil
	}
	cfg.MaxDeliver = MaxDeliverAttempts
	cfg.AckWait = ackWait
	cfg.MaxAckPending = maxAckPending
	if _, err := c.js.UpdateConsumer(stream, &cfg); err != nil {
		return fmt.Errorf("failed to update consumer %s policy: %w", DurableConsumerName, err)
	}
	return nil
}

// Start initiates the JetStream push subscription.
func (c *OrderFulfillmentConsumer) Start(ctx context.Context) error {
	if err := c.ensureConsumerPolicy(); err != nil {
		return err
	}
	sub, err := c.js.Subscribe(
		OrderCreatedSubject,
		func(msg *nats.Msg) {
			if err := c.HandleMessage(context.Background(), msg); err != nil {
				if settleFailure(msg) {
					logger.Error("[OrderFulfillmentConsumer] message dropped after max attempts", zap.Error(err), zap.Int("max_attempts", MaxDeliverAttempts))
				} else {
					logger.Warn("[OrderFulfillmentConsumer] message processing failed, will retry", zap.Error(err))
				}
				return
			}
			if err := msg.Ack(); err != nil {
				logger.Error("[OrderFulfillmentConsumer] failed to ack message", zap.Error(err))
			}
		},
		nats.Durable(DurableConsumerName),
		nats.ManualAck(),
		nats.AckWait(ackWait),
		nats.MaxDeliver(MaxDeliverAttempts),
		nats.MaxAckPending(maxAckPending),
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
