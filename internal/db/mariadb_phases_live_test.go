package db

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestLiveMariaDBPhases2To8AndKRLabor(t *testing.T) {
	if os.Getenv("GROVE_LIVE_MARIADB") != "1" {
		t.Skip("set GROVE_LIVE_MARIADB=1 to run live MariaDB Phase 2-8 & KRLabor tests")
	}

	dsn := os.Getenv("MARIADB_DSN")
	if dsn == "" {
		dsn = "root:rootpassword@tcp(127.0.0.1:3306)/grove_db?parseTime=true&multiStatements=true"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := Run(ctx, MigrationConfig{
		Driver:  DriverMariaDB,
		DSN:     dsn,
		Command: "up",
	}); err != nil {
		t.Fatalf("mariadb migrations up failed: %v", err)
	}

	reg, err := NewRepository(ctx, DriverMariaDB, dsn)
	if err != nil {
		t.Fatalf("NewRepository(MariaDB) failed: %v", err)
	}
	defer reg.Close()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	// Phase 2: Period Lock + Trial Balance
	periodRepo := reg.Finance().(*mariadbFinanceRepo)
	if _, err := periodRepo.OpenPeriod(ctx, "comp_maria", "2026-12", "tester"); err != nil {
		t.Fatalf("Phase 2 OpenPeriod failed: %v", err)
	}
	if closed, err := periodRepo.IsPeriodClosed(ctx, "comp_maria", "2026-12"); err != nil || closed {
		t.Fatalf("Phase 2 IsPeriodClosed expected false, got closed=%v err=%v", closed, err)
	}
	if _, err := reg.Billing().(*mariadbBillingRepo).GetTrialBalance(ctx); err != nil {
		t.Fatalf("Phase 2 GetTrialBalance failed: %v", err)
	}

	// Phase 3: BOM, Work Order, Fixed Asset, Inventory Lot
	procRepo := reg.Procurement().(*mariadbProcurementRepo)
	bomID := "bom_maria_" + suffix
	if err := procRepo.CreateBOM(ctx, &BOMHeader{
		ID:            bomID,
		ProductItemID: "prod_maria_" + suffix,
		Version:       "1",
		Status:        "ACTIVE",
		CreatedBy:     "tester",
		UpdatedBy:     "tester",
	}, []*BOMLine{{
		ID:              "boml_maria_" + suffix,
		BOMID:           bomID,
		ComponentItemID: "comp_maria_" + suffix,
		QuantityPerUnit: 2,
		CreatedBy:       "tester",
	}}); err != nil {
		t.Fatalf("Phase 3 CreateBOM failed: %v", err)
	}
	if err := procRepo.CreateWorkOrder(ctx, &WorkOrder{
		ID:            "wo_maria_" + suffix,
		WONumber:      "WO-M-" + suffix,
		ProductItemID: "prod_maria_" + suffix,
		BOMID:         bomID,
		PlannedQty:    5,
		Status:        "IN_PROGRESS",
		CreatedBy:     "tester",
		UpdatedBy:     "tester",
	}); err != nil {
		t.Fatalf("Phase 3 CreateWorkOrder failed: %v", err)
	}
	if err := periodRepo.CreateFixedAsset(ctx, &FixedAsset{
		ID:                 "fa_maria_" + suffix,
		AssetCode:          "FA-M-" + suffix,
		Name:               "Maria Server",
		AcquisitionCost:    1000000,
		SalvageValue:       100000,
		UsefulLifeMonths:   36,
		DepreciationMethod: DepreciationMethod("STRAIGHT_LINE"),
		BookValue:          1000000,
		Status:             "ACTIVE",
		CreatedBy:          "tester",
		UpdatedBy:          "tester",
	}); err != nil {
		t.Fatalf("Phase 3 CreateFixedAsset failed: %v", err)
	}
	invRepo := reg.Inventories().(*mariadbInventoryRepo)
	if err := invRepo.CreateLot(ctx, &InventoryLot{
		ID:           "lot_maria_" + suffix,
		ItemID:       "prod_maria_" + suffix,
		WarehouseID:  "wh_default",
		LotNumber:    "LOT-M-" + suffix,
		ExpiryDate:   time.Date(2028, 12, 31, 0, 0, 0, 0, time.UTC),
		ReceivedAt:   time.Now(),
		Quantity:     100,
		RemainingQty: 100,
		CreatedBy:    "tester",
		UpdatedBy:    "tester",
	}); err != nil {
		t.Fatalf("Phase 3 CreateLot failed: %v", err)
	}

	// Phase 4: FX Rate + Budget
	if err := periodRepo.UpsertFXRate(ctx, &FXRate{
		ID:            "fx_maria_" + suffix,
		FromCurrency:  "USD",
		ToCurrency:    "KRW",
		RateMicros:    1380500000,
		EffectiveDate: "2026-12-23",
		CreatedBy:     "tester",
	}); err != nil {
		t.Fatalf("Phase 4 UpsertFXRate failed: %v", err)
	}
	if err := periodRepo.UpsertBudget(ctx, &Budget{
		ID:              "bdg_maria_" + suffix,
		DepartmentID:    "dept_tech",
		AccountCode:     "6001",
		FiscalPeriod:    "2026-12",
		AllocatedAmount: 5000000,
		CreatedBy:       "tester",
		UpdatedBy:       "tester",
	}); err != nil {
		t.Fatalf("Phase 4 UpsertBudget failed: %v", err)
	}

	// Phase 5: Approval + Audit
	reqID := "apr_maria_" + suffix
	if err := periodRepo.CreateApprovalRequest(ctx, &ApprovalRequest{
		ID:          reqID,
		DocType:     "EXPENSE",
		DocID:       "exp_" + suffix,
		InitiatorID: "emp_admin",
		Amount:      100000,
		CurrentStep: 1,
		TotalSteps:  1,
		Status:      "PENDING_APPROVAL",
		CreatedBy:   "tester",
		UpdatedBy:   "tester",
	}, []*ApprovalStep{{
		ID:         "aprs_" + suffix,
		RequestID:  reqID,
		StepOrder:  1,
		ApproverID: "mgr_01",
		CreatedBy:  "tester",
	}}); err != nil {
		t.Fatalf("Phase 5 CreateApprovalRequest failed: %v", err)
	}
	if err := periodRepo.Record(ctx, AuditRecord{
		CompanyID:  "comp_maria",
		ActorID:    "tester",
		EntityType: "ORDER",
		EntityID:   "ord_" + suffix,
		Action:     "CREATE",
	}); err != nil {
		t.Fatalf("Phase 5 Audit Record failed: %v", err)
	}

	// Phase 6: WorkCenter + WBS + Quality + Subscription
	if err := periodRepo.UpsertWorkCenter(ctx, &WorkCenter{
		ID:                "wc_maria_" + suffix,
		Code:              "WC-M-" + suffix,
		Name:              "CNC Line",
		ScheduleDate:      "2026-12-23",
		DailyCapacityMins: 480,
		CreatedBy:         "tester",
		UpdatedBy:         "tester",
	}); err != nil {
		t.Fatalf("Phase 6 UpsertWorkCenter failed: %v", err)
	}
	if err := periodRepo.CreateWBSProject(ctx, &WBSProject{
		ID:                 "wbs_maria_" + suffix,
		Code:               "WBS-M-" + suffix,
		Name:               "ERP Rollout",
		ContractAmount:     10000000,
		EstimatedTotalCost: 7000000,
		CreatedBy:          "tester",
		UpdatedBy:          "tester",
	}); err != nil {
		t.Fatalf("Phase 6 CreateWBSProject failed: %v", err)
	}

	// Phase 7: Bank Line + e-Tax Invoice
	if err := periodRepo.CreateBankLine(ctx, &BankStatementLine{
		ID:          "bnk_maria_" + suffix,
		BankAccount: "110-001-0001",
		TxDate:      "2026-12-23",
		Direction:   "IN",
		Amount:      110000,
		CreatedBy:   "tester",
		UpdatedBy:   "tester",
	}); err != nil {
		t.Fatalf("Phase 7 CreateBankLine failed: %v", err)
	}
	if err := periodRepo.CreateETaxInvoice(ctx, &ETaxInvoice{
		ID:           "etax_maria_" + suffix,
		InvoiceID:    "inv_maria_" + suffix,
		SupplierBNO:  "1248100998",
		BuyerBNO:     "2208162517",
		SupplyAmount: 100000,
		TaxAmount:    10000,
		CreatedBy:    "tester",
		UpdatedBy:    "tester",
	}); err != nil {
		t.Fatalf("Phase 7 CreateETaxInvoice failed: %v", err)
	}

	// Phase 8: PII Vault
	if err := periodRepo.StorePIIRecord(ctx, &PIIRecord{
		ID:             "pii_maria_" + suffix,
		EntityType:     "EMPLOYEE",
		EntityID:       "emp_maria_" + suffix,
		FieldName:      "rrn",
		Ciphertext:     "enc_data",
		RetentionUntil: time.Now().Add(-24 * time.Hour),
		CreatedBy:      "tester",
		UpdatedBy:      "tester",
	}); err != nil {
		t.Fatalf("Phase 8 StorePIIRecord failed: %v", err)
	}
	if _, err := periodRepo.AnonymizeExpiredPII(ctx, time.Now(), "tester"); err != nil {
		t.Fatalf("Phase 8 AnonymizeExpiredPII failed: %v", err)
	}

	// KRLabor (00021): Leave Balance/Request/Approval, Overtime, Severance
	labor := reg.(KRLaborProvider).KRLabor()
	empID := "emp_kr_maria_" + suffix
	if err := labor.UpsertLeaveBalance(ctx, &LeaveBalance{
		ID:            "lb_maria_" + suffix,
		EmployeeID:    empID,
		FiscalYear:    2026,
		AccruedDays:   15,
		RemainingDays: 15,
		CreatedBy:     "tester",
		UpdatedBy:     "tester",
	}); err != nil {
		t.Fatalf("KRLabor UpsertLeaveBalance failed: %v", err)
	}
	lr := &LeaveRequest{
		ID:         "lreq_maria_" + suffix,
		EmployeeID: empID,
		FiscalYear: 2026,
		LeaveType:  "FULL_DAY",
		StartDate:  "2026-12-24",
		EndDate:    "2026-12-24",
		Days:       1.0,
		CreatedBy:  "tester",
		UpdatedBy:  "tester",
	}
	if err := labor.CreateLeaveRequest(ctx, lr); err != nil {
		t.Fatalf("KRLabor CreateLeaveRequest failed: %v", err)
	}
	if _, err := labor.ApproveLeaveRequestAtomic(ctx, lr.ID, "mgr"); err != nil {
		t.Fatalf("KRLabor ApproveLeaveRequestAtomic failed: %v", err)
	}
	bal, err := labor.DeductLeaveBalanceAtomic(ctx, empID, 2026, 1.0, "mgr")
	if err != nil || bal.RemainingDays != 14 {
		t.Fatalf("KRLabor DeductLeaveBalanceAtomic expected 14 remaining, got %+v (err=%v)", bal, err)
	}

	ot := &OvertimeLog{
		ID:              "ot_maria_" + suffix,
		EmployeeID:      empID,
		WorkDate:        "2026-12-23",
		PeriodMonth:     "2026-12",
		OvertimeMinutes: 120,
		ComputedPay:     60000,
		CreatedBy:       "tester",
		UpdatedBy:       "tester",
	}
	if err := labor.CreateOvertimeLog(ctx, ot); err != nil {
		t.Fatalf("KRLabor CreateOvertimeLog failed: %v", err)
	}
	if _, err := labor.ApproveOvertimeLogAtomic(ctx, ot.ID, "mgr"); err != nil {
		t.Fatalf("KRLabor ApproveOvertimeLogAtomic failed: %v", err)
	}
	sumOT, err := labor.SumApprovedOvertimePay(ctx, empID, "2026-12")
	if err != nil || sumOT != 60000 {
		t.Fatalf("KRLabor SumApprovedOvertimePay expected 60000, got %d (err=%v)", sumOT, err)
	}

	if err := labor.CreateSeveranceSettlement(ctx, &SeveranceSettlement{
		ID:               "sev_maria_" + suffix,
		EmployeeID:       empID,
		HireDate:         "2022-01-01",
		RetireDate:       "2026-12-23",
		ServiceDays:      1817,
		DailyAverageWage: 130000,
		AppliedDailyWage: 135000,
		GrossSeverance:   20161644,
		IncomeTax:        100000,
		LocalIncomeTax:   10000,
		NetSeverance:     20051644,
		JournalEntryID:   "je_sev_maria_" + suffix,
		CreatedBy:        "tester",
		UpdatedBy:        "tester",
	}); err != nil {
		t.Fatalf("KRLabor CreateSeveranceSettlement failed: %v", err)
	}
	if got, err := labor.GetSeveranceByEmployee(ctx, empID); err != nil || got.NetSeverance != 20051644 {
		t.Fatalf("KRLabor GetSeveranceByEmployee failed: got=%+v err=%v", got, err)
	}
}
