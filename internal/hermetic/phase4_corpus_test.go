package hermetic

import (
	"context"
	"errors"
	"testing"

	"grove/internal/db"
)

// Scenario 14 (Multi-Currency): Realized & Unrealized FX Gain/Loss
func TestPhase4_Scenario14_MultiCurrencyFXGainLoss(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	// 1. Realized FX Gain: $1,000 booked @ 1,300 KRW (1,300,000), settled @ 1,350 KRW (1,350,000) -> +50,000 Gain (7010)
	open1, _, err := h.Billing.RecordFXInvoice(ctx, "comp_default", "inv_fx_1", "USD", 1000, 1300_000000, "fx_op")
	if err != nil || open1.BookedBaseAmount != 1300000 {
		t.Fatalf("RecordFXInvoice failed: err=%v open=%+v", err, open1)
	}
	jeSettle, diff1, err := h.Billing.SettleFXInvoice(ctx, open1.ID, 1350_000000, "fx_op")
	if err != nil || diff1 != 50000 || jeSettle.TotalAmount != 1350000 {
		t.Fatalf("SettleFXInvoice gain failed: err=%v diff=%d je=%+v", err, diff1, jeSettle)
	}
	// Settling twice must fail
	if _, _, err := h.Billing.SettleFXInvoice(ctx, open1.ID, 1350_000000, "fx_op"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on duplicate settle, got %v", err)
	}

	// 2. Realized FX Loss: $1,000 booked @ 1,350 KRW, settled @ 1,310 KRW -> -40,000 Loss (6030)
	open2, _, _ := h.Billing.RecordFXInvoice(ctx, "comp_default", "inv_fx_2", "USD", 1000, 1350_000000, "fx_op")
	_, diff2, err := h.Billing.SettleFXInvoice(ctx, open2.ID, 1310_000000, "fx_op")
	if err != nil || diff2 != -40000 {
		t.Fatalf("SettleFXInvoice loss failed: err=%v diff=%d", err, diff2)
	}

	// 3. Month-End Unrealized Revaluation on open $2,000 @ 1,300 -> closing 1,320 -> +40,000 (7015)
	_, _, _ = h.Billing.RecordFXInvoice(ctx, "comp_default", "inv_fx_3", "USD", 2000, 1300_000000, "fx_op")
	jes, netUnreal, err := h.Billing.RevalueOpenFXItems(ctx, "comp_default", "USD", 1320_000000, "fx_op")
	if err != nil || len(jes) != 1 || netUnreal != 40000 {
		t.Fatalf("RevalueOpenFXItems failed: err=%v len=%d net=%d", err, len(jes), netUnreal)
	}
}

// Scenario 15 (Multi-Company): Intercompany Bilateral Postings & Consolidation Elimination
func TestPhase4_Scenario15_IntercompanyConsolidation(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	// Boundary: same company rejected
	if _, err := h.Billing.PostIntercompanyTrade(ctx, "comp_a", "comp_a", 100000, "ic_op"); err == nil {
		t.Fatal("expected error for same-company intercompany trade")
	}

	ic, err := h.Billing.PostIntercompanyTrade(ctx, "comp_kr", "comp_us", 500000, "ic_op")
	if err != nil || ic.SellerJournalID == "" || ic.BuyerJournalID == "" {
		t.Fatalf("PostIntercompanyTrade failed: err=%v ic=%+v", err, ic)
	}

	report, err := h.Billing.ConsolidateGroupStatements(ctx)
	if err != nil {
		t.Fatalf("ConsolidateGroupStatements failed: %v", err)
	}
	if report.EliminatedAmount != 500000 || report.NetIntercompanyAR != 0 || report.NetIntercompanyAP != 0 || report.NetIntercompanyRevenue != 0 || report.NetIntercompanyCost != 0 {
		t.Fatalf("intercompany elimination incomplete: %+v", report)
	}
}

// Scenario 16 (Budgeting): Department/Account Budget Control & Budget vs Actual
func TestPhase4_Scenario16_BudgetControlAndEnforcement(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	if _, err := h.Billing.AllocateDepartmentBudget(ctx, "dept_tech", "6001", "2026-12", 100000, "cfo"); err != nil {
		t.Fatalf("AllocateDepartmentBudget failed: %v", err)
	}

	// Commit 70,000 -> succeeds (remaining 30,000)
	b1, je1, err := h.Billing.CommitBudgetExpense(ctx, "dept_tech", "6001", "2026-12", 70000, "KTX travel", "emp_1")
	if err != nil || b1.SpentAmount != 70000 || je1 == nil {
		t.Fatalf("CommitBudgetExpense(70000) failed: err=%v b=%+v", err, b1)
	}

	// Attempt 40,000 (70k + 40k > 100k) -> blocked with ErrBudgetExceeded!
	if _, _, err := h.Billing.CommitBudgetExpense(ctx, "dept_tech", "6001", "2026-12", 40000, "Over budget", "emp_1"); !errors.Is(err, db.ErrBudgetExceeded) {
		t.Fatalf("expected ErrBudgetExceeded, got %v", err)
	}

	// Exact remaining 30,000 -> succeeds (100,000 / 100,000)
	b2, _, err := h.Billing.CommitBudgetExpense(ctx, "dept_tech", "6001", "2026-12", 30000, "Exact fit", "emp_1")
	if err != nil || b2.SpentAmount != 100000 {
		t.Fatalf("CommitBudgetExpense(30000) failed: err=%v b=%+v", err, b2)
	}
}
