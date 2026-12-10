package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// --- Scenario 22: WorkCenter CRP on pgFinanceRepo ---

func (r *pgFinanceRepo) UpsertWorkCenter(ctx context.Context, wc *WorkCenter) error {
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO work_centers (id, code, name, schedule_date, daily_capacity_mins, scheduled_mins, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 ON CONFLICT (code, schedule_date)
		 DO UPDATE SET daily_capacity_mins = EXCLUDED.daily_capacity_mins, updated_at = CURRENT_TIMESTAMP, updated_by = EXCLUDED.updated_by
		 RETURNING id, created_at, updated_at`,
		wc.ID, wc.Code, wc.Name, wc.ScheduleDate, wc.DailyCapacityMins, wc.ScheduledMins, wc.CreatedBy, wc.UpdatedBy,
	).Scan(&wc.ID, &cAt, &uAt)
	if err != nil {
		return err
	}
	wc.CreatedAt = cAt.Time
	wc.UpdatedAt = uAt.Time
	return nil
}

func (r *pgFinanceRepo) ScheduleWorkCenter(ctx context.Context, code, scheduleDate string, mins int32, actor string) (*WorkCenter, error) {
	if mins <= 0 {
		return nil, ErrInvalidFulfillmentQty
	}
	if actor == "" {
		actor = DefaultActorID
	}
	wc := &WorkCenter{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE work_centers
			SET scheduled_mins = scheduled_mins + $3, updated_at = CURRENT_TIMESTAMP, updated_by = $4
			WHERE code = $1 AND schedule_date = $2 AND (scheduled_mins + $3) <= daily_capacity_mins
			RETURNING id, code, name, schedule_date, daily_capacity_mins, scheduled_mins, created_at, created_by, updated_at, updated_by
		)
		SELECT id, code, name, schedule_date, daily_capacity_mins, scheduled_mins, created_at, created_by, updated_at, updated_by FROM upd`,
		code, scheduleDate, mins, actor,
	).Scan(&wc.ID, &wc.Code, &wc.Name, &wc.ScheduleDate, &wc.DailyCapacityMins, &wc.ScheduledMins, &cAt, &wc.CreatedBy, &uAt, &wc.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			var cnt int
			_ = r.router.masterPool.QueryRow(ctx, `SELECT COUNT(*) FROM work_centers WHERE code = $1 AND schedule_date = $2`, code, scheduleDate).Scan(&cnt)
			if cnt == 0 {
				return nil, ErrNotFound
			}
			return nil, ErrCapacityExceeded
		}
		return nil, err
	}
	wc.CreatedAt = cAt.Time
	wc.UpdatedAt = uAt.Time
	return wc, nil
}

// --- Scenario 23: WBSProject on pgFinanceRepo ---

func (r *pgFinanceRepo) CreateWBSProject(ctx context.Context, p *WBSProject) error {
	if p.Status == "" {
		p.Status = "ACTIVE"
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO wbs_projects (id, code, name, contract_amount, estimated_total_cost, actual_cost, recognized_revenue, status, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING created_at, updated_at`,
		p.ID, p.Code, p.Name, p.ContractAmount, p.EstimatedTotalCost, p.ActualCost, p.RecognizedRevenue, p.Status, p.CreatedBy, p.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		return err
	}
	p.CreatedAt = cAt.Time
	p.UpdatedAt = uAt.Time
	return nil
}

func (r *pgFinanceRepo) RecordWBSCostAndRevenue(ctx context.Context, id string, costDelta, revDelta int64, actor string) (*WBSProject, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	p := &WBSProject{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE wbs_projects
			SET actual_cost = actual_cost + $2, recognized_revenue = recognized_revenue + $3, updated_at = CURRENT_TIMESTAMP, updated_by = $4
			WHERE id = $1
			RETURNING id, code, name, contract_amount, estimated_total_cost, actual_cost, recognized_revenue, status, created_at, created_by, updated_at, updated_by
		)
		SELECT id, code, name, contract_amount, estimated_total_cost, actual_cost, recognized_revenue, status, created_at, created_by, updated_at, updated_by FROM upd`,
		id, costDelta, revDelta, actor,
	).Scan(&p.ID, &p.Code, &p.Name, &p.ContractAmount, &p.EstimatedTotalCost, &p.ActualCost, &p.RecognizedRevenue, &p.Status, &cAt, &p.CreatedBy, &uAt, &p.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	p.CreatedAt = cAt.Time
	p.UpdatedAt = uAt.Time
	return p, nil
}

// --- Scenario 24: QMS Inspection on pgFinanceRepo ---

func (r *pgFinanceRepo) CreateQualityInspection(ctx context.Context, qi *QualityInspection) error {
	if qi.WarehouseID == "" {
		qi.WarehouseID = "wh_default"
	}
	if qi.Status == "" {
		qi.Status = "QUARANTINE"
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO quality_inspections (id, inspection_type, item_id, warehouse_id, quantity, status, disposition, journal_entry_id, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING created_at, updated_at`,
		qi.ID, qi.InspectionType, qi.ItemID, qi.WarehouseID, qi.Quantity, qi.Status, qi.Disposition, qi.JournalEntryID, qi.CreatedBy, qi.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		return err
	}
	qi.CreatedAt = cAt.Time
	qi.UpdatedAt = uAt.Time
	return nil
}

func (r *pgFinanceRepo) CompleteQualityInspection(ctx context.Context, id, status, disposition, journalID, actor string) (*QualityInspection, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	qi := &QualityInspection{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE quality_inspections
			SET status = $2, disposition = $3, journal_entry_id = $4, updated_at = CURRENT_TIMESTAMP, updated_by = $5
			WHERE id = $1 AND status = 'QUARANTINE'
			RETURNING id, inspection_type, item_id, warehouse_id, quantity, status, disposition, journal_entry_id, created_at, created_by, updated_at, updated_by
		)
		SELECT id, inspection_type, item_id, warehouse_id, quantity, status, disposition, journal_entry_id, created_at, created_by, updated_at, updated_by FROM upd`,
		id, status, disposition, journalID, actor,
	).Scan(&qi.ID, &qi.InspectionType, &qi.ItemID, &qi.WarehouseID, &qi.Quantity, &qi.Status, &qi.Disposition, &qi.JournalEntryID, &cAt, &qi.CreatedBy, &uAt, &qi.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	qi.CreatedAt = cAt.Time
	qi.UpdatedAt = uAt.Time
	return qi, nil
}

// --- Scenario 25: Subscription Deferred Revenue on pgFinanceRepo ---

func (r *pgFinanceRepo) CreateSubscription(ctx context.Context, sub *SubscriptionContract) error {
	if sub.Status == "" {
		sub.Status = "ACTIVE"
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO subscription_contracts (id, customer_id, total_amount, total_months, recognized_months, deferred_balance, monthly_amount, status, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING created_at, updated_at`,
		sub.ID, sub.CustomerID, sub.TotalAmount, sub.TotalMonths, sub.RecognizedMonths, sub.DeferredBalance, sub.MonthlyAmount, sub.Status, sub.CreatedBy, sub.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		return err
	}
	sub.CreatedAt = cAt.Time
	sub.UpdatedAt = uAt.Time
	return nil
}

func (r *pgFinanceRepo) RecognizeSubscriptionMonth(ctx context.Context, id, actor string) (*SubscriptionContract, int64, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	sub := &SubscriptionContract{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE subscription_contracts
			SET recognized_months = recognized_months + 1,
			    deferred_balance = deferred_balance - CASE WHEN recognized_months + 1 >= total_months THEN deferred_balance ELSE monthly_amount END,
			    status = CASE WHEN recognized_months + 1 >= total_months THEN 'COMPLETED' ELSE 'ACTIVE' END,
			    updated_at = CURRENT_TIMESTAMP,
			    updated_by = $2
			WHERE id = $1 AND status = 'ACTIVE' AND recognized_months < total_months
			RETURNING id, customer_id, total_amount, total_months, recognized_months, deferred_balance, monthly_amount, status, created_at, created_by, updated_at, updated_by
		)
		SELECT id, customer_id, total_amount, total_months, recognized_months, deferred_balance, monthly_amount, status, created_at, created_by, updated_at, updated_by FROM upd`,
		id, actor,
	).Scan(&sub.ID, &sub.CustomerID, &sub.TotalAmount, &sub.TotalMonths, &sub.RecognizedMonths, &sub.DeferredBalance, &sub.MonthlyAmount, &sub.Status, &cAt, &sub.CreatedBy, &uAt, &sub.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, 0, ErrNotFound
		}
		return nil, 0, err
	}
	sub.CreatedAt = cAt.Time
	sub.UpdatedAt = uAt.Time
	recAmt := sub.MonthlyAmount
	if sub.RecognizedMonths == sub.TotalMonths {
		recAmt = sub.TotalAmount - sub.MonthlyAmount*int64(sub.TotalMonths-1)
	}
	return sub, recAmt, nil
}
