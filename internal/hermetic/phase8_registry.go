package hermetic

import (
	"context"
	"time"

	"grove/internal/db"
)

// --- Scenario 28: PrivacyRepository on memoryFinanceRepo ---

func piiKey(entityType, entityID, fieldName string) string {
	return entityType + "|" + entityID + "|" + fieldName
}

func (r *memoryFinanceRepo) StorePIIRecord(ctx context.Context, rec *db.PIIRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.piiRecords == nil {
		r.piiRecords = make(map[string]*db.PIIRecord)
	}
	now := time.Now()
	rec.CreatedAt = now
	rec.UpdatedAt = now
	cp := *rec
	r.piiRecords[piiKey(rec.EntityType, rec.EntityID, rec.FieldName)] = &cp
	return nil
}

func (r *memoryFinanceRepo) GetPIIRecord(ctx context.Context, entityType, entityID, fieldName string) (*db.PIIRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.piiRecords == nil {
		return nil, db.ErrNotFound
	}
	rec, ok := r.piiRecords[piiKey(entityType, entityID, fieldName)]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *rec
	return &cp, nil
}

func (r *memoryFinanceRepo) AnonymizeExpiredPII(ctx context.Context, asOf time.Time, actor string) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var count int64
	now := time.Now()
	for _, rec := range r.piiRecords {
		if !rec.Anonymized && !rec.RetentionUntil.After(asOf) {
			rec.Ciphertext = "ANONYMIZED"
			rec.Anonymized = true
			rec.UpdatedAt = now
			rec.UpdatedBy = actor
			count++
		}
	}
	return count, nil
}
