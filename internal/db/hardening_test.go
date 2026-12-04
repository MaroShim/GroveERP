package db

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestExecutionScopeDefaultsAndWithScope(t *testing.T) {
	def := ScopeFromContext(context.Background())
	if def.CompanyID != DefaultCompanyID || def.Currency != DefaultCurrency || def.ActorID != DefaultActorID {
		t.Fatalf("unexpected default scope: %+v", def)
	}
	if len(def.FiscalPeriod) != 7 {
		t.Fatalf("expected YYYY-MM fiscal period, got %q", def.FiscalPeriod)
	}

	ctx := WithScope(context.Background(), ExecutionScope{
		CompanyID:    "comp_kr_01",
		Currency:     "USD",
		FiscalPeriod: "2026-11",
		ActorID:      "usr_cfo",
	})
	got := ScopeFromContext(ctx)
	if got.CompanyID != "comp_kr_01" || got.Currency != "USD" || got.FiscalPeriod != "2026-11" || got.ActorID != "usr_cfo" {
		t.Fatalf("unexpected custom scope: %+v", got)
	}
}

func TestDocumentTransitionsAndSoD(t *testing.T) {
	next, err := TransitionDocumentStatus(DocDraft, DocPendingApproval)
	if err != nil || next != DocPendingApproval {
		t.Fatalf("expected DRAFT -> PENDING_APPROVAL, got next=%s err=%v", next, err)
	}
	next, err = TransitionDocumentStatus(DocPendingApproval, DocApproved)
	if err != nil || next != DocApproved {
		t.Fatalf("expected PENDING_APPROVAL -> APPROVED, got next=%s err=%v", next, err)
	}
	next, err = TransitionDocumentStatus(DocApproved, DocPosted)
	if err != nil || next != DocPosted {
		t.Fatalf("expected APPROVED -> POSTED, got next=%s err=%v", next, err)
	}
	if _, err := TransitionDocumentStatus(DocPosted, DocDraft); !errors.Is(err, ErrInvalidDocTransition) {
		t.Fatalf("expected ErrInvalidDocTransition for POSTED -> DRAFT, got %v", err)
	}

	if err := ValidateSegregationOfDuties("usr_alice", "usr_alice"); !errors.Is(err, ErrSoDViolation) {
		t.Fatalf("expected ErrSoDViolation on self-approval, got %v", err)
	}
	if err := ValidateSegregationOfDuties("usr_alice", "usr_bob"); err != nil {
		t.Fatalf("expected valid SoD for distinct actors, got %v", err)
	}
}

type stubPeriodLock struct {
	closed map[string]bool
}

func (s *stubPeriodLock) IsPeriodClosed(_ context.Context, companyID, fiscalPeriod string) (bool, error) {
	return s.closed[companyID+":"+fiscalPeriod], nil
}

type stubBillingRepo struct {
	BillingRepository
	posted []*JournalEntry
}

func (s *stubBillingRepo) CreateJournal(_ context.Context, entry *JournalEntry, _ []*JournalLine) error {
	s.posted = append(s.posted, entry)
	return nil
}

func TestPostingEngineEnforcesLocksWORMAndAudit(t *testing.T) {
	billing := &stubBillingRepo{}
	locks := &stubPeriodLock{closed: map[string]bool{"comp_default:2026-10": true}}
	audit := &InMemoryAuditSink{}
	engine := NewPostingEngine(billing, locks, audit)

	validEntry := &JournalEntry{ID: "je_1", InvoiceID: "inv_1", TotalAmount: 1000, CreatedBy: "u1", UpdatedBy: "u1"}
	validLines := []*JournalLine{
		{ID: "jl_1", JournalEntryID: "je_1", AccountCode: "1100", DebitAmount: 1000},
		{ID: "jl_2", JournalEntryID: "je_1", AccountCode: "4001", CreditAmount: 1000},
	}

	// 1. Closed period must reject posting
	err := engine.Post(context.Background(), PostingRequest{
		FiscalPeriod: "2026-10",
		ActorID:      "usr_a",
		Entry:        validEntry,
		Lines:        validLines,
	})
	if !errors.Is(err, ErrPeriodClosed) {
		t.Fatalf("expected ErrPeriodClosed, got %v", err)
	}

	// 2. SoD violation must reject posting
	err = engine.Post(context.Background(), PostingRequest{
		FiscalPeriod: "2026-11",
		ActorID:      "usr_a",
		ApproverID:   "usr_a",
		Entry:        validEntry,
		Lines:        validLines,
	})
	if !errors.Is(err, ErrSoDViolation) {
		t.Fatalf("expected ErrSoDViolation, got %v", err)
	}

	// 3. Unbalanced journal must reject posting
	err = engine.Post(context.Background(), PostingRequest{
		FiscalPeriod: "2026-11",
		ActorID:      "usr_a",
		ApproverID:   "usr_b",
		Entry:        validEntry,
		Lines: []*JournalLine{
			{ID: "jl_1", JournalEntryID: "je_1", AccountCode: "1100", DebitAmount: 1000},
			{ID: "jl_2", JournalEntryID: "je_1", AccountCode: "4001", CreditAmount: 900},
		},
	})
	if !errors.Is(err, ErrUnbalancedJournal) {
		t.Fatalf("expected ErrUnbalancedJournal, got %v", err)
	}

	// 4. Valid posting persists journal and writes audit record
	ctx := WithScope(context.Background(), ExecutionScope{CompanyID: "comp_default", FiscalPeriod: "2026-11", ActorID: "usr_a"})
	if err := engine.Post(ctx, PostingRequest{
		ApproverID: "usr_b",
		Entry:      validEntry,
		Lines:      validLines,
	}); err != nil {
		t.Fatalf("expected valid Post to succeed, got %v", err)
	}
	if len(billing.posted) != 1 || len(audit.Records()) != 1 {
		t.Fatalf("expected 1 posted journal and 1 audit record, got posted=%d audit=%d", len(billing.posted), len(audit.Records()))
	}
	rec := audit.Records()[0]
	if rec.EntityID != "je_1" || rec.Action != "POST" || rec.OccurredAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("unexpected audit record: %+v", rec)
	}
}
