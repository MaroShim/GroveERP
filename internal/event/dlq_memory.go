package event

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"grove/internal/id"
)

// MemoryDLQManager is an in-memory, thread-safe implementation of DLQManager
// for unit tests, hermetic regression test harnesses, and offline mode.
type MemoryDLQManager struct {
	mu      sync.RWMutex
	records map[string]*DeadLetterRecord
}

// NewMemoryDLQManager initializes a new in-memory DLQ store.
func NewMemoryDLQManager() *MemoryDLQManager {
	return &MemoryDLQManager{
		records: make(map[string]*DeadLetterRecord),
	}
}

// Isolate encapsulates an exhausted message into a DeadLetterRecord and stores it in memory.
func (m *MemoryDLQManager) Isolate(
	ctx context.Context,
	originalSubject string,
	payload []byte,
	failureErr error,
	deliverAttempts uint64,
	traceID string,
) (*DeadLetterRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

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
		nextRetry = time.Time{}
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
	m.records[rec.ID] = rec
	return rec, nil
}

// List returns all DeadLetterRecords currently in memory.
func (m *MemoryDLQManager) List(ctx context.Context) ([]*DeadLetterRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	records := make([]*DeadLetterRecord, 0, len(m.records))
	for _, r := range m.records {
		records = append(records, r)
	}
	return records, nil
}

// Get retrieves a single DeadLetterRecord by ID.
func (m *MemoryDLQManager) Get(ctx context.Context, id string) (*DeadLetterRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	r, ok := m.records[id]
	if !ok {
		return nil, fmt.Errorf("dlq record %s not found", id)
	}
	return r, nil
}

// Replay marks the dead letter record as REPLAYED in memory.
func (m *MemoryDLQManager) Replay(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, ok := m.records[id]
	if !ok {
		return errors.New("dlq record not found")
	}
	r.Status = DLQStatusReplayed
	r.UpdatedAt = time.Now().UTC()
	return nil
}

// Purge removes all dead letter records from memory.
func (m *MemoryDLQManager) Purge(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.records = make(map[string]*DeadLetterRecord)
	return nil
}
