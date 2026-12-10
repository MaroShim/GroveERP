package db

import "time"

// PIIRecord stores an AES-GCM encrypted sensitive field with retention expiry (Scenario 28).
type PIIRecord struct {
	ID             string    `json:"id"`
	EntityType     string    `json:"entity_type"`
	EntityID       string    `json:"entity_id"`
	FieldName      string    `json:"field_name"`
	Ciphertext     string    `json:"ciphertext"`
	RetentionUntil time.Time `json:"retention_until"`
	Anonymized     bool      `json:"anonymized"`
	CreatedAt      time.Time `json:"created_at"`
	CreatedBy      string    `json:"created_by"`
	UpdatedAt      time.Time `json:"updated_at"`
	UpdatedBy      string    `json:"updated_by"`
}
