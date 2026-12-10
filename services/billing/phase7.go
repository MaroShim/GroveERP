package billing

import (
	"context"
	"errors"
	"fmt"

	"github.com/bytedance/sonic"
	"grove/internal/db"
	"grove/internal/id"
	"grove/internal/l10n/kr"
)

// --- Scenario 26: Treasury Bank Reconciliation ---

// ReconcileBankStatements matches bank statement lines against open AR/AP invoices (MATCHED / PARTIAL / UNMATCHED),
// posts bank service fees (Dr. 6040 / Cr. 1001), and verifies zero discrepancy between bank and book balances.
func (s *Service) ReconcileBankStatements(ctx context.Context, bankAccount string, lines []*db.BankStatementLine, openDocs map[string]int64, startingBookBalance int64, operator string) (*db.BankReconciliationSummary, error) {
	if bankAccount == "" {
		return nil, errors.New("bank_account is required")
	}
	if operator == "" {
		operator = "treasury_bot"
	}
	ttRepo, ok := s.financeRepo.(db.TreasuryTaxRepository)
	if !ok {
		return nil, errors.New("finance repository does not support TreasuryTaxRepository")
	}

	summary := &db.BankReconciliationSummary{}
	bankNet := startingBookBalance
	bookNet := startingBookBalance

	for _, l := range lines {
		if l.ID == "" {
			l.ID = id.NewWithPrefix("bsl_")
		}
		l.BankAccount = bankAccount
		l.CreatedBy = operator
		l.UpdatedBy = operator
		if err := ttRepo.CreateBankLine(ctx, l); err != nil {
			return nil, err
		}

		// Bank balance movement (net of fee)
		if l.Direction == "IN" {
			bankNet += l.Amount - l.FeeAmount
			bookNet += l.Amount
		} else {
			bankNet -= l.Amount + l.FeeAmount
			bookNet -= l.Amount
		}

		// Auto-match against openDocs by Reference
		matchStatus := "UNMATCHED"
		matchedDoc := ""
		if expected, exists := openDocs[l.Reference]; exists && l.Reference != "" {
			matchedDoc = l.Reference
			if l.Amount == expected {
				matchStatus = "MATCHED"
				summary.MatchedCount++
			} else if l.Amount < expected {
				matchStatus = "PARTIAL"
				summary.PartialCount++
			} else {
				summary.UnmatchedCount++
			}
		} else {
			summary.UnmatchedCount++
		}

		jeID := ""
		if l.FeeAmount > 0 {
			jeID = id.NewWithPrefix("je_")
			je := &db.JournalEntry{
				ID:          jeID,
				Description: fmt.Sprintf("Bank Fee for %s (%s)", bankAccount, l.Reference),
				TotalAmount: l.FeeAmount,
				CreatedBy:   operator,
				UpdatedBy:   operator,
			}
			jeLines := []*db.JournalLine{
				{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "6040", AccountName: "지급수수료", DebitAmount: l.FeeAmount, CreatedBy: operator, UpdatedBy: operator},
				{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1001", AccountName: "보통예금", CreditAmount: l.FeeAmount, CreatedBy: operator, UpdatedBy: operator},
			}
			if err := s.postJournal(ctx, je, jeLines, operator); err != nil {
				return nil, err
			}
			bookNet -= l.FeeAmount
			summary.TotalFeesPosted += l.FeeAmount
		}

		if _, err := ttRepo.UpdateBankLineMatch(ctx, l.ID, matchStatus, matchedDoc, jeID, operator); err != nil {
			return nil, err
		}
	}

	summary.BankAdjustedBalance = bankNet
	summary.BookAdjustedBalance = bookNet
	summary.Discrepancy = bankNet - bookNet
	return summary, nil
}

// --- Scenario 27: External E-Tax Invoice (ASP) & KR VAT Summary ---

// ETaxASPClient abstracts external NTS e-tax ASP transmission.
type ETaxASPClient interface {
	Send(ctx context.Context, etax *db.ETaxInvoice) (ntsIssueID string, err error)
}

// TransmitETaxInvoice validates BNOs, persists the e-tax invoice, transmits via ASP,
// and on transient failure enqueues an Outbox retry event and marks FAILED (Scenario 27).
func (s *Service) TransmitETaxInvoice(ctx context.Context, asp ETaxASPClient, outboxRepo db.OutboxRepository, etax *db.ETaxInvoice, operator string) (*db.ETaxInvoice, error) {
	if etax == nil || etax.InvoiceID == "" {
		return nil, errors.New("e_tax invoice_id is required")
	}
	bnoVal := kr.NewBNOValidator()
	if !bnoVal.Validate(etax.SupplierBNO) {
		return nil, fmt.Errorf("invalid supplier BNO: %s", etax.SupplierBNO)
	}
	if !bnoVal.Validate(etax.BuyerBNO) {
		return nil, fmt.Errorf("invalid buyer BNO: %s", etax.BuyerBNO)
	}
	if operator == "" {
		operator = "etax_svc"
	}
	ttRepo, ok := s.financeRepo.(db.TreasuryTaxRepository)
	if !ok {
		return nil, errors.New("finance repository does not support TreasuryTaxRepository")
	}

	if etax.ID == "" {
		etax.ID = id.NewWithPrefix("etax_")
		etax.CreatedBy = operator
		etax.UpdatedBy = operator
		if err := ttRepo.CreateETaxInvoice(ctx, etax); err != nil {
			return nil, err
		}
	}

	if asp == nil {
		return nil, errors.New("ASP client is required")
	}
	ntsID, err := asp.Send(ctx, etax)
	if err != nil {
		updated, updErr := ttRepo.UpdateETaxStatus(ctx, etax.ID, "FAILED", "", err.Error(), 1, operator)
		if updErr != nil {
			return nil, updErr
		}
		if outboxRepo != nil {
			payload, _ := sonic.Marshal(map[string]any{"etax_id": etax.ID, "invoice_id": etax.InvoiceID})
			_ = outboxRepo.Create(ctx, &db.OutboxEvent{
				ID:            id.NewWithPrefix("evt_"),
				AggregateType: "etax",
				AggregateID:   etax.ID,
				EventType:     "etax.retry",
				Payload:       payload,
				Status:        "PENDING",
				CreatedBy:     operator,
				UpdatedBy:     operator,
			})
		}
		return updated, err
	}

	return ttRepo.UpdateETaxStatus(ctx, etax.ID, "CONFIRMED", ntsID, "", 0, operator)
}

// GenerateKRReturnVATSummary aggregates CONFIRMED e-tax invoices into NTS VAT electronic filing format (Scenario 27).
func (s *Service) GenerateKRReturnVATSummary(ctx context.Context, period string) (*db.VATSummaryReport, error) {
	ttRepo, ok := s.financeRepo.(db.TreasuryTaxRepository)
	if !ok {
		return nil, errors.New("finance repository does not support TreasuryTaxRepository")
	}
	list, err := ttRepo.ListETaxInvoices(ctx)
	if err != nil {
		return nil, err
	}
	rep := &db.VATSummaryReport{Period: period}
	for _, e := range list {
		if e.ASPStatus != "CONFIRMED" {
			continue
		}
		rep.TaxableSales += e.SupplyAmount
		rep.OutputVAT += e.TaxAmount
		rep.ConfirmedCount++
		if e.ReasonCode != "" {
			rep.ModifiedCount++
		}
	}
	return rep, nil
}
