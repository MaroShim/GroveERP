package event

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bytedance/sonic"
	"github.com/nats-io/nats.go"
	"go.uber.org/zap"
	"grove/internal/bridge"
	"grove/internal/logger"
	billingv1 "grove/kitex_gen/billing/v1"
	customerv1 "grove/kitex_gen/customer/v1"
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
	nc          *nats.Conn
	js          nats.JetStreamContext
	inventory   bridge.InventoryBridge
	billing     bridge.BillingBridge
	customer    bridge.CustomerBridge
	sub         *nats.Subscription
	stopCh      chan struct{}
	msgCh       chan *nats.Msg
	workerCount int
	dlq         DLQManager
	wg          sync.WaitGroup
	stopOnce    sync.Once
}

// ConsumerOption configures OrderFulfillmentConsumer.
type ConsumerOption func(*OrderFulfillmentConsumer)

// WithCustomer configures customer bridge to track customer outstanding balance upon invoice creation.
func WithCustomer(cb bridge.CustomerBridge) ConsumerOption {
	return func(c *OrderFulfillmentConsumer) {
		c.customer = cb
	}
}

// WithWorkerCount sets the number of concurrent worker goroutines.
func WithWorkerCount(workers int) ConsumerOption {
	return func(c *OrderFulfillmentConsumer) {
		if workers > 0 {
			c.workerCount = workers
		}
	}
}

// WithDLQManager configures Dead Letter Queue management for isolating exhausted messages.
func WithDLQManager(dlq DLQManager) ConsumerOption {
	return func(c *OrderFulfillmentConsumer) {
		c.dlq = dlq
	}
}

// NewOrderFulfillmentConsumer creates a new worker for order fulfillment.
func NewOrderFulfillmentConsumer(
	nc *nats.Conn,
	invBridge bridge.InventoryBridge,
	billBridge bridge.BillingBridge,
	opts ...ConsumerOption,
) (*OrderFulfillmentConsumer, error) {
	js, err := nc.JetStream()
	if err != nil {
		return nil, fmt.Errorf("failed to get jetstream context: %w", err)
	}

	c := &OrderFulfillmentConsumer{
		nc:          nc,
		js:          js,
		inventory:   invBridge,
		billing:     billBridge,
		stopCh:      make(chan struct{}),
		msgCh:       make(chan *nats.Msg, maxAckPending),
		workerCount: 16,
	}

	for _, opt := range opts {
		opt(c)
	}

	return c, nil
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

// extractDeliverAttempts gets the delivery count from JetStream metadata, with a fallback
// for test environments where msg.Sub is not bound to a live connection.
func extractDeliverAttempts(msg *nats.Msg) uint64 {
	if md, err := msg.Metadata(); err == nil && md != nil {
		return md.NumDelivered
	}
	if strings.HasPrefix(msg.Reply, "$JS.ACK.") {
		parts := strings.Split(msg.Reply, ".")
		if len(parts) >= 9 {
			if n, err := strconv.ParseUint(parts[4], 10, 64); err == nil {
				return n
			}
		}
	}
	return 1
}

// settleFailure terminates a message that exhausted its attempts, otherwise
// schedules a delayed redelivery. If DLQManager is configured, it isolates the message
// before terminating it from the main stream.
func (c *OrderFulfillmentConsumer) settleFailure(msg *nats.Msg, procErr error) (terminated bool) {
	delivered := extractDeliverAttempts(msg)
	if delivered >= MaxDeliverAttempts {
		if c.dlq != nil {
			var traceID string
			if msg.Header != nil {
				traceID = msg.Header.Get("X-Request-ID")
			}
			if _, err := c.dlq.Isolate(context.Background(), msg.Subject, msg.Data, procErr, delivered, traceID); err != nil {
				logger.Error("[OrderFulfillmentConsumer] failed to isolate message to DLQ", zap.Error(err))
			}
		}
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

// settleFailureStandalone is a helper for legacy tests without a consumer instance.
func settleFailure(msg *nats.Msg) (terminated bool) {
	c := &OrderFulfillmentConsumer{}
	return c.settleFailure(msg, nil)
}

// ensureConsumerPolicy updates a pre-existing durable consumer created before
// the bounded policy (max_deliver=-1, ack_wait=5s, max_ack_pending=1000) so
// that subscribing does not fail on a configuration mismatch. A missing
// consumer is not an error.
func (c *OrderFulfillmentConsumer) ensureConsumerPolicy() error {
	stream, err := c.js.StreamNameBySubject(OrderCreatedSubject)
	if err != nil {
		if errors.Is(err, nats.ErrStreamNotFound) {
			return nil // stream not created yet; Subscribe will create the consumer with the new policy
		}
		return fmt.Errorf("failed to inspect stream for %s: %w", OrderCreatedSubject, err)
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

// Start initiates the JetStream push subscription and concurrent worker pool.
func (c *OrderFulfillmentConsumer) Start(ctx context.Context) error {
	if err := c.ensureConsumerPolicy(); err != nil {
		return err
	}

	// Spawn concurrent worker pool
	for i := 0; i < c.workerCount; i++ {
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			for {
				select {
				case <-c.stopCh:
					return
				case msg, ok := <-c.msgCh:
					if !ok {
						return
					}
					c.processMessage(msg)
				}
			}
		}()
	}

	sub, err := c.js.Subscribe(
		OrderCreatedSubject,
		func(msg *nats.Msg) {
			select {
			case <-c.stopCh:
				// Dropping or naking messages when stopping
				_ = msg.Nak()
			case c.msgCh <- msg:
			}
		},
		nats.Durable(DurableConsumerName),
		nats.ManualAck(),
		nats.AckWait(ackWait),
		nats.MaxDeliver(MaxDeliverAttempts),
		nats.MaxAckPending(maxAckPending),
	)
	if err != nil {
		if stopErr := c.Stop(); stopErr != nil {
			return fmt.Errorf("failed to subscribe to %s: %w (stop error: %v)", OrderCreatedSubject, err, stopErr)
		}
		return fmt.Errorf("failed to subscribe to %s: %w", OrderCreatedSubject, err)
	}

	c.sub = sub
	return nil
}

func (c *OrderFulfillmentConsumer) processMessage(msg *nats.Msg) {
	if err := c.HandleMessage(context.Background(), msg); err != nil {
		if c.settleFailure(msg, err) {
			logger.Error("[OrderFulfillmentConsumer] message isolated after max attempts", zap.Error(err), zap.Int("max_attempts", MaxDeliverAttempts))
		} else {
			logger.Warn("[OrderFulfillmentConsumer] message processing failed, will retry", zap.Error(err))
		}
		return
	}
	if err := msg.Ack(); err != nil {
		logger.Error("[OrderFulfillmentConsumer] failed to ack message", zap.Error(err))
	}
}

// Stop unbinds the consumer subscription and gracefully shuts down all workers.
func (c *OrderFulfillmentConsumer) Stop() error {
	var unsubErr error
	c.stopOnce.Do(func() {
		close(c.stopCh)
		if c.sub != nil {
			unsubErr = c.sub.Unsubscribe()
		}
		c.wg.Wait()
	})
	return unsubErr
}

// HandleMessage parses and executes stock deduction and invoice creation.
func (c *OrderFulfillmentConsumer) HandleMessage(ctx context.Context, msg *nats.Msg) error {
	var payload OrderCreatedPayload
	if err := sonic.Unmarshal(msg.Data, &payload); err != nil {
		return fmt.Errorf("failed to decode order.created payload: %w", err)
	}

	// If the payload has no order_id (e.g. empty or legacy notification-only event),
	// safely acknowledge without executing redundant stock deduction.
	if payload.OrderID == "" || payload.TotalAmount <= 0 {
		return nil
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

	// 3. Update customer outstanding balance if customer bridge is configured
	if c.customer != nil && payload.CustomerID != "" && payload.TotalAmount > 0 {
		_, _ = c.customer.AdjustBalance(ctx, &customerv1.AdjustBalanceRequest{
			CustomerId:  payload.CustomerID,
			DeltaAmount: payload.TotalAmount,
			ReferenceId: payload.OrderID,
			UpdatedBy:   "worker:fulfillment",
		})
	}

	return nil
}
