package hermetic

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"grove/internal/db"
)

type memoryKRLaborRepo struct {
	mu         sync.RWMutex
	balances   map[string]*db.LeaveBalance
	requests   map[string]*db.LeaveRequest
	overtimes  map[string]*db.OvertimeLog
	severances map[string]*db.SeveranceSettlement
}

func newMemoryKRLaborRepo() *memoryKRLaborRepo {
	return &memoryKRLaborRepo{
		balances:   make(map[string]*db.LeaveBalance),
		requests:   make(map[string]*db.LeaveRequest),
		overtimes:  make(map[string]*db.OvertimeLog),
		severances: make(map[string]*db.SeveranceSettlement),
	}
}

func balanceKey(empID string, year int32) string {
	return fmt.Sprintf("%s:%d", empID, year)
}

func (m *memoryKRLaborRepo) UpsertLeaveBalance(_ context.Context, b *db.LeaveBalance) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := balanceKey(b.EmployeeID, b.FiscalYear)
	now := time.Now()
	if existing, ok := m.balances[k]; ok {
		existing.AccruedDays = b.AccruedDays
		existing.RemainingDays = b.AccruedDays - existing.UsedDays
		existing.UpdatedAt = now
		existing.UpdatedBy = b.UpdatedBy
		*b = *existing
		return nil
	}
	cp := *b
	cp.CreatedAt = now
	cp.UpdatedAt = now
	m.balances[k] = &cp
	*b = cp
	return nil
}

func (m *memoryKRLaborRepo) GetLeaveBalance(_ context.Context, employeeID string, fiscalYear int32) (*db.LeaveBalance, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.balances[balanceKey(employeeID, fiscalYear)]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *b
	return &cp, nil
}

func (m *memoryKRLaborRepo) ListLeaveBalances(_ context.Context, fiscalYear int32) ([]*db.LeaveBalance, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []*db.LeaveBalance
	for _, b := range m.balances {
		if fiscalYear == 0 || b.FiscalYear == fiscalYear {
			cp := *b
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (m *memoryKRLaborRepo) DeductLeaveBalanceAtomic(_ context.Context, employeeID string, fiscalYear int32, days float64, updatedBy string) (*db.LeaveBalance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.balances[balanceKey(employeeID, fiscalYear)]
	if !ok || b.RemainingDays < days {
		return nil, errors.New("insufficient remaining annual leave balance")
	}
	b.UsedDays += days
	b.RemainingDays -= days
	b.UpdatedBy = updatedBy
	b.UpdatedAt = time.Now()
	cp := *b
	return &cp, nil
}

func (m *memoryKRLaborRepo) CreateLeaveRequest(_ context.Context, req *db.LeaveRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *req
	if cp.Status == "" {
		cp.Status = "PENDING"
	}
	now := time.Now()
	cp.CreatedAt = now
	cp.UpdatedAt = now
	m.requests[cp.ID] = &cp
	*req = cp
	return nil
}

func (m *memoryKRLaborRepo) GetLeaveRequest(_ context.Context, id string) (*db.LeaveRequest, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.requests[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *r
	return &cp, nil
}

func (m *memoryKRLaborRepo) ListLeaveRequests(_ context.Context, employeeID string) ([]*db.LeaveRequest, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []*db.LeaveRequest
	for _, r := range m.requests {
		if employeeID == "" || r.EmployeeID == employeeID {
			cp := *r
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (m *memoryKRLaborRepo) ApproveLeaveRequestAtomic(_ context.Context, id, approvedBy string) (*db.LeaveRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.requests[id]
	if !ok || r.Status != "PENDING" {
		return nil, errors.New("leave request not found or not pending")
	}
	r.Status = "APPROVED"
	r.ApprovedBy = approvedBy
	r.UpdatedBy = approvedBy
	r.UpdatedAt = time.Now()
	cp := *r
	return &cp, nil
}

func (m *memoryKRLaborRepo) CreateOvertimeLog(_ context.Context, log *db.OvertimeLog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *log
	if cp.Status == "" {
		cp.Status = "PENDING"
	}
	now := time.Now()
	cp.CreatedAt = now
	cp.UpdatedAt = now
	m.overtimes[cp.ID] = &cp
	*log = cp
	return nil
}

func (m *memoryKRLaborRepo) GetOvertimeLog(_ context.Context, id string) (*db.OvertimeLog, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	l, ok := m.overtimes[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *l
	return &cp, nil
}

func (m *memoryKRLaborRepo) ListOvertimeLogs(_ context.Context, employeeID, periodMonth string) ([]*db.OvertimeLog, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []*db.OvertimeLog
	for _, l := range m.overtimes {
		if (employeeID == "" || l.EmployeeID == employeeID) && (periodMonth == "" || l.PeriodMonth == periodMonth) {
			cp := *l
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (m *memoryKRLaborRepo) ApproveOvertimeLogAtomic(_ context.Context, id, approvedBy string) (*db.OvertimeLog, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.overtimes[id]
	if !ok || l.Status != "PENDING" {
		return nil, errors.New("overtime log not found or not pending")
	}
	l.Status = "APPROVED"
	l.ApprovedBy = approvedBy
	l.UpdatedBy = approvedBy
	l.UpdatedAt = time.Now()
	cp := *l
	return &cp, nil
}

func (m *memoryKRLaborRepo) SumApprovedOvertimePay(_ context.Context, employeeID, periodMonth string) (int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var sum int64
	for _, l := range m.overtimes {
		if l.EmployeeID == employeeID && l.PeriodMonth == periodMonth && l.Status == "APPROVED" {
			sum += l.ComputedPay
		}
	}
	return sum, nil
}

func (m *memoryKRLaborRepo) CreateSeveranceSettlement(_ context.Context, s *db.SeveranceSettlement) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.severances[s.EmployeeID]; exists {
		return db.ErrDuplicateKey
	}
	cp := *s
	if cp.Status == "" {
		cp.Status = "SETTLED"
	}
	now := time.Now()
	cp.CreatedAt = now
	cp.UpdatedAt = now
	m.severances[cp.EmployeeID] = &cp
	*s = cp
	return nil
}

func (m *memoryKRLaborRepo) GetSeveranceByEmployee(_ context.Context, employeeID string) (*db.SeveranceSettlement, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.severances[employeeID]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *s
	return &cp, nil
}

func (m *memoryKRLaborRepo) ListSeveranceSettlements(_ context.Context) ([]*db.SeveranceSettlement, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []*db.SeveranceSettlement
	for _, s := range m.severances {
		cp := *s
		out = append(out, &cp)
	}
	return out, nil
}
