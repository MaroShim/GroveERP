package event

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"go.uber.org/zap"
	"grove/internal/db"
	"grove/internal/logger"
)

const (
	DefaultStreamName = "GROVE_EVENTS"
	DefaultSubjectPrefix = "grove.events"
)

// OutboxDispatcher polls the outbox_events table and publishes pending events to NATS JetStream.
type OutboxDispatcher struct {
	repo       db.OutboxRepository
	nc         *nats.Conn
	js         nats.JetStreamContext
	streamName string
	interval   time.Duration
	batchSize  int32
	stopCh     chan struct{}
}

// Option configures the OutboxDispatcher.
type Option func(*OutboxDispatcher)

func WithInterval(d time.Duration) Option {
	return func(o *OutboxDispatcher) {
		o.interval = d
	}
}

func WithBatchSize(size int32) Option {
	return func(o *OutboxDispatcher) {
		o.batchSize = size
	}
}

func WithStreamName(name string) Option {
	return func(o *OutboxDispatcher) {
		o.streamName = name
	}
}

// NewOutboxDispatcher creates and initializes an OutboxDispatcher with JetStream stream verification.
func NewOutboxDispatcher(repo db.OutboxRepository, nc *nats.Conn, opts ...Option) (*OutboxDispatcher, error) {
	js, err := nc.JetStream()
	if err != nil {
		return nil, fmt.Errorf("failed to get jetstream context: %w", err)
	}

	d := &OutboxDispatcher{
		repo:       repo,
		nc:         nc,
		js:         js,
		streamName: DefaultStreamName,
		interval:   100 * time.Millisecond,
		batchSize:  200,
		stopCh:     make(chan struct{}),
	}

	for _, opt := range opts {
		opt(d)
	}

	// Ensure JetStream stream exists
	streamSubject := fmt.Sprintf("%s.>", DefaultSubjectPrefix)
	streamInfo, err := js.StreamInfo(d.streamName)
	if err != nil || streamInfo == nil {
		_, err = js.AddStream(&nats.StreamConfig{
			Name:     d.streamName,
			Subjects: []string{streamSubject},
			Storage:  nats.FileStorage,
		})
		if err != nil && !strings.Contains(err.Error(), "already in use") {
			return nil, fmt.Errorf("failed to create jetstream stream %q: %w", d.streamName, err)
		}
	}

	return d, nil
}

// Start begins the polling loop in a non-blocking goroutine with adaptive backlog draining.
func (d *OutboxDispatcher) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(d.interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-d.stopCh:
				return
			case <-ticker.C:
				// Adaptive drain: keep dispatching immediately while a full batch was processed
				for {
					count, err := d.DispatchOnce(ctx)
					if err != nil {
						logger.WithContext(ctx).Error("[OutboxDispatcher] dispatch cycle error", zap.Error(err))
						break
					}
					// If the batch was not completely full, wait for the next ticker tick
					if count < int(d.batchSize) {
						break
					}
					// Check for cancellation between adaptive batches
					select {
					case <-ctx.Done():
						return
					case <-d.stopCh:
						return
					default:
					}
				}
			}
		}
	}()
}

// Stop stops the background polling loop.
func (d *OutboxDispatcher) Stop() {
	close(d.stopCh)
}

type pendingPublish struct {
	id     string
	future nats.PubAckFuture
}

// DispatchOnce processes a single batch of pending outbox events using pipelined async publishing.
func (d *OutboxDispatcher) DispatchOnce(ctx context.Context) (int, error) {
	events, err := d.repo.ListPending(ctx, d.batchSize)
	if err != nil {
		return 0, fmt.Errorf("failed to list pending events: %w", err)
	}

	if len(events) == 0 {
		return 0, nil
	}

	pending := make([]pendingPublish, 0, len(events))
	for _, ev := range events {
		subj := fmt.Sprintf("%s.%s", DefaultSubjectPrefix, ev.EventType)

		msg := &nats.Msg{
			Subject: subj,
			Data:    ev.Payload,
			Header:  nats.Header{},
		}
		// Built-in NATS deduplication using event ID
		msg.Header.Set(nats.MsgIdHdr, ev.ID)
		msg.Header.Set("X-Aggregate-Type", ev.AggregateType)
		msg.Header.Set("X-Aggregate-ID", ev.AggregateID)
		msg.Header.Set("X-Event-Type", ev.EventType)

		future, pubErr := d.js.PublishMsgAsync(msg)
		if pubErr != nil {
			logger.WithContext(ctx).Warn("[OutboxDispatcher] failed to enqueue async publish",
				zap.String("event_id", ev.ID),
				zap.Error(pubErr),
			)
			_ = d.repo.IncrementRetry(ctx, ev.ID, "dispatcher")
			continue
		}

		pending = append(pending, pendingPublish{id: ev.ID, future: future})
	}

	dispatchedIDs := make([]string, 0, len(pending))
	for _, p := range pending {
		select {
		case <-ctx.Done():
			return len(dispatchedIDs), ctx.Err()
		case <-p.future.Ok():
			dispatchedIDs = append(dispatchedIDs, p.id)
		case pubErr := <-p.future.Err():
			logger.WithContext(ctx).Warn("[OutboxDispatcher] async publish ack failed",
				zap.String("event_id", p.id),
				zap.Error(pubErr),
			)
			_ = d.repo.IncrementRetry(ctx, p.id, "dispatcher")
		}
	}

	if len(dispatchedIDs) > 0 {
		if err := d.repo.MarkPublishedBatch(ctx, dispatchedIDs, "dispatcher"); err != nil {
			logger.WithContext(ctx).Error("[OutboxDispatcher] failed to mark batch events published",
				zap.Int("count", len(dispatchedIDs)),
				zap.Error(err),
			)
			return 0, err
		}
	}

	return len(dispatchedIDs), nil
}
