package events

import (
	"context"
	"fmt"
	"time"

	"ms2/infrastructure/observability"

	"github.com/redis/rueidis"
	"google.golang.org/protobuf/proto"
)

// EventBus defines the interface for publishing and subscribing to events.
type EventBus interface {
	Publish(ctx context.Context, topic string, event interface{}) error
	Subscribe(ctx context.Context, topic string, group string, consumer string, handler EventHandler) error
}

// EventHandler is a function that processes an event.
type EventHandler func(ctx context.Context, payload []byte) error

// RedisEventBus implements EventBus using Redis Streams.
type RedisEventBus struct {
	client rueidis.Client
}

// NewRedisEventBus creates a new RedisEventBus.
func NewRedisEventBus(client rueidis.Client) *RedisEventBus {
	return &RedisEventBus{client: client}
}

// Publish publishes an event to a Redis Stream topic (MsgPack encoded).
func (b *RedisEventBus) Publish(ctx context.Context, topic string, event interface{}) error {
	// Marshal the event using protobuf
	msg, ok := event.(proto.Message)
	if !ok {
		return fmt.Errorf("event does not implement proto.Message")
	}
	payload, err := proto.Marshal(msg)
	if err != nil {
		return fmt.Errorf("failed to marshal event (proto): %w", err)
	}

	// XADD topic * payload <protobuf>
	cmd := b.client.B().Xadd().Key(topic).Id("*").FieldValue().FieldValue("payload", string(payload)).Build()
	err = b.client.Do(ctx, cmd).Error()
	if err != nil {
		observability.Error().Err(err).Str("topic", topic).Msg("Failed to publish event")
		return fmt.Errorf("failed to publish to redis: %w", err)
	}

	observability.Info().Str("topic", topic).Msg("Event published")
	return nil
}

// Subscribe subscribes to a Redis Stream topic using a Consumer Group.
// This function blocks and should be run in a goroutine.
func (b *RedisEventBus) Subscribe(ctx context.Context, topic string, group string, consumer string, handler EventHandler) error {
	// 1. Create Consumer Group (if not exists)
	// XGROUP CREATE topic group $ MKSTREAM
	err := b.client.Do(ctx, b.client.B().XgroupCreate().Key(topic).Group(group).Id("$").Mkstream().Build()).Error()
	if err != nil && !rueidis.IsRedisBusyGroup(err) {
		return fmt.Errorf("failed to create consumer group: %w", err)
	}

	observability.Info().Str("topic", topic).Str("group", group).Msg("Subscribed to event stream")

	// 2. Consume Loop
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			// XREADGROUP GROUP group consumer COUNT 10 BLOCK 2000 STREAMS topic >
			// Fix order: Count -> Block -> Streams
			resp := b.client.Do(ctx, b.client.B().Xreadgroup().Group(group, consumer).Count(10).Block(2000).Streams().Key(topic).Id(">").Build())
			if err := resp.Error(); err != nil {
				if !rueidis.IsRedisNil(err) {
					observability.Error().Err(err).Str("topic", topic).Msg("XREADGROUP error")
					time.Sleep(time.Second) // Backoff
				}
				continue
			}

			// Process Messages
			streams, _ := resp.AsXRead()
			for _, entries := range streams {
				for _, msg := range entries {
					var payloadStr string
					if v, ok := msg.FieldValues["payload"]; ok {
						payloadStr = v
					} else {
						b.ack(ctx, topic, group, msg.ID)
						continue
					}

					if err := handler(ctx, []byte(payloadStr)); err != nil {
						observability.Error().Err(err).Str("id", msg.ID).Msg("Event handler failed")
						continue
					}

					b.ack(ctx, topic, group, msg.ID)
				}
			}
		}
	}
}

func (b *RedisEventBus) ack(ctx context.Context, topic, group, id string) {
	b.client.Do(ctx, b.client.B().Xack().Key(topic).Group(group).Id(id).Build())
}


