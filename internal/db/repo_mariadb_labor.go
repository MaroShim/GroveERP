package db

import (
	"context"
	"database/sql"
	"errors"
)

func (r *mariadbRegistry) KRLabor() KRLaborRepository { return r.hrm }

var _ KRLaborRepository = (*mariadbHRMRepo)(nil)

func (r *mariadbHRMRepo) UpsertLeaveBalance(ctx context.Context, b *LeaveBalance) error {
	if b.CreatedBy == "" {
		b.CreatedBy = DefaultActorID
	}
	if b.UpdatedBy == "" {
		b.UpdatedBy = b.CreatedBy
	}
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO leave_balances (id, employee_id, fiscal_year, accrued_days, used_days, remaining_days, created_by, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE
		 accrued_days = VALUES(accrued_days),
		 remaining_days = VALUES(accrued_days) - used_days,
		 updated_by = VALUES(updated_by),
		 updated_at = CURRENT_TIMESTAMP(6)`,
		b.ID, b.EmployeeID, b.FiscalYear, b.AccruedDays, b.UsedDays, b.RemainingDays, b.CreatedBy, b.UpdatedBy,
	)
	return err
}

func (r *mariadbHRMRepo) GetLeaveBalance(ctx context.Context, employeeID string, fiscalYear int32) (*LeaveBalance, error) {
	var b LeaveBalance
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT id, employee_id, fiscal_year, accrued_days, used_days, remaining_days, created_at, created_by, updated_at, updated_by
		 FROM leave_balances WHERE employee_id = ? AND fiscal_year = ?`,
		employeeID, fiscalYear,
	).Scan(&b.ID, &b.EmployeeID, &b.FiscalYear, &b.AccruedDays, &b.UsedDays, &b.RemainingDays, &b.CreatedAt, &b.CreatedBy, &b.UpdatedAt, &b.UpdatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &b, err
}

func (r *mariadbHRMRepo) ListLeaveBalances(ctx context.Context, fiscalYear int32) ([]*LeaveBalance, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT id, employee_id, fiscal_year, accrued_days, used_days, remaining_days, created_at, created_by, updated_at, updated_by
		 FROM leave_balances WHERE (? = 0 OR fiscal_year = ?) ORDER BY fiscal_year DESC, employee_id ASC LIMIT 200`,
		fiscalYear, fiscalYear,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*LeaveBalance
	for rows.Next() {
		var b LeaveBalance
		if err := rows.Scan(&b.ID, &b.EmployeeID, &b.FiscalYear, &b.AccruedDays, &b.UsedDays, &b.RemainingDays, &b.CreatedAt, &b.CreatedBy, &b.UpdatedAt, &b.UpdatedBy); err != nil {
			return nil, err
		}
		out = append(out, &b)
	}
	return out, rows.Err()
}

func (r *mariadbHRMRepo) DeductLeaveBalanceAtomic(ctx context.Context, employeeID string, fiscalYear int32, days float64, updatedBy string) (*LeaveBalance, error) {
	if updatedBy == "" {
		updatedBy = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE leave_balances
		 SET used_days = used_days + ?,
		     remaining_days = remaining_days - ?,
		     updated_by = ?,
		     updated_at = CURRENT_TIMESTAMP(6)
		 WHERE employee_id = ? AND fiscal_year = ? AND remaining_days >= ?`,
		days, days, updatedBy, employeeID, fiscalYear, days,
	)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, errors.New("insufficient remaining annual leave balance")
	}
	return r.GetLeaveBalance(ctx, employeeID, fiscalYear)
}

func (r *mariadbHRMRepo) CreateLeaveRequest(ctx context.Context, req *LeaveRequest) error {
	if req.Status == "" {
		req.Status = "PENDING"
	}
	if req.CreatedBy == "" {
		req.CreatedBy = DefaultActorID
	}
	if req.UpdatedBy == "" {
		req.UpdatedBy = req.CreatedBy
	}
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO leave_requests (id, employee_id, fiscal_year, leave_type, start_date, end_date, days, reason, status, approved_by, created_by, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		req.ID, req.EmployeeID, req.FiscalYear, req.LeaveType, req.StartDate, req.EndDate, req.Days, req.Reason, req.Status, req.ApprovedBy, req.CreatedBy, req.UpdatedBy,
	)
	return err
}

func (r *mariadbHRMRepo) GetLeaveRequest(ctx context.Context, id string) (*LeaveRequest, error) {
	var lr LeaveRequest
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT id, employee_id, fiscal_year, leave_type, start_date, end_date, days, reason, status, approved_by, created_at, created_by, updated_at, updated_by
		 FROM leave_requests WHERE id = ?`,
		id,
	).Scan(&lr.ID, &lr.EmployeeID, &lr.FiscalYear, &lr.LeaveType, &lr.StartDate, &lr.EndDate, &lr.Days, &lr.Reason, &lr.Status, &lr.ApprovedBy, &lr.CreatedAt, &lr.CreatedBy, &lr.UpdatedAt, &lr.UpdatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &lr, err
}

func (r *mariadbHRMRepo) ListLeaveRequests(ctx context.Context, employeeID string) ([]*LeaveRequest, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT id, employee_id, fiscal_year, leave_type, start_date, end_date, days, reason, status, approved_by, created_at, created_by, updated_at, updated_by
		 FROM leave_requests WHERE (? = '' OR employee_id = ?) ORDER BY created_at DESC LIMIT 200`,
		employeeID, employeeID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*LeaveRequest
	for rows.Next() {
		var lr LeaveRequest
		if err := rows.Scan(&lr.ID, &lr.EmployeeID, &lr.FiscalYear, &lr.LeaveType, &lr.StartDate, &lr.EndDate, &lr.Days, &lr.Reason, &lr.Status, &lr.ApprovedBy, &lr.CreatedAt, &lr.CreatedBy, &lr.UpdatedAt, &lr.UpdatedBy); err != nil {
			return nil, err
		}
		out = append(out, &lr)
	}
	return out, rows.Err()
}

func (r *mariadbHRMRepo) ApproveLeaveRequestAtomic(ctx context.Context, id, approvedBy string) (*LeaveRequest, error) {
	if approvedBy == "" {
		approvedBy = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE leave_requests SET status = 'APPROVED', approved_by = ?, updated_by = ?, updated_at = CURRENT_TIMESTAMP(6) WHERE id = ? AND status = 'PENDING'`,
		approvedBy, approvedBy, id,
	)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, errors.New("leave request not found or not pending")
	}
	return r.GetLeaveRequest(ctx, id)
}

func (r *mariadbHRMRepo) CreateOvertimeLog(ctx context.Context, log *OvertimeLog) error {
	if log.Status == "" {
		log.Status = "PENDING"
	}
	if log.CreatedBy == "" {
		log.CreatedBy = DefaultActorID
	}
	if log.UpdatedBy == "" {
		log.UpdatedBy = log.CreatedBy
	}
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO overtime_logs (id, employee_id, work_date, period_month, overtime_minutes, night_minutes, holiday_minutes, holiday_over_8h_minutes, weekly_total_minutes, weekly_52h_exceeded, computed_pay, status, approved_by, created_by, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		log.ID, log.EmployeeID, log.WorkDate, log.PeriodMonth, log.OvertimeMinutes, log.NightMinutes, log.HolidayMinutes, log.HolidayOver8hMinutes, log.WeeklyTotalMinutes, log.Weekly52hExceeded, log.ComputedPay, log.Status, log.ApprovedBy, log.CreatedBy, log.UpdatedBy,
	)
	return err
}

func (r *mariadbHRMRepo) GetOvertimeLog(ctx context.Context, id string) (*OvertimeLog, error) {
	var l OvertimeLog
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT id, employee_id, work_date, period_month, overtime_minutes, night_minutes, holiday_minutes, holiday_over_8h_minutes, weekly_total_minutes, weekly_52h_exceeded, computed_pay, status, approved_by, created_at, created_by, updated_at, updated_by
		 FROM overtime_logs WHERE id = ?`,
		id,
	).Scan(&l.ID, &l.EmployeeID, &l.WorkDate, &l.PeriodMonth, &l.OvertimeMinutes, &l.NightMinutes, &l.HolidayMinutes, &l.HolidayOver8hMinutes, &l.WeeklyTotalMinutes, &l.Weekly52hExceeded, &l.ComputedPay, &l.Status, &l.ApprovedBy, &l.CreatedAt, &l.CreatedBy, &l.UpdatedAt, &l.UpdatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &l, err
}

func (r *mariadbHRMRepo) ListOvertimeLogs(ctx context.Context, employeeID, periodMonth string) ([]*OvertimeLog, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT id, employee_id, work_date, period_month, overtime_minutes, night_minutes, holiday_minutes, holiday_over_8h_minutes, weekly_total_minutes, weekly_52h_exceeded, computed_pay, status, approved_by, created_at, created_by, updated_at, updated_by
		 FROM overtime_logs WHERE (? = '' OR employee_id = ?) AND (? = '' OR period_month = ?) ORDER BY work_date DESC LIMIT 200`,
		employeeID, employeeID, periodMonth, periodMonth,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*OvertimeLog
	for rows.Next() {
		var l OvertimeLog
		if err := rows.Scan(&l.ID, &l.EmployeeID, &l.WorkDate, &l.PeriodMonth, &l.OvertimeMinutes, &l.NightMinutes, &l.HolidayMinutes, &l.HolidayOver8hMinutes, &l.WeeklyTotalMinutes, &l.Weekly52hExceeded, &l.ComputedPay, &l.Status, &l.ApprovedBy, &l.CreatedAt, &l.CreatedBy, &l.UpdatedAt, &l.UpdatedBy); err != nil {
			return nil, err
		}
		out = append(out, &l)
	}
	return out, rows.Err()
}

func (r *mariadbHRMRepo) ApproveOvertimeLogAtomic(ctx context.Context, id, approvedBy string) (*OvertimeLog, error) {
	if approvedBy == "" {
		approvedBy = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE overtime_logs SET status = 'APPROVED', approved_by = ?, updated_by = ?, updated_at = CURRENT_TIMESTAMP(6) WHERE id = ? AND status = 'PENDING'`,
		approvedBy, approvedBy, id,
	)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, errors.New("overtime log not found or not pending")
	}
	return r.GetOvertimeLog(ctx, id)
}

func (r *mariadbHRMRepo) SumApprovedOvertimePay(ctx context.Context, employeeID, periodMonth string) (int64, error) {
	var total int64
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT COALESCE(SUM(computed_pay), 0) FROM overtime_logs WHERE employee_id = ? AND period_month = ? AND status = 'APPROVED'`,
		employeeID, periodMonth,
	).Scan(&total)
	return total, err
}

func (r *mariadbHRMRepo) CreateSeveranceSettlement(ctx context.Context, s *SeveranceSettlement) error {
	if s.Status == "" {
		s.Status = "SETTLED"
	}
	if s.CreatedBy == "" {
		s.CreatedBy = DefaultActorID
	}
	if s.UpdatedBy == "" {
		s.UpdatedBy = s.CreatedBy
	}
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO severance_settlements (id, employee_id, hire_date, retire_date, service_days, daily_average_wage, applied_daily_wage, gross_severance, income_tax, local_income_tax, net_severance, journal_entry_id, status, created_by, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.EmployeeID, s.HireDate, s.RetireDate, s.ServiceDays, s.DailyAverageWage, s.AppliedDailyWage, s.GrossSeverance, s.IncomeTax, s.LocalIncomeTax, s.NetSeverance, s.JournalEntryID, s.Status, s.CreatedBy, s.UpdatedBy,
	)
	return err
}

func (r *mariadbHRMRepo) GetSeveranceByEmployee(ctx context.Context, employeeID string) (*SeveranceSettlement, error) {
	var s SeveranceSettlement
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT id, employee_id, hire_date, retire_date, service_days, daily_average_wage, applied_daily_wage, gross_severance, income_tax, local_income_tax, net_severance, journal_entry_id, status, created_at, created_by, updated_at, updated_by
		 FROM severance_settlements WHERE employee_id = ?`,
		employeeID,
	).Scan(&s.ID, &s.EmployeeID, &s.HireDate, &s.RetireDate, &s.ServiceDays, &s.DailyAverageWage, &s.AppliedDailyWage, &s.GrossSeverance, &s.IncomeTax, &s.LocalIncomeTax, &s.NetSeverance, &s.JournalEntryID, &s.Status, &s.CreatedAt, &s.CreatedBy, &s.UpdatedAt, &s.UpdatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &s, err
}

func (r *mariadbHRMRepo) ListSeveranceSettlements(ctx context.Context) ([]*SeveranceSettlement, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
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
		if err := rows.Scan(&s.ID, &s.EmployeeID, &s.HireDate, &s.RetireDate, &s.ServiceDays, &s.DailyAverageWage, &s.AppliedDailyWage, &s.GrossSeverance, &s.IncomeTax, &s.LocalIncomeTax, &s.NetSeverance, &s.JournalEntryID, &s.Status, &s.CreatedAt, &s.CreatedBy, &s.UpdatedAt, &s.UpdatedBy); err != nil {
			return nil, err
		}
		out = append(out, &s)
	}
	return out, rows.Err()
}
