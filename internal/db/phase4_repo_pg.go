package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// --- Scenario 14: FXRepository on pgFinanceRepo ---

func (r *pgFinanceRepo) UpsertFXRate(ctx context.Context, rate *FXRate) error {
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO fx_rates (id, from_currency, to_currency, rate_micros, effective_date, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 ON CONFLICT (from_currency, to_currency, effective_date)
		 DO UPDATE SET rate_micros = EXCLUDED.rate_micros, updated_at = CURRENT_TIMESTAMP, updated_by = EXCLUDED.updated_by
		 RETURNING id, created_at, updated_at`,
		rate.ID, rate.FromCurrency, rate.ToCurrency, rate.RateMicros, rate.EffectiveDate, rate.CreatedBy, rate.UpdatedBy,
	).Scan(&rate.ID, &cAt, &uAt)
	if err != nil {
		return err
	}
	rate.CreatedAt = cAt.Time
	rate.UpdatedAt = uAt.Time
	return nil
}

func (r *pgFinanceRepo) GetFXRate(ctx context.Context, fromCurrency, toCurrency, effectiveDate string) (*FXRate, error) {
	rate := &FXRate{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, from_currency, to_currency, rate_micros, effective_date, created_at, created_by, updated_at, updated_by
		 FROM fx_rates WHERE from_currency = $1 AND to_currency = $2 AND effective_date = $3`,
		fromCurrency, toCurrency, effectiveDate,
	).Scan(&rate.ID, &rate.FromCurrency, &rate.ToCurrency, &rate.RateMicros, &rate.EffectiveDate, &cAt, &rate.CreatedBy, &uAt, &rate.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rate.CreatedAt = cAt.Time
	rate.UpdatedAt = uAt.Time
	return rate, nil
}

func (r *pgFinanceRepo) CreateFXOpenItem(ctx context.Context, item *FXOpenItem) error {
	if item.CompanyID == "" {
		item.CompanyID = DefaultCompanyID
	}
	if item.Status == "" {
		item.Status = "OPEN"
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO fx_open_items (id, company_id, invoice_id, currency, foreign_amount, booking_rate_micros, booked_base_amount, status, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING created_at, updated_at`,
		item.ID, item.CompanyID, item.InvoiceID, item.Currency, item.ForeignAmount, item.BookingRateMicros, item.BookedBaseAmount, item.Status, item.CreatedBy, item.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		return err
	}
	item.CreatedAt = cAt.Time
	item.UpdatedAt = uAt.Time
	return nil
}

func (r *pgFinanceRepo) SettleFXOpenItem(ctx context.Context, id, actor string) (*FXOpenItem, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	item := &FXOpenItem{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE fx_open_items SET status = 'SETTLED', updated_at = CURRENT_TIMESTAMP, updated_by = $2
			WHERE id = $1 AND status = 'OPEN'
			RETURNING id, company_id, invoice_id, currency, foreign_amount, booking_rate_micros, booked_base_amount, status, created_at, created_by, updated_at, updated_by
		)
		SELECT id, company_id, invoice_id, currency, foreign_amount, booking_rate_micros, booked_base_amount, status, created_at, created_by, updated_at, updated_by FROM upd`,
		id, actor,
	).Scan(&item.ID, &item.CompanyID, &item.InvoiceID, &item.Currency, &item.ForeignAmount, &item.BookingRateMicros, &item.BookedBaseAmount, &item.Status, &cAt, &item.CreatedBy, &uAt, &item.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	item.CreatedAt = cAt.Time
	item.UpdatedAt = uAt.Time
	return item, nil
}

func (r *pgFinanceRepo) ListOpenFXItems(ctx context.Context, companyID string) ([]*FXOpenItem, error) {
	if companyID == "" {
		companyID = DefaultCompanyID
	}
	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, company_id, invoice_id, currency, foreign_amount, booking_rate_micros, booked_base_amount, status, created_at, created_by, updated_at, updated_by
		 FROM fx_open_items WHERE company_id = $1 AND status = 'OPEN' ORDER BY created_at ASC`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*FXOpenItem
	for rows.Next() {
		item := &FXOpenItem{}
		var cAt, uAt pgtype.Timestamptz
		if err := rows.Scan(&item.ID, &item.CompanyID, &item.InvoiceID, &item.Currency, &item.ForeignAmount, &item.BookingRateMicros, &item.BookedBaseAmount, &item.Status, &cAt, &item.CreatedBy, &uAt, &item.UpdatedBy); err != nil {
			return nil, err
		}
		item.CreatedAt = cAt.Time
		item.UpdatedAt = uAt.Time
		res = append(res, item)
	}
	return res, rows.Err()
}

// --- Scenario 15: IntercompanyRepository on pgFinanceRepo ---

func (r *pgFinanceRepo) CreateIntercompanyTx(ctx context.Context, ic *IntercompanyTransaction) error {
	if ic.Status == "" {
		ic.Status = "POSTED"
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO intercompany_transactions (id, seller_company_id, buyer_company_id, amount, seller_journal_id, buyer_journal_id, status, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING created_at, updated_at`,
		ic.ID, ic.SellerCompanyID, ic.BuyerCompanyID, ic.Amount, ic.SellerJournalID, ic.BuyerJournalID, ic.Status, ic.CreatedBy, ic.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		return err
	}
	ic.CreatedAt = cAt.Time
	ic.UpdatedAt = uAt.Time
	return nil
}

func (r *pgFinanceRepo) ListIntercompanyTxs(ctx context.Context) ([]*IntercompanyTransaction, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, seller_company_id, buyer_company_id, amount, seller_journal_id, buyer_journal_id, status, created_at, created_by, updated_at, updated_by
		 FROM intercompany_transactions ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*IntercompanyTransaction
	for rows.Next() {
		ic := &IntercompanyTransaction{}
		var cAt, uAt pgtype.Timestamptz
		if err := rows.Scan(&ic.ID, &ic.SellerCompanyID, &ic.BuyerCompanyID, &ic.Amount, &ic.SellerJournalID, &ic.BuyerJournalID, &ic.Status, &cAt, &ic.CreatedBy, &uAt, &ic.UpdatedBy); err != nil {
			return nil, err
		}
		ic.CreatedAt = cAt.Time
		ic.UpdatedAt = uAt.Time
		res = append(res, ic)
	}
	return res, rows.Err()
}

// --- Scenario 16: BudgetRepository on pgFinanceRepo ---

func (r *pgFinanceRepo) UpsertBudget(ctx context.Context, b *Budget) error {
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO budgets (id, department_id, account_code, fiscal_period, allocated_amount, spent_amount, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 ON CONFLICT (department_id, account_code, fiscal_period)
		 DO UPDATE SET allocated_amount = EXCLUDED.allocated_amount, updated_at = CURRENT_TIMESTAMP, updated_by = EXCLUDED.updated_by
		 RETURNING id, created_at, updated_at`,
		b.ID, b.DepartmentID, b.AccountCode, b.FiscalPeriod, b.AllocatedAmount, b.SpentAmount, b.CreatedBy, b.UpdatedBy,
	).Scan(&b.ID, &cAt, &uAt)
	if err != nil {
		return err
	}
	b.CreatedAt = cAt.Time
	b.UpdatedAt = uAt.Time
	return nil
}

func (r *pgFinanceRepo) ConsumeBudget(ctx context.Context, departmentID, accountCode, fiscalPeriod string, amount int64, actor string) (*Budget, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	b := &Budget{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE budgets
			SET spent_amount = spent_amount + $4, updated_at = CURRENT_TIMESTAMP, updated_by = $5
			WHERE department_id = $1 AND account_code = $2 AND fiscal_period = $3 AND (spent_amount + $4) <= allocated_amount
			RETURNING id, department_id, account_code, fiscal_period, allocated_amount, spent_amount, created_at, created_by, updated_at, updated_by
		)
		SELECT id, department_id, account_code, fiscal_period, allocated_amount, spent_amount, created_at, created_by, updated_at, updated_by FROM upd`,
		departmentID, accountCode, fiscalPeriod, amount, actor,
	).Scan(&b.ID, &b.DepartmentID, &b.AccountCode, &b.FiscalPeriod, &b.AllocatedAmount, &b.SpentAmount, &cAt, &b.CreatedBy, &uAt, &b.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			var cnt int
			_ = r.router.masterPool.QueryRow(ctx, `SELECT COUNT(*) FROM budgets WHERE department_id = $1 AND account_code = $2 AND fiscal_period = $3`, departmentID, accountCode, fiscalPeriod).Scan(&cnt)
			if cnt == 0 {
				return nil, ErrNotFound
			}
			return nil, ErrBudgetExceeded
		}
		return nil, err
	}
	b.CreatedAt = cAt.Time
	b.UpdatedAt = uAt.Time
	return b, nil
}

func (r *pgFinanceRepo) GetBudget(ctx context.Context, departmentID, accountCode, fiscalPeriod string) (*Budget, error) {
	b := &Budget{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, department_id, account_code, fiscal_period, allocated_amount, spent_amount, created_at, created_by, updated_at, updated_by
		 FROM budgets WHERE department_id = $1 AND account_code = $2 AND fiscal_period = $3`,
		departmentID, accountCode, fiscalPeriod,
	).Scan(&b.ID, &b.DepartmentID, &b.AccountCode, &b.FiscalPeriod, &b.AllocatedAmount, &b.SpentAmount, &cAt, &b.CreatedBy, &uAt, &b.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	b.CreatedAt = cAt.Time
	b.UpdatedAt = uAt.Time
	return b, nil
}
