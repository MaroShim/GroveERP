package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"grove/internal/id"
)

// --- Scenario 17: ApprovalRepository on pgFinanceRepo ---

func (r *pgFinanceRepo) CreateApprovalRequest(ctx context.Context, req *ApprovalRequest, steps []*ApprovalStep) error {
	if req.Status == "" {
		req.Status = string(DocPendingApproval)
	}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO approval_requests (id, doc_type, doc_id, initiator_id, amount, current_step, total_steps, status, delegated_to, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING created_at, updated_at`,
		req.ID, req.DocType, req.DocID, req.InitiatorID, req.Amount, req.CurrentStep, req.TotalSteps, req.Status, req.DelegatedTo, req.CreatedBy, req.UpdatedBy,
	).Scan(&cAt, &uAt)
	if err != nil {
		return err
	}
	req.CreatedAt = cAt.Time
	req.UpdatedAt = uAt.Time
	for _, s := range steps {
		s.RequestID = req.ID
		var scAt, suAt pgtype.Timestamptz
		if err := r.router.masterPool.QueryRow(ctx,
			`INSERT INTO approval_steps (id, request_id, step_order, role_required, approver_id, decision, comment, created_by, updated_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING created_at, updated_at`,
			s.ID, s.RequestID, s.StepOrder, s.RoleRequired, s.ApproverID, s.Decision, s.Comment, s.CreatedBy, s.UpdatedBy,
		).Scan(&scAt, &suAt); err != nil {
			return err
		}
		s.CreatedAt = scAt.Time
		s.UpdatedAt = suAt.Time
	}
	req.Steps = steps
	return nil
}

func (r *pgFinanceRepo) GetApprovalRequest(ctx context.Context, requestID string) (*ApprovalRequest, error) {
	req := &ApprovalRequest{}
	var cAt, uAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, doc_type, doc_id, initiator_id, amount, current_step, total_steps, status, delegated_to, created_at, created_by, updated_at, updated_by
		 FROM approval_requests WHERE id = $1`, requestID,
	).Scan(&req.ID, &req.DocType, &req.DocID, &req.InitiatorID, &req.Amount, &req.CurrentStep, &req.TotalSteps, &req.Status, &req.DelegatedTo, &cAt, &req.CreatedBy, &uAt, &req.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	req.CreatedAt = cAt.Time
	req.UpdatedAt = uAt.Time

	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, request_id, step_order, role_required, approver_id, decision, comment, decided_at, created_at, created_by, updated_at, updated_by
		 FROM approval_steps WHERE request_id = $1 ORDER BY step_order ASC`, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		s := &ApprovalStep{}
		var decAt, scAt, suAt pgtype.Timestamptz
		if err := rows.Scan(&s.ID, &s.RequestID, &s.StepOrder, &s.RoleRequired, &s.ApproverID, &s.Decision, &s.Comment, &decAt, &scAt, &s.CreatedBy, &suAt, &s.UpdatedBy); err != nil {
			return nil, err
		}
		if decAt.Valid {
			t := decAt.Time
			s.DecidedAt = &t
		}
		s.CreatedAt = scAt.Time
		s.UpdatedAt = suAt.Time
		req.Steps = append(req.Steps, s)
	}
	return req, rows.Err()
}

func (r *pgFinanceRepo) UpdateApprovalStepAndRequest(ctx context.Context, requestID string, stepOrder int32, approverID, decision, comment, nextStatus string, nextStep int32) (*ApprovalRequest, error) {
	if _, err := r.router.masterPool.Exec(ctx,
		`UPDATE approval_steps
		 SET approver_id = $3, decision = $4, comment = $5, decided_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP, updated_by = $3
		 WHERE request_id = $1 AND step_order = $2`,
		requestID, stepOrder, approverID, decision, comment,
	); err != nil {
		return nil, err
	}
	if _, err := r.router.masterPool.Exec(ctx,
		`UPDATE approval_requests
		 SET status = $2, current_step = $3, updated_at = CURRENT_TIMESTAMP, updated_by = $4
		 WHERE id = $1`,
		requestID, nextStatus, nextStep, approverID,
	); err != nil {
		return nil, err
	}
	return r.GetApprovalRequest(ctx, requestID)
}

func (r *pgFinanceRepo) SetApprovalDelegation(ctx context.Context, requestID, delegatedTo, actor string) (*ApprovalRequest, error) {
	if _, err := r.router.masterPool.Exec(ctx,
		`UPDATE approval_requests SET delegated_to = $2, updated_at = CURRENT_TIMESTAMP, updated_by = $3 WHERE id = $1`,
		requestID, delegatedTo, actor,
	); err != nil {
		return nil, err
	}
	return r.GetApprovalRequest(ctx, requestID)
}

// --- Scenario 19: AuditLogRepository (AuditSink) on pgFinanceRepo ---

func (r *pgFinanceRepo) Record(ctx context.Context, rec AuditRecord) error {
	if rec.CompanyID == "" {
		rec.CompanyID = DefaultCompanyID
	}
	if rec.ActorID == "" {
		rec.ActorID = DefaultActorID
	}
	if rec.OccurredAt.IsZero() {
		rec.OccurredAt = time.Now().UTC()
	}
	_, err := r.router.masterPool.Exec(ctx,
		`INSERT INTO audit_logs (id, company_id, actor_id, entity_type, entity_id, action, before_json, after_json, occurred_at, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10)`,
		id.NewWithPrefix("aud_"), rec.CompanyID, rec.ActorID, rec.EntityType, rec.EntityID, rec.Action,
		string(rec.BeforeJSON), string(rec.AfterJSON), rec.OccurredAt, rec.ActorID,
	)
	return err
}

func (r *pgFinanceRepo) ListAuditLogs(ctx context.Context, entityType, entityID string) ([]AuditRecord, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT company_id, actor_id, entity_type, entity_id, action, before_json, after_json, occurred_at
		 FROM audit_logs WHERE entity_type = $1 AND entity_id = $2 ORDER BY occurred_at ASC`,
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
		var occAt pgtype.Timestamptz
		if err := rows.Scan(&rec.CompanyID, &rec.ActorID, &rec.EntityType, &rec.EntityID, &rec.Action, &beforeStr, &afterStr, &occAt); err != nil {
			return nil, err
		}
		rec.BeforeJSON = []byte(beforeStr)
		rec.AfterJSON = []byte(afterStr)
		rec.OccurredAt = occAt.Time
		res = append(res, rec)
	}
	return res, rows.Err()
}
