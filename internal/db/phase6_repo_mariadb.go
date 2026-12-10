package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// --- Scenario 22: WorkCenter CRP on mariadbFinanceRepo ---

func (r *mariadbFinanceRepo) UpsertWorkCenter(ctx context.Context, wc *WorkCenter) error {
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO work_centers (id, code, name, schedule_date, daily_capacity_mins, scheduled_mins, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE daily_capacity_mins = VALUES(daily_capacity_mins), updated_at = CURRENT_TIMESTAMP, updated_by = VALUES(updated_by)`,
		wc.ID, wc.Code, wc.Name, wc.ScheduleDate, wc.DailyCapacityMins, wc.ScheduledMins, now, wc.CreatedBy, now, wc.UpdatedBy,
	)
	if err != nil {
		return err
	}
	wc.CreatedAt = now
	wc.UpdatedAt = now
	return nil
}

func (r *mariadbFinanceRepo) ScheduleWorkCenter(ctx context.Context, code, scheduleDate string, mins int32, actor string) (*WorkCenter, error) {
	if mins <= 0 {
		return nil, ErrInvalidFulfillmentQty
	}
	if actor == "" {
		actor = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE work_centers
		 SET scheduled_mins = scheduled_mins + ?, updated_at = CURRENT_TIMESTAMP, updated_by = ?
		 WHERE code = ? AND schedule_date = ? AND (scheduled_mins + ?) <= daily_capacity_mins`,
		mins, actor, code, scheduleDate, mins,
	)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		var cnt int
		_ = r.router.masterDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM work_centers WHERE code = ? AND schedule_date = ?`, code, scheduleDate).Scan(&cnt)
		if cnt == 0 {
			return nil, ErrNotFound
		}
		return nil, ErrCapacityExceeded
	}
	wc := &WorkCenter{}
	err = r.router.readDB().QueryRowContext(ctx,
		`SELECT id, code, name, schedule_date, daily_capacity_mins, scheduled_mins, created_at, created_by, updated_at, updated_by
		 FROM work_centers WHERE code = ? AND schedule_date = ?`, code, scheduleDate,
	).Scan(&wc.ID, &wc.Code, &wc.Name, &wc.ScheduleDate, &wc.DailyCapacityMins, &wc.ScheduledMins, &wc.CreatedAt, &wc.CreatedBy, &wc.UpdatedAt, &wc.UpdatedBy)
	if err != nil {
		return nil, err
	}
	return wc, nil
}

// --- Scenario 23: WBSProject on mariadbFinanceRepo ---

func (r *mariadbFinanceRepo) CreateWBSProject(ctx context.Context, p *WBSProject) error {
	if p.Status == "" {
		p.Status = "ACTIVE"
	}
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO wbs_projects (id, code, name, contract_amount, estimated_total_cost, actual_cost, recognized_revenue, status, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Code, p.Name, p.ContractAmount, p.EstimatedTotalCost, p.ActualCost, p.RecognizedRevenue, p.Status, now, p.CreatedBy, now, p.UpdatedBy,
	)
	if err != nil {
		return err
	}
	p.CreatedAt = now
	p.UpdatedAt = now
	return nil
}

func (r *mariadbFinanceRepo) RecordWBSCostAndRevenue(ctx context.Context, id string, costDelta, revDelta int64, actor string) (*WBSProject, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE wbs_projects SET actual_cost = actual_cost + ?, recognized_revenue = recognized_revenue + ?, updated_at = CURRENT_TIMESTAMP, updated_by = ? WHERE id = ?`,
		costDelta, revDelta, actor, id,
	)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, ErrNotFound
	}
	p := &WBSProject{}
	err = r.router.readDB().QueryRowContext(ctx,
		`SELECT id, code, name, contract_amount, estimated_total_cost, actual_cost, recognized_revenue, status, created_at, created_by, updated_at, updated_by
		 FROM wbs_projects WHERE id = ?`, id,
	).Scan(&p.ID, &p.Code, &p.Name, &p.ContractAmount, &p.EstimatedTotalCost, &p.ActualCost, &p.RecognizedRevenue, &p.Status, &p.CreatedAt, &p.CreatedBy, &p.UpdatedAt, &p.UpdatedBy)
	if err != nil {
		return nil, err
	}
	return p, nil
}

// --- Scenario 24: QMS Inspection on mariadbFinanceRepo ---

func (r *mariadbFinanceRepo) CreateQualityInspection(ctx context.Context, qi *QualityInspection) error {
	if qi.WarehouseID == "" {
		qi.WarehouseID = "wh_default"
	}
	if qi.Status == "" {
		qi.Status = "QUARANTINE"
	}
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO quality_inspections (id, inspection_type, item_id, warehouse_id, quantity, status, disposition, journal_entry_id, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		qi.ID, qi.InspectionType, qi.ItemID, qi.WarehouseID, qi.Quantity, qi.Status, qi.Disposition, qi.JournalEntryID, now, qi.CreatedBy, now, qi.UpdatedBy,
	)
	if err != nil {
		return err
	}
	qi.CreatedAt = now
	qi.UpdatedAt = now
	return nil
}

func (r *mariadbFinanceRepo) CompleteQualityInspection(ctx context.Context, id, status, disposition, journalID, actor string) (*QualityInspection, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE quality_inspections SET status = ?, disposition = ?, journal_entry_id = ?, updated_at = CURRENT_TIMESTAMP, updated_by = ?
		 WHERE id = ? AND status = 'QUARANTINE'`,
		status, disposition, journalID, actor, id,
	)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, ErrNotFound
	}
	qi := &QualityInspection{}
	err = r.router.readDB().QueryRowContext(ctx,
		`SELECT id, inspection_type, item_id, warehouse_id, quantity, status, disposition, journal_entry_id, created_at, created_by, updated_at, updated_by
		 FROM quality_inspections WHERE id = ?`, id,
	).Scan(&qi.ID, &qi.InspectionType, &qi.ItemID, &qi.WarehouseID, &qi.Quantity, &qi.Status, &qi.Disposition, &qi.JournalEntryID, &qi.CreatedAt, &qi.CreatedBy, &qi.UpdatedAt, &qi.UpdatedBy)
	if err != nil {
		return nil, err
	}
	return qi, nil
}

// --- Scenario 25: Subscription Deferred Revenue on mariadbFinanceRepo ---

func (r *mariadbFinanceRepo) CreateSubscription(ctx context.Context, sub *SubscriptionContract) error {
	if sub.Status == "" {
		sub.Status = "ACTIVE"
	}
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO subscription_contracts (id, customer_id, total_amount, total_months, recognized_months, deferred_balance, monthly_amount, status, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sub.ID, sub.CustomerID, sub.TotalAmount, sub.TotalMonths, sub.RecognizedMonths, sub.DeferredBalance, sub.MonthlyAmount, sub.Status, now, sub.CreatedBy, now, sub.UpdatedBy,
	)
	if err != nil {
		return err
	}
	sub.CreatedAt = now
	sub.UpdatedAt = now
	return nil
}

func (r *mariadbFinanceRepo) RecognizeSubscriptionMonth(ctx context.Context, id, actor string) (*SubscriptionContract, int64, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE subscription_contracts
		 SET recognized_months = recognized_months + 1,
		     deferred_balance = deferred_balance - CASE WHEN recognized_months + 1 >= total_months THEN deferred_balance ELSE monthly_amount END,
		     status = CASE WHEN recognized_months + 1 >= total_months THEN 'COMPLETED' ELSE 'ACTIVE' END,
		     updated_at = CURRENT_TIMESTAMP,
		     updated_by = ?
		 WHERE id = ? AND status = 'ACTIVE' AND recognized_months < total_months`,
		actor, id,
	)
	if err != nil {
		return nil, 0, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, 0, ErrNotFound
	}
	sub := &SubscriptionContract{}
	err = r.router.readDB().QueryRowContext(ctx,
		`SELECT id, customer_id, total_amount, total_months, recognized_months, deferred_balance, monthly_amount, status, created_at, created_by, updated_at, updated_by
		 FROM subscription_contracts WHERE id = ?`, id,
	).Scan(&sub.ID, &sub.CustomerID, &sub.TotalAmount, &sub.TotalMonths, &sub.RecognizedMonths, &sub.DeferredBalance, &sub.MonthlyAmount, &sub.Status, &sub.CreatedAt, &sub.CreatedBy, &sub.UpdatedAt, &sub.UpdatedBy)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, 0, ErrNotFound
		}
		return nil, 0, err
	}
	recAmt := sub.MonthlyAmount
	if sub.RecognizedMonths == sub.TotalMonths {
		recAmt = sub.TotalAmount - sub.MonthlyAmount*int64(sub.TotalMonths-1)
	}
	return sub, recAmt, nil
}
