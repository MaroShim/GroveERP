package hermetic

import (
	"context"
	"time"

	"grove/internal/db"
)

// --- Scenario 14: FXRepository on memoryFinanceRepo ---

func fxRateKey(from, to, date string) string { return from + "|" + to + "|" + date }

func (r *memoryFinanceRepo) UpsertFXRate(ctx context.Context, rate *db.FXRate) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fxRates == nil {
		r.fxRates = make(map[string]*db.FXRate)
	}
	now := time.Now()
	rate.CreatedAt = now
	rate.UpdatedAt = now
	cp := *rate
	r.fxRates[fxRateKey(rate.FromCurrency, rate.ToCurrency, rate.EffectiveDate)] = &cp
	return nil
}

func (r *memoryFinanceRepo) GetFXRate(ctx context.Context, fromCurrency, toCurrency, effectiveDate string) (*db.FXRate, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.fxRates == nil {
		return nil, db.ErrNotFound
	}
	rate, ok := r.fxRates[fxRateKey(fromCurrency, toCurrency, effectiveDate)]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *rate
	return &cp, nil
}

func (r *memoryFinanceRepo) CreateFXOpenItem(ctx context.Context, item *db.FXOpenItem) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fxOpenItems == nil {
		r.fxOpenItems = make(map[string]*db.FXOpenItem)
	}
	if item.CompanyID == "" {
		item.CompanyID = db.DefaultCompanyID
	}
	if item.Status == "" {
		item.Status = "OPEN"
	}
	now := time.Now()
	item.CreatedAt = now
	item.UpdatedAt = now
	cp := *item
	r.fxOpenItems[item.ID] = &cp
	return nil
}

func (r *memoryFinanceRepo) SettleFXOpenItem(ctx context.Context, id, actor string) (*db.FXOpenItem, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.fxOpenItems[id]
	if !ok || item.Status != "OPEN" {
		return nil, db.ErrNotFound
	}
	item.Status = "SETTLED"
	item.UpdatedAt = time.Now()
	item.UpdatedBy = actor
	cp := *item
	return &cp, nil
}

func (r *memoryFinanceRepo) ListOpenFXItems(ctx context.Context, companyID string) ([]*db.FXOpenItem, error) {
	if companyID == "" {
		companyID = db.DefaultCompanyID
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var res []*db.FXOpenItem
	for _, item := range r.fxOpenItems {
		if item.CompanyID == companyID && item.Status == "OPEN" {
			cp := *item
			res = append(res, &cp)
		}
	}
	return res, nil
}

// --- Scenario 15: IntercompanyRepository on memoryFinanceRepo ---

func (r *memoryFinanceRepo) CreateIntercompanyTx(ctx context.Context, ic *db.IntercompanyTransaction) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ic.Status == "" {
		ic.Status = "POSTED"
	}
	now := time.Now()
	ic.CreatedAt = now
	ic.UpdatedAt = now
	cp := *ic
	r.intercompany = append(r.intercompany, &cp)
	return nil
}

func (r *memoryFinanceRepo) ListIntercompanyTxs(ctx context.Context) ([]*db.IntercompanyTransaction, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	res := make([]*db.IntercompanyTransaction, len(r.intercompany))
	for i, ic := range r.intercompany {
		cp := *ic
		res[i] = &cp
	}
	return res, nil
}

// --- Scenario 16: BudgetRepository on memoryFinanceRepo ---

func budgetKey(dept, acc, period string) string { return dept + "|" + acc + "|" + period }

func (r *memoryFinanceRepo) UpsertBudget(ctx context.Context, b *db.Budget) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.budgets == nil {
		r.budgets = make(map[string]*db.Budget)
	}
	key := budgetKey(b.DepartmentID, b.AccountCode, b.FiscalPeriod)
	now := time.Now()
	if existing, ok := r.budgets[key]; ok {
		existing.AllocatedAmount = b.AllocatedAmount
		existing.UpdatedAt = now
		existing.UpdatedBy = b.UpdatedBy
		*b = *existing
		return nil
	}
	b.CreatedAt = now
	b.UpdatedAt = now
	cp := *b
	r.budgets[key] = &cp
	return nil
}

func (r *memoryFinanceRepo) ConsumeBudget(ctx context.Context, departmentID, accountCode, fiscalPeriod string, amount int64, actor string) (*db.Budget, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.budgets == nil {
		return nil, db.ErrNotFound
	}
	b, ok := r.budgets[budgetKey(departmentID, accountCode, fiscalPeriod)]
	if !ok {
		return nil, db.ErrNotFound
	}
	if b.SpentAmount+amount > b.AllocatedAmount {
		return nil, db.ErrBudgetExceeded
	}
	b.SpentAmount += amount
	b.UpdatedAt = time.Now()
	b.UpdatedBy = actor
	cp := *b
	return &cp, nil
}

func (r *memoryFinanceRepo) GetBudget(ctx context.Context, departmentID, accountCode, fiscalPeriod string) (*db.Budget, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.budgets == nil {
		return nil, db.ErrNotFound
	}
	b, ok := r.budgets[budgetKey(departmentID, accountCode, fiscalPeriod)]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *b
	return &cp, nil
}
