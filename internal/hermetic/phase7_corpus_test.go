package hermetic

import (
	"context"
	"errors"
	"testing"

	"grove/internal/db"
)

type mockASPClient struct {
	failNext bool
	calls    int
}

func (m *mockASPClient) Send(_ context.Context, etax *db.ETaxInvoice) (string, error) {
	m.calls++
	if m.failNext {
		m.failNext = false
		return "", errors.New("ASP gateway timeout 504")
	}
	return "NTS-2026-" + etax.InvoiceID, nil
}

// Scenario 26 (Treasury): Bank Statement Auto-Reconciliation & Zero Discrepancy
func TestPhase7_Scenario26_BankReconciliation(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	openDocs := map[string]int64{
		"INV-001": 500000,
		"INV-002": 300000,
	}
	lines := []*db.BankStatementLine{
		{TxDate: "2026-12-10", Direction: "IN", Amount: 500000, FeeAmount: 500, Reference: "INV-001"},
		{TxDate: "2026-12-10", Direction: "IN", Amount: 200000, FeeAmount: 0, Reference: "INV-002"},   // PARTIAL
		{TxDate: "2026-12-10", Direction: "OUT", Amount: 50000, FeeAmount: 500, Reference: "UNKNOWN"}, // UNMATCHED
	}

	summary, err := h.Billing.ReconcileBankStatements(ctx, "KRW-SHINHAN-01", lines, openDocs, 1_000_000, "treasury")
	if err != nil {
		t.Fatalf("ReconcileBankStatements failed: %v", err)
	}
	if summary.MatchedCount != 1 || summary.PartialCount != 1 || summary.UnmatchedCount != 1 {
		t.Fatalf("unexpected match counts: %+v", summary)
	}
	if summary.TotalFeesPosted != 1000 {
		t.Fatalf("expected 1000 fees posted, got %d", summary.TotalFeesPosted)
	}
	if summary.Discrepancy != 0 {
		t.Fatalf("expected 0 bank-book discrepancy, got %d", summary.Discrepancy)
	}
}

// Scenario 27 (External Tax): E-Tax ASP Retry/Outbox & KR VAT Summary Format
func TestPhase7_Scenario27_ETaxASPRetryAndVATSummary(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	asp := &mockASPClient{failNext: true}

	// Boundary: invalid BNO rejected
	if _, err := h.Billing.TransmitETaxInvoice(ctx, asp, h.Registry.Outbox(), &db.ETaxInvoice{
		InvoiceID: "inv_bad", SupplierBNO: "000-00-00000", BuyerBNO: "220-81-62517", SupplyAmount: 100000, TaxAmount: 10000,
	}, "tax_op"); err == nil {
		t.Fatal("expected error for invalid supplier BNO")
	}

	// 1. First ASP attempt fails -> status FAILED, retry_count=1, Outbox etax.retry queued
	etax := &db.ETaxInvoice{
		InvoiceID:    "inv_etax_1",
		SupplierBNO:  "124-81-00998",
		BuyerBNO:     "220-81-62517",
		SupplyAmount: 1_000_000,
		TaxAmount:    100_000,
	}
	failed, err := h.Billing.TransmitETaxInvoice(ctx, asp, h.Registry.Outbox(), etax, "tax_op")
	if err == nil || failed.ASPStatus != "FAILED" || failed.RetryCount != 1 {
		t.Fatalf("expected FAILED with retry_count=1, got err=%v etax=%+v", err, failed)
	}
	pending, _ := h.Registry.Outbox().ListPending(ctx, 10)
	if len(pending) == 0 {
		t.Fatal("expected etax.retry outbox event queued")
	}

	// 2. Retry succeeds -> CONFIRMED with NTS issue ID
	confirmed, err := h.Billing.TransmitETaxInvoice(ctx, asp, h.Registry.Outbox(), failed, "tax_op")
	if err != nil || confirmed.ASPStatus != "CONFIRMED" || confirmed.NTSIssueID != "NTS-2026-inv_etax_1" {
		t.Fatalf("expected CONFIRMED on retry, got err=%v etax=%+v", err, confirmed)
	}

	// 3. Modified tax invoice (-200k / -20k)
	mod := &db.ETaxInvoice{
		InvoiceID:    "inv_etax_mod",
		SupplierBNO:  "124-81-00998",
		BuyerBNO:     "220-81-62517",
		SupplyAmount: -200_000,
		TaxAmount:    -20_000,
		ReasonCode:   "03",
	}
	if _, err := h.Billing.TransmitETaxInvoice(ctx, asp, h.Registry.Outbox(), mod, "tax_op"); err != nil {
		t.Fatalf("modified e-tax transmission failed: %v", err)
	}

	// 4. VAT electronic filing summary: net 800,000 supply, 80,000 VAT, 2 confirmed, 1 modified
	vatRep, err := h.Billing.GenerateKRReturnVATSummary(ctx, "2026-2H")
	if err != nil {
		t.Fatalf("GenerateKRReturnVATSummary failed: %v", err)
	}
	if vatRep.TaxableSales != 800_000 || vatRep.OutputVAT != 80_000 || vatRep.ConfirmedCount != 2 || vatRep.ModifiedCount != 1 {
		t.Fatalf("unexpected VAT summary: %+v", vatRep)
	}
}
