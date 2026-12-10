package billing

import (
	"context"
	"errors"
	"fmt"

	"grove/internal/db"
	"grove/internal/id"
	"grove/internal/l10n"
)

// GenerateFinancialStatements computes the Trial Balance, Income Statement, and Balance Sheet
// from posted journal lines with zero rounding error (Scenario 09).
func (s *Service) GenerateFinancialStatements(ctx context.Context) (*db.FinancialStatements, error) {
	rep, ok := s.repo.(db.ReportingRepository)
	if !ok {
		return nil, errors.New("billing repository does not support financial statement reporting")
	}

	tb, err := rep.GetTrialBalance(ctx)
	if err != nil {
		return nil, err
	}

	fs := &db.FinancialStatements{
		TrialBalance: tb,
	}
	for _, r := range tb {
		fs.TotalDebit += r.TotalDebit
		fs.TotalCredit += r.TotalCredit

		switch r.AccountType {
		case "ASSET":
			fs.TotalAssets += r.TotalDebit - r.TotalCredit
		case "LIABILITY":
			fs.TotalLiabilities += r.TotalCredit - r.TotalDebit
		case "EQUITY":
			fs.TotalEquity += r.TotalCredit - r.TotalDebit
		case "REVENUE":
			fs.TotalRevenue += r.TotalCredit - r.TotalDebit
		case "EXPENSE":
			exp := r.TotalDebit - r.TotalCredit
			if r.AccountCode == "5001" {
				fs.TotalCOGS += exp
			} else {
				fs.TotalOtherExpenses += exp
			}
		}
	}
	fs.NetIncome = fs.TotalRevenue - fs.TotalCOGS - fs.TotalOtherExpenses
	return fs, nil
}

// PostTaxedInvoiceJournal computes statutory sales tax / VAT via l10n.TaxEngine (KR/US)
// and posts a balanced WORM journal entry via PostingEngine.
// Negative baseAmount represents a KR modified tax invoice (수정세금계산서) and requires reasonCode (Scenario 10).
func (s *Service) PostTaxedInvoiceJournal(ctx context.Context, engine l10n.TaxEngine, taxType l10n.TaxType, invoiceID string, baseAmount int64, reasonCode, operator string) (*db.JournalEntry, l10n.TaxResult, error) {
	if engine == nil {
		return nil, l10n.TaxResult{}, errors.New("tax engine is required")
	}
	if baseAmount == 0 {
		return nil, l10n.TaxResult{}, errors.New("base_amount must be non-zero")
	}
	if operator == "" {
		operator = "billing_svc"
	}

	isModified := baseAmount < 0
	absBase := baseAmount
	if isModified {
		if reasonCode == "" {
			return nil, l10n.TaxResult{}, errors.New("reason_code is required for modified tax invoice (수정세금계산서)")
		}
		absBase = -baseAmount
	}

	res, err := engine.CalculateSalesTax(taxType, absBase)
	if err != nil {
		return nil, l10n.TaxResult{}, err
	}

	jeID := id.NewWithPrefix("je_")
	var lines []*db.JournalLine
	var desc string

	if !isModified {
		desc = fmt.Sprintf("Taxed Sales Invoice %s (%s)", invoiceID, taxType)
		lines = append(lines, &db.JournalLine{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: jeID,
			AccountCode:    "1100",
			AccountName:    "외상매출금 (Accounts Receivable)",
			DebitAmount:    res.TotalAmount,
			CreditAmount:   0,
			CreatedBy:      operator,
			UpdatedBy:      operator,
		})
		lines = append(lines, &db.JournalLine{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: jeID,
			AccountCode:    "4001",
			AccountName:    "상품매출 (Product Sales Revenue)",
			DebitAmount:    0,
			CreditAmount:   res.BaseAmount,
			CreatedBy:      operator,
			UpdatedBy:      operator,
		})
		if res.TaxAmount > 0 && res.TaxAccountCode != "" {
			lines = append(lines, &db.JournalLine{
				ID:             id.NewWithPrefix("jl_"),
				JournalEntryID: jeID,
				AccountCode:    res.TaxAccountCode,
				AccountName:    res.TaxAccountName,
				DebitAmount:    0,
				CreditAmount:   res.TaxAmount,
				CreatedBy:      operator,
				UpdatedBy:      operator,
			})
		}
	} else {
		desc = fmt.Sprintf("Modified Tax Invoice %s [reason=%s]", invoiceID, reasonCode)
		lines = append(lines, &db.JournalLine{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: jeID,
			AccountCode:    "4001",
			AccountName:    "상품매출 (Modified Revenue Reversal)",
			DebitAmount:    res.BaseAmount,
			CreditAmount:   0,
			CreatedBy:      operator,
			UpdatedBy:      operator,
		})
		if res.TaxAmount > 0 && res.TaxAccountCode != "" {
			lines = append(lines, &db.JournalLine{
				ID:             id.NewWithPrefix("jl_"),
				JournalEntryID: jeID,
				AccountCode:    res.TaxAccountCode,
				AccountName:    res.TaxAccountName + " (수정)",
				DebitAmount:    res.TaxAmount,
				CreditAmount:   0,
				CreatedBy:      operator,
				UpdatedBy:      operator,
			})
		}
		lines = append(lines, &db.JournalLine{
			ID:             id.NewWithPrefix("jl_"),
			JournalEntryID: jeID,
			AccountCode:    "1100",
			AccountName:    "외상매출금 (Accounts Receivable Reversal)",
			DebitAmount:    0,
			CreditAmount:   res.TotalAmount,
			CreatedBy:      operator,
			UpdatedBy:      operator,
		})
		res.BaseAmount = -res.BaseAmount
		res.TaxAmount = -res.TaxAmount
		res.TotalAmount = -res.TotalAmount
	}

	entry := &db.JournalEntry{
		ID:          jeID,
		InvoiceID:   invoiceID,
		Description: desc,
		TotalAmount: absBase + absInt64(res.TaxAmount),
		CreatedBy:   operator,
		UpdatedBy:   operator,
	}
	if err := s.postJournal(ctx, entry, lines, operator); err != nil {
		return nil, l10n.TaxResult{}, err
	}
	return entry, res, nil
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
