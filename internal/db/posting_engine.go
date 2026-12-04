package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var ErrPeriodClosed = errors.New("fiscal period is closed: posting rejected")

// PeriodLockChecker verifies whether a given company fiscal period is locked for posting.
type PeriodLockChecker interface {
	IsPeriodClosed(ctx context.Context, companyID, fiscalPeriod string) (bool, error)
}

// PostingRequest encapsulates a centralized accounting journal posting request.
type PostingRequest struct {
	CompanyID    string
	FiscalPeriod string // YYYY-MM (defaults to ScopeFromContext)
	ActorID      string // Initiator actor (defaults to ScopeFromContext)
	ApproverID   string // Optional; when set, enforces Segregation of Duties (SoD)
	Entry        *JournalEntry
	Lines        []*JournalLine
}

// PostingEngine centralizes accounting journal invariants across all ERP modules:
//  1. Fiscal period lock enforcement
//  2. WORM double-entry balancing validation (ValidateJournalEntry)
//  3. Optional Segregation of Duties (SoD) verification
//  4. Atomic journal persistence via BillingRepository
//  5. Immutable audit trail emission
type PostingEngine struct {
	billing     BillingRepository
	lockChecker PeriodLockChecker
	audit       AuditSink
}

// NewPostingEngine constructs a centralized PostingEngine.
// lockChecker and audit are optional (nil skips those hooks).
func NewPostingEngine(billing BillingRepository, lockChecker PeriodLockChecker, audit AuditSink) *PostingEngine {
	return &PostingEngine{
		billing:     billing,
		lockChecker: lockChecker,
		audit:       audit,
	}
}

// Post validates period locks, WORM balancing, and optional SoD before persisting the journal entry.
func (e *PostingEngine) Post(ctx context.Context, req PostingRequest) error {
	if e == nil || e.billing == nil {
		return errors.New("posting engine requires a non-nil BillingRepository")
	}

	scope := ScopeFromContext(ctx)
	companyID := req.CompanyID
	if companyID == "" {
		companyID = scope.CompanyID
	}
	fiscalPeriod := req.FiscalPeriod
	if fiscalPeriod == "" {
		fiscalPeriod = scope.FiscalPeriod
	}
	actorID := req.ActorID
	if actorID == "" {
		actorID = scope.ActorID
	}

	if e.lockChecker != nil {
		closed, err := e.lockChecker.IsPeriodClosed(ctx, companyID, fiscalPeriod)
		if err != nil {
			return fmt.Errorf("period lock check failed: %w", err)
		}
		if closed {
			return fmt.Errorf("%w: company=%s period=%s", ErrPeriodClosed, companyID, fiscalPeriod)
		}
	}

	if req.ApproverID != "" {
		if err := ValidateSegregationOfDuties(actorID, req.ApproverID); err != nil {
			return err
		}
	}

	if err := ValidateJournalEntry(req.Entry, req.Lines); err != nil {
		return err
	}

	if err := e.billing.CreateJournal(ctx, req.Entry, req.Lines); err != nil {
		return err
	}

	if e.audit != nil {
		afterBytes, _ := json.Marshal(map[string]any{
			"journal_id":    req.Entry.ID,
			"invoice_id":    req.Entry.InvoiceID,
			"total_amount":  req.Entry.TotalAmount,
			"fiscal_period": fiscalPeriod,
			"line_count":    len(req.Lines),
		})
		if err := e.audit.Record(ctx, AuditRecord{
			CompanyID:  companyID,
			ActorID:    actorID,
			EntityType: "journal_entry",
			EntityID:   req.Entry.ID,
			Action:     "POST",
			AfterJSON:  afterBytes,
			OccurredAt: time.Now().UTC(),
		}); err != nil {
			return fmt.Errorf("audit record failed: %w", err)
		}
	}
	return nil
}
