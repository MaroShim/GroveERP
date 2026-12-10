package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"grove/internal/db"
	"grove/internal/id"
)

// approvalRolesForAmount returns the tiered approval chain based on monetary threshold (Scenario 17).
func approvalRolesForAmount(amount int64) []string {
	if amount <= 1_000_000 {
		return []string{"TEAM_LEAD"}
	}
	if amount <= 10_000_000 {
		return []string{"TEAM_LEAD", "DIRECTOR"}
	}
	return []string{"TEAM_LEAD", "DIRECTOR", "CFO"}
}

// SubmitForApproval creates a multi-step ApprovalRequest and records an immutable audit trail entry (Scenario 17).
func (s *Service) SubmitForApproval(ctx context.Context, docType, docID, initiatorID string, amount int64) (*db.ApprovalRequest, error) {
	if docType == "" || docID == "" || initiatorID == "" || amount <= 0 {
		return nil, errors.New("doc_type, doc_id, initiator_id, and positive amount are required")
	}
	appRepo, ok := s.financeRepo.(db.ApprovalRepository)
	if !ok {
		return nil, errors.New("finance repository does not support ApprovalRepository")
	}
	if _, err := db.TransitionDocumentStatus(db.DocDraft, db.DocPendingApproval); err != nil {
		return nil, err
	}

	roles := approvalRolesForAmount(amount)
	reqID := id.NewWithPrefix("apr_")
	req := &db.ApprovalRequest{
		ID:          reqID,
		DocType:     docType,
		DocID:       docID,
		InitiatorID: initiatorID,
		Amount:      amount,
		CurrentStep: 1,
		TotalSteps:  int32(len(roles)),
		Status:      string(db.DocPendingApproval),
		CreatedBy:   initiatorID,
		UpdatedBy:   initiatorID,
	}
	steps := make([]*db.ApprovalStep, len(roles))
	for i, role := range roles {
		steps[i] = &db.ApprovalStep{
			ID:           id.NewWithPrefix("aps_"),
			RequestID:    reqID,
			StepOrder:    int32(i + 1),
			RoleRequired: role,
			Decision:     "PENDING",
			CreatedBy:    initiatorID,
			UpdatedBy:    initiatorID,
		}
	}
	if err := appRepo.CreateApprovalRequest(ctx, req, steps); err != nil {
		return nil, err
	}
	s.emitAudit(ctx, initiatorID, "approval_request", req.ID, "SUBMIT", nil, req)
	return req, nil
}

// ApproveStep advances the current sequential approval step after enforcing SoD and role/delegation rules (Scenarios 17 & 19).
func (s *Service) ApproveStep(ctx context.Context, requestID, approverID, role, comment string) (*db.ApprovalRequest, error) {
	if requestID == "" || approverID == "" {
		return nil, errors.New("request_id and approver_id are required")
	}
	appRepo, ok := s.financeRepo.(db.ApprovalRepository)
	if !ok {
		return nil, errors.New("finance repository does not support ApprovalRepository")
	}

	req, err := appRepo.GetApprovalRequest(ctx, requestID)
	if err != nil {
		return nil, err
	}
	if req.Status != string(db.DocPendingApproval) {
		return nil, fmt.Errorf("%w: cannot approve request in status %s", db.ErrInvalidDocTransition, req.Status)
	}
	if err := db.ValidateSegregationOfDuties(req.InitiatorID, approverID); err != nil {
		return nil, err
	}

	var currStep *db.ApprovalStep
	for _, st := range req.Steps {
		if st.StepOrder == req.CurrentStep {
			currStep = st
			break
		}
	}
	if currStep == nil {
		return nil, errors.New("current approval step not found")
	}
	if currStep.RoleRequired != role && req.DelegatedTo != approverID {
		return nil, fmt.Errorf("role %q not authorized for step %d (requires %q)", role, req.CurrentStep, currStep.RoleRequired)
	}

	nextStep := req.CurrentStep + 1
	nextStatus := string(db.DocPendingApproval)
	if req.CurrentStep >= req.TotalSteps {
		st, err := db.TransitionDocumentStatus(db.DocPendingApproval, db.DocApproved)
		if err != nil {
			return nil, err
		}
		nextStatus = string(st)
		nextStep = req.TotalSteps
	}

	updated, err := appRepo.UpdateApprovalStepAndRequest(ctx, requestID, req.CurrentStep, approverID, "APPROVED", comment, nextStatus, nextStep)
	if err != nil {
		return nil, err
	}
	s.emitAudit(ctx, approverID, "approval_request", req.ID, "APPROVE_STEP", req, updated)
	return updated, nil
}

// RejectStep rejects the approval request, halting any further steps and recording an audit trail entry (Scenario 17).
func (s *Service) RejectStep(ctx context.Context, requestID, approverID, role, comment string) (*db.ApprovalRequest, error) {
	if requestID == "" || approverID == "" {
		return nil, errors.New("request_id and approver_id are required")
	}
	appRepo, ok := s.financeRepo.(db.ApprovalRepository)
	if !ok {
		return nil, errors.New("finance repository does not support ApprovalRepository")
	}

	req, err := appRepo.GetApprovalRequest(ctx, requestID)
	if err != nil {
		return nil, err
	}
	if req.Status != string(db.DocPendingApproval) {
		return nil, fmt.Errorf("%w: cannot reject request in status %s", db.ErrInvalidDocTransition, req.Status)
	}
	if err := db.ValidateSegregationOfDuties(req.InitiatorID, approverID); err != nil {
		return nil, err
	}
	nextStatus, err := db.TransitionDocumentStatus(db.DocPendingApproval, db.DocRejected)
	if err != nil {
		return nil, err
	}

	updated, err := appRepo.UpdateApprovalStepAndRequest(ctx, requestID, req.CurrentStep, approverID, "REJECTED", comment, string(nextStatus), req.CurrentStep)
	if err != nil {
		return nil, err
	}
	s.emitAudit(ctx, approverID, "approval_request", req.ID, "REJECT_STEP", req, updated)
	return updated, nil
}

// DelegateApproval delegates approval authority to toActor (excluding the initiator per SoD) (Scenario 17).
func (s *Service) DelegateApproval(ctx context.Context, requestID, fromActor, toActor string) (*db.ApprovalRequest, error) {
	if requestID == "" || fromActor == "" || toActor == "" {
		return nil, errors.New("request_id, from_actor, and to_actor are required")
	}
	appRepo, ok := s.financeRepo.(db.ApprovalRepository)
	if !ok {
		return nil, errors.New("finance repository does not support ApprovalRepository")
	}
	req, err := appRepo.GetApprovalRequest(ctx, requestID)
	if err != nil {
		return nil, err
	}
	if err := db.ValidateSegregationOfDuties(req.InitiatorID, toActor); err != nil {
		return nil, err
	}
	updated, err := appRepo.SetApprovalDelegation(ctx, requestID, toActor, fromActor)
	if err != nil {
		return nil, err
	}
	s.emitAudit(ctx, fromActor, "approval_request", req.ID, "DELEGATE", req, updated)
	return updated, nil
}

func (s *Service) emitAudit(ctx context.Context, actor, entityType, entityID, action string, beforeVal, afterVal any) {
	sink, ok := s.financeRepo.(db.AuditLogRepository)
	if !ok {
		return
	}
	var beforeBytes, afterBytes []byte
	if beforeVal != nil {
		beforeBytes, _ = json.Marshal(beforeVal)
	}
	if afterVal != nil {
		afterBytes, _ = json.Marshal(afterVal)
	}
	_ = sink.Record(ctx, db.AuditRecord{
		CompanyID:  db.ScopeFromContext(ctx).CompanyID,
		ActorID:    actor,
		EntityType: entityType,
		EntityID:   entityID,
		Action:     action,
		BeforeJSON: beforeBytes,
		AfterJSON:  afterBytes,
		OccurredAt: time.Now().UTC(),
	})
}
