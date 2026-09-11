package eventbus

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	"github.com/redis/rueidis"
	"github.com/rs/zerolog/log"

	"ms2/pkg/config"
)

// Event 시스템 내부 표준 이벤트 구조체
type Event struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Payload   []byte    `json:"payload"`
	Timestamp time.Time `json:"timestamp"`
}

// Handler 이벤트 수신 핸들러 함수
type Handler func(ctx context.Context, event Event) error

// EventBus Redis Streams 기반 이벤트 버스 인터페이스
type EventBus interface {
	Publish(ctx context.Context, eventType string, payload any) (string, error)
	Subscribe(ctx context.Context, eventType string, handler Handler) error
	Start(ctx context.Context) error
	Stop()
}

type redisStreamEventBus struct {
	client        rueidis.Client
	streamName    string
	consumerGroup string
	consumerID    string
	batchSize     int64
	handlers      map[string][]Handler
	mu            sync.RWMutex
	stopChan      chan struct{}
	wg            sync.WaitGroup
}

// NewRedisEventBus Redis Streams 기반 EventBus 생성
func NewRedisEventBus(client rueidis.Client, cfg config.EventBusConfig) EventBus {
	return &redisStreamEventBus{
		client:        client,
		streamName:    cfg.StreamName,
		consumerGroup: cfg.ConsumerGroup,
		consumerID:    fmt.Sprintf("consumer-%s", uuid.NewString()[:8]),
		batchSize:     cfg.BatchSize,
		handlers:      make(map[string][]Handler),
		stopChan:      make(chan struct{}),
	}
}

// Publish 스트림에 이벤트 발행
func (b *redisStreamEventBus) Publish(ctx context.Context, eventType string, payload any) (string, error) {
	data, err := sonic.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("failed to marshal event payload: %w", err)
	}

	event := Event{
		ID:        uuid.NewString(),
		Type:      eventType,
		Payload:   data,
		Timestamp: time.Now().UTC(),
	}

	eventBytes, err := sonic.Marshal(event)
	if err != nil {
		return "", fmt.Errorf("failed to marshal event: %w", err)
	}

	cmd := b.client.B().Xadd().
		Key(b.streamName).
		Id("*").
		FieldValue().
		FieldValue("type", eventType).
		FieldValue("data", rueidis.BinaryString(eventBytes)).
		Build()

	res := b.client.Do(ctx, cmd)
	if err := res.Error(); err != nil {
		return "", fmt.Errorf("failed to publish event to stream: %w", err)
	}

	msgID, _ := res.ToString()
	log.Debug().
		Str("stream", b.streamName).
		Str("event_type", eventType).
		Str("msg_id", msgID).
		Msg("Event published")

	return msgID, nil
}

// Subscribe 특정 이벤트 타입에 핸들러 등록
func (b *redisStreamEventBus) Subscribe(ctx context.Context, eventType string, handler Handler) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.handlers[eventType] = append(b.handlers[eventType], handler)
	return nil
}

// Start Consumer Group 초기화 및 백그라운드 스트림 폴링 루프 실행
func (b *redisStreamEventBus) Start(ctx context.Context) error {
	// Consumer Group 생성 (이미 존재하면 무시)
	mkGroupCmd := b.client.B().XgroupCreate().
		Key(b.streamName).
		Group(b.consumerGroup).
		Id("0").
		Mkstream().
		Build()

	if err := b.client.Do(ctx, mkGroupCmd).Error(); err != nil {
		// BUSYGROUP Consumer Group name already exists 오류는 정상
		log.Debug().Err(err).Msg("Consumer group check/creation status")
	}

	b.wg.Add(1)
	go b.pollLoop()

	log.Info().
		Str("stream", b.streamName).
		Str("group", b.consumerGroup).
		Str("consumer", b.consumerID).
		Msg("EventBus worker loop started")

	return nil
}

func (b *redisStreamEventBus) pollLoop() {
	defer b.wg.Done()

	for {
		select {
		case <-b.stopChan:
			return
		default:
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			readCmd := b.client.B().Xreadgroup().
				Group(b.consumerGroup, b.consumerID).
				Count(b.batchSize).
				Block(1000).
				Streams().
				Key(b.streamName).
				Id(">").
				Build()

			resp := b.client.Do(ctx, readCmd)
			cancel()

			if err := resp.Error(); err != nil {
				if rueidis.IsRedisNil(err) {
					continue
				}
				time.Sleep(100 * time.Millisecond)
				continue
			}

			// 스트림 메시지 처리
			streamMap, err := resp.AsXRead()
			if err != nil {
				continue
			}

			for _, messages := range streamMap {
				for _, msg := range messages {
					b.processMessage(msg.ID, msg.FieldValues)
				}
			}
		}
	}
}

func (b *redisStreamEventBus) processMessage(msgID string, fieldValues map[string]string) {
	dataStr, ok := fieldValues["data"]
	if !ok {
		return
	}

	var event Event
	if err := sonic.Unmarshal([]byte(dataStr), &event); err != nil {
		log.Error().Err(err).Str("msg_id", msgID).Msg("Failed to unmarshal event message")
		return
	}

	b.mu.RLock()
	handlers := b.handlers[event.Type]
	allHandlers := b.handlers["*"]
	b.mu.RUnlock()

	ctx := context.Background()
	for _, h := range append(handlers, allHandlers...) {
		if err := h(ctx, event); err != nil {
			log.Error().Err(err).Str("event_type", event.Type).Str("event_id", event.ID).Msg("Handler error processing event")
		}
	}

	// ACK
	ackCmd := b.client.B().Xack().Key(b.streamName).Group(b.consumerGroup).Id(msgID).Build()
	_ = b.client.Do(ctx, ackCmd)
}

// Stop 이벤트 버스 종료
func (b *redisStreamEventBus) Stop() {
	close(b.stopChan)
	b.wg.Wait()
	log.Info().Msg("EventBus worker stopped")
}
