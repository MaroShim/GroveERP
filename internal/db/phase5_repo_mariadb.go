package db

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"grove/internal/id"
)

// --- Scenario 17: ApprovalRepository on mariadbFinanceRepo ---

func (r *mariadbFinanceRepo) CreateApprovalRequest(ctx context.Context, req *ApprovalRequest, steps []*ApprovalStep) error {
	if req.Status == "" {
		req.Status = string(DocPendingApproval)
	}
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO approval_requests (id, doc_type, doc_id, initiator_id, amount, current_step, total_steps, status, delegated_to, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		req.ID, req.DocType, req.DocID, req.InitiatorID, req.Amount, req.CurrentStep, req.TotalSteps, req.Status, req.DelegatedTo, now, req.CreatedBy, now, req.UpdatedBy,
	)
	if err != nil {
		return err
	}
	req.CreatedAt = now
	req.UpdatedAt = now
	for _, s := range steps {
		s.RequestID = req.ID
		if _, err := r.router.masterDB.ExecContext(ctx,
			`INSERT INTO approval_steps (id, request_id, step_order, role_required, approver_id, decision, comment, created_at, created_by, updated_at, updated_by)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.ID, s.RequestID, s.StepOrder, s.RoleRequired, s.ApproverID, s.Decision, s.Comment, now, s.CreatedBy, now, s.UpdatedBy,
		); err != nil {
			return err
		}
		s.CreatedAt = now
		s.UpdatedAt = now
	}
	req.Steps = steps
	return nil
}

func (r *mariadbFinanceRepo) GetApprovalRequest(ctx context.Context, requestID string) (*ApprovalRequest, error) {
	req := &ApprovalRequest{}
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT id, doc_type, doc_id, initiator_id, amount, current_step, total_steps, status, delegated_to, created_at, created_by, updated_at, updated_by
		 FROM approval_requests WHERE id = ?`, requestID,
	).Scan(&req.ID, &req.DocType, &req.DocID, &req.InitiatorID, &req.Amount, &req.CurrentStep, &req.TotalSteps, &req.Status, &req.DelegatedTo, &req.CreatedAt, &req.CreatedBy, &req.UpdatedAt, &req.UpdatedBy)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT id, request_id, step_order, role_required, approver_id, decision, comment, decided_at, created_at, created_by, updated_at, updated_by
		 FROM approval_steps WHERE request_id = ? ORDER BY step_order ASC`, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		s := &ApprovalStep{}
		var decAt sql.NullTime
		if err := rows.Scan(&s.ID, &s.RequestID, &s.StepOrder, &s.RoleRequired, &s.ApproverID, &s.Decision, &s.Comment, &decAt, &s.CreatedAt, &s.CreatedBy, &s.UpdatedAt, &s.UpdatedBy); err != nil {
			return nil, err
		}
		if decAt.Valid {
			t := decAt.Time
			s.DecidedAt = &t
		}
		req.Steps = append(req.Steps, s)
	}
	return req, rows.Err()
}

func (r *mariadbFinanceRepo) UpdateApprovalStepAndRequest(ctx context.Context, requestID string, stepOrder int32, approverID, decision, comment, nextStatus string, nextStep int32) (*ApprovalRequest, error) {
	if _, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE approval_steps
		 SET approver_id = ?, decision = ?, comment = ?, decided_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP, updated_by = ?
		 WHERE request_id = ? AND step_order = ?`,
		approverID, decision, comment, approverID, requestID, stepOrder,
	); err != nil {
		return nil, err
	}
	if _, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE approval_requests SET status = ?, current_step = ?, updated_at = CURRENT_TIMESTAMP, updated_by = ? WHERE id = ?`,
		nextStatus, nextStep, approverID, requestID,
	); err != nil {
		return nil, err
	}
	return r.GetApprovalRequest(ctx, requestID)
}

func (r *mariadbFinanceRepo) SetApprovalDelegation(ctx context.Context, requestID, delegatedTo, actor string) (*ApprovalRequest, error) {
	if _, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE approval_requests SET delegated_to = ?, updated_at = CURRENT_TIMESTAMP, updated_by = ? WHERE id = ?`,
		delegatedTo, actor, requestID,
	); err != nil {
		return nil, err
	}
	return r.GetApprovalRequest(ctx, requestID)
}

// --- Scenario 19: AuditLogRepository (AuditSink) on mariadbFinanceRepo ---

func (r *mariadbFinanceRepo) Record(ctx context.Context, rec AuditRecord) error {
	if rec.CompanyID == "" {
		rec.CompanyID = DefaultCompanyID
	}
	if rec.ActorID == "" {
		rec.ActorID = DefaultActorID
	}
	if rec.OccurredAt.IsZero() {
		rec.OccurredAt = time.Now().UTC()
	}
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO audit_logs (id, company_id, actor_id, entity_type, entity_id, action, before_json, after_json, occurred_at, created_by, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id.NewWithPrefix("aud_"), rec.CompanyID, rec.ActorID, rec.EntityType, rec.EntityID, rec.Action,
		string(rec.BeforeJSON), string(rec.AfterJSON), rec.OccurredAt, rec.ActorID, rec.ActorID,
	)
	return err
}

func (r *mariadbFinanceRepo) ListAuditLogs(ctx context.Context, entityType, entityID string) ([]AuditRecord, error) {
	rows, err := r.router.readDB().QueryContext(ctx,
		`SELECT company_id, actor_id, entity_type, entity_id, action, before_json, after_json, occurred_at
		 FROM audit_logs WHERE entity_type = ? AND entity_id = ? ORDER BY occurred_at ASC`,
		entityType, entityID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []AuditRecord
	for rows.Next() {
		var rec AuditRecord
		var beforeStr, afterStr string
		if err := rows.Scan(&rec.CompanyID, &rec.ActorID, &rec.EntityType, &rec.EntityID, &rec.Action, &beforeStr, &afterStr, &rec.OccurredAt); err != nil {
			return nil, err
		}
		rec.BeforeJSON = []byte(beforeStr)
		rec.AfterJSON = []byte(afterStr)
		res = append(res, rec)
	}
	return res, rows.Err()
}
