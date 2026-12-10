package hermetic

import (
	"context"
	"time"

	"grove/internal/db"
)

// --- EnterpriseOpsRepository on memoryFinanceRepo ---

func wcKey(code, date string) string { return code + "|" + date }

func (r *memoryFinanceRepo) UpsertWorkCenter(ctx context.Context, wc *db.WorkCenter) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.workCenters == nil {
		r.workCenters = make(map[string]*db.WorkCenter)
	}
	now := time.Now()
	wc.CreatedAt = now
	wc.UpdatedAt = now
	cp := *wc
	r.workCenters[wcKey(wc.Code, wc.ScheduleDate)] = &cp
	return nil
}

func (r *memoryFinanceRepo) ScheduleWorkCenter(ctx context.Context, code, scheduleDate string, mins int32, actor string) (*db.WorkCenter, error) {
	if mins <= 0 {
		return nil, db.ErrInvalidFulfillmentQty
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	wc, ok := r.workCenters[wcKey(code, scheduleDate)]
	if !ok {
		return nil, db.ErrNotFound
	}
	if wc.ScheduledMins+mins > wc.DailyCapacityMins {
		return nil, db.ErrCapacityExceeded
	}
	wc.ScheduledMins += mins
	wc.UpdatedAt = time.Now()
	wc.UpdatedBy = actor
	cp := *wc
	return &cp, nil
}

func (r *memoryFinanceRepo) CreateWBSProject(ctx context.Context, p *db.WBSProject) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.wbsProjects == nil {
		r.wbsProjects = make(map[string]*db.WBSProject)
	}
	if p.Status == "" {
		p.Status = "ACTIVE"
	}
	now := time.Now()
	p.CreatedAt = now
	p.UpdatedAt = now
	cp := *p
	r.wbsProjects[p.ID] = &cp
	return nil
}

func (r *memoryFinanceRepo) RecordWBSCostAndRevenue(ctx context.Context, id string, costDelta, revDelta int64, actor string) (*db.WBSProject, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.wbsProjects[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	p.ActualCost += costDelta
	p.RecognizedRevenue += revDelta
	p.UpdatedAt = time.Now()
	p.UpdatedBy = actor
	cp := *p
	return &cp, nil
}

func (r *memoryFinanceRepo) CreateQualityInspection(ctx context.Context, qi *db.QualityInspection) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inspections == nil {
		r.inspections = make(map[string]*db.QualityInspection)
	}
	if qi.WarehouseID == "" {
		qi.WarehouseID = "wh_default"
	}
	if qi.Status == "" {
		qi.Status = "QUARANTINE"
	}
	now := time.Now()
	qi.CreatedAt = now
	qi.UpdatedAt = now
	cp := *qi
	r.inspections[qi.ID] = &cp
	return nil
}

func (r *memoryFinanceRepo) CompleteQualityInspection(ctx context.Context, id, status, disposition, journalID, actor string) (*db.QualityInspection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	qi, ok := r.inspections[id]
	if !ok || qi.Status != "QUARANTINE" {
		return nil, db.ErrNotFound
	}
	qi.Status = status
	qi.Disposition = disposition
	qi.JournalEntryID = journalID
	qi.UpdatedAt = time.Now()
	qi.UpdatedBy = actor
	cp := *qi
	return &cp, nil
}

func (r *memoryFinanceRepo) CreateSubscription(ctx context.Context, sub *db.SubscriptionContract) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.subs == nil {
		r.subs = make(map[string]*db.SubscriptionContract)
	}
	if sub.Status == "" {
		sub.Status = "ACTIVE"
	}
	now := time.Now()
	sub.CreatedAt = now
	sub.UpdatedAt = now
	cp := *sub
	r.subs[sub.ID] = &cp
	return nil
}

func (r *memoryFinanceRepo) RecognizeSubscriptionMonth(ctx context.Context, id, actor string) (*db.SubscriptionContract, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	sub, ok := r.subs[id]
	if !ok || sub.Status != "ACTIVE" || sub.RecognizedMonths >= sub.TotalMonths {
		return nil, 0, db.ErrNotFound
	}
	sub.RecognizedMonths++
	recAmt := sub.MonthlyAmount
	if sub.RecognizedMonths >= sub.TotalMonths {
		recAmt = sub.DeferredBalance
		sub.DeferredBalance = 0
		sub.Status = "COMPLETED"
	} else {
		sub.DeferredBalance -= recAmt
	}
	sub.UpdatedAt = time.Now()
	sub.UpdatedBy = actor
	cp := *sub
	return &cp, recAmt, nil
}
