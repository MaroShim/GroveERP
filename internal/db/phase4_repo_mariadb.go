package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// --- Scenario 14: FXRepository on mariadbFinanceRepo ---

func (r *mariadbFinanceRepo) UpsertFXRate(ctx context.Context, rate *FXRate) error {
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO fx_rates (id, from_currency, to_currency, rate_micros, effective_date, created_by, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE rate_micros = VALUES(rate_micros), updated_at = CURRENT_TIMESTAMP, updated_by = VALUES(updated_by)`,
		rate.ID, rate.FromCurrency, rate.ToCurrency, rate.RateMicros, rate.EffectiveDate, rate.CreatedBy, rate.UpdatedBy,
	)
	if err != nil {
		return err
	}
	got, err := r.GetFXRate(ctx, rate.FromCurrency, rate.ToCurrency, rate.EffectiveDate)
	if err == nil {
		*rate = *got
	}
	return nil
}

func (r *mariadbFinanceRepo) GetFXRate(ctx context.Context, fromCurrency, toCurrency, effectiveDate string) (*FXRate, error) {
	rate := &FXRate{}
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT id, from_currency, to_currency, rate_micros, effective_date, created_at, created_by, updated_at, updated_by
		 FROM fx_rates WHERE from_currency = ? AND to_currency = ? AND effective_date = ?`,
		fromCurrency, toCurrency, effectiveDate,
	).Scan(&rate.ID, &rate.FromCurrency, &rate.ToCurrency, &rate.RateMicros, &rate.EffectiveDate, &rate.CreatedAt, &rate.CreatedBy, &rate.UpdatedAt, &rate.UpdatedBy)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return rate, nil
}

func (r *mariadbFinanceRepo) CreateFXOpenItem(ctx context.Context, item *FXOpenItem) error {
	if item.CompanyID == "" {
		item.CompanyID = DefaultCompanyID
	}
	if item.Status == "" {
		item.Status = "OPEN"
	}
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO fx_open_items (id, company_id, invoice_id, currency, foreign_amount, booking_rate_micros, booked_base_amount, status, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.CompanyID, item.InvoiceID, item.Currency, item.ForeignAmount, item.BookingRateMicros, item.BookedBaseAmount, item.Status, now, item.CreatedBy, now, item.UpdatedBy,
	)
	if err != nil {
		return err
	}
	item.CreatedAt = now
	item.UpdatedAt = now
	return nil
}

func (r *mariadbFinanceRepo) SettleFXOpenItem(ctx context.Context, id, actor string) (*FXOpenItem, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE fx_open_items SET status = 'SETTLED', updated_at = CURRENT_TIMESTAMP, updated_by = ? WHERE id = ? AND status = 'OPEN'`,
		actor, id,
	)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, ErrNotFound
	}
	item := &FXOpenItem{}
	err = r.router.readDB().QueryRowContext(ctx,
		`SELECT id, company_id, invoice_id, currency, foreign_amount, booking_rate_micros, booked_base_amount, status, created_at, created_by, updated_at, updated_by
		 FROM fx_open_items WHERE id = ?`, id,
	).Scan(&item.ID, &item.CompanyID, &item.InvoiceID, &item.Currency, &item.ForeignAmount, &item.BookingRateMicros, &item.BookedBaseAmount, &item.Status, &item.CreatedAt, &item.CreatedBy, &item.UpdatedAt, &item.UpdatedBy)
	if err != nil {
		return nil, err
	}
	return item, nil
}

func (r *mariadbFinanceRepo) ListOpenFXItems(ctx context.Context, companyID string) ([]*FXOpenItem, error) {
	if companyID == "" {
		companyID = DefaultCompanyID
	}
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT id, company_id, invoice_id, currency, foreign_amount, booking_rate_micros, booked_base_amount, status, created_at, created_by, updated_at, updated_by
		 FROM fx_open_items WHERE company_id = ? AND status = 'OPEN' ORDER BY created_at ASC`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*FXOpenItem
	for rows.Next() {
		item := &FXOpenItem{}
		if err := rows.Scan(&item.ID, &item.CompanyID, &item.InvoiceID, &item.Currency, &item.ForeignAmount, &item.BookingRateMicros, &item.BookedBaseAmount, &item.Status, &item.CreatedAt, &item.CreatedBy, &item.UpdatedAt, &item.UpdatedBy); err != nil {
			return nil, err
		}
		res = append(res, item)
	}
	return res, rows.Err()
}

// --- Scenario 15: IntercompanyRepository on mariadbFinanceRepo ---

func (r *mariadbFinanceRepo) CreateIntercompanyTx(ctx context.Context, ic *IntercompanyTransaction) error {
	if ic.Status == "" {
		ic.Status = "POSTED"
	}
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO intercompany_transactions (id, seller_company_id, buyer_company_id, amount, seller_journal_id, buyer_journal_id, status, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ic.ID, ic.SellerCompanyID, ic.BuyerCompanyID, ic.Amount, ic.SellerJournalID, ic.BuyerJournalID, ic.Status, now, ic.CreatedBy, now, ic.UpdatedBy,
	)
	if err != nil {
		return err
	}
	ic.CreatedAt = now
	ic.UpdatedAt = now
	return nil
}

func (r *mariadbFinanceRepo) ListIntercompanyTxs(ctx context.Context) ([]*IntercompanyTransaction, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT id, seller_company_id, buyer_company_id, amount, seller_journal_id, buyer_journal_id, status, created_at, created_by, updated_at, updated_by
		 FROM intercompany_transactions ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*IntercompanyTransaction
	for rows.Next() {
		ic := &IntercompanyTransaction{}
		if err := rows.Scan(&ic.ID, &ic.SellerCompanyID, &ic.BuyerCompanyID, &ic.Amount, &ic.SellerJournalID, &ic.BuyerJournalID, &ic.Status, &ic.CreatedAt, &ic.CreatedBy, &ic.UpdatedAt, &ic.UpdatedBy); err != nil {
			return nil, err
		}
		res = append(res, ic)
	}
	return res, rows.Err()
}

// --- Scenario 16: BudgetRepository on mariadbFinanceRepo ---

func (r *mariadbFinanceRepo) UpsertBudget(ctx context.Context, b *Budget) error {
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO budgets (id, department_id, account_code, fiscal_period, allocated_amount, spent_amount, created_by, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE allocated_amount = VALUES(allocated_amount), updated_at = CURRENT_TIMESTAMP, updated_by = VALUES(updated_by)`,
		b.ID, b.DepartmentID, b.AccountCode, b.FiscalPeriod, b.AllocatedAmount, b.SpentAmount, b.CreatedBy, b.UpdatedBy,
	)
	if err != nil {
		return err
	}
	got, err := r.GetBudget(ctx, b.DepartmentID, b.AccountCode, b.FiscalPeriod)
	if err == nil {
		*b = *got
	}
	return nil
}

func (r *mariadbFinanceRepo) ConsumeBudget(ctx context.Context, departmentID, accountCode, fiscalPeriod string, amount int64, actor string) (*Budget, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE budgets
		 SET spent_amount = spent_amount + ?, updated_at = CURRENT_TIMESTAMP, updated_by = ?
		 WHERE department_id = ? AND account_code = ? AND fiscal_period = ? AND (spent_amount + ?) <= allocated_amount`,
		amount, actor, departmentID, accountCode, fiscalPeriod, amount,
	)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		var cnt int
		_ = r.router.masterDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM budgets WHERE department_id = ? AND account_code = ? AND fiscal_period = ?`, departmentID, accountCode, fiscalPeriod).Scan(&cnt)
		if cnt == 0 {
			return nil, ErrNotFound
		}
		return nil, ErrBudgetExceeded
	}
	return r.GetBudget(ctx, departmentID, accountCode, fiscalPeriod)
}

func (r *mariadbFinanceRepo) GetBudget(ctx context.Context, departmentID, accountCode, fiscalPeriod string) (*Budget, error) {
	b := &Budget{}
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT id, department_id, account_code, fiscal_period, allocated_amount, spent_amount, created_at, created_by, updated_at, updated_by
		 FROM budgets WHERE department_id = ? AND account_code = ? AND fiscal_period = ?`,
		departmentID, accountCode, fiscalPeriod,
	).Scan(&b.ID, &b.DepartmentID, &b.AccountCode, &b.FiscalPeriod, &b.AllocatedAmount, &b.SpentAmount, &b.CreatedAt, &b.CreatedBy, &b.UpdatedAt, &b.UpdatedBy)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return b, nil
}
