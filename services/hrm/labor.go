package hrm

import (
	"context"
	"errors"
	"fmt"
	"time"

	"grove/internal/db"
	"grove/internal/id"
	"grove/internal/l10n/kr"
)

func (s *Service) laborRepo() (db.KRLaborRepository, error) {
	if s.krLabor != nil {
		return s.krLabor, nil
	}
	if r, ok := s.repo.(db.KRLaborRepository); ok {
		return r, nil
	}
	return nil, errors.New("KR labor repository is not configured")
}

// AccrueAnnualLeaveInput defines parameters for statutory Korean annual leave accrual.
type AccrueAnnualLeaveInput struct {
	EmployeeID     string
	FiscalYear     int32
	HireDate       time.Time
	TargetDate     time.Time
	AttendanceRate float64
	Operator       string
}

// AccrueAnnualLeave calculates statutory annual leave under Article 60 LSA and upserts the balance.
func (s *Service) AccrueAnnualLeave(ctx context.Context, in AccrueAnnualLeaveInput) (*db.LeaveBalance, error) {
	if in.EmployeeID == "" || in.FiscalYear <= 0 {
		return nil, errors.New("employee_id and positive fiscal_year are required")
	}
	lr, err := s.laborRepo()
	if err != nil {
		return nil, err
	}
	res, err := kr.CalculateAnnualLeave(in.HireDate, in.TargetDate, in.AttendanceRate)
	if err != nil {
		return nil, err
	}
	op := in.Operator
	if op == "" {
		op = "hrm_svc"
	}
	bal := &db.LeaveBalance{
		ID:            id.NewWithPrefix("lb_"),
		EmployeeID:    in.EmployeeID,
		FiscalYear:    in.FiscalYear,
		AccruedDays:   res.AccruedDays,
		UsedDays:      0,
		RemainingDays: res.AccruedDays,
		CreatedBy:     op,
		UpdatedBy:     op,
	}
	if err := lr.UpsertLeaveBalance(ctx, bal); err != nil {
		return nil, err
	}
	return bal, nil
}

// RequestLeaveInput defines parameters to request annual/half-day leave.
type RequestLeaveInput struct {
	EmployeeID string
	FiscalYear int32
	LeaveType  string // FULL_DAY, HALF_AM, HALF_PM, QUARTER
	StartDate  string
	EndDate    string
	Days       float64
	Reason     string
	Operator   string
}

// RequestLeave validates leave balance availability and records a PENDING leave request.
func (s *Service) RequestLeave(ctx context.Context, in RequestLeaveInput) (*db.LeaveRequest, error) {
	if in.EmployeeID == "" || in.FiscalYear <= 0 || in.Days <= 0 {
		return nil, errors.New("employee_id, fiscal_year, and positive days are required")
	}
	lr, err := s.laborRepo()
	if err != nil {
		return nil, err
	}
	bal, err := lr.GetLeaveBalance(ctx, in.EmployeeID, in.FiscalYear)
	if err != nil {
		return nil, fmt.Errorf("leave balance not found for %s (%d): %w", in.EmployeeID, in.FiscalYear, err)
	}
	if bal.RemainingDays < in.Days {
		return nil, fmt.Errorf("insufficient annual leave balance: remaining=%.2f requested=%.2f", bal.RemainingDays, in.Days)
	}
	lt := in.LeaveType
	if lt == "" {
		lt = "FULL_DAY"
	}
	op := in.Operator
	if op == "" {
		op = in.EmployeeID
	}
	req := &db.LeaveRequest{
		ID:         id.NewWithPrefix("lreq_"),
		EmployeeID: in.EmployeeID,
		FiscalYear: in.FiscalYear,
		LeaveType:  lt,
		StartDate:  in.StartDate,
		EndDate:    in.EndDate,
		Days:       in.Days,
		Reason:     in.Reason,
		Status:     "PENDING",
		CreatedBy:  op,
		UpdatedBy:  op,
	}
	if err := lr.CreateLeaveRequest(ctx, req); err != nil {
		return nil, err
	}
	return req, nil
}

// ApproveLeave atomically transitions a PENDING leave request to APPROVED and deducts the leave balance.
func (s *Service) ApproveLeave(ctx context.Context, requestID, approver string) (*db.LeaveRequest, *db.LeaveBalance, error) {
	if requestID == "" {
		return nil, nil, errors.New("request_id is required")
	}
	lr, err := s.laborRepo()
	if err != nil {
		return nil, nil, err
	}
	if approver == "" {
		approver = "hr_admin"
	}
	approved, err := lr.ApproveLeaveRequestAtomic(ctx, requestID, approver)
	if err != nil {
		return nil, nil, err
	}
	bal, err := lr.DeductLeaveBalanceAtomic(ctx, approved.EmployeeID, approved.FiscalYear, approved.Days, approver)
	if err != nil {
		return nil, nil, err
	}
	return approved, bal, nil
}

// ListLeaveBalances lists accrued/remaining leave balances for a fiscal year (0 = all).
func (s *Service) ListLeaveBalances(ctx context.Context, fiscalYear int32) ([]*db.LeaveBalance, error) {
	lr, err := s.laborRepo()
	if err != nil {
		return nil, err
	}
	return lr.ListLeaveBalances(ctx, fiscalYear)
}

// ListLeaveRequests lists leave requests for an employee (empty = all).
func (s *Service) ListLeaveRequests(ctx context.Context, employeeID string) ([]*db.LeaveRequest, error) {
	lr, err := s.laborRepo()
	if err != nil {
		return nil, err
	}
	return lr.ListLeaveRequests(ctx, employeeID)
}

// RecordOvertimeInput defines parameters to log overtime, night, and holiday minutes.
type RecordOvertimeInput struct {
	EmployeeID           string
	WorkDate             string
	PeriodMonth          string
	MonthlyOrdinaryWage  int64
	OvertimeMinutes      int32
	NightMinutes         int32
	HolidayMinutes       int32
	HolidayOver8hMinutes int32
	WeeklyTotalMinutes   int32
	Operator             string
}

// RecordOvertime calculates statutory premium pay + 52h cap check and stores a PENDING overtime log.
func (s *Service) RecordOvertime(ctx context.Context, in RecordOvertimeInput) (*db.OvertimeLog, error) {
	if in.EmployeeID == "" || in.WorkDate == "" || in.PeriodMonth == "" {
		return nil, errors.New("employee_id, work_date, and period_month are required")
	}
	lr, err := s.laborRepo()
	if err != nil {
		return nil, err
	}
	calc, err := kr.CalculateOvertimePay(kr.OvertimeInput{
		MonthlyOrdinaryWage:  in.MonthlyOrdinaryWage,
		OvertimeMinutes:      int(in.OvertimeMinutes),
		NightMinutes:         int(in.NightMinutes),
		HolidayMinutes:       int(in.HolidayMinutes),
		HolidayOver8hMinutes: int(in.HolidayOver8hMinutes),
		WeeklyTotalMinutes:   int(in.WeeklyTotalMinutes),
	})
	if err != nil {
		return nil, err
	}
	op := in.Operator
	if op == "" {
		op = in.EmployeeID
	}
	log := &db.OvertimeLog{
		ID:                   id.NewWithPrefix("ot_"),
		EmployeeID:           in.EmployeeID,
		WorkDate:             in.WorkDate,
		PeriodMonth:          in.PeriodMonth,
		OvertimeMinutes:      in.OvertimeMinutes,
		NightMinutes:         in.NightMinutes,
		HolidayMinutes:       in.HolidayMinutes,
		HolidayOver8hMinutes: in.HolidayOver8hMinutes,
		WeeklyTotalMinutes:   in.WeeklyTotalMinutes,
		Weekly52hExceeded:    calc.Weekly52hExceeded,
		ComputedPay:          calc.TotalPremiumPay,
		Status:               "PENDING",
		CreatedBy:            op,
		UpdatedBy:            op,
	}
	if err := lr.CreateOvertimeLog(ctx, log); err != nil {
		return nil, err
	}
	return log, nil
}

// ApproveOvertime atomically approves a PENDING overtime log so it is included in monthly payroll.
func (s *Service) ApproveOvertime(ctx context.Context, logID, approver string) (*db.OvertimeLog, error) {
	if logID == "" {
		return nil, errors.New("overtime log id is required")
	}
	lr, err := s.laborRepo()
	if err != nil {
		return nil, err
	}
	if approver == "" {
		approver = "hr_admin"
	}
	return lr.ApproveOvertimeLogAtomic(ctx, logID, approver)
}

// ListOvertimeLogs lists overtime logs filtered by employeeID and/or periodMonth.
func (s *Service) ListOvertimeLogs(ctx context.Context, employeeID, periodMonth string) ([]*db.OvertimeLog, error) {
	lr, err := s.laborRepo()
	if err != nil {
		return nil, err
	}
	return lr.ListOvertimeLogs(ctx, employeeID, periodMonth)
}
