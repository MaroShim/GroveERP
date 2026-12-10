package hermetic

import (
	"context"
	"time"

	"grove/internal/db"
)

// --- Scenario 17: ApprovalRepository on memoryFinanceRepo ---

func (r *memoryFinanceRepo) CreateApprovalRequest(ctx context.Context, req *db.ApprovalRequest, steps []*db.ApprovalStep) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.approvals == nil {
		r.approvals = make(map[string]*db.ApprovalRequest)
	}
	if req.Status == "" {
		req.Status = string(db.DocPendingApproval)
	}
	now := time.Now()
	req.CreatedAt = now
	req.UpdatedAt = now
	cp := *req
	cpSteps := make([]*db.ApprovalStep, len(steps))
	for i, s := range steps {
		s.RequestID = req.ID
		s.CreatedAt = now
		s.UpdatedAt = now
		scp := *s
		cpSteps[i] = &scp
	}
	cp.Steps = cpSteps
	r.approvals[req.ID] = &cp
	return nil
}

func (r *memoryFinanceRepo) GetApprovalRequest(ctx context.Context, requestID string) (*db.ApprovalRequest, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	req, ok := r.approvals[requestID]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *req
	cp.Steps = make([]*db.ApprovalStep, len(req.Steps))
	for i, s := range req.Steps {
		scp := *s
		cp.Steps[i] = &scp
	}
	return &cp, nil
}

func (r *memoryFinanceRepo) UpdateApprovalStepAndRequest(ctx context.Context, requestID string, stepOrder int32, approverID, decision, comment, nextStatus string, nextStep int32) (*db.ApprovalRequest, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	req, ok := r.approvals[requestID]
	if !ok {
		return nil, db.ErrNotFound
	}
	now := time.Now()
	for _, s := range req.Steps {
		if s.StepOrder == stepOrder {
			s.ApproverID = approverID
			s.Decision = decision
			s.Comment = comment
			s.DecidedAt = &now
			s.UpdatedAt = now
			s.UpdatedBy = approverID
		}
	}
	req.Status = nextStatus
	req.CurrentStep = nextStep
	req.UpdatedAt = now
	req.UpdatedBy = approverID

	cp := *req
	cp.Steps = make([]*db.ApprovalStep, len(req.Steps))
	for i, s := range req.Steps {
		scp := *s
		cp.Steps[i] = &scp
	}
	return &cp, nil
}

func (r *memoryFinanceRepo) SetApprovalDelegation(ctx context.Context, requestID, delegatedTo, actor string) (*db.ApprovalRequest, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	req, ok := r.approvals[requestID]
	if !ok {
		return nil, db.ErrNotFound
	}
	req.DelegatedTo = delegatedTo
	req.UpdatedAt = time.Now()
	req.UpdatedBy = actor
	cp := *req
	return &cp, nil
}

// --- Scenario 19: AuditLogRepository (AuditSink) on memoryFinanceRepo ---

func (r *memoryFinanceRepo) Record(ctx context.Context, rec db.AuditRecord) error {
	if rec.CompanyID == "" {
		rec.CompanyID = db.DefaultCompanyID
	}
	if rec.ActorID == "" {
		rec.ActorID = db.DefaultActorID
	}
	if rec.OccurredAt.IsZero() {
		rec.OccurredAt = time.Now().UTC()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.auditLogs = append(r.auditLogs, rec)
	return nil
}

func (r *memoryFinanceRepo) ListAuditLogs(ctx context.Context, entityType, entityID string) ([]db.AuditRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var res []db.AuditRecord
	for _, rec := range r.auditLogs {
		if rec.EntityType == entityType && rec.EntityID == entityID {
			res = append(res, rec)
		}
	}
	return res, nil
}
