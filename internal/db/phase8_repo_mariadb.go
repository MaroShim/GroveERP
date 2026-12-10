package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// --- Scenario 28: PrivacyRepository on mariadbFinanceRepo ---

func (r *mariadbFinanceRepo) StorePIIRecord(ctx context.Context, rec *PIIRecord) error {
	now := time.Now()
	_, err := r.router.masterDB.ExecContext(ctx,
		`INSERT INTO pii_vault_records (id, entity_type, entity_id, field_name, ciphertext, retention_until, anonymized, created_at, created_by, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE ciphertext = VALUES(ciphertext), retention_until = VALUES(retention_until), anonymized = VALUES(anonymized), updated_at = CURRENT_TIMESTAMP, updated_by = VALUES(updated_by)`,
		rec.ID, rec.EntityType, rec.EntityID, rec.FieldName, rec.Ciphertext, rec.RetentionUntil, rec.Anonymized, now, rec.CreatedBy, now, rec.UpdatedBy,
	)
	if err != nil {
		return err
	}
	rec.CreatedAt = now
	rec.UpdatedAt = now
	return nil
}

func (r *mariadbFinanceRepo) GetPIIRecord(ctx context.Context, entityType, entityID, fieldName string) (*PIIRecord, error) {
	rec := &PIIRecord{}
	err := r.router.readDB().QueryRowContext(ctx,
		`SELECT id, entity_type, entity_id, field_name, ciphertext, retention_until, anonymized, created_at, created_by, updated_at, updated_by
		 FROM pii_vault_records WHERE entity_type = ? AND entity_id = ? AND field_name = ?`,
		entityType, entityID, fieldName,
	).Scan(&rec.ID, &rec.EntityType, &rec.EntityID, &rec.FieldName, &rec.Ciphertext, &rec.RetentionUntil, &rec.Anonymized, &rec.CreatedAt, &rec.CreatedBy, &rec.UpdatedAt, &rec.UpdatedBy)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return rec, nil
}

func (r *mariadbFinanceRepo) AnonymizeExpiredPII(ctx context.Context, asOf time.Time, actor string) (int64, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	res, err := r.router.masterDB.ExecContext(ctx,
		`UPDATE pii_vault_records
		 SET ciphertext = 'ANONYMIZED', anonymized = TRUE, updated_at = CURRENT_TIMESTAMP, updated_by = ?
		 WHERE anonymized = FALSE AND retention_until <= ?`,
		actor, asOf,
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
