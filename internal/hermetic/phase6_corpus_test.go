package hermetic

import (
	"context"
	"errors"
	"testing"

	"grove/internal/db"
	"grove/internal/id"
)

// Scenario 21 (Costing): Standard Cost & PPV / Usage Variance
func TestPhase6_Scenario21_StandardCostVariance(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	// Std: 100 units @ 1,000 = 100,000; Actual: 105 units @ 1,100 = 115,500
	// PPV = (1100 - 1000) * 105 = +10,500; UsageVar = (105 - 100) * 1000 = +5,000
	ppv, usageVar, je, err := h.Billing.PostStandardCostVariance(ctx, "item_std_1", 1000, 1100, 100, 105, "cost_acct")
	if err != nil {
		t.Fatalf("PostStandardCostVariance failed: %v", err)
	}
	if ppv != 10500 || usageVar != 5000 || je.TotalAmount != 115500 {
		t.Fatalf("unexpected variance: ppv=%d usage=%d total=%d", ppv, usageVar, je.TotalAmount)
	}
}

// Scenario 22 (Manufacturing): Work Center Routing & CRP Capacity Guard
func TestPhase6_Scenario22_WorkCenterCRPCapacity(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	ops := h.Registry.Finance().(db.EnterpriseOpsRepository)
	_ = ops.UpsertWorkCenter(ctx, &db.WorkCenter{
		ID: id.NewWithPrefix("wc_"), Code: "WC-CNC-1", Name: "CNC Line 1",
		ScheduleDate: "2026-12-10", DailyCapacityMins: 480, CreatedBy: "mfg", UpdatedBy: "mfg",
	})

	wc, err := h.Inv.ScheduleWorkCenterOperation(ctx, ops, "WC-CNC-1", "2026-12-10", 300, "planner")
	if err != nil || wc.ScheduledMins != 300 {
		t.Fatalf("ScheduleWorkCenterOperation(300) failed: err=%v wc=%+v", err, wc)
	}
	// Exceeding 480 daily capacity (300 + 200 > 480) -> ErrCapacityExceeded
	if _, err := h.Inv.ScheduleWorkCenterOperation(ctx, ops, "WC-CNC-1", "2026-12-10", 200, "planner"); !errors.Is(err, db.ErrCapacityExceeded) {
		t.Fatalf("expected ErrCapacityExceeded, got %v", err)
	}
}

// Scenario 23 (Project / WBS): Percentage-of-Completion (POC) Revenue Recognition
func TestPhase6_Scenario23_WBSAndPOCRevenue(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	proj, err := h.Billing.CreateWBSProject(ctx, "WBS-2026-01", "ERP Rollout", 10_000_000, 8_000_000, "pm")
	if err != nil {
		t.Fatalf("CreateWBSProject failed: %v", err)
	}
	// Incur 2,000,000 of 8,000,000 (25% POC) -> recognize 2,500,000 revenue
	updated, je, err := h.Billing.RecordWBSCostAndRecognizePOC(ctx, proj, 2_000_000, "pm")
	if err != nil {
		t.Fatalf("RecordWBSCostAndRecognizePOC failed: %v", err)
	}
	if updated.RecognizedRevenue != 2_500_000 || je.TotalAmount != 2_500_000 {
		t.Fatalf("expected 2,500,000 POC revenue, got rev=%d je=%+v", updated.RecognizedRevenue, je)
	}
}

// Scenario 24 (Quality QMS): Quarantine Hold, Pass to Available & Fail Scrap Loss
func TestPhase6_Scenario24_QMSQuarantineAndDisposition(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	ops := h.Registry.Finance().(db.EnterpriseOpsRepository)
	invBefore, _ := h.Registry.Inventories().Get(ctx, "item_hermetic_aeron")
	beforeAvail := invBefore.AvailableQuantity

	// Quarantine 10 units -> sellable inventory MUST NOT increase yet
	qi1, err := h.Inv.CreateQuarantineInspection(ctx, ops, "IQC", "item_hermetic_aeron", "wh_default", 10, "qc")
	if err != nil || qi1.Status != "QUARANTINE" {
		t.Fatalf("CreateQuarantineInspection failed: err=%v qi=%+v", err, qi1)
	}
	invDuring, _ := h.Registry.Inventories().Get(ctx, "item_hermetic_aeron")
	if invDuring.AvailableQuantity != beforeAvail {
		t.Fatalf("quarantine must not add to sellable stock: before=%d during=%d", beforeAvail, invDuring.AvailableQuantity)
	}

	// Pass -> restocks +10 into AVAILABLE
	qiPass, _, err := h.Inv.CompleteQualityInspection(ctx, ops, qi1.ID, true, 10000, "qc")
	if err != nil || qiPass.Status != "PASSED" || qiPass.Disposition != "AVAILABLE" {
		t.Fatalf("CompleteQualityInspection(PASS) failed: err=%v qi=%+v", err, qiPass)
	}
	invAfterPass, _ := h.Registry.Inventories().Get(ctx, "item_hermetic_aeron")
	if invAfterPass.AvailableQuantity != beforeAvail+10 {
		t.Fatalf("expected +10 after QMS pass, got %d", invAfterPass.AvailableQuantity)
	}

	// Fail 4 units @ 10,000 -> SCRAP loss journal 40,000 (Dr. 5020 / Cr. 1200)
	qi2, _ := h.Inv.CreateQuarantineInspection(ctx, ops, "IQC", "item_hermetic_aeron", "wh_default", 4, "qc")
	qiFail, jeScrap, err := h.Inv.CompleteQualityInspection(ctx, ops, qi2.ID, false, 10000, "qc")
	if err != nil || qiFail.Status != "FAILED" || jeScrap == nil || jeScrap.TotalAmount != 40000 {
		t.Fatalf("CompleteQualityInspection(FAIL) failed: err=%v qi=%+v je=%+v", err, qiFail, jeScrap)
	}
}

// Scenario 25 (Recurring Billing): Annual Subscription & Monthly Deferred Revenue Amortization
func TestPhase6_Scenario25_SubscriptionDeferredRevenue(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	sub, jeInit, err := h.Billing.CreateAnnualSubscription(ctx, "cust_hermetic_corp", 1_200_000, 12, "billing")
	if err != nil || sub.DeferredBalance != 1_200_000 || jeInit.Lines[1].AccountCode != "2300" {
		t.Fatalf("CreateAnnualSubscription failed: err=%v sub=%+v", err, sub)
	}

	// Recognize 1st month -> 100,000 revenue, 1,100,000 deferred remaining
	sub1, jeRec, err := h.Billing.RecognizeMonthlyDeferredRevenue(ctx, sub.ID, "billing")
	if err != nil || sub1.RecognizedMonths != 1 || sub1.DeferredBalance != 1_100_000 || jeRec.TotalAmount != 100_000 {
		t.Fatalf("RecognizeMonthlyDeferredRevenue failed: err=%v sub=%+v je=%+v", err, sub1, jeRec)
	}
}
