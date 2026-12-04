package db

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrInvalidDocTransition = errors.New("invalid document status transition")
	ErrSoDViolation         = errors.New("segregation of duties violation: initiator and approver must be distinct")
)

// DocumentStatus represents the shared lifecycle state for controlled ERP documents
// (orders, POs, RMAs, asset disposals, and manual journal entries).
type DocumentStatus string

const (
	DocDraft           DocumentStatus = "DRAFT"
	DocPendingApproval DocumentStatus = "PENDING_APPROVAL"
	DocApproved        DocumentStatus = "APPROVED"
	DocRejected        DocumentStatus = "REJECTED"
	DocPosted          DocumentStatus = "POSTED"
	DocReversed        DocumentStatus = "REVERSED"
)

var allowedDocTransitions = map[DocumentStatus]map[DocumentStatus]bool{
	DocDraft: {
		DocPendingApproval: true,
		DocPosted:          true, // fast-path when no multi-step approval is required
	},
	DocPendingApproval: {
		DocApproved: true,
		DocRejected: true,
	},
	DocApproved: {
		DocPosted: true,
	},
	DocRejected: {
		DocDraft: true,
	},
	DocPosted: {
		DocReversed: true,
	},
}

// TransitionDocumentStatus validates and returns the next DocumentStatus.
func TransitionDocumentStatus(from, to DocumentStatus) (DocumentStatus, error) {
	targets, ok := allowedDocTransitions[from]
	if !ok || !targets[to] {
		return from, fmt.Errorf("%w: %s -> %s", ErrInvalidDocTransition, from, to)
	}
	return to, nil
}

// ValidateSegregationOfDuties enforces that an approver cannot be the same actor who initiated the document.
func ValidateSegregationOfDuties(initiatorID, approverID string) error {
	if initiatorID == "" || approverID == "" {
		return fmt.Errorf("%w: actor IDs cannot be empty", ErrSoDViolation)
	}
	if initiatorID == approverID {
		return fmt.Errorf("%w: %s", ErrSoDViolation, initiatorID)
	}
	return nil
}

// AuditRecord captures an immutable before/after mutation event for compliance auditing.
type AuditRecord struct {
	CompanyID  string
	ActorID    string
	EntityType string
	EntityID   string
	Action     string
	BeforeJSON []byte
	AfterJSON  []byte
	OccurredAt time.Time
}

// AuditSink persists or streams immutable AuditRecords.
type AuditSink interface {
	Record(ctx context.Context, rec AuditRecord) error
}

// InMemoryAuditSink is a thread-safe AuditSink for tests and hermetic execution.
type InMemoryAuditSink struct {
	mu      sync.Mutex
	records []AuditRecord
}

// Record appends rec with an explicit UTC timestamp if unset.
func (s *InMemoryAuditSink) Record(_ context.Context, rec AuditRecord) error {
	if rec.OccurredAt.IsZero() {
		rec.OccurredAt = time.Now().UTC()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, rec)
	return nil
}

// Records returns a snapshot copy of all recorded audit events.
func (s *InMemoryAuditSink) Records() []AuditRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]AuditRecord, len(s.records))
	copy(out, s.records)
	return out
}
