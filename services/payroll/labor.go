package payroll

import (
	"context"
	"errors"
	"fmt"
	"time"

	"grove/internal/db"
	"grove/internal/id"
	"grove/internal/l10n/kr"
)

// CalculatePayslipWithOvertime computes statutory deductions including approved overtime pay.
func CalculatePayslipWithOvertime(runID, empID string, st *db.SalaryStructure, overtimePay int64, operator string) *db.Payslip {
	if overtimePay <= 0 {
		return CalculatePayslip(runID, empID, st, operator)
	}
	stWithOT := *st
	stWithOT.BaseSalary = st.BaseSalary + overtimePay
	return CalculatePayslip(runID, empID, &stWithOT, operator)
}

// SettleSeveranceInput defines parameters to compute and settle statutory Korean severance pay.
type SettleSeveranceInput struct {
	EmployeeID           string
	HireDate             time.Time
	RetireDate           time.Time
	ThreeMonthTotalWages int64
	ThreeMonthTotalDays  int
	DailyOrdinaryWage    int64
	Operator             string
}

// SettleSeverance calculates severance pay + retirement tax, posts a balanced WORM journal entry,
// and records the settlement idempotently per employee.
func (s *Service) SettleSeverance(ctx context.Context, in SettleSeveranceInput) (*db.SeveranceSettlement, error) {
	if in.EmployeeID == "" {
		return nil, errors.New("employee_id is required")
	}
	if s.krLabor == nil {
		return nil, errors.New("KR labor repository is not configured")
	}
	if existing, err := s.krLabor.GetSeveranceByEmployee(ctx, in.EmployeeID); err == nil && existing != nil {
		return nil, fmt.Errorf("%w: severance already settled for employee %s", db.ErrDuplicateKey, in.EmployeeID)
	}

	calc, err := kr.CalculateSeverance(kr.SeveranceInput{
		HireDate:             in.HireDate,
		RetireDate:           in.RetireDate,
		ThreeMonthTotalWages: in.ThreeMonthTotalWages,
		ThreeMonthTotalDays:  in.ThreeMonthTotalDays,
		DailyOrdinaryWage:    in.DailyOrdinaryWage,
	})
	if err != nil {
		return nil, err
	}
	if !calc.Eligible {
		return nil, fmt.Errorf("employee %s is not eligible for statutory severance (%d service days < 365)", in.EmployeeID, calc.ServiceDays)
	}

	op := in.Operator
	if op == "" {
		op = "payroll_svc"
	}

	var journalID string
	if s.billingRepo != nil {
		jeID := id.NewWithPrefix("je_sev_")
		totalTax := calc.IncomeTax + calc.LocalIncomeTax
		now := time.Now()
		entry := &db.JournalEntry{
			ID:          jeID,
			InvoiceID:   "SEVERANCE:" + in.EmployeeID,
			Description: fmt.Sprintf("퇴직금 정산 기표 (%s, 근속 %d일)", in.EmployeeID, calc.ServiceDays),
			TotalAmount: calc.GrossSeverance,
			CreatedAt:   now,
			CreatedBy:   op,
			UpdatedAt:   now,
			UpdatedBy:   op,
		}
		lines := []*db.JournalLine{
			{
				ID:             id.NewWithPrefix("jl_"),
				JournalEntryID: jeID,
				AccountCode:    "6102",
				AccountName:    "퇴직급여",
				DebitAmount:    calc.GrossSeverance,
				CreditAmount:   0,
				CreatedAt:      now,
				CreatedBy:      op,
				UpdatedAt:      now,
				UpdatedBy:      op,
			},
			{
				ID:             id.NewWithPrefix("jl_"),
				JournalEntryID: jeID,
				AccountCode:    "2105",
				AccountName:    "예수금(퇴직소득세)",
				DebitAmount:    0,
				CreditAmount:   totalTax,
				CreatedAt:      now,
				CreatedBy:      op,
				UpdatedAt:      now,
				UpdatedBy:      op,
			},
			{
				ID:             id.NewWithPrefix("jl_"),
				JournalEntryID: jeID,
				AccountCode:    "1001",
				AccountName:    "보통예금",
				DebitAmount:    0,
				CreditAmount:   calc.NetSeverance,
				CreatedAt:      now,
				CreatedBy:      op,
				UpdatedAt:      now,
				UpdatedBy:      op,
			},
		}
		if err := db.ValidateJournalEntry(entry, lines); err != nil {
			return nil, fmt.Errorf("severance journal validation failed: %w", err)
		}
		if err := s.billingRepo.CreateJournal(ctx, entry, lines); err != nil {
			return nil, fmt.Errorf("failed to post severance journal: %w", err)
		}
		journalID = jeID
	}

	rec := &db.SeveranceSettlement{
		ID:               id.NewWithPrefix("sev_"),
		EmployeeID:       in.EmployeeID,
		HireDate:         in.HireDate.Format("2006-01-02"),
		RetireDate:       in.RetireDate.Format("2006-01-02"),
		ServiceDays:      int32(calc.ServiceDays),
		DailyAverageWage: calc.DailyAverageWage,
		AppliedDailyWage: calc.AppliedDailyWage,
		GrossSeverance:   calc.GrossSeverance,
		IncomeTax:        calc.IncomeTax,
		LocalIncomeTax:   calc.LocalIncomeTax,
		NetSeverance:     calc.NetSeverance,
		JournalEntryID:   journalID,
		Status:           "SETTLED",
		CreatedBy:        op,
		UpdatedBy:        op,
	}
	if err := s.krLabor.CreateSeveranceSettlement(ctx, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// ListSeveranceSettlements returns all settled severance records.
func (s *Service) ListSeveranceSettlements(ctx context.Context) ([]*db.SeveranceSettlement, error) {
	if s.krLabor == nil {
		return nil, errors.New("KR labor repository is not configured")
	}
	return s.krLabor.ListSeveranceSettlements(ctx)
}
