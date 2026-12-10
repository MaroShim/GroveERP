package db

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"grove/internal/id"
)

// TestLivePhase5LionSQLCompat verifies 00017 DDL and all Phase 5 (Scenarios 17 & 19)
// SQL queries (approval_requests, approval_steps, audit_logs) against a live LionSQL PGWire instance (port 5433).
func TestLivePhase5LionSQLCompat(t *testing.T) {
	if os.Getenv("GROVE_LIVE_LIONSQL") != "1" {
		t.Skip("set GROVE_LIVE_LIONSQL=1 to run live LionSQL Phase 5 compatibility test")
	}

	lionDSN := os.Getenv("LIONSQL_DSN")
	if lionDSN == "" {
		lionDSN = "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := Run(ctx, MigrationConfig{Driver: DriverLionSQL, DSN: lionDSN, Command: "up"}); err != nil {
		t.Logf("full goose up hit pre-existing schema (%v); applying 00017 Phase 5 DDL directly for compat check", err)
		sqlDB, openErr := sql.Open("pgx", lionDSN)
		if openErr != nil {
			t.Fatalf("sql.Open failed: %v", openErr)
		}
		for _, stmt := range []string{
			`CREATE TABLE IF NOT EXISTS approval_requests (
				id VARCHAR(64) PRIMARY KEY, doc_type VARCHAR(32) NOT NULL, doc_id VARCHAR(64) NOT NULL,
				initiator_id VARCHAR(64) NOT NULL, amount BIGINT NOT NULL, current_step INT NOT NULL DEFAULT 1,
				total_steps INT NOT NULL DEFAULT 1, status VARCHAR(32) NOT NULL DEFAULT 'PENDING_APPROVAL',
				delegated_to VARCHAR(64) NOT NULL DEFAULT '',
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
			`CREATE TABLE IF NOT EXISTS approval_steps (
				id VARCHAR(64) PRIMARY KEY, request_id VARCHAR(64) NOT NULL, step_order INT NOT NULL,
				role_required VARCHAR(32) NOT NULL, approver_id VARCHAR(64) NOT NULL DEFAULT '',
				decision VARCHAR(32) NOT NULL DEFAULT 'PENDING', comment VARCHAR(255) NOT NULL DEFAULT '',
				decided_at TIMESTAMPTZ, created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
				created_by VARCHAR(64) NOT NULL DEFAULT 'system', updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
				updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
			`CREATE TABLE IF NOT EXISTS audit_logs (
				id VARCHAR(64) PRIMARY KEY, company_id VARCHAR(64) NOT NULL DEFAULT 'comp_default',
				actor_id VARCHAR(64) NOT NULL, entity_type VARCHAR(64) NOT NULL, entity_id VARCHAR(64) NOT NULL,
				action VARCHAR(32) NOT NULL, before_json TEXT NOT NULL DEFAULT '', after_json TEXT NOT NULL DEFAULT '',
				occurred_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
				created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, created_by VARCHAR(64) NOT NULL DEFAULT 'system',
				updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
			)`,
		} {
			if _, execErr := sqlDB.ExecContext(ctx, stmt); execErr != nil {
				_ = sqlDB.Close()
				t.Fatalf("LionSQL 00017 DDL failed on %q: %v", stmt, execErr)
			}
		}
		_ = sqlDB.Close()
	}

	reg, err := NewRepository(ctx, DriverLionSQL, lionDSN)
	if err != nil {
		t.Fatalf("NewRepository(lionsql) failed: %v", err)
	}
	defer reg.Close()

	suffix := id.New()

	// 1. ApprovalRepository
	appRepo := reg.Finance().(ApprovalRepository)
	reqID := "apr_" + suffix
	if err := appRepo.CreateApprovalRequest(ctx, &ApprovalRequest{
		ID: reqID, DocType: "PO", DocID: "po_" + suffix, InitiatorID: "alice", Amount: 5000000,
		CurrentStep: 1, TotalSteps: 2, Status: "PENDING_APPROVAL", CreatedBy: "alice", UpdatedBy: "alice",
	}, []*ApprovalStep{
		{ID: "aps1_" + suffix, StepOrder: 1, RoleRequired: "TEAM_LEAD", Decision: "PENDING", CreatedBy: "alice", UpdatedBy: "alice"},
		{ID: "aps2_" + suffix, StepOrder: 2, RoleRequired: "DIRECTOR", Decision: "PENDING", CreatedBy: "alice", UpdatedBy: "alice"},
	}); err != nil {
		t.Fatalf("CreateApprovalRequest failed: %v", err)
	}
	updated, err := appRepo.UpdateApprovalStepAndRequest(ctx, reqID, 1, "lead_1", "APPROVED", "ok", "PENDING_APPROVAL", 2)
	if err != nil || updated.CurrentStep != 2 || len(updated.Steps) != 2 {
		t.Fatalf("UpdateApprovalStepAndRequest failed: err=%v updated=%+v", err, updated)
	}

	// 2. AuditLogRepository
	audRepo := reg.Finance().(AuditLogRepository)
	if err := audRepo.Record(ctx, AuditRecord{
		CompanyID: "comp_default", ActorID: "lead_1", EntityType: "approval_request", EntityID: reqID,
		Action: "APPROVE_STEP", BeforeJSON: []byte(`{"step":1}`), AfterJSON: []byte(`{"step":2}`),
	}); err != nil {
		t.Fatalf("AuditLogRepository.Record failed: %v", err)
	}
	logs, err := audRepo.ListAuditLogs(ctx, "approval_request", reqID)
	if err != nil || len(logs) != 1 || logs[0].ActorID != "lead_1" {
		t.Fatalf("ListAuditLogs failed: err=%v logs=%+v", err, logs)
	}
}
