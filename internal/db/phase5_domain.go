package db

import "time"

// ApprovalRequest represents a multi-step approval workflow instance (Scenario 17).
type ApprovalRequest struct {
	ID          string          `json:"id"`
	DocType     string          `json:"doc_type"`
	DocID       string          `json:"doc_id"`
	InitiatorID string          `json:"initiator_id"`
	Amount      int64           `json:"amount"`
	CurrentStep int32           `json:"current_step"`
	TotalSteps  int32           `json:"total_steps"`
	Status      string          `json:"status"` // "PENDING_APPROVAL", "APPROVED", "REJECTED"
	DelegatedTo string          `json:"delegated_to,omitempty"`
	Steps       []*ApprovalStep `json:"steps,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
	CreatedBy   string          `json:"created_by"`
	UpdatedAt   time.Time       `json:"updated_at"`
	UpdatedBy   string          `json:"updated_by"`
}

// ApprovalStep represents a single sequential approver step inside an ApprovalRequest.
type ApprovalStep struct {
	ID           string     `json:"id"`
	RequestID    string     `json:"request_id"`
	StepOrder    int32      `json:"step_order"`
	RoleRequired string     `json:"role_required"`
	ApproverID   string     `json:"approver_id,omitempty"`
	Decision     string     `json:"decision"` // "PENDING", "APPROVED", "REJECTED"
	Comment      string     `json:"comment,omitempty"`
	DecidedAt    *time.Time `json:"decided_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	CreatedBy    string     `json:"created_by"`
	UpdatedAt    time.Time  `json:"updated_at"`
	UpdatedBy    string     `json:"updated_by"`
}
