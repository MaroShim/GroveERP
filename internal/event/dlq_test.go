package event

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

func TestIsPermanentError(t *testing.T) {
	transientCases := []error{
		errors.New("dial tcp 127.0.0.1:5432: connect: connection refused"),
		errors.New("context deadline exceeded"),
		errors.New("lock wait timeout exceeded"),
		errors.New("deadlock detected"),
		errors.New("connection reset by peer"),
		nil,
	}

	for _, err := range transientCases {
		if IsPermanentError(err) {
			t.Errorf("expected transient error for %v, got permanent", err)
		}
	}

	permanentCases := []error{
		errors.New("failed to decode order.created payload: invalid character '}' looking for beginning of value"),
		errors.New("json: unmarshal error"),
		errors.New("item not found: item_xyz"),
		errors.New("violates foreign key constraint"),
		errors.New("invalid input: amount must be positive"),
		errors.New("malformed protobuf frame"),
	}

	for _, err := range permanentCases {
		if !IsPermanentError(err) {
			t.Errorf("expected permanent error for %v, got transient", err)
		}
	}
}

func TestAutoReplayer_ProcessPending(t *testing.T) {
	ctx := context.Background()
	mgr := NewMemoryDLQManager()

	// 1. Transient record scheduled in the past -> should be replayed
	now := time.Now().UTC()
	transientRec := &DeadLetterRecord{
		ID:              "dlq_transient",
		OriginalSubject: OrderCreatedSubject,
		Payload:         []byte(`{"order_id":"ord_1"}`),
		ErrorMessage:    "connection refused",
		ErrorType:       ErrorTypeTransient,
		DeliverAttempts: 5,
		AutoReplayCount: 0,
		MaxAutoReplays:  3,
		NextRetryAt:     now.Add(-10 * time.Second), // Ready now
		Status:          DLQStatusPendingRetry,
		FailedAt:        now.Add(-1 * time.Minute),
		UpdatedAt:       now.Add(-1 * time.Minute),
	}
	mgr.records[transientRec.ID] = transientRec

	// 2. Permanent error record -> should NOT be replayed
	permRec := &DeadLetterRecord{
		ID:              "dlq_perm",
		OriginalSubject: OrderCreatedSubject,
		Payload:         []byte(`invalid json`),
		ErrorMessage:    "decode error",
		ErrorType:       ErrorTypePermanent,
		DeliverAttempts: 5,
		AutoReplayCount: 0,
		MaxAutoReplays:  3,
		Status:          DLQStatusFrozenManual,
		FailedAt:        now,
		UpdatedAt:       now,
	}
	mgr.records[permRec.ID] = permRec

	// 3. Exhausted auto replays -> should be frozen
	exhaustedRec := &DeadLetterRecord{
		ID:              "dlq_exhausted",
		OriginalSubject: OrderCreatedSubject,
		Payload:         []byte(`{"order_id":"ord_3"}`),
		ErrorMessage:    "timeout",
		ErrorType:       ErrorTypeTransient,
		DeliverAttempts: 5,
		AutoReplayCount: 3,
		MaxAutoReplays:  3,
		NextRetryAt:     now.Add(-5 * time.Second),
		Status:          DLQStatusPendingRetry,
		FailedAt:        now.Add(-10 * time.Minute),
		UpdatedAt:       now.Add(-1 * time.Minute),
	}
	mgr.records[exhaustedRec.ID] = exhaustedRec

	replayer := NewAutoReplayer(mgr, 100*time.Millisecond)

	count := replayer.ProcessPending(ctx)
	if count != 1 {
		t.Fatalf("expected 1 replayed record, got %d", count)
	}

	// Verify transient record status
	if transientRec.Status != DLQStatusReplayed {
		t.Errorf("expected transientRec to be REPLAYED, got %s", transientRec.Status)
	}
	if transientRec.AutoReplayCount != 1 {
		t.Errorf("expected transientRec.AutoReplayCount=1, got %d", transientRec.AutoReplayCount)
	}

	// Verify permanent record untouched
	if permRec.Status != DLQStatusFrozenManual {
		t.Errorf("expected permRec to remain FROZEN_MANUAL, got %s", permRec.Status)
	}

	// Verify exhausted record frozen
	if exhaustedRec.Status != DLQStatusFrozenManual {
		t.Errorf("expected exhaustedRec to be frozen to FROZEN_MANUAL, got %s", exhaustedRec.Status)
	}
}

func TestOrderFulfillmentConsumer_DLQIsolation(t *testing.T) {
	mgr := NewMemoryDLQManager()
	consumer := &OrderFulfillmentConsumer{
		dlq: mgr,
	}

	msg := &nats.Msg{
		Subject: OrderCreatedSubject,
		Data:    []byte(`{"invalid":true}`),
		Header:  nats.Header{},
	}
	msg.Header.Set("X-Request-ID", "req_test_dlq_01")

	// Simulate exhausted attempts (9-token JetStream ACK format)
	meta := "$JS.ACK.grove_stream.worker.5.1.1.178912345.0"
	msg.Reply = meta

	// Trigger failure settlement
	err := errors.New("failed to decode order.created payload: invalid json")
	terminated := consumer.settleFailure(msg, err)
	if !terminated {
		t.Fatalf("expected message to be terminated")
	}

	records, _ := mgr.List(context.Background())
	if len(records) != 1 {
		t.Fatalf("expected 1 record isolated in DLQ, got %d", len(records))
	}
	rec := records[0]
	if rec.ErrorType != ErrorTypePermanent {
		t.Errorf("expected ErrorTypePermanent for decode error, got %s", rec.ErrorType)
	}
	if rec.Status != DLQStatusFrozenManual {
		t.Errorf("expected Status FROZEN_MANUAL, got %s", rec.Status)
	}
	if rec.TraceID != "req_test_dlq_01" {
		t.Errorf("expected TraceID req_test_dlq_01, got %s", rec.TraceID)
	}
}

func TestNatsDLQManager_LiveLifecycle(t *testing.T) {
	if os.Getenv("GROVE_LIVE_NATS") != "1" {
		t.Skip("set GROVE_LIVE_NATS=1 to run live NATS JetStream DLQ test")
	}
	nc, err := nats.Connect("nats://localhost:4222")
	if err != nil {
		t.Skipf("skipping live NATS test: %v", err)
		return
	}
	defer nc.Close()

	js, err := nc.JetStream()
	if err != nil {
		t.Skipf("skipping live JetStream test: %v", err)
		return
	}

	mgr, err := EnsureDLQManager(js)
	if err != nil {
		t.Fatalf("failed to initialize NatsDLQManager: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Purge previous records
	_ = mgr.Purge(ctx)

	// 2. Isolate a transient error message
	payload := []byte(`{"order_id":"ord_live_dlq_test","amount":10000}`)
	rec, err := mgr.Isolate(ctx, OrderCreatedSubject, payload, errors.New("connection timeout"), 5, "req_live_01")
	if err != nil {
		t.Fatalf("failed to isolate message: %v", err)
	}
	if rec.ErrorType != ErrorTypeTransient {
		t.Errorf("expected ErrorTypeTransient, got %s", rec.ErrorType)
	}
	if rec.Status != DLQStatusPendingRetry {
		t.Errorf("expected DLQStatusPendingRetry, got %s", rec.Status)
	}

	// 3. List and Get
	records, err := mgr.List(ctx)
	if err != nil {
		t.Fatalf("failed to list dlq records: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 record in DLQ, got %d", len(records))
	}

	fetched, err := mgr.Get(ctx, rec.ID)
	if err != nil {
		t.Fatalf("failed to get dlq record %s: %v", rec.ID, err)
	}
	if fetched.ID != rec.ID {
		t.Errorf("expected fetched ID %s, got %s", rec.ID, fetched.ID)
	}

	// 4. Replay
	if err := mgr.Replay(ctx, rec.ID); err != nil {
		t.Fatalf("failed to replay message: %v", err)
	}

	replayed, err := mgr.Get(ctx, rec.ID)
	if err != nil {
		t.Fatalf("failed to get replayed record: %v", err)
	}
	if replayed.Status != DLQStatusReplayed {
		t.Errorf("expected status REPLAYED, got %s", replayed.Status)
	}

	// 5. Purge and clean up
	if err := mgr.Purge(ctx); err != nil {
		t.Fatalf("failed to purge records: %v", err)
	}

	recordsAfterPurge, err := mgr.List(ctx)
	if err != nil {
		t.Fatalf("failed to list after purge: %v", err)
	}
	if len(recordsAfterPurge) != 0 {
		t.Errorf("expected 0 records after purge, got %d", len(recordsAfterPurge))
	}
}
