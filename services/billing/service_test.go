package billing

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"grove/internal/db"
	billingv1 "grove/kitex_gen/billing/v1"
)

func TestBillingService_InMemory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	svc := NewService()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	// 1. Create Invoice
	invReq := &billingv1.CreateInvoiceRequest{
		OrderId:        "ord_" + suffix,
		CustomerId:     "cust_" + suffix,
		Amount:         50000,
		IdempotencyKey: "ik_billing_" + suffix,
	}

	res1, err := svc.CreateInvoice(ctx, invReq)
	if err != nil {
		t.Fatalf("failed to create invoice: %v", err)
	}
	if res1.Invoice.Amount != 50000 || res1.Invoice.Status != "ISSUED" {
		t.Errorf("unexpected invoice: %+v", res1.Invoice)
	}

	// 2. Idempotent Retry with same key
	res2, err := svc.CreateInvoice(ctx, invReq)
	if err != nil {
		t.Fatalf("failed idempotent retry: %v", err)
	}
	if res2.Invoice.Id != res1.Invoice.Id {
		t.Errorf("expected same invoice id %s, got %s", res1.Invoice.Id, res2.Invoice.Id)
	}

	// 3. Get Invoice
	getRes, err := svc.GetInvoice(ctx, &billingv1.GetInvoiceRequest{Id: res1.Invoice.Id})
	if err != nil {
		t.Fatalf("failed to get invoice: %v", err)
	}
	if getRes.Invoice.Amount != 50000 {
		t.Errorf("expected amount 50000, got %d", getRes.Invoice.Amount)
	}
}

func TestBillingService_PersistentLedger(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	dsn := "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable"
	repo, err := db.NewRepository(ctx, db.DriverPostgres, dsn)
	if err != nil {
		t.Skipf("skipping persistent billing test, postgres not available: %v", err)
		return
	}
	defer repo.Close()

	svc := NewService(WithRepository(repo.Billing()))
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	invReq := &billingv1.CreateInvoiceRequest{
		OrderId:        "ord_ledger_" + suffix,
		CustomerId:     "cust_ledger_" + suffix,
		Amount:         750000,
		IdempotencyKey: "ik_ledger_" + suffix,
	}

	// 1. Create Invoice with automated double-entry journal lines
	res, err := svc.CreateInvoice(ctx, invReq)
	if err != nil {
		t.Fatalf("failed to create invoice with ledger: %v", err)
	}
	if res.Invoice.Amount != 750000 {
		t.Fatalf("expected amount 750000, got %d", res.Invoice.Amount)
	}

	// 2. Idempotent query
	getRes, err := svc.GetInvoice(ctx, &billingv1.GetInvoiceRequest{Id: res.Invoice.Id})
	if err != nil {
		t.Fatalf("failed to get persistent invoice: %v", err)
	}
	if getRes.Invoice.Id != res.Invoice.Id {
		t.Errorf("expected invoice id %s, got %s", res.Invoice.Id, getRes.Invoice.Id)
	}

	// 3. Idempotent re-submission
	resDup, err := svc.CreateInvoice(ctx, invReq)
	if err != nil {
		t.Fatalf("idempotent resubmission failed: %v", err)
	}
	if resDup.Invoice.Id != res.Invoice.Id {
		t.Errorf("expected duplicate request to return original id %s, got %s", res.Invoice.Id, resDup.Invoice.Id)
	}
}

func TestBillingService_JournalBalancingLaws(t *testing.T) {
	ctx := context.Background()
	svc := NewService()

	// 1. Nil entry or zero amount
	err := svc.CreateJournalEntry(ctx, nil, nil)
	if !errors.Is(err, ErrInvalidJournalEntry) {
		t.Fatalf("expected ErrInvalidJournalEntry for nil entry, got %v", err)
	}

	entry := &db.JournalEntry{
		ID:          "je_test_1",
		InvoiceID:   "inv_test_1",
		Description: "Unbalanced test",
		TotalAmount: 10000,
	}

	// 2. Less than 2 lines
	err = svc.CreateJournalEntry(ctx, entry, []*db.JournalLine{
		{AccountCode: "1100", DebitAmount: 10000},
	})
	if !errors.Is(err, ErrInvalidJournalEntry) {
		t.Fatalf("expected ErrInvalidJournalEntry for single line, got %v", err)
	}

	// 3. Line with both debit and credit
	err = svc.CreateJournalEntry(ctx, entry, []*db.JournalLine{
		{AccountCode: "1100", DebitAmount: 10000, CreditAmount: 5000},
		{AccountCode: "4100", CreditAmount: 5000},
	})
	if !errors.Is(err, ErrInvalidJournalEntry) {
		t.Fatalf("expected ErrInvalidJournalEntry for line with both debit and credit, got %v", err)
	}

	// 4. Line with negative amount
	err = svc.CreateJournalEntry(ctx, entry, []*db.JournalLine{
		{AccountCode: "1100", DebitAmount: -10000},
		{AccountCode: "4100", CreditAmount: 10000},
	})
	if !errors.Is(err, ErrInvalidJournalEntry) {
		t.Fatalf("expected ErrInvalidJournalEntry for negative amount, got %v", err)
	}

	// 5. Unbalanced Debits != Credits
	err = svc.CreateJournalEntry(ctx, entry, []*db.JournalLine{
		{AccountCode: "1100", DebitAmount: 10000},
		{AccountCode: "4100", CreditAmount: 9000},
	})
	if !errors.Is(err, ErrUnbalancedJournalEntry) {
		t.Fatalf("expected ErrUnbalancedJournalEntry for debits != credits, got %v", err)
	}

	// 6. Balanced Debits == Credits but != TotalAmount
	err = svc.CreateJournalEntry(ctx, entry, []*db.JournalLine{
		{AccountCode: "1100", DebitAmount: 5000},
		{AccountCode: "4100", CreditAmount: 5000},
	})
	if !errors.Is(err, ErrUnbalancedJournalEntry) {
		t.Fatalf("expected ErrUnbalancedJournalEntry when sum != TotalAmount, got %v", err)
	}

	// 7. Perfectly balanced entry
	err = svc.CreateJournalEntry(ctx, entry, []*db.JournalLine{
		{AccountCode: "1100", AccountName: "AR", DebitAmount: 10000},
		{AccountCode: "4100", AccountName: "Revenue", CreditAmount: 10000},
	})
	if err != nil {
		t.Fatalf("expected success for balanced entry, got %v", err)
	}

	// 8. Fetch and verify
	fetched, err := svc.GetJournalEntry(ctx, entry.ID)
	if err != nil {
		t.Fatalf("failed to fetch journal entry: %v", err)
	}
	if len(fetched.Lines) != 2 {
		t.Fatalf("expected 2 lines in fetched entry, got %d", len(fetched.Lines))
	}
	if fetched.Lines[0].DebitAmount != 10000 || fetched.Lines[1].CreditAmount != 10000 {
		t.Errorf("line amount mismatch: %+v", fetched.Lines)
	}
}

func TestBillingService_ReversalJournalEntry(t *testing.T) {
	ctx := context.Background()
	svc := NewService()

	// 1. Create original sales journal entry
	origEntry := &db.JournalEntry{
		ID:          "je_orig_100",
		InvoiceID:   "inv_orig_100",
		Description: "Original sale",
		TotalAmount: 250000,
	}
	origLines := []*db.JournalLine{
		{AccountCode: "1100", AccountName: "Accounts Receivable", DebitAmount: 250000, CreditAmount: 0},
		{AccountCode: "4100", AccountName: "Product Sales Revenue", DebitAmount: 0, CreditAmount: 250000},
	}
	if err := svc.CreateJournalEntry(ctx, origEntry, origLines); err != nil {
		t.Fatalf("failed to create original journal entry: %v", err)
	}

	// 2. Create Reversal Entry (WORM correction mechanism)
	revEntry, revLines, err := svc.CreateReversalJournalEntry(ctx, origEntry.ID, "Reversal for cancelled order", "test_worker")
	if err != nil {
		t.Fatalf("failed to create reversal journal entry: %v", err)
	}

	if revEntry.TotalAmount != 250000 {
		t.Errorf("expected reversal total amount 250000, got %d", revEntry.TotalAmount)
	}
	if len(revLines) != 2 {
		t.Fatalf("expected 2 reversal lines, got %d", len(revLines))
	}

	// Verify that debit and credit are swapped:
	// Line 0 (1100): originally Debit 250000 -> now Credit 250000
	if revLines[0].AccountCode != "1100" || revLines[0].CreditAmount != 250000 || revLines[0].DebitAmount != 0 {
		t.Errorf("expected 1100 line to be Credit 250000, got Debit=%d Credit=%d", revLines[0].DebitAmount, revLines[0].CreditAmount)
	}
	// Line 1 (4100): originally Credit 250000 -> now Debit 250000
	if revLines[1].AccountCode != "4100" || revLines[1].DebitAmount != 250000 || revLines[1].CreditAmount != 0 {
		t.Errorf("expected 4100 line to be Debit 250000, got Debit=%d Credit=%d", revLines[1].DebitAmount, revLines[1].CreditAmount)
	}

	// 3. Verify net balance across original + reversal is exactly ZERO
	fetchedRev, err := svc.GetJournalEntry(ctx, revEntry.ID)
	if err != nil {
		t.Fatalf("failed to fetch reversal entry: %v", err)
	}
	netAR := origLines[0].DebitAmount - origLines[0].CreditAmount + (fetchedRev.Lines[0].DebitAmount - fetchedRev.Lines[0].CreditAmount)
	netRev := origLines[1].CreditAmount - origLines[1].DebitAmount + (fetchedRev.Lines[1].CreditAmount - fetchedRev.Lines[1].DebitAmount)
	if netAR != 0 || netRev != 0 {
		t.Errorf("expected net zero balance, got netAR=%d netRev=%d", netAR, netRev)
	}
}
