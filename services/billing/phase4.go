package billing

import (
	"context"
	"errors"
	"fmt"

	"grove/internal/db"
	"grove/internal/id"
)

// --- Scenario 14: Multi-Currency Realized & Unrealized FX Gain/Loss ---

func convertMicros(foreignAmount, rateMicros int64) int64 {
	return (foreignAmount * rateMicros) / 1_000_000
}

// RecordFXInvoice books a foreign-currency invoice at bookingRateMicros and creates an open FX item.
func (s *Service) RecordFXInvoice(ctx context.Context, companyID, invoiceID, currency string, foreignAmount, bookingRateMicros int64, operator string) (*db.FXOpenItem, *db.JournalEntry, error) {
	if invoiceID == "" || currency == "" || foreignAmount <= 0 || bookingRateMicros <= 0 {
		return nil, nil, errors.New("invoice_id, currency, positive foreign_amount, and positive booking_rate_micros are required")
	}
	if companyID == "" {
		companyID = db.DefaultCompanyID
	}
	if operator == "" {
		operator = "fx_svc"
	}
	fxRepo, ok := s.financeRepo.(db.FXRepository)
	if !ok {
		return nil, nil, errors.New("finance repository does not support FXRepository")
	}

	baseAmt := convertMicros(foreignAmount, bookingRateMicros)
	item := &db.FXOpenItem{
		ID:                id.NewWithPrefix("fxo_"),
		CompanyID:         companyID,
		InvoiceID:         invoiceID,
		Currency:          currency,
		ForeignAmount:     foreignAmount,
		BookingRateMicros: bookingRateMicros,
		BookedBaseAmount:  baseAmt,
		Status:            "OPEN",
		CreatedBy:         operator,
		UpdatedBy:         operator,
	}
	if err := fxRepo.CreateFXOpenItem(ctx, item); err != nil {
		return nil, nil, err
	}

	jeID := id.NewWithPrefix("je_")
	je := &db.JournalEntry{
		ID:          jeID,
		InvoiceID:   invoiceID,
		Description: fmt.Sprintf("FX Invoice %s (%d %s @ %d)", invoiceID, foreignAmount, currency, bookingRateMicros),
		TotalAmount: baseAmt,
		CreatedBy:   operator,
		UpdatedBy:   operator,
	}
	lines := []*db.JournalLine{
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1100", AccountName: "외상매출금", DebitAmount: baseAmt, CreatedBy: operator, UpdatedBy: operator},
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "4001", AccountName: "상품매출", CreditAmount: baseAmt, CreatedBy: operator, UpdatedBy: operator},
	}
	if err := s.postJournal(ctx, je, lines, operator); err != nil {
		return nil, nil, err
	}
	return item, je, nil
}

// SettleFXInvoice settles an open FX invoice at settlementRateMicros and posts realized FX Gain (7010) or Loss (6030).
func (s *Service) SettleFXInvoice(ctx context.Context, openItemID string, settlementRateMicros int64, operator string) (*db.JournalEntry, int64, error) {
	if openItemID == "" || settlementRateMicros <= 0 {
		return nil, 0, errors.New("open_item_id and positive settlement_rate_micros are required")
	}
	if operator == "" {
		operator = "fx_svc"
	}
	fxRepo, ok := s.financeRepo.(db.FXRepository)
	if !ok {
		return nil, 0, errors.New("finance repository does not support FXRepository")
	}

	item, err := fxRepo.SettleFXOpenItem(ctx, openItemID, operator)
	if err != nil {
		return nil, 0, err
	}

	settledBase := convertMicros(item.ForeignAmount, settlementRateMicros)
	fxDiff := settledBase - item.BookedBaseAmount // >0 gain, <0 loss

	jeID := id.NewWithPrefix("je_")
	var lines []*db.JournalLine
	totalAmt := settledBase
	if fxDiff > 0 {
		lines = []*db.JournalLine{
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1001", AccountName: "보통예금", DebitAmount: settledBase, CreatedBy: operator, UpdatedBy: operator},
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1100", AccountName: "외상매출금", CreditAmount: item.BookedBaseAmount, CreatedBy: operator, UpdatedBy: operator},
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "7010", AccountName: "외환차익", CreditAmount: fxDiff, CreatedBy: operator, UpdatedBy: operator},
		}
	} else if fxDiff < 0 {
		loss := -fxDiff
		totalAmt = item.BookedBaseAmount
		lines = []*db.JournalLine{
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1001", AccountName: "보통예금", DebitAmount: settledBase, CreatedBy: operator, UpdatedBy: operator},
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "6030", AccountName: "외환차손", DebitAmount: loss, CreatedBy: operator, UpdatedBy: operator},
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1100", AccountName: "외상매출금", CreditAmount: item.BookedBaseAmount, CreatedBy: operator, UpdatedBy: operator},
		}
	} else {
		lines = []*db.JournalLine{
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1001", AccountName: "보통예금", DebitAmount: settledBase, CreatedBy: operator, UpdatedBy: operator},
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1100", AccountName: "외상매출금", CreditAmount: item.BookedBaseAmount, CreatedBy: operator, UpdatedBy: operator},
		}
	}

	je := &db.JournalEntry{
		ID:          jeID,
		InvoiceID:   item.InvoiceID,
		Description: fmt.Sprintf("Settle FX Invoice %s (diff=%d)", item.InvoiceID, fxDiff),
		TotalAmount: totalAmt,
		CreatedBy:   operator,
		UpdatedBy:   operator,
	}
	if err := s.postJournal(ctx, je, lines, operator); err != nil {
		return nil, 0, err
	}
	return je, fxDiff, nil
}

// RevalueOpenFXItems revalues open FX receivables at month-end closingRateMicros,
// posting unrealized FX Gain (7015) or Loss (6035).
func (s *Service) RevalueOpenFXItems(ctx context.Context, companyID, currency string, closingRateMicros int64, operator string) ([]*db.JournalEntry, int64, error) {
	if currency == "" || closingRateMicros <= 0 {
		return nil, 0, errors.New("currency and positive closing_rate_micros are required")
	}
	if companyID == "" {
		companyID = db.DefaultCompanyID
	}
	if operator == "" {
		operator = "fx_reval"
	}
	fxRepo, ok := s.financeRepo.(db.FXRepository)
	if !ok {
		return nil, 0, errors.New("finance repository does not support FXRepository")
	}

	items, err := fxRepo.ListOpenFXItems(ctx, companyID)
	if err != nil {
		return nil, 0, err
	}

	var journals []*db.JournalEntry
	var netUnrealized int64
	for _, it := range items {
		if it.Currency != currency {
			continue
		}
		revalAmt := convertMicros(it.ForeignAmount, closingRateMicros)
		diff := revalAmt - it.BookedBaseAmount
		if diff == 0 {
			continue
		}
		netUnrealized += diff
		jeID := id.NewWithPrefix("je_")
		var lines []*db.JournalLine
		amt := diff
		if diff > 0 {
			lines = []*db.JournalLine{
				{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1100", AccountName: "외상매출금(환평가)", DebitAmount: diff, CreatedBy: operator, UpdatedBy: operator},
				{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "7015", AccountName: "외화환산이익", CreditAmount: diff, CreatedBy: operator, UpdatedBy: operator},
			}
		} else {
			amt = -diff
			lines = []*db.JournalLine{
				{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "6035", AccountName: "외화환산손실", DebitAmount: amt, CreatedBy: operator, UpdatedBy: operator},
				{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1100", AccountName: "외상매출금(환평가)", CreditAmount: amt, CreatedBy: operator, UpdatedBy: operator},
			}
		}
		je := &db.JournalEntry{
			ID:          jeID,
			InvoiceID:   it.InvoiceID,
			Description: fmt.Sprintf("Month-End FX Revaluation %s", it.InvoiceID),
			TotalAmount: amt,
			CreatedBy:   operator,
			UpdatedBy:   operator,
		}
		if err := s.postJournal(ctx, je, lines, operator); err != nil {
			return nil, 0, err
		}
		journals = append(journals, je)
	}
	return journals, netUnrealized, nil
}

// --- Scenario 15: Multi-Company Intercompany & Consolidation Elimination ---

// PostIntercompanyTrade books bilateral seller (Dr. 1150 / Cr. 4150) and buyer (Dr. 5150 / Cr. 2150) journals.
func (s *Service) PostIntercompanyTrade(ctx context.Context, sellerCo, buyerCo string, amount int64, operator string) (*db.IntercompanyTransaction, error) {
	if sellerCo == "" || buyerCo == "" || sellerCo == buyerCo || amount <= 0 {
		return nil, errors.New("distinct seller/buyer companies and positive amount are required")
	}
	if operator == "" {
		operator = "ic_svc"
	}
	icRepo, ok := s.financeRepo.(db.IntercompanyRepository)
	if !ok {
		return nil, errors.New("finance repository does not support IntercompanyRepository")
	}

	sellerJE := &db.JournalEntry{
		ID:          id.NewWithPrefix("je_"),
		Description: fmt.Sprintf("IC Sale %s -> %s", sellerCo, buyerCo),
		TotalAmount: amount,
		CreatedBy:   operator,
		UpdatedBy:   operator,
	}
	sellerLines := []*db.JournalLine{
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: sellerJE.ID, AccountCode: "1150", AccountName: "관계사채권", DebitAmount: amount, CreatedBy: operator, UpdatedBy: operator},
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: sellerJE.ID, AccountCode: "4150", AccountName: "내부매출", CreditAmount: amount, CreatedBy: operator, UpdatedBy: operator},
	}
	if err := s.postJournal(ctx, sellerJE, sellerLines, operator); err != nil {
		return nil, err
	}

	buyerJE := &db.JournalEntry{
		ID:          id.NewWithPrefix("je_"),
		Description: fmt.Sprintf("IC Purchase %s <- %s", buyerCo, sellerCo),
		TotalAmount: amount,
		CreatedBy:   operator,
		UpdatedBy:   operator,
	}
	buyerLines := []*db.JournalLine{
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: buyerJE.ID, AccountCode: "5150", AccountName: "내부매입", DebitAmount: amount, CreatedBy: operator, UpdatedBy: operator},
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: buyerJE.ID, AccountCode: "2150", AccountName: "관계사채무", CreditAmount: amount, CreatedBy: operator, UpdatedBy: operator},
	}
	if err := s.postJournal(ctx, buyerJE, buyerLines, operator); err != nil {
		return nil, err
	}

	ic := &db.IntercompanyTransaction{
		ID:              id.NewWithPrefix("ic_"),
		SellerCompanyID: sellerCo,
		BuyerCompanyID:  buyerCo,
		Amount:          amount,
		SellerJournalID: sellerJE.ID,
		BuyerJournalID:  buyerJE.ID,
		Status:          "POSTED",
		CreatedBy:       operator,
		UpdatedBy:       operator,
	}
	if err := icRepo.CreateIntercompanyTx(ctx, ic); err != nil {
		return nil, err
	}
	return ic, nil
}

// ConsolidateGroupStatements eliminates 100% of intercompany AR/AP and Revenue/Cost balances.
func (s *Service) ConsolidateGroupStatements(ctx context.Context) (*db.ConsolidatedGroupReport, error) {
	icRepo, ok := s.financeRepo.(db.IntercompanyRepository)
	if !ok {
		return nil, errors.New("finance repository does not support IntercompanyRepository")
	}
	txs, err := icRepo.ListIntercompanyTxs(ctx)
	if err != nil {
		return nil, err
	}
	var totalIC int64
	for _, tx := range txs {
		totalIC += tx.Amount
	}
	return &db.ConsolidatedGroupReport{
		RawIntercompanyAR:      totalIC,
		RawIntercompanyAP:      totalIC,
		RawIntercompanyRevenue: totalIC,
		RawIntercompanyCost:    totalIC,
		EliminatedAmount:       totalIC,
		NetIntercompanyAR:      0,
		NetIntercompanyAP:      0,
		NetIntercompanyRevenue: 0,
		NetIntercompanyCost:    0,
	}, nil
}

// --- Scenario 16: Department/Account Budget Control ---

// AllocateDepartmentBudget sets or updates a department/account/period budget.
func (s *Service) AllocateDepartmentBudget(ctx context.Context, departmentID, accountCode, fiscalPeriod string, allocatedAmount int64, operator string) (*db.Budget, error) {
	if departmentID == "" || accountCode == "" || fiscalPeriod == "" || allocatedAmount < 0 {
		return nil, errors.New("department_id, account_code, fiscal_period, and non-negative allocated_amount are required")
	}
	if operator == "" {
		operator = "budget_admin"
	}
	bRepo, ok := s.financeRepo.(db.BudgetRepository)
	if !ok {
		return nil, errors.New("finance repository does not support BudgetRepository")
	}
	b := &db.Budget{
		ID:              id.NewWithPrefix("bdg_"),
		DepartmentID:    departmentID,
		AccountCode:     accountCode,
		FiscalPeriod:    fiscalPeriod,
		AllocatedAmount: allocatedAmount,
		CreatedBy:       operator,
		UpdatedBy:       operator,
	}
	if err := bRepo.UpsertBudget(ctx, b); err != nil {
		return nil, err
	}
	return b, nil
}

// CommitBudgetExpense enforces budget ceiling (ErrBudgetExceeded on breach) and posts the expense journal.
func (s *Service) CommitBudgetExpense(ctx context.Context, departmentID, accountCode, fiscalPeriod string, amount int64, description, operator string) (*db.Budget, *db.JournalEntry, error) {
	if departmentID == "" || accountCode == "" || fiscalPeriod == "" || amount <= 0 {
		return nil, nil, errors.New("department_id, account_code, fiscal_period, and positive amount are required")
	}
	if operator == "" {
		operator = "budget_user"
	}
	bRepo, ok := s.financeRepo.(db.BudgetRepository)
	if !ok {
		return nil, nil, errors.New("finance repository does not support BudgetRepository")
	}

	b, err := bRepo.ConsumeBudget(ctx, departmentID, accountCode, fiscalPeriod, amount, operator)
	if err != nil {
		return nil, nil, err
	}

	jeID := id.NewWithPrefix("je_")
	je := &db.JournalEntry{
		ID:          jeID,
		Description: fmt.Sprintf("Budgeted Expense [%s/%s/%s]: %s", departmentID, accountCode, fiscalPeriod, description),
		TotalAmount: amount,
		CreatedBy:   operator,
		UpdatedBy:   operator,
	}
	lines := []*db.JournalLine{
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: accountCode, AccountName: "부서경비", DebitAmount: amount, CreatedBy: operator, UpdatedBy: operator},
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1001", AccountName: "보통예금", CreditAmount: amount, CreatedBy: operator, UpdatedBy: operator},
	}
	if err := s.postJournal(ctx, je, lines, operator); err != nil {
		return nil, nil, err
	}
	return b, je, nil
}
