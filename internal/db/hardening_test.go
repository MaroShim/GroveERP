package db

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestExecutionScopeDefaultsAndWithScope(t *testing.T) {
	nilScope := ScopeFromContext(nil) //nolint:staticcheck // explicit nil-ctx defensive guard test
	if nilScope.CompanyID != DefaultCompanyID || nilScope.Currency != DefaultCurrency || nilScope.ActorID != DefaultActorID {
		t.Fatalf("unexpected nil-context default scope: %+v", nilScope)
	}

	def := ScopeFromContext(context.Background())
	if def.CompanyID != DefaultCompanyID || def.Currency != DefaultCurrency || def.ActorID != DefaultActorID {
		t.Fatalf("unexpected default scope: %+v", def)
	}
	if len(def.FiscalPeriod) != 7 {
		t.Fatalf("expected YYYY-MM fiscal period, got %q", def.FiscalPeriod)
	}

	// Partial scope preserves explicit CompanyID while normalizing omitted fields.
	partialCtx := WithScope(context.Background(), ExecutionScope{CompanyID: "comp_partial"})
	partial := ScopeFromContext(partialCtx)
	if partial.CompanyID != "comp_partial" || partial.Currency != DefaultCurrency || partial.ActorID != DefaultActorID || len(partial.FiscalPeriod) != 7 {
		t.Fatalf("unexpected partial scope normalization: %+v", partial)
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
	validCases := []struct {
		from, to DocumentStatus
	}{
		{DocDraft, DocPendingApproval},
		{DocDraft, DocPosted},
		{DocPendingApproval, DocApproved},
		{DocPendingApproval, DocRejected},
		{DocApproved, DocPosted},
		{DocRejected, DocDraft},
		{DocPosted, DocReversed},
	}
	for _, tc := range validCases {
		next, err := TransitionDocumentStatus(tc.from, tc.to)
		if err != nil || next != tc.to {
			t.Fatalf("expected %s -> %s to succeed, got next=%s err=%v", tc.from, tc.to, next, err)
		}
	}

	invalidCases := []struct {
		from, to DocumentStatus
	}{
		{DocDraft, DocApproved},
		{DocDraft, DocReversed},
		{DocPendingApproval, DocPosted},
		{DocRejected, DocPosted},
		{DocPosted, DocDraft},
		{DocReversed, DocDraft},
		{DocReversed, DocPosted},
	}
	for _, tc := range invalidCases {
		next, err := TransitionDocumentStatus(tc.from, tc.to)
		if !errors.Is(err, ErrInvalidDocTransition) || next != tc.from {
			t.Fatalf("expected ErrInvalidDocTransition for %s -> %s, got next=%s err=%v", tc.from, tc.to, next, err)
		}
	}

	for _, tc := range []struct {
		init, appr string
		wantErr    bool
	}{
		{"", "usr_bob", true},
		{"usr_alice", "", true},
		{"usr_alice", "usr_alice", true},
		{"usr_alice", "usr_bob", false},
	} {
		err := ValidateSegregationOfDuties(tc.init, tc.appr)
		if tc.wantErr && !errors.Is(err, ErrSoDViolation) {
			t.Fatalf("expected ErrSoDViolation for (%q, %q), got %v", tc.init, tc.appr, err)
		}
		if !tc.wantErr && err != nil {
			t.Fatalf("expected valid SoD for (%q, %q), got %v", tc.init, tc.appr, err)
		}
	}
}

func TestInMemoryAuditSinkConcurrencyAndSnapshot(t *testing.T) {
	sink := &InMemoryAuditSink{}
	const workers = 16
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			if err := sink.Record(context.Background(), AuditRecord{
				CompanyID:  DefaultCompanyID,
				ActorID:    "usr_worker",
				EntityType: "order",
				EntityID:   "ord_test",
				Action:     "CREATE",
			}); err != nil {
				t.Errorf("worker %d Record failed: %v", id, err)
			}
		}(i)
	}
	wg.Wait()

	recs := sink.Records()
	if len(recs) != workers {
		t.Fatalf("expected %d records, got %d", workers, len(recs))
	}
	// Mutating returned snapshot must not mutate internal slice.
	recs[0].Action = "MUTATED"
	if sink.Records()[0].Action != "CREATE" {
		t.Fatal("Records() returned shared backing slice instead of defensive copy")
	}
}

func TestRetryOnConflictBehavior(t *testing.T) {
	retryErr := errors.New("transient conflict")
	isRetryable := func(err error) bool { return errors.Is(err, retryErr) }

	// 1. Exhaust maxAttempts and return last error.
	attempts := 0
	err := retryOnConflict(context.Background(), 3, isRetryable, func() error {
		attempts++
		return retryErr
	})
	if !errors.Is(err, retryErr) || attempts != 3 {
		t.Fatalf("expected 3 attempts and retryErr, got attempts=%d err=%v", attempts, err)
	}

	// 2. maxAttempts < 1 clamps to 1 attempt.
	attempts = 0
	err = retryOnConflict(context.Background(), 0, isRetryable, func() error {
		attempts++
		return retryErr
	})
	if !errors.Is(err, retryErr) || attempts != 1 {
		t.Fatalf("expected clamped 1 attempt, got attempts=%d err=%v", attempts, err)
	}

	// 3. nil isRetryable stops after 1 attempt.
	attempts = 0
	err = retryOnConflict(context.Background(), 5, nil, func() error {
		attempts++
		return retryErr
	})
	if !errors.Is(err, retryErr) || attempts != 1 {
		t.Fatalf("expected 1 attempt with nil isRetryable, got attempts=%d err=%v", attempts, err)
	}

	// 4. Context cancellation aborts before/during backoff without running remaining attempts.
	ctx, cancel := context.WithCancel(context.Background())
	attempts = 0
	err = retryOnConflict(ctx, 5, isRetryable, func() error {
		attempts++
		cancel()
		return retryErr
	})
	if !errors.Is(err, context.Canceled) || attempts != 1 {
		t.Fatalf("expected context.Canceled after 1 attempt, got attempts=%d err=%v", attempts, err)
	}
}

type stubPeriodLock struct {
	closed map[string]bool
	err    error
}

func (s *stubPeriodLock) IsPeriodClosed(_ context.Context, companyID, fiscalPeriod string) (bool, error) {
	if s.err != nil {
		return false, s.err
	}
	return s.closed[companyID+":"+fiscalPeriod], nil
}

type stubBillingRepo struct {
	BillingRepository
	posted []*JournalEntry
	err    error
}

func (s *stubBillingRepo) CreateJournal(_ context.Context, entry *JournalEntry, _ []*JournalLine) error {
	if s.err != nil {
		return s.err
	}
	s.posted = append(s.posted, entry)
	return nil
}

type failingAuditSink struct {
	err error
}

func (s *failingAuditSink) Record(_ context.Context, _ AuditRecord) error {
	return s.err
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

	// 1. Nil engine or nil BillingRepository must fail safely.
	var nilEngine *PostingEngine
	if err := nilEngine.Post(context.Background(), PostingRequest{}); err == nil {
		t.Fatal("expected error from nil PostingEngine")
	}
	if err := NewPostingEngine(nil, nil, nil).Post(context.Background(), PostingRequest{}); err == nil {
		t.Fatal("expected error from nil BillingRepository")
	}

	// 2. Closed period must reject posting.
	err := engine.Post(context.Background(), PostingRequest{
		FiscalPeriod: "2026-10",
		ActorID:      "usr_a",
		Entry:        validEntry,
		Lines:        validLines,
	})
	if !errors.Is(err, ErrPeriodClosed) {
		t.Fatalf("expected ErrPeriodClosed, got %v", err)
	}

	// 3. Period lock checker error propagates without persisting journal.
	lockErrEngine := NewPostingEngine(billing, &stubPeriodLock{err: errors.New("lock store down")}, audit)
	if err := lockErrEngine.Post(context.Background(), PostingRequest{Entry: validEntry, Lines: validLines}); err == nil || len(billing.posted) != 0 {
		t.Fatalf("expected period lock error with 0 posted journals, got err=%v posted=%d", err, len(billing.posted))
	}

	// 4. SoD violation must reject posting.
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

	// 5. Unbalanced journal must reject posting.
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

	// 6. BillingRepository error must not emit audit record.
	failBilling := &stubBillingRepo{err: errors.New("db failure")}
	failBillingEngine := NewPostingEngine(failBilling, locks, audit)
	if err := failBillingEngine.Post(context.Background(), PostingRequest{FiscalPeriod: "2026-11", Entry: validEntry, Lines: validLines}); err == nil {
		t.Fatal("expected billing error")
	}
	if len(audit.Records()) != 0 {
		t.Fatalf("expected 0 audit records on failed journal write, got %d", len(audit.Records()))
	}

	// 7. AuditSink error propagates.
	failAuditEngine := NewPostingEngine(billing, nil, &failingAuditSink{err: errors.New("audit down")})
	if err := failAuditEngine.Post(context.Background(), PostingRequest{Entry: validEntry, Lines: validLines}); err == nil {
		t.Fatal("expected audit error")
	}
	billing.posted = nil

	// 8. Valid posting persists journal and writes audit record with scope override.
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

type stubPGXTx struct {
	pgx.Tx
}

func TestPGRouterHelpersAndTxSingleAttempt(t *testing.T) {
	if !isPGUniqueViolation(&pgconn.PgError{Code: "23505"}) {
		t.Fatal("expected SQLSTATE 23505 to be unique violation")
	}
	if isPGUniqueViolation(&pgconn.PgError{Code: "40001"}) || isPGUniqueViolation(nil) {
		t.Fatal("unexpected unique violation match")
	}

	// When inside an outer pgx.Tx, pgRouter.retryOnConflict must execute exactly 1 attempt.
	txRouter := &pgRouter{masterTx: &stubPGXTx{}}
	attempts := 0
	err := txRouter.retryOnConflict(context.Background(), func() error {
		attempts++
		return &pgconn.PgError{Code: "40001"}
	})
	if !isPGRetryableConflict(err) || attempts != 1 {
		t.Fatalf("expected 1 attempt inside outer tx, got attempts=%d err=%v", attempts, err)
	}

	// Replica fallback returns masterPool when replicas are empty or nil.
	master := &pgxpool.Pool{}
	rEmpty := newPGRouter(master, nil)
	if rEmpty.readPool() != master {
		t.Fatal("expected fallback to master pool when no replicas configured")
	}
	rNilRep := newPGRouter(master, []*pgxpool.Pool{nil})
	if rNilRep.readPool() != master {
		t.Fatal("expected fallback to master pool when replica entry is nil")
	}
}

func TestMigrationsParityAndAuditColumnsRegression(t *testing.T) {
	pgEntries, err := fs.ReadDir(postgresMigrations, "migrations/postgres")
	if err != nil {
		t.Fatalf("read postgres migrations: %v", err)
	}
	mariaEntries, err := fs.ReadDir(mariadbMigrations, "migrations/mariadb")
	if err != nil {
		t.Fatalf("read mariadb migrations: %v", err)
	}
	if len(pgEntries) == 0 || len(pgEntries) != len(mariaEntries) {
		t.Fatalf("postgres (%d) and mariadb (%d) migration counts must match and be non-empty", len(pgEntries), len(mariaEntries))
	}

	var allPG strings.Builder
	for i := range pgEntries {
		pgName := pgEntries[i].Name()
		mariaName := mariaEntries[i].Name()
		if pgName != mariaName {
			t.Fatalf("migration filename mismatch at index %d: pg=%q mariadb=%q", i, pgName, mariaName)
		}
		pgRaw, err := fs.ReadFile(postgresMigrations, "migrations/postgres/"+pgName)
		if err != nil {
			t.Fatalf("read pg migration %s: %v", pgName, err)
		}
		mariaRaw, err := fs.ReadFile(mariadbMigrations, "migrations/mariadb/"+mariaName)
		if err != nil {
			t.Fatalf("read mariadb migration %s: %v", mariaName, err)
		}
		pgText := string(pgRaw)
		mariaText := string(mariaRaw)
		for _, directive := range []string{"-- +goose Up", "-- +goose Down"} {
			if !strings.Contains(pgText, directive) {
				t.Fatalf("postgres migration %s missing %q", pgName, directive)
			}
			if !strings.Contains(mariaText, directive) {
				t.Fatalf("mariadb migration %s missing %q", mariaName, directive)
			}
		}
		allPG.WriteString(pgText)
		allPG.WriteByte('\n')
	}

	combinedPG := allPG.String()
	for _, required := range []string{
		"CREATE TABLE IF NOT EXISTS items",
		"CREATE TABLE IF NOT EXISTS inventories",
		"CREATE TABLE IF NOT EXISTS inventory_transactions",
		"CREATE TABLE IF NOT EXISTS orders",
		"CREATE TABLE IF NOT EXISTS outbox_events",
		"CREATE TABLE IF NOT EXISTS invoices",
		"CREATE TABLE IF NOT EXISTS journal_entries",
		"CREATE TABLE IF NOT EXISTS journal_lines",
		"CREATE TABLE IF NOT EXISTS customers",
		"outstanding_balance",
		"idx_orders_created_at",
		"idx_journal_entries_created_at",
		"idx_journal_lines_account_created",
		"idx_invoices_status_created",
		"return_authorizations",
		"vendor_returns",
		"fiscal_periods",
		"stock_transfers",
		"inventory_cost_layers",
		"bom_headers",
		"bom_lines",
		"work_orders",
		"fixed_assets",
		"inventory_lots",
		"lot_allocations",
		"fx_rates",
		"fx_open_items",
		"intercompany_transactions",
		"budgets",
		"approval_requests",
		"approval_steps",
		"audit_logs",
		"work_centers",
		"wbs_projects",
		"quality_inspections",
		"subscription_contracts",
		"bank_statement_lines",
		"e_tax_invoices",
		"pii_vault_records",
		"ledger_archive_partitioned",
		"created_at",
		"created_by",
		"updated_at",
		"updated_by",
	} {
		if !strings.Contains(combinedPG, required) {
			t.Fatalf("postgres migrations missing required schema element %q", required)
		}
	}
}

func TestKeysetCursorContractsAndLimitBounds(t *testing.T) {
	var _ OrderCursorRepository = (*pgOrderRepo)(nil)
	var _ JournalCursorRepository = (*pgBillingRepo)(nil)
	var _ InventoryTxCursorRepository = (*pgInventoryTxRepo)(nil)

	for _, tc := range []struct {
		in, want int32
	}{
		{-10, 50},
		{0, 50},
		{1, 1},
		{100, 100},
		{500, 500},
		{9999, 500},
	} {
		if got := normalizeCursorLimit(tc.in); got != tc.want {
			t.Fatalf("normalizeCursorLimit(%d): expected %d, got %d", tc.in, tc.want, got)
		}
	}
}
