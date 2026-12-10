package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// --- Scenario 28: PrivacyRepository on pgFinanceRepo ---

func (r *pgFinanceRepo) StorePIIRecord(ctx context.Context, rec *PIIRecord) error {
	var retAt, cAt, uAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO pii_vault_records (id, entity_type, entity_id, field_name, ciphertext, retention_until, anonymized, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		 ON CONFLICT (entity_type, entity_id, field_name)
		 DO UPDATE SET ciphertext = EXCLUDED.ciphertext, retention_until = EXCLUDED.retention_until, anonymized = EXCLUDED.anonymized, updated_at = CURRENT_TIMESTAMP, updated_by = EXCLUDED.updated_by
		 RETURNING id, retention_until, created_at, updated_at`,
		rec.ID, rec.EntityType, rec.EntityID, rec.FieldName, rec.Ciphertext, rec.RetentionUntil, rec.Anonymized, rec.CreatedBy, rec.UpdatedBy,
	).Scan(&rec.ID, &retAt, &cAt, &uAt)
	if err != nil {
		return err
	}
	rec.RetentionUntil = retAt.Time
	rec.CreatedAt = cAt.Time
	rec.UpdatedAt = uAt.Time
	return nil
}

func (r *pgFinanceRepo) GetPIIRecord(ctx context.Context, entityType, entityID, fieldName string) (*PIIRecord, error) {
	rec := &PIIRecord{}
	var retAt, cAt, uAt pgtype.Timestamptz
	err := r.router.readPool().QueryRow(ctx,
		`SELECT id, entity_type, entity_id, field_name, ciphertext, retention_until, anonymized, created_at, created_by, updated_at, updated_by
		 FROM pii_vault_records WHERE entity_type = $1 AND entity_id = $2 AND field_name = $3`,
		entityType, entityID, fieldName,
	).Scan(&rec.ID, &rec.EntityType, &rec.EntityID, &rec.FieldName, &rec.Ciphertext, &retAt, &rec.Anonymized, &cAt, &rec.CreatedBy, &uAt, &rec.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rec.RetentionUntil = retAt.Time
	rec.CreatedAt = cAt.Time
	rec.UpdatedAt = uAt.Time
	return rec, nil
}

func (r *pgFinanceRepo) AnonymizeExpiredPII(ctx context.Context, asOf time.Time, actor string) (int64, error) {
	if actor == "" {
		actor = DefaultActorID
	}
	tag, err := r.router.masterPool.Exec(ctx,
		`UPDATE pii_vault_records
		 SET ciphertext = 'ANONYMIZED', anonymized = TRUE, updated_at = CURRENT_TIMESTAMP, updated_by = $2
		 WHERE anonymized = FALSE AND retention_until <= $1`,
		asOf, actor,
	)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
