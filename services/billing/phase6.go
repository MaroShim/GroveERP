package billing

import (
	"context"
	"errors"
	"fmt"

	"grove/internal/db"
	"grove/internal/id"
)

// --- Scenario 21: Standard Cost & PPV / Usage Variance ---

// PostStandardCostVariance calculates Purchase Price Variance (PPV) and Usage Variance
// and posts a balanced WORM journal (Inventory at standard cost + variances = AP at actual) (Scenario 21).
func (s *Service) PostStandardCostVariance(ctx context.Context, itemID string, stdPrice, actualPrice int64, stdQty, actualQty int32, operator string) (int64, int64, *db.JournalEntry, error) {
	if itemID == "" || stdPrice <= 0 || actualPrice <= 0 || stdQty <= 0 || actualQty <= 0 {
		return 0, 0, nil, errors.New("item_id and positive standard/actual prices and quantities are required")
	}
	if operator == "" {
		operator = "cost_acct"
	}

	stdCost := stdPrice * int64(stdQty)
	actualAP := actualPrice * int64(actualQty)
	ppv := (actualPrice - stdPrice) * int64(actualQty)
	usageVar := int64(actualQty-stdQty) * stdPrice

	jeID := id.NewWithPrefix("je_")
	var lines []*db.JournalLine
	totalDr := stdCost

	lines = append(lines, &db.JournalLine{
		ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1200", AccountName: "재고자산(표준원가)",
		DebitAmount: stdCost, CreatedBy: operator, UpdatedBy: operator,
	})
	if ppv > 0 {
		totalDr += ppv
		lines = append(lines, &db.JournalLine{
			ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "5010", AccountName: "매입가격차이(불리)",
			DebitAmount: ppv, CreatedBy: operator, UpdatedBy: operator,
		})
	} else if ppv < 0 {
		lines = append(lines, &db.JournalLine{
			ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "5010", AccountName: "매입가격차이(유리)",
			CreditAmount: -ppv, CreatedBy: operator, UpdatedBy: operator,
		})
	}
	if usageVar > 0 {
		totalDr += usageVar
		lines = append(lines, &db.JournalLine{
			ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "5015", AccountName: "원가수량차이(불리)",
			DebitAmount: usageVar, CreatedBy: operator, UpdatedBy: operator,
		})
	} else if usageVar < 0 {
		lines = append(lines, &db.JournalLine{
			ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "5015", AccountName: "원가수량차이(유리)",
			CreditAmount: -usageVar, CreatedBy: operator, UpdatedBy: operator,
		})
	}
	lines = append(lines, &db.JournalLine{
		ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "2100", AccountName: "외상매입금(실제)",
		CreditAmount: actualAP, CreatedBy: operator, UpdatedBy: operator,
	})

	je := &db.JournalEntry{
		ID:          jeID,
		Description: fmt.Sprintf("Standard Cost Variance %s (PPV=%d, Usage=%d)", itemID, ppv, usageVar),
		TotalAmount: totalDr,
		CreatedBy:   operator,
		UpdatedBy:   operator,
	}
	if err := s.postJournal(ctx, je, lines, operator); err != nil {
		return 0, 0, nil, err
	}
	return ppv, usageVar, je, nil
}

// --- Scenario 23: Project Accounting (WBS) & POC Revenue Recognition ---

// CreateWBSProject registers a WBS project with contract amount and estimated total cost.
func (s *Service) CreateWBSProject(ctx context.Context, code, name string, contractAmount, estimatedTotalCost int64, operator string) (*db.WBSProject, error) {
	if code == "" || name == "" || contractAmount <= 0 || estimatedTotalCost <= 0 {
		return nil, errors.New("code, name, positive contract_amount, and positive estimated_total_cost are required")
	}
	if operator == "" {
		operator = "pm_user"
	}
	ops, ok := s.financeRepo.(db.EnterpriseOpsRepository)
	if !ok {
		return nil, errors.New("finance repository does not support EnterpriseOpsRepository")
	}
	p := &db.WBSProject{
		ID:                 id.NewWithPrefix("wbs_"),
		Code:               code,
		Name:               name,
		ContractAmount:     contractAmount,
		EstimatedTotalCost: estimatedTotalCost,
		Status:             "ACTIVE",
		CreatedBy:          operator,
		UpdatedBy:          operator,
	}
	if err := ops.CreateWBSProject(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

// RecordWBSCostAndRecognizePOC records project cost and recognizes incremental POC revenue
// (Dr. 1160 Unbilled AR / Cr. 4001 Revenue) (Scenario 23).
func (s *Service) RecordWBSCostAndRecognizePOC(ctx context.Context, project *db.WBSProject, costDelta int64, operator string) (*db.WBSProject, *db.JournalEntry, error) {
	if project == nil || costDelta <= 0 {
		return nil, nil, errors.New("project and positive cost_delta are required")
	}
	if operator == "" {
		operator = "pm_user"
	}
	ops, ok := s.financeRepo.(db.EnterpriseOpsRepository)
	if !ok {
		return nil, nil, errors.New("finance repository does not support EnterpriseOpsRepository")
	}

	newActual := project.ActualCost + costDelta
	targetRev := (project.ContractAmount * newActual) / project.EstimatedTotalCost
	if targetRev > project.ContractAmount {
		targetRev = project.ContractAmount
	}
	revDelta := targetRev - project.RecognizedRevenue
	if revDelta < 0 {
		revDelta = 0
	}

	updated, err := ops.RecordWBSCostAndRevenue(ctx, project.ID, costDelta, revDelta, operator)
	if err != nil {
		return nil, nil, err
	}

	var je *db.JournalEntry
	if revDelta > 0 {
		jeID := id.NewWithPrefix("je_")
		je = &db.JournalEntry{
			ID:          jeID,
			Description: fmt.Sprintf("POC Revenue Recognition for WBS %s", project.Code),
			TotalAmount: revDelta,
			CreatedBy:   operator,
			UpdatedBy:   operator,
		}
		lines := []*db.JournalLine{
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1160", AccountName: "미청구공사", DebitAmount: revDelta, CreatedBy: operator, UpdatedBy: operator},
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "4001", AccountName: "상품매출", CreditAmount: revDelta, CreatedBy: operator, UpdatedBy: operator},
		}
		if err := s.postJournal(ctx, je, lines, operator); err != nil {
			return nil, nil, err
		}
	}
	return updated, je, nil
}

// --- Scenario 25: Recurring Subscription & Deferred Revenue ---

// CreateAnnualSubscription collects upfront cash and books Deferred Revenue (2300) (Scenario 25).
func (s *Service) CreateAnnualSubscription(ctx context.Context, customerID string, totalAmount int64, totalMonths int32, operator string) (*db.SubscriptionContract, *db.JournalEntry, error) {
	if customerID == "" || totalAmount <= 0 || totalMonths <= 0 {
		return nil, nil, errors.New("customer_id, positive total_amount, and positive total_months are required")
	}
	if operator == "" {
		operator = "sub_svc"
	}
	ops, ok := s.financeRepo.(db.EnterpriseOpsRepository)
	if !ok {
		return nil, nil, errors.New("finance repository does not support EnterpriseOpsRepository")
	}

	sub := &db.SubscriptionContract{
		ID:              id.NewWithPrefix("sub_"),
		CustomerID:      customerID,
		TotalAmount:     totalAmount,
		TotalMonths:     totalMonths,
		DeferredBalance: totalAmount,
		MonthlyAmount:   totalAmount / int64(totalMonths),
		Status:          "ACTIVE",
		CreatedBy:       operator,
		UpdatedBy:       operator,
	}
	if err := ops.CreateSubscription(ctx, sub); err != nil {
		return nil, nil, err
	}

	jeID := id.NewWithPrefix("je_")
	je := &db.JournalEntry{
		ID:          jeID,
		Description: fmt.Sprintf("Upfront Subscription Receipt %s (%d months)", sub.ID, totalMonths),
		TotalAmount: totalAmount,
		CreatedBy:   operator,
		UpdatedBy:   operator,
	}
	lines := []*db.JournalLine{
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1001", AccountName: "보통예금", DebitAmount: totalAmount, CreatedBy: operator, UpdatedBy: operator},
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "2300", AccountName: "선수수익", CreditAmount: totalAmount, CreatedBy: operator, UpdatedBy: operator},
	}
	if err := s.postJournal(ctx, je, lines, operator); err != nil {
		return nil, nil, err
	}
	return sub, je, nil
}

// RecognizeMonthlyDeferredRevenue amortizes 1 month of Deferred Revenue into Sales Revenue (Scenario 25).
func (s *Service) RecognizeMonthlyDeferredRevenue(ctx context.Context, subID, operator string) (*db.SubscriptionContract, *db.JournalEntry, error) {
	if subID == "" {
		return nil, nil, errors.New("sub_id is required")
	}
	if operator == "" {
		operator = "sub_svc"
	}
	ops, ok := s.financeRepo.(db.EnterpriseOpsRepository)
	if !ok {
		return nil, nil, errors.New("finance repository does not support EnterpriseOpsRepository")
	}

	sub, recAmt, err := ops.RecognizeSubscriptionMonth(ctx, subID, operator)
	if err != nil {
		return nil, nil, err
	}

	jeID := id.NewWithPrefix("je_")
	je := &db.JournalEntry{
		ID:          jeID,
		Description: fmt.Sprintf("Deferred Revenue Recognition %s (month %d/%d)", sub.ID, sub.RecognizedMonths, sub.TotalMonths),
		TotalAmount: recAmt,
		CreatedBy:   operator,
		UpdatedBy:   operator,
	}
	lines := []*db.JournalLine{
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "2300", AccountName: "선수수익", DebitAmount: recAmt, CreatedBy: operator, UpdatedBy: operator},
		{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "4001", AccountName: "상품매출", CreditAmount: recAmt, CreatedBy: operator, UpdatedBy: operator},
	}
	if err := s.postJournal(ctx, je, lines, operator); err != nil {
		return nil, nil, err
	}
	return sub, je, nil
}
