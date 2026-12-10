package hermetic

import (
	"context"
	"errors"
	"testing"

	"grove/internal/db"
	"grove/internal/id"
)

// Scenario 17 (Governance): Multi-Step Approval Chain, Rejection & Delegation
func TestPhase5_Scenario17_MultiStepApprovalAndDelegation(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	// 1. Amount > 10,000,000 -> 3-step chain: TEAM_LEAD -> DIRECTOR -> CFO
	req, err := h.Billing.SubmitForApproval(ctx, "PO", "po_big_1", "emp_initiator", 15_000_000)
	if err != nil {
		t.Fatalf("SubmitForApproval failed: %v", err)
	}
	if req.TotalSteps != 3 || req.Status != string(db.DocPendingApproval) {
		t.Fatalf("expected 3 steps PENDING_APPROVAL, got steps=%d status=%s", req.TotalSteps, req.Status)
	}

	// Out-of-order role (CFO trying step 1) must fail
	if _, err := h.Billing.ApproveStep(ctx, req.ID, "cfo_1", "CFO", "skip"); err == nil {
		t.Fatal("expected error for wrong role at step 1")
	}

	// Step 1: TEAM_LEAD
	req, err = h.Billing.ApproveStep(ctx, req.ID, "lead_1", "TEAM_LEAD", "ok lead")
	if err != nil || req.CurrentStep != 2 || req.Status != string(db.DocPendingApproval) {
		t.Fatalf("step 1 approval failed: err=%v req=%+v", err, req)
	}

	// Step 2: Delegate DIRECTOR to deputy_dir, then approve via delegation
	if _, err := h.Billing.DelegateApproval(ctx, req.ID, "dir_1", "deputy_dir"); err != nil {
		t.Fatalf("DelegateApproval failed: %v", err)
	}
	req, err = h.Billing.ApproveStep(ctx, req.ID, "deputy_dir", "DEPUTY", "ok deputy")
	if err != nil || req.CurrentStep != 3 {
		t.Fatalf("step 2 delegated approval failed: err=%v req=%+v", err, req)
	}

	// Step 3: CFO -> APPROVED
	req, err = h.Billing.ApproveStep(ctx, req.ID, "cfo_1", "CFO", "final ok")
	if err != nil || req.Status != string(db.DocApproved) {
		t.Fatalf("step 3 final approval failed: err=%v req=%+v", err, req)
	}

	// Already approved cannot be approved or rejected again
	if _, err := h.Billing.ApproveStep(ctx, req.ID, "cfo_1", "CFO", "dup"); !errors.Is(err, db.ErrInvalidDocTransition) {
		t.Fatalf("expected ErrInvalidDocTransition on duplicate approve, got %v", err)
	}

	// 2. Rejection workflow halts chain
	req2, err := h.Billing.SubmitForApproval(ctx, "EXPENSE", "exp_1", "emp_initiator", 500_000)
	if err != nil {
		t.Fatalf("SubmitForApproval(req2) failed: %v", err)
	}
	rej, err := h.Billing.RejectStep(ctx, req2.ID, "lead_1", "TEAM_LEAD", "missing receipt")
	if err != nil || rej.Status != string(db.DocRejected) {
		t.Fatalf("RejectStep failed: err=%v rej=%+v", err, rej)
	}
	if _, err := h.Billing.ApproveStep(ctx, req2.ID, "lead_1", "TEAM_LEAD", "after reject"); !errors.Is(err, db.ErrInvalidDocTransition) {
		t.Fatalf("expected ErrInvalidDocTransition after rejection, got %v", err)
	}
}

// Scenario 19 (Compliance): Segregation of Duties (SoD) & Immutable Audit Trail
func TestPhase5_Scenario19_SoDAndImmutableAuditTrail(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	// 1. SoD in Approval Chain: initiator == approver -> ErrSoDViolation
	req, err := h.Billing.SubmitForApproval(ctx, "PO", "po_sod_1", "alice", 2_000_000)
	if err != nil {
		t.Fatalf("SubmitForApproval failed: %v", err)
	}
	if _, err := h.Billing.ApproveStep(ctx, req.ID, "alice", "TEAM_LEAD", "self-approve"); !errors.Is(err, db.ErrSoDViolation) {
		t.Fatalf("expected ErrSoDViolation on self-approval, got %v", err)
	}
	if _, err := h.Billing.DelegateApproval(ctx, req.ID, "lead_1", "alice"); !errors.Is(err, db.ErrSoDViolation) {
		t.Fatalf("expected ErrSoDViolation on self-delegation, got %v", err)
	}

	// 2. SoD & AuditSink in PostingEngine: ActorID == ApproverID -> ErrSoDViolation
	auditRepo, ok := h.Registry.Finance().(db.AuditLogRepository)
	if !ok {
		t.Fatal("memoryFinanceRepo must implement AuditLogRepository")
	}
	pe := db.NewPostingEngine(h.Registry.Billing(), nil, auditRepo)
	jeID := id.NewWithPrefix("je_")
	err = pe.Post(ctx, db.PostingRequest{
		ActorID:    "bob",
		ApproverID: "bob",
		Entry:      &db.JournalEntry{ID: jeID, Description: "Self-approved JE", TotalAmount: 1000, CreatedBy: "bob", UpdatedBy: "bob"},
		Lines: []*db.JournalLine{
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1001", AccountName: "Cash", DebitAmount: 1000, CreatedBy: "bob", UpdatedBy: "bob"},
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "4001", AccountName: "Rev", CreditAmount: 1000, CreatedBy: "bob", UpdatedBy: "bob"},
		},
	})
	if !errors.Is(err, db.ErrSoDViolation) {
		t.Fatalf("expected ErrSoDViolation from PostingEngine, got %v", err)
	}

	// 3. Valid distinct approver posts and writes immutable audit log (Who/When/After)
	if err := pe.Post(ctx, db.PostingRequest{
		ActorID:    "bob",
		ApproverID: "carol",
		Entry:      &db.JournalEntry{ID: jeID, Description: "Approved JE", TotalAmount: 1000, CreatedBy: "bob", UpdatedBy: "bob"},
		Lines: []*db.JournalLine{
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1001", AccountName: "Cash", DebitAmount: 1000, CreatedBy: "bob", UpdatedBy: "bob"},
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "4001", AccountName: "Rev", CreditAmount: 1000, CreatedBy: "bob", UpdatedBy: "bob"},
		},
	}); err != nil {
		t.Fatalf("PostingEngine.Post with distinct approver failed: %v", err)
	}

	jeLogs, err := auditRepo.ListAuditLogs(ctx, "journal_entry", jeID)
	if err != nil || len(jeLogs) != 1 || jeLogs[0].ActorID != "bob" || jeLogs[0].Action != "POST" {
		t.Fatalf("expected 1 immutable audit log for journal_entry, got err=%v logs=%+v", err, jeLogs)
	}

	// Approval submission also recorded Before/After audit log
	aprLogs, err := auditRepo.ListAuditLogs(ctx, "approval_request", req.ID)
	if err != nil || len(aprLogs) != 1 || aprLogs[0].Action != "SUBMIT" || len(aprLogs[0].AfterJSON) == 0 {
		t.Fatalf("expected 1 SUBMIT audit log for approval_request, got err=%v logs=%+v", err, aprLogs)
	}
}
