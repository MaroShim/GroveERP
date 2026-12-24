package event

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/bytedance/sonic"
	"github.com/nats-io/nats.go"
	"go.uber.org/zap"
	"grove/internal/id"
	"grove/internal/logger"
)

const (
	DefaultDLQStreamName      = "GROVE_EVENTS_DLQ"
	DefaultDLQSubjectPrefix   = "grove.dlq"
	DefaultDLQSubjectWildcard = "grove.dlq.>"

	DLQStatusPendingRetry = "PENDING_RETRY"
	DLQStatusFrozenManual = "FROZEN_MANUAL"
	DLQStatusReplayed     = "REPLAYED"

	ErrorTypeTransient = "transient"
	ErrorTypePermanent = "permanent"

	DefaultMaxAutoReplays = 3
	DefaultBaseReplayDelay = 1 * time.Minute
)

// DeadLetterRecord represents an isolated event with metadata, failure reasoning, and retry tracking.
type DeadLetterRecord struct {
	ID              string    `json:"id"`
	OriginalSubject string    `json:"original_subject"`
	Payload         []byte    `json:"payload"`
	ErrorMessage    string    `json:"error_message"`
	ErrorType       string    `json:"error_type"`
	DeliverAttempts uint64    `json:"deliver_attempts"`
	AutoReplayCount int       `json:"auto_replay_count"`
	MaxAutoReplays  int       `json:"max_auto_replays"`
	NextRetryAt     time.Time `json:"next_retry_at"`
	Status          string    `json:"status"`
	FailedAt        time.Time `json:"failed_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	TraceID         string    `json:"trace_id,omitempty"`
}

// IsPermanentError inspects an error to determine whether it is non-recoverable (deterministic).
func IsPermanentError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	// Deterministic / Unrecoverable conditions
	if strings.Contains(msg, "decode") ||
		strings.Contains(msg, "unmarshal") ||
		strings.Contains(msg, "syntax") ||
		strings.Contains(msg, "invalid payload") ||
		strings.Contains(msg, "foreign key") ||
		strings.Contains(msg, "not found") ||
		strings.Contains(msg, "invalid input") ||
		strings.Contains(msg, "violates check constraint") ||
		strings.Contains(msg, "malformed") {
		return true
	}
	return false
}

// DLQManager defines the interface for Dead Letter Queue operations.
type DLQManager interface {
	Isolate(ctx context.Context, originalSubject string, payload []byte, failureErr error, deliverAttempts uint64, traceID string) (*DeadLetterRecord, error)
	List(ctx context.Context) ([]*DeadLetterRecord, error)
	Get(ctx context.Context, id string) (*DeadLetterRecord, error)
	Replay(ctx context.Context, id string) error
	Purge(ctx context.Context) error
}

// NatsDLQManager manages dead-lettered messages using NATS JetStream KeyValue or Stream storage.
// We use a dedicated JetStream KeyValue store ("grove_dlq_records") for robust CRUD and state mutation,
// paired with a DLQ stream ("GROVE_EVENTS_DLQ") for event auditing.
type NatsDLQManager struct {
	js        nats.JetStreamContext
	kv        nats.KeyValue
	streamName string
	mu        sync.RWMutex
}

// EnsureDLQManager initializes the JetStream DLQ KeyValue bucket and auditing stream.
func EnsureDLQManager(js nats.JetStreamContext) (*NatsDLQManager, error) {
	// 1. Ensure KeyValue bucket for persistent record state management
	kv, err := js.KeyValue("grove_dlq_records")
	if err != nil {
		kv, err = js.CreateKeyValue(&nats.KeyValueConfig{
			Bucket:      "grove_dlq_records",
			Description: "Grove Dead Letter Queue Records with Retry State",
			History:     5,
			Storage:     nats.FileStorage,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to create dlq kv bucket: %w", err)
		}
	}

	// 2. Ensure DLQ Stream for audit log
	_, err = js.StreamInfo(DefaultDLQStreamName)
	if err != nil {
		_, err = js.AddStream(&nats.StreamConfig{
			Name:        DefaultDLQStreamName,
			Description: "Grove Dead Letter Queue Stream",
			Subjects:    []string{DefaultDLQSubjectWildcard},
			Storage:     nats.FileStorage,
			Retention:   nats.LimitsPolicy,
		})
		if err != nil && !strings.Contains(err.Error(), "already in use") {
			return nil, fmt.Errorf("failed to create dlq stream: %w", err)
		}
	}

	return &NatsDLQManager{
		js:         js,
		kv:         kv,
		streamName: DefaultDLQStreamName,
	}, nil
}

// Isolate encapsulates an exhausted message into a DeadLetterRecord and stores it in the DLQ.
func (m *NatsDLQManager) Isolate(
	ctx context.Context,
	originalSubject string,
	payload []byte,
	failureErr error,
	deliverAttempts uint64,
	traceID string,
) (*DeadLetterRecord, error) {
	now := time.Now().UTC()
	errType := ErrorTypeTransient
	status := DLQStatusPendingRetry
	nextRetry := now.Add(DefaultBaseReplayDelay)

	errMsg := ""
	if failureErr != nil {
		errMsg = failureErr.Error()
	}

	if IsPermanentError(failureErr) {
		errType = ErrorTypePermanent
		status = DLQStatusFrozenManual
		nextRetry = time.Time{} // No auto-retry
	}

	rec := &DeadLetterRecord{
		ID:              fmt.Sprintf("dlq_%s", id.New()),
		OriginalSubject: originalSubject,
		Payload:         payload,
		ErrorMessage:    errMsg,
		ErrorType:       errType,
		DeliverAttempts: deliverAttempts,
		AutoReplayCount: 0,
		MaxAutoReplays:  DefaultMaxAutoReplays,
		NextRetryAt:     nextRetry,
		Status:          status,
		FailedAt:        now,
		UpdatedAt:       now,
		TraceID:         traceID,
	}

	data, err := sonic.Marshal(rec)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal dlq record: %w", err)
	}

	// Store in KV
	if _, err := m.kv.Put(rec.ID, data); err != nil {
		return nil, fmt.Errorf("failed to store dlq record in kv: %w", err)
	}

	// Publish audit event to DLQ stream
	subject := fmt.Sprintf("%s.%s", DefaultDLQSubjectPrefix, strings.TrimPrefix(originalSubject, "grove.events."))
	_, _ = m.js.PublishMsgAsync(&nats.Msg{
		Subject: subject,
		Data:    data,
	})

	logger.Warn("[DLQ] Message isolated to Dead Letter Queue",
		zap.String("id", rec.ID),
		zap.String("original_subject", rec.OriginalSubject),
		zap.String("error_type", rec.ErrorType),
		zap.String("status", rec.Status),
		zap.String("error", rec.ErrorMessage),
	)

	return rec, nil
}

// List returns all active DeadLetterRecords from KV storage.
func (m *NatsDLQManager) List(ctx context.Context) ([]*DeadLetterRecord, error) {
	keys, err := m.kv.Keys(nats.Context(ctx))
	if err != nil {
		if errorsIsNoKeys(err) {
			return []*DeadLetterRecord{}, nil
		}
		return nil, fmt.Errorf("failed to list dlq keys: %w", err)
	}

	records := make([]*DeadLetterRecord, 0, len(keys))
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry, err := m.kv.Get(k)
		if err != nil {
			continue
		}
		var rec DeadLetterRecord
		if err := sonic.Unmarshal(entry.Value(), &rec); err == nil {
			records = append(records, &rec)
		}
	}
	return records, nil
}

// Get retrieves a single DeadLetterRecord by ID.
func (m *NatsDLQManager) Get(ctx context.Context, id string) (*DeadLetterRecord, error) {
	entry, err := m.kv.Get(id)
	if err != nil {
		return nil, fmt.Errorf("dlq record %s not found: %w", id, err)
	}
	var rec DeadLetterRecord
	if err := sonic.Unmarshal(entry.Value(), &rec); err != nil {
		return nil, fmt.Errorf("failed to decode dlq record: %w", err)
	}
	return &rec, nil
}

// Replay re-publishes the original message payload to the original subject and marks it as REPLAYED.
func (m *NatsDLQManager) Replay(ctx context.Context, id string) error {
	rec, err := m.Get(ctx, id)
	if err != nil {
		return err
	}

	msg := &nats.Msg{
		Subject: rec.OriginalSubject,
		Data:    rec.Payload,
		Header:  nats.Header{},
	}
	msg.Header.Set("X-Grove-DLQ-ID", rec.ID)
	msg.Header.Set("X-Grove-Replay", "true")

	if _, err := m.js.PublishMsg(msg); err != nil {
		return fmt.Errorf("failed to re-publish message to %s: %w", rec.OriginalSubject, err)
	}

	rec.Status = DLQStatusReplayed
	rec.UpdatedAt = time.Now().UTC()

	data, err := sonic.Marshal(rec)
	if err != nil {
		return err
	}
	if _, err := m.kv.Put(rec.ID, data); err != nil {
		return fmt.Errorf("failed to update dlq status to REPLAYED: %w", err)
	}

	logger.Info("[DLQ] Message replayed to original subject",
		zap.String("id", rec.ID),
		zap.String("target_subject", rec.OriginalSubject),
	)
	return nil
}

// Purge removes all dead letter records from the KV bucket.
func (m *NatsDLQManager) Purge(ctx context.Context) error {
	keys, err := m.kv.Keys()
	if err != nil {
		if errorsIsNoKeys(err) {
			return nil
		}
		return err
	}
	for _, k := range keys {
		_ = m.kv.Delete(k)
	}
	logger.Info("[DLQ] Purged all dead letter records", zap.Int("purged_count", len(keys)))
	return nil
}

func errorsIsNoKeys(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "no keys") || strings.Contains(err.Error(), "10090")
}

// AutoReplayer runs a periodic background daemon checking for eligible PENDING_RETRY records.
type AutoReplayer struct {
	manager  DLQManager
	interval time.Duration
	stopCh   chan struct{}
	wg       sync.WaitGroup
	running  bool
	mu       sync.Mutex
}

// NewAutoReplayer creates a new AutoReplayer worker.
func NewAutoReplayer(manager DLQManager, interval time.Duration) *AutoReplayer {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	return &AutoReplayer{
		manager:  manager,
		interval: interval,
		stopCh:   make(chan struct{}),
	}
}

// Start spawns the auto-replay background loop.
func (r *AutoReplayer) Start(ctx context.Context) {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return
	}
	r.running = true
	r.mu.Unlock()

	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		ticker := time.NewTicker(r.interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-r.stopCh:
				return
			case <-ticker.C:
				r.ProcessPending(ctx)
			}
		}
	}()
}

// ProcessPending performs a single pass over PENDING_RETRY records, replaying eligible transient errors.
func (r *AutoReplayer) ProcessPending(ctx context.Context) int {
	records, err := r.manager.List(ctx)
	if err != nil {
		logger.Error("[AutoReplayer] failed to list dlq records", zap.Error(err))
		return 0
	}

	replayedCount := 0
	now := time.Now().UTC()

	for _, rec := range records {
		if rec.Status != DLQStatusPendingRetry {
			continue
		}
		if rec.ErrorType != ErrorTypeTransient {
			continue
		}
		if !rec.NextRetryAt.IsZero() && rec.NextRetryAt.After(now) {
			continue
		}

		// Check if max auto-replays exceeded
		if rec.AutoReplayCount >= rec.MaxAutoReplays {
			rec.Status = DLQStatusFrozenManual
			rec.UpdatedAt = now
			logger.Warn("[AutoReplayer] Max auto-replays exhausted; freezing to manual isolation",
				zap.String("id", rec.ID),
				zap.Int("auto_replays", rec.AutoReplayCount),
			)
			// Re-save status via manager if supported
			continue
		}

		// Attempt auto replay
		rec.AutoReplayCount++
		// Exponential delayed backoff for next attempt: 1m, 2m, 4m...
		delay := DefaultBaseReplayDelay * time.Duration(1<<rec.AutoReplayCount)
		rec.NextRetryAt = now.Add(delay)
		rec.UpdatedAt = now

		if err := r.manager.Replay(ctx, rec.ID); err != nil {
			logger.Error("[AutoReplayer] auto-replay attempt failed",
				zap.String("id", rec.ID),
				zap.Error(err),
			)
			continue
		}

		replayedCount++
		logger.Info("[AutoReplayer] Auto-replayed transient failure",
			zap.String("id", rec.ID),
			zap.Int("attempt", rec.AutoReplayCount),
			zap.String("target_subject", rec.OriginalSubject),
		)
	}

	return replayedCount
}

// Stop gracefully shuts down the AutoReplayer.
func (r *AutoReplayer) Stop() {
	r.mu.Lock()
	if !r.running {
		r.mu.Unlock()
		return
	}
	r.running = false
	close(r.stopCh)
	r.mu.Unlock()

	r.wg.Wait()
}
