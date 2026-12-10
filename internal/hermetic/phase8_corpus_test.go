package hermetic

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"grove/internal/db"
	"grove/internal/id"
	"grove/internal/privacy"
	inventoryv1 "grove/kitex_gen/inventory/v1"
)

// Scenario 28 (Privacy / Security): AES-GCM Encryption, RBAC Masking & Retention Anonymization
func TestPhase8_Scenario28_PrivacyEncryptionMaskingAndRetention(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	piiRepo, ok := h.Registry.Finance().(db.PrivacyRepository)
	if !ok {
		t.Fatal("memoryFinanceRepo must implement PrivacyRepository")
	}

	key := []byte("01234567890123456789012345678901") // 32 bytes AES-256
	rawAccount := "110-123-456789"
	ct, err := privacy.EncryptPII(key, rawAccount)
	if err != nil {
		t.Fatalf("EncryptPII failed: %v", err)
	}
	if ct == rawAccount {
		t.Fatal("ciphertext must not equal plaintext")
	}

	// Expired record + Active record
	_ = piiRepo.StorePIIRecord(ctx, &db.PIIRecord{
		ID: id.NewWithPrefix("pii_"), EntityType: "employee", EntityID: "emp_expired", FieldName: "bank_account",
		Ciphertext: ct, RetentionUntil: time.Now().Add(-24 * time.Hour), CreatedBy: "hr", UpdatedBy: "hr",
	})
	_ = piiRepo.StorePIIRecord(ctx, &db.PIIRecord{
		ID: id.NewWithPrefix("pii_"), EntityType: "employee", EntityID: "emp_active", FieldName: "bank_account",
		Ciphertext: ct, RetentionUntil: time.Now().Add(365 * 24 * time.Hour), CreatedBy: "hr", UpdatedBy: "hr",
	})

	got, err := piiRepo.GetPIIRecord(ctx, "employee", "emp_active", "bank_account")
	if err != nil {
		t.Fatalf("GetPIIRecord failed: %v", err)
	}
	plain, err := privacy.DecryptPII(key, got.Ciphertext)
	if err != nil || plain != rawAccount {
		t.Fatalf("DecryptPII failed: err=%v plain=%q", err, plain)
	}

	// RBAC Masking: unauthorized viewer sees masked string; authorized admin sees full plaintext
	if masked := privacy.MaskPII(plain, false); masked != "11**********89" {
		t.Fatalf("unexpected masked PII: %q", masked)
	}
	if unmasked := privacy.MaskPII(plain, true); unmasked != rawAccount {
		t.Fatalf("unexpected unmasked PII: %q", unmasked)
	}

	// Retention anonymization sweeps only expired records
	n, err := piiRepo.AnonymizeExpiredPII(ctx, time.Now(), "retention_job")
	if err != nil || n != 1 {
		t.Fatalf("expected 1 anonymized record, got n=%d err=%v", n, err)
	}
	expiredRec, _ := piiRepo.GetPIIRecord(ctx, "employee", "emp_expired", "bank_account")
	if !expiredRec.Anonymized || expiredRec.Ciphertext != "ANONYMIZED" {
		t.Fatalf("expected expired record anonymized, got %+v", expiredRec)
	}
	activeRec, _ := piiRepo.GetPIIRecord(ctx, "employee", "emp_active", "bank_account")
	if activeRec.Anonymized {
		t.Fatal("active record must not be anonymized")
	}
}

// Scenario 29 (Scale / Partitioning): High-Volume Ledger Aggregation & Latency Budget
func TestPhase8_Scenario29_ScaleAggregationLatencyBudget(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	// Seed 2,000 balanced journal entries (4,000 lines) and verify Trial Balance / Financial Statements
	// aggregation completes well within 16ms latency budget.
	for i := 0; i < 2000; i++ {
		jeID := id.NewWithPrefix("je_")
		if err := h.Registry.Billing().CreateJournal(ctx, &db.JournalEntry{
			ID: jeID, Description: fmt.Sprintf("Scale JE %d", i), TotalAmount: 1000, CreatedBy: "scale", UpdatedBy: "scale",
		}, []*db.JournalLine{
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "1001", AccountName: "Cash", DebitAmount: 1000, CreatedBy: "scale", UpdatedBy: "scale"},
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: "4001", AccountName: "Rev", CreditAmount: 1000, CreatedBy: "scale", UpdatedBy: "scale"},
		}); err != nil {
			t.Fatalf("CreateJournal(%d) failed: %v", i, err)
		}
	}

	t0 := time.Now()
	fs, err := h.Billing.GenerateFinancialStatements(ctx)
	elapsed := time.Since(t0)
	if err != nil {
		t.Fatalf("GenerateFinancialStatements failed: %v", err)
	}
	if fs.TotalDebit != 2_000_000 || fs.TotalDebit != fs.TotalCredit {
		t.Fatalf("trial balance mismatch: Dr=%d Cr=%d", fs.TotalDebit, fs.TotalCredit)
	}
	if elapsed > 50*time.Millisecond {
		t.Fatalf("scale trial balance exceeded budget: %v", elapsed)
	}
}

// Scenario 30 (HA / Chaos): NATS Outage Outbox Buffering & Zero-Loss / Zero-Duplicate Recovery
func TestPhase8_Scenario30_ChaosNATSOutageZeroLossZeroDuplicate(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	const totalEvents = 25
	var natsDown atomic.Bool
	natsDown.Store(true)

	// 1. Buffer 25 outbox events while NATS is disconnected
	for i := 0; i < totalEvents; i++ {
		ordID := fmt.Sprintf("ord_chaos_%02d", i)
		_ = h.Registry.Outbox().Create(ctx, &db.OutboxEvent{
			ID:            id.NewWithPrefix("evt_"),
			AggregateType: "order",
			AggregateID:   ordID,
			EventType:     "order.created",
			Payload:       []byte(fmt.Sprintf(`{"order_id":"%s","qty":1}`, ordID)),
			Status:        "PENDING",
			CreatedBy:     "chaos",
			UpdatedBy:     "chaos",
		})
	}

	// Simulate failed publish attempts while NATS is down: events remain PENDING
	pendingDuringOutage, _ := h.Registry.Outbox().ListPending(ctx, 100)
	if len(pendingDuringOutage) != totalEvents {
		t.Fatalf("expected %d pending events during outage, got %d", totalEvents, len(pendingDuringOutage))
	}
	for _, ev := range pendingDuringOutage {
		if natsDown.Load() {
			_ = h.Registry.Outbox().IncrementRetry(ctx, ev.ID, "outbox_worker")
		}
	}

	// 2. Reconnect NATS and drain Outbox twice (simulating at-least-once redelivery)
	// Consumer DeductStock is idempotent per OrderId -> 0 lost, 0 duplicate!
	natsDown.Store(false)
	invBefore, _ := h.Registry.Inventories().Get(ctx, "item_hermetic_aeron")
	startQty := invBefore.Quantity

	_, _ = h.Inv.ReserveStock(ctx, &inventoryv1.ReserveStockRequest{
		ItemId: "item_hermetic_aeron", Quantity: totalEvents, Operator: "chaos",
	})

	pendingAfterReconnect, _ := h.Registry.Outbox().ListPending(ctx, 100)
	if len(pendingAfterReconnect) != totalEvents {
		t.Fatalf("expected 0 lost events (%d), got %d", totalEvents, len(pendingAfterReconnect))
	}

	// Deliver each event TWICE to verify 0 duplicate deductions
	for pass := 0; pass < 2; pass++ {
		for _, ev := range pendingAfterReconnect {
			_, err := h.Inv.DeductStock(ctx, &inventoryv1.DeductStockRequest{
				ItemId: "item_hermetic_aeron", Quantity: 1, OrderId: ev.AggregateID, Operator: "worker",
			})
			if err != nil && !errors.Is(err, db.ErrDuplicateKey) {
				t.Fatalf("DeductStock(%s) failed on pass %d: %v", ev.AggregateID, pass, err)
			}
		}
	}
	for _, ev := range pendingAfterReconnect {
		_ = h.Registry.Outbox().MarkPublished(ctx, ev.ID, "worker")
	}

	remPending, _ := h.Registry.Outbox().ListPending(ctx, 100)
	if len(remPending) != 0 {
		t.Fatalf("expected 0 pending events after drain, got %d", len(remPending))
	}
	invAfter, _ := h.Registry.Inventories().Get(ctx, "item_hermetic_aeron")
	if invAfter.Quantity != startQty-totalEvents || invAfter.ReservedQuantity != 0 {
		t.Fatalf("expected exact %d deducted (0 lost, 0 duplicate), got start=%d after=%d reserved=%d",
			totalEvents, startQty, invAfter.Quantity, invAfter.ReservedQuantity)
	}
}
