package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (r *postgresRegistry) KRLabor() KRLaborRepository { return r.hrm }

var _ KRLaborRepository = (*pgHRMRepo)(nil)

func (r *pgHRMRepo) UpsertLeaveBalance(ctx context.Context, b *LeaveBalance) error {
	if b.CreatedBy == "" {
		b.CreatedBy = DefaultActorID
	}
	if b.UpdatedBy == "" {
		b.UpdatedBy = b.CreatedBy
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO leave_balances (id, employee_id, fiscal_year, accrued_days, used_days, remaining_days, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 ON CONFLICT (employee_id, fiscal_year) DO UPDATE
		 SET accrued_days = EXCLUDED.accrued_days,
		     remaining_days = EXCLUDED.accrued_days - leave_balances.used_days,
		     updated_by = EXCLUDED.updated_by,
		     updated_at = CURRENT_TIMESTAMP
		 RETURNING used_days, remaining_days, created_at, updated_at`,
		b.ID, b.EmployeeID, b.FiscalYear, b.AccruedDays, b.UsedDays, b.RemainingDays, b.CreatedBy, b.UpdatedBy,
	).Scan(&b.UsedDays, &b.RemainingDays, &cAt, &uAt)
	if err != nil {
		return err
	}
	b.CreatedAt = cAt.Time
	b.UpdatedAt = uAt.Time
	return nil
}

func (r *pgHRMRepo) GetLeaveBalance(ctx context.Context, employeeID string, fiscalYear int32) (*LeaveBalance, error) {
	var b LeaveBalance
	var cAt, uAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, employee_id, fiscal_year, accrued_days, used_days, remaining_days, created_at, created_by, updated_at, updated_by
		 FROM leave_balances WHERE employee_id = $1 AND fiscal_year = $2`,
		employeeID, fiscalYear,
	).Scan(&b.ID, &b.EmployeeID, &b.FiscalYear, &b.AccruedDays, &b.UsedDays, &b.RemainingDays, &cAt, &b.CreatedBy, &uAt, &b.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	b.CreatedAt = cAt.Time
	b.UpdatedAt = uAt.Time
	return &b, nil
}

func (r *pgHRMRepo) ListLeaveBalances(ctx context.Context, fiscalYear int32) ([]*LeaveBalance, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, employee_id, fiscal_year, accrued_days, used_days, remaining_days, created_at, created_by, updated_at, updated_by
		 FROM leave_balances WHERE ($1 = 0 OR fiscal_year = $1) ORDER BY fiscal_year DESC, employee_id ASC LIMIT 200`,
		fiscalYear,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*LeaveBalance
	for rows.Next() {
		var b LeaveBalance
		var cAt, uAt pgtype.Timestamptz
		if err := rows.Scan(&b.ID, &b.EmployeeID, &b.FiscalYear, &b.AccruedDays, &b.UsedDays, &b.RemainingDays, &cAt, &b.CreatedBy, &uAt, &b.UpdatedBy); err != nil {
			return nil, err
		}
		b.CreatedAt = cAt.Time
		b.UpdatedAt = uAt.Time
		out = append(out, &b)
	}
	return out, rows.Err()
}

func (r *pgHRMRepo) DeductLeaveBalanceAtomic(ctx context.Context, employeeID string, fiscalYear int32, days float64, updatedBy string) (*LeaveBalance, error) {
	if updatedBy == "" {
		updatedBy = DefaultActorID
	}
	var b LeaveBalance
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`UPDATE leave_balances
		 SET used_days = used_days + $3,
		     remaining_days = remaining_days - $3,
		     updated_by = $4,
		     updated_at = CURRENT_TIMESTAMP
		 WHERE employee_id = $1 AND fiscal_year = $2 AND remaining_days >= $3
		 RETURNING id, employee_id, fiscal_year, accrued_days, used_days, remaining_days, created_at, created_by, updated_at, updated_by`,
		employeeID, fiscalYear, days, updatedBy,
	).Scan(&b.ID, &b.EmployeeID, &b.FiscalYear, &b.AccruedDays, &b.UsedDays, &b.RemainingDays, &cAt, &b.CreatedBy, &uAt, &b.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errors.New("insufficient remaining annual leave balance")
		}
		return nil, err
	}
	b.CreatedAt = cAt.Time
	b.UpdatedAt = uAt.Time
	return &b, nil
}

func (r *pgHRMRepo) CreateLeaveRequest(ctx context.Context, req *LeaveRequest) error {
	if req.Status == "" {
		req.Status = "PENDING"
	}
	if req.CreatedBy == "" {
		req.CreatedBy = DefaultActorID
	}
	if req.UpdatedBy == "" {
		req.UpdatedBy = req.CreatedBy
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO leave_requests (id, employee_id, fiscal_year, leave_type, start_date, end_date, days, reason, status, approved_by, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		 RETURNING created_at, updated_at`,
		req.ID, req.EmployeeID, req.FiscalYear, req.LeaveType, req.StartDate, req.EndDate, req.Days, req.Reason, req.Status, req.ApprovedBy, req.CreatedBy, req.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		return err
	}
	req.CreatedAt = cAt.Time
	req.UpdatedAt = uAt.Time
	return nil
}

func (r *pgHRMRepo) GetLeaveRequest(ctx context.Context, id string) (*LeaveRequest, error) {
	var lr LeaveRequest
	var cAt, uAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, employee_id, fiscal_year, leave_type, start_date, end_date, days, reason, status, approved_by, created_at, created_by, updated_at, updated_by
		 FROM leave_requests WHERE id = $1`,
		id,
	).Scan(&lr.ID, &lr.EmployeeID, &lr.FiscalYear, &lr.LeaveType, &lr.StartDate, &lr.EndDate, &lr.Days, &lr.Reason, &lr.Status, &lr.ApprovedBy, &cAt, &lr.CreatedBy, &uAt, &lr.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	lr.CreatedAt = cAt.Time
	lr.UpdatedAt = uAt.Time
	return &lr, nil
}

func (r *pgHRMRepo) ListLeaveRequests(ctx context.Context, employeeID string) ([]*LeaveRequest, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, employee_id, fiscal_year, leave_type, start_date, end_date, days, reason, status, approved_by, created_at, created_by, updated_at, updated_by
		 FROM leave_requests WHERE ($1 = '' OR employee_id = $1) ORDER BY created_at DESC LIMIT 200`,
		employeeID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*LeaveRequest
	for rows.Next() {
		var lr LeaveRequest
		var cAt, uAt pgtype.Timestamptz
		if err := rows.Scan(&lr.ID, &lr.EmployeeID, &lr.FiscalYear, &lr.LeaveType, &lr.StartDate, &lr.EndDate, &lr.Days, &lr.Reason, &lr.Status, &lr.ApprovedBy, &cAt, &lr.CreatedBy, &uAt, &lr.UpdatedBy); err != nil {
			return nil, err
		}
		lr.CreatedAt = cAt.Time
		lr.UpdatedAt = uAt.Time
		out = append(out, &lr)
	}
	return out, rows.Err()
}

func (r *pgHRMRepo) ApproveLeaveRequestAtomic(ctx context.Context, id, approvedBy string) (*LeaveRequest, error) {
	if approvedBy == "" {
		approvedBy = DefaultActorID
	}
	var lr LeaveRequest
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`UPDATE leave_requests
		 SET status = 'APPROVED', approved_by = $2, updated_by = $2, updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND status = 'PENDING'
		 RETURNING id, employee_id, fiscal_year, leave_type, start_date, end_date, days, reason, status, approved_by, created_at, created_by, updated_at, updated_by`,
		id, approvedBy,
	).Scan(&lr.ID, &lr.EmployeeID, &lr.FiscalYear, &lr.LeaveType, &lr.StartDate, &lr.EndDate, &lr.Days, &lr.Reason, &lr.Status, &lr.ApprovedBy, &cAt, &lr.CreatedBy, &uAt, &lr.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errors.New("leave request not found or not pending")
		}
		return nil, err
	}
	lr.CreatedAt = cAt.Time
	lr.UpdatedAt = uAt.Time
	return &lr, nil
}

func (r *pgHRMRepo) CreateOvertimeLog(ctx context.Context, log *OvertimeLog) error {
	if log.Status == "" {
		log.Status = "PENDING"
	}
	if log.CreatedBy == "" {
		log.CreatedBy = DefaultActorID
	}
	if log.UpdatedBy == "" {
		log.UpdatedBy = log.CreatedBy
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO overtime_logs (id, employee_id, work_date, period_month, overtime_minutes, night_minutes, holiday_minutes, holiday_over_8h_minutes, weekly_total_minutes, weekly_52h_exceeded, computed_pay, status, approved_by, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		 RETURNING created_at, updated_at`,
		log.ID, log.EmployeeID, log.WorkDate, log.PeriodMonth, log.OvertimeMinutes, log.NightMinutes, log.HolidayMinutes, log.HolidayOver8hMinutes, log.WeeklyTotalMinutes, log.Weekly52hExceeded, log.ComputedPay, log.Status, log.ApprovedBy, log.CreatedBy, log.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		return err
	}
	log.CreatedAt = cAt.Time
	log.UpdatedAt = uAt.Time
	return nil
}

func (r *pgHRMRepo) GetOvertimeLog(ctx context.Context, id string) (*OvertimeLog, error) {
	var l OvertimeLog
	var cAt, uAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, employee_id, work_date, period_month, overtime_minutes, night_minutes, holiday_minutes, holiday_over_8h_minutes, weekly_total_minutes, weekly_52h_exceeded, computed_pay, status, approved_by, created_at, created_by, updated_at, updated_by
		 FROM overtime_logs WHERE id = $1`,
		id,
	).Scan(&l.ID, &l.EmployeeID, &l.WorkDate, &l.PeriodMonth, &l.OvertimeMinutes, &l.NightMinutes, &l.HolidayMinutes, &l.HolidayOver8hMinutes, &l.WeeklyTotalMinutes, &l.Weekly52hExceeded, &l.ComputedPay, &l.Status, &l.ApprovedBy, &cAt, &l.CreatedBy, &uAt, &l.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	l.CreatedAt = cAt.Time
	l.UpdatedAt = uAt.Time
	return &l, nil
}

func (r *pgHRMRepo) ListOvertimeLogs(ctx context.Context, employeeID, periodMonth string) ([]*OvertimeLog, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, employee_id, work_date, period_month, overtime_minutes, night_minutes, holiday_minutes, holiday_over_8h_minutes, weekly_total_minutes, weekly_52h_exceeded, computed_pay, status, approved_by, created_at, created_by, updated_at, updated_by
		 FROM overtime_logs WHERE ($1 = '' OR employee_id = $1) AND ($2 = '' OR period_month = $2) ORDER BY work_date DESC LIMIT 200`,
		employeeID, periodMonth,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*OvertimeLog
	for rows.Next() {
		var l OvertimeLog
		var cAt, uAt pgtype.Timestamptz
		if err := rows.Scan(&l.ID, &l.EmployeeID, &l.WorkDate, &l.PeriodMonth, &l.OvertimeMinutes, &l.NightMinutes, &l.HolidayMinutes, &l.HolidayOver8hMinutes, &l.WeeklyTotalMinutes, &l.Weekly52hExceeded, &l.ComputedPay, &l.Status, &l.ApprovedBy, &cAt, &l.CreatedBy, &uAt, &l.UpdatedBy); err != nil {
			return nil, err
		}
		l.CreatedAt = cAt.Time
		l.UpdatedAt = uAt.Time
		out = append(out, &l)
	}
	return out, rows.Err()
}

func (r *pgHRMRepo) ApproveOvertimeLogAtomic(ctx context.Context, id, approvedBy string) (*OvertimeLog, error) {
	if approvedBy == "" {
		approvedBy = DefaultActorID
	}
	var l OvertimeLog
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`UPDATE overtime_logs
		 SET status = 'APPROVED', approved_by = $2, updated_by = $2, updated_at = CURRENT_TIMESTAMP
		 WHERE id = $1 AND status = 'PENDING'
		 RETURNING id, employee_id, work_date, period_month, overtime_minutes, night_minutes, holiday_minutes, holiday_over_8h_minutes, weekly_total_minutes, weekly_52h_exceeded, computed_pay, status, approved_by, created_at, created_by, updated_at, updated_by`,
		id, approvedBy,
	).Scan(&l.ID, &l.EmployeeID, &l.WorkDate, &l.PeriodMonth, &l.OvertimeMinutes, &l.NightMinutes, &l.HolidayMinutes, &l.HolidayOver8hMinutes, &l.WeeklyTotalMinutes, &l.Weekly52hExceeded, &l.ComputedPay, &l.Status, &l.ApprovedBy, &cAt, &l.CreatedBy, &uAt, &l.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errors.New("overtime log not found or not pending")
		}
		return nil, err
	}
	l.CreatedAt = cAt.Time
	l.UpdatedAt = uAt.Time
	return &l, nil
}

func (r *pgHRMRepo) SumApprovedOvertimePay(ctx context.Context, employeeID, periodMonth string) (int64, error) {
	var total int64
	err := r.router.readPool().QueryRow(ctx,
		`SELECT COALESCE(SUM(computed_pay), 0) FROM overtime_logs WHERE employee_id = $1 AND period_month = $2 AND status = 'APPROVED'`,
		employeeID, periodMonth,
	).Scan(&total)
	return total, err
}

func (r *pgHRMRepo) CreateSeveranceSettlement(ctx context.Context, s *SeveranceSettlement) error {
	if s.Status == "" {
		s.Status = "SETTLED"
	}
	if s.CreatedBy == "" {
		s.CreatedBy = DefaultActorID
	}
	if s.UpdatedBy == "" {
		s.UpdatedBy = s.CreatedBy
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO severance_settlements (id, employee_id, hire_date, retire_date, service_days, daily_average_wage, applied_daily_wage, gross_severance, income_tax, local_income_tax, net_severance, journal_entry_id, status, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		 RETURNING created_at, updated_at`,
		s.ID, s.EmployeeID, s.HireDate, s.RetireDate, s.ServiceDays, s.DailyAverageWage, s.AppliedDailyWage, s.GrossSeverance, s.IncomeTax, s.LocalIncomeTax, s.NetSeverance, s.JournalEntryID, s.Status, s.CreatedBy, s.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	s.CreatedAt = cAt.Time
	s.UpdatedAt = uAt.Time
	return nil
}

func (r *pgHRMRepo) GetSeveranceByEmployee(ctx context.Context, employeeID string) (*SeveranceSettlement, error) {
	var s SeveranceSettlement
	var cAt, uAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, employee_id, hire_date, retire_date, service_days, daily_average_wage, applied_daily_wage, gross_severance, income_tax, local_income_tax, net_severance, journal_entry_id, status, created_at, created_by, updated_at, updated_by
		 FROM severance_settlements WHERE employee_id = $1`,
		employeeID,
	).Scan(&s.ID, &s.EmployeeID, &s.HireDate, &s.RetireDate, &s.ServiceDays, &s.DailyAverageWage, &s.AppliedDailyWage, &s.GrossSeverance, &s.IncomeTax, &s.LocalIncomeTax, &s.NetSeverance, &s.JournalEntryID, &s.Status, &cAt, &s.CreatedBy, &uAt, &s.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s.CreatedAt = cAt.Time
	s.UpdatedAt = uAt.Time
	return &s, nil
}

func (r *pgHRMRepo) ListSeveranceSettlements(ctx context.Context) ([]*SeveranceSettlement, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, employee_id, hire_date, retire_date, service_days, daily_average_wage, applied_daily_wage, gross_severance, income_tax, local_income_tax, net_severance, journal_entry_id, status, created_at, created_by, updated_at, updated_by
		 FROM severance_settlements ORDER BY created_at DESC LIMIT 200`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*SeveranceSettlement
	for rows.Next() {
		var s SeveranceSettlement
		var cAt, uAt pgtype.Timestamptz
		if err := rows.Scan(&s.ID, &s.EmployeeID, &s.HireDate, &s.RetireDate, &s.ServiceDays, &s.DailyAverageWage, &s.AppliedDailyWage, &s.GrossSeverance, &s.IncomeTax, &s.LocalIncomeTax, &s.NetSeverance, &s.JournalEntryID, &s.Status, &cAt, &s.CreatedBy, &uAt, &s.UpdatedBy); err != nil {
			return nil, err
		}
		s.CreatedAt = cAt.Time
		s.UpdatedAt = uAt.Time
		out = append(out, &s)
	}
	return out, rows.Err()
}
