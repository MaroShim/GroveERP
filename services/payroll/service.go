package payroll

import (
	"context"
	"errors"
	"fmt"
	"time"

	"grove/internal/db"
	"grove/internal/id"
	billingv1 "grove/kitex_gen/billing/v1"
	payrollv1 "grove/kitex_gen/payroll/v1"
)

// Option configures Service with optional dependencies.
type Option func(*Service)

// WithBillingRepo injects db.BillingRepository for automated double-entry accounting entries.
func WithBillingRepo(br db.BillingRepository) Option {
	return func(s *Service) {
		s.billingRepo = br
	}
}

// WithBilling injects BillingService client for finance integration.
func WithBilling(b billingv1.BillingService) Option {
	return func(s *Service) {
		s.billing = b
	}
}

// WithKRLaborRepo injects KRLaborRepository for overtime aggregation and severance settlement.
func WithKRLaborRepo(r db.KRLaborRepository) Option {
	return func(s *Service) {
		s.krLabor = r
	}
}

// Service implements PayrollService for Kitex RPC and monolith dispatch.
type Service struct {
	payrollv1.UnimplementedPayrollServiceServer
	repo        db.PayrollRepository
	billingRepo db.BillingRepository
	billing     billingv1.BillingService
	krLabor     db.KRLaborRepository
}

// NewService creates a new Payroll domain service backed by db.PayrollRepository.
func NewService(repo db.PayrollRepository, opts ...Option) *Service {
	s := &Service{
		repo: repo,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// CreateSalaryStructure registers or updates an employee's salary structure master.
func (s *Service) CreateSalaryStructure(ctx context.Context, req *payrollv1.CreateSalaryStructureRequest) (*payrollv1.CreateSalaryStructureResponse, error) {
	if req == nil || req.EmployeeId == "" {
		return nil, errors.New("employee_id is required")
	}
	if req.BaseSalary <= 0 {
		return nil, errors.New("base_salary must be greater than zero")
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}

	structItem := &db.SalaryStructure{
		ID:                 id.New(),
		EmployeeID:         req.EmployeeId,
		BaseSalary:         req.BaseSalary,
		MealAllowance:      req.MealAllowance,
		TransportAllowance: req.TransportAllowance,
		Status:             "ACTIVE",
		CreatedBy:          operator,
		UpdatedBy:          operator,
	}

	if err := s.repo.CreateSalaryStructure(ctx, structItem); err != nil {
		return nil, fmt.Errorf("failed to create salary structure: %w", err)
	}

	return &payrollv1.CreateSalaryStructureResponse{
		Structure: toProtoSalaryStructure(structItem),
	}, nil
}

// GetSalaryStructure returns the salary structure for a specific employee.
func (s *Service) GetSalaryStructure(ctx context.Context, req *payrollv1.GetSalaryStructureRequest) (*payrollv1.GetSalaryStructureResponse, error) {
	if req == nil || req.EmployeeId == "" {
		return nil, errors.New("employee_id is required")
	}

	item, err := s.repo.GetSalaryStructureByEmployee(ctx, req.EmployeeId)
	if err != nil {
		return nil, err
	}

	return &payrollv1.GetSalaryStructureResponse{
		Structure: toProtoSalaryStructure(item),
	}, nil
}

// ListSalaryStructures returns a paginated list of salary structures.
func (s *Service) ListSalaryStructures(ctx context.Context, req *payrollv1.ListSalaryStructuresRequest) (*payrollv1.ListSalaryStructuresResponse, error) {
	limit := int32(50)
	offset := int32(0)
	if req != nil {
		if req.Limit > 0 {
			limit = req.Limit
		}
		if req.Offset > 0 {
			offset = req.Offset
		}
	}

	items, total, err := s.repo.ListSalaryStructures(ctx, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to list salary structures: %w", err)
	}

	res := make([]*payrollv1.SalaryStructure, len(items))
	for i, item := range items {
		res[i] = toProtoSalaryStructure(item)
	}

	return &payrollv1.ListSalaryStructuresResponse{
		Structures: res,
		Total:      total,
	}, nil
}

// CreatePayrollRun calculates monthly payroll and creates payslips for eligible employees.
func (s *Service) CreatePayrollRun(ctx context.Context, req *payrollv1.CreatePayrollRunRequest) (*payrollv1.CreatePayrollRunResponse, error) {
	if req == nil || req.PeriodMonth == "" {
		return nil, errors.New("period_month is required (e.g. 2026-11)")
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}

	var targetStructures []*db.SalaryStructure
	if len(req.EmployeeIds) > 0 {
		for _, empID := range req.EmployeeIds {
			st, err := s.repo.GetSalaryStructureByEmployee(ctx, empID)
			if err != nil {
				return nil, fmt.Errorf("failed to fetch salary structure for employee %s: %w", empID, err)
			}
			targetStructures = append(targetStructures, st)
		}
	} else {
		var err error
		targetStructures, err = s.repo.ListActiveSalaryStructures(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to list active salary structures: %w", err)
		}
	}

	if len(targetStructures) == 0 {
		return nil, errors.New("no active salary structures found for payroll run")
	}

	runID := id.New()
	runNum := fmt.Sprintf("PAY-%s-%s", req.PeriodMonth, runID[len(runID)-6:])

	var totalGross int64
	var totalDeduction int64
	var totalNet int64
	var domainPayslips []*db.Payslip

	for _, st := range targetStructures {
		var overtimePay int64
		if s.krLabor != nil {
			if sum, oErr := s.krLabor.SumApprovedOvertimePay(ctx, st.EmployeeID, req.PeriodMonth); oErr == nil {
				overtimePay = sum
			}
		}
		payslip := CalculatePayslipWithOvertime(runID, st.EmployeeID, st, overtimePay, operator)
		if err := s.repo.CreatePayslip(ctx, payslip); err != nil {
			return nil, fmt.Errorf("failed to create payslip for employee %s: %w", st.EmployeeID, err)
		}

		totalGross += payslip.GrossPay
		totalDeduction += payslip.TotalDeduction
		totalNet += payslip.NetPay
		domainPayslips = append(domainPayslips, payslip)
	}

	now := time.Now()
	run := &db.PayrollRun{
		ID:             runID,
		RunNumber:      runNum,
		PeriodMonth:    req.PeriodMonth,
		TotalGross:     totalGross,
		TotalDeduction: totalDeduction,
		TotalNet:       totalNet,
		Status:         "DRAFT",
		CreatedAt:      now,
		CreatedBy:      operator,
		UpdatedAt:      now,
		UpdatedBy:      operator,
	}

	if err := s.repo.CreatePayrollRun(ctx, run); err != nil {
		return nil, fmt.Errorf("failed to create payroll run: %w", err)
	}

	protoPayslips := make([]*payrollv1.Payslip, len(domainPayslips))
	for i, p := range domainPayslips {
		protoPayslips[i] = toProtoPayslip(p)
	}

	return &payrollv1.CreatePayrollRunResponse{
		Run:      toProtoPayrollRun(run),
		Payslips: protoPayslips,
	}, nil
}

// GetPayrollRun returns a payroll run and its payslips.
func (s *Service) GetPayrollRun(ctx context.Context, req *payrollv1.GetPayrollRunRequest) (*payrollv1.GetPayrollRunResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("id is required")
	}

	run, err := s.repo.GetPayrollRun(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	slips, err := s.repo.ListPayslipsByRun(ctx, req.Id)
	if err != nil {
		return nil, fmt.Errorf("failed to list payslips for run %s: %w", req.Id, err)
	}

	protoPayslips := make([]*payrollv1.Payslip, len(slips))
	for i, p := range slips {
		protoPayslips[i] = toProtoPayslip(p)
	}

	return &payrollv1.GetPayrollRunResponse{
		Run:      toProtoPayrollRun(run),
		Payslips: protoPayslips,
	}, nil
}

// ListPayrollRuns returns a paginated list of payroll runs.
func (s *Service) ListPayrollRuns(ctx context.Context, req *payrollv1.ListPayrollRunsRequest) (*payrollv1.ListPayrollRunsResponse, error) {
	limit := int32(50)
	offset := int32(0)
	if req != nil {
		if req.Limit > 0 {
			limit = req.Limit
		}
		if req.Offset > 0 {
			offset = req.Offset
		}
	}

	runs, total, err := s.repo.ListPayrollRuns(ctx, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to list payroll runs: %w", err)
	}

	protoRuns := make([]*payrollv1.PayrollRun, len(runs))
	for i, r := range runs {
		protoRuns[i] = toProtoPayrollRun(r)
	}

	return &payrollv1.ListPayrollRunsResponse{
		Runs:  protoRuns,
		Total: total,
	}, nil
}

// ApprovePayrollRun approves the payroll run and posts balanced double-entry accounting journals.
func (s *Service) ApprovePayrollRun(ctx context.Context, req *payrollv1.ApprovePayrollRunRequest) (*payrollv1.ApprovePayrollRunResponse, error) {
	if req == nil || req.Id == "" {
		return nil, errors.New("id is required")
	}

	operator := req.Operator
	if operator == "" {
		operator = "system"
	}

	run, err := s.repo.GetPayrollRun(ctx, req.Id)
	if err != nil {
		return nil, fmt.Errorf("payroll run not found: %w", err)
	}

	if run.Status != "DRAFT" {
		return nil, fmt.Errorf("cannot approve payroll run in status %s (must be DRAFT)", run.Status)
	}

	journalID := ""
	if s.billingRepo != nil && run.TotalGross > 0 {
		journalID = id.New()
		now := time.Now()
		entry := &db.JournalEntry{
			ID:          journalID,
			InvoiceID:   "PAYROLL:" + run.RunNumber,
			Description: fmt.Sprintf("Payroll Settlement for Period %s", run.PeriodMonth),
			TotalAmount: run.TotalGross,
			CreatedAt:   now,
			CreatedBy:   operator,
			UpdatedAt:   now,
			UpdatedBy:   operator,
		}

		lines := []*db.JournalLine{
			{
				ID:             id.New(),
				JournalEntryID: journalID,
				AccountCode:    "6003",
				AccountName:    "급여",
				DebitAmount:    run.TotalGross,
				CreditAmount:   0,
				CreatedAt:      now,
				CreatedBy:      operator,
				UpdatedAt:      now,
				UpdatedBy:      operator,
			},
			{
				ID:             id.New(),
				JournalEntryID: journalID,
				AccountCode:    "2200",
				AccountName:    "예수금",
				DebitAmount:    0,
				CreditAmount:   run.TotalDeduction,
				CreatedAt:      now,
				CreatedBy:      operator,
				UpdatedAt:      now,
				UpdatedBy:      operator,
			},
			{
				ID:             id.New(),
				JournalEntryID: journalID,
				AccountCode:    "1001",
				AccountName:    "보통예금",
				DebitAmount:    0,
				CreditAmount:   run.TotalNet,
				CreatedAt:      now,
				CreatedBy:      operator,
				UpdatedAt:      now,
				UpdatedBy:      operator,
			},
		}

		if err := s.billingRepo.CreateJournal(ctx, entry, lines); err != nil {
			return nil, fmt.Errorf("failed to post double-entry payroll journal: %w", err)
		}
	}

	if err := s.repo.UpdatePayrollRunStatus(ctx, run.ID, "APPROVED", journalID, operator); err != nil {
		return nil, fmt.Errorf("failed to update payroll run status: %w", err)
	}

	run.Status = "APPROVED"
	run.JournalEntryID = journalID
	run.UpdatedBy = operator

	return &payrollv1.ApprovePayrollRunResponse{
		Run:            toProtoPayrollRun(run),
		JournalEntryId: journalID,
	}, nil
}

// ListPayslips returns payslips filtered by run ID or employee ID.
func (s *Service) ListPayslips(ctx context.Context, req *payrollv1.ListPayslipsRequest) (*payrollv1.ListPayslipsResponse, error) {
	if req == nil {
		return nil, errors.New("request cannot be nil")
	}

	limit := int32(50)
	offset := int32(0)
	if req.Limit > 0 {
		limit = req.Limit
	}
	if req.Offset > 0 {
		offset = req.Offset
	}

	var payslips []*db.Payslip
	var total int64
	var err error

	if req.PayrollRunId != "" {
		payslips, err = s.repo.ListPayslipsByRun(ctx, req.PayrollRunId)
		if err != nil {
			return nil, fmt.Errorf("failed to list payslips by run: %w", err)
		}
		total = int64(len(payslips))
	} else if req.EmployeeId != "" {
		payslips, total, err = s.repo.ListPayslipsByEmployee(ctx, req.EmployeeId, limit, offset)
		if err != nil {
			return nil, fmt.Errorf("failed to list payslips by employee: %w", err)
		}
	} else {
		return nil, errors.New("either payroll_run_id or employee_id is required")
	}

	protoSlips := make([]*payrollv1.Payslip, len(payslips))
	for i, p := range payslips {
		protoSlips[i] = toProtoPayslip(p)
	}

	return &payrollv1.ListPayslipsResponse{
		Payslips: protoSlips,
		Total:    total,
	}, nil
}

// CalculatePayslip computes earnings and Korean statutory deductions.
func CalculatePayslip(runID, employeeID string, st *db.SalaryStructure, operator string) *db.Payslip {
	base := st.BaseSalary
	meal := st.MealAllowance
	transport := st.TransportAllowance
	gross := base + meal + transport

	// Non-taxable allowances (meal up to 200,000 KRW, transport up to 200,000 KRW)
	nonTaxableMeal := meal
	if nonTaxableMeal > 200000 {
		nonTaxableMeal = 200000
	}
	nonTaxableTransport := transport
	if nonTaxableTransport > 200000 {
		nonTaxableTransport = 200000
	}
	taxable := gross - (nonTaxableMeal + nonTaxableTransport)
	if taxable < 0 {
		taxable = 0
	}

	// 4 Major Statutory Insurances + Simplified Withholding Tax
	nationalPension := taxable * 45 / 1000       // 4.5%
	healthInsurance := taxable * 3545 / 100000   // 3.545%
	employmentInsurance := taxable * 9 / 1000    // 0.9%
	incomeTax := taxable * 3 / 100               // 3.0%

	totalDeduction := nationalPension + healthInsurance + employmentInsurance + incomeTax
	netPay := gross - totalDeduction

	return &db.Payslip{
		ID:                  id.New(),
		PayrollRunID:        runID,
		EmployeeID:          employeeID,
		BaseSalary:          base,
		MealAllowance:       meal,
		TransportAllowance:  transport,
		GrossPay:            gross,
		NationalPension:     nationalPension,
		HealthInsurance:     healthInsurance,
		EmploymentInsurance: employmentInsurance,
		IncomeTax:           incomeTax,
		TotalDeduction:      totalDeduction,
		NetPay:              netPay,
		Status:              "GENERATED",
		CreatedAt:           time.Now(),
		CreatedBy:           operator,
	}
}

func toProtoSalaryStructure(s *db.SalaryStructure) *payrollv1.SalaryStructure {
	if s == nil {
		return nil
	}
	return &payrollv1.SalaryStructure{
		Id:                 s.ID,
		EmployeeId:         s.EmployeeID,
		BaseSalary:         s.BaseSalary,
		MealAllowance:      s.MealAllowance,
		TransportAllowance: s.TransportAllowance,
		Status:             s.Status,
		CreatedAt:          s.CreatedAt.Format(time.RFC3339),
		UpdatedAt:          s.UpdatedAt.Format(time.RFC3339),
	}
}

func toProtoPayrollRun(r *db.PayrollRun) *payrollv1.PayrollRun {
	if r == nil {
		return nil
	}
	return &payrollv1.PayrollRun{
		Id:             r.ID,
		RunNumber:      r.RunNumber,
		PeriodMonth:    r.PeriodMonth,
		TotalGross:     r.TotalGross,
		TotalDeduction: r.TotalDeduction,
		TotalNet:       r.TotalNet,
		Status:         r.Status,
		JournalEntryId: r.JournalEntryID,
		CreatedAt:      r.CreatedAt.Format(time.RFC3339),
		CreatedBy:      r.CreatedBy,
		UpdatedAt:      r.UpdatedAt.Format(time.RFC3339),
		UpdatedBy:      r.UpdatedBy,
	}
}

func toProtoPayslip(p *db.Payslip) *payrollv1.Payslip {
	if p == nil {
		return nil
	}
	return &payrollv1.Payslip{
		Id:                  p.ID,
		PayrollRunId:        p.PayrollRunID,
		EmployeeId:          p.EmployeeID,
		BaseSalary:          p.BaseSalary,
		MealAllowance:       p.MealAllowance,
		TransportAllowance:  p.TransportAllowance,
		GrossPay:            p.GrossPay,
		NationalPension:     p.NationalPension,
		HealthInsurance:     p.HealthInsurance,
		EmploymentInsurance: p.EmploymentInsurance,
		IncomeTax:           p.IncomeTax,
		TotalDeduction:      p.TotalDeduction,
		NetPay:              p.NetPay,
		Status:              p.Status,
		CreatedAt:           p.CreatedAt.Format(time.RFC3339),
	}
}
