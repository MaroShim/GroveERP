package hermetic

import (
	"context"
	"errors"
	"testing"

	"grove/internal/db"
	"grove/internal/id"
	"grove/internal/l10n"
	"grove/internal/l10n/kr"
	"grove/internal/l10n/us"
	inventoryv1 "grove/kitex_gen/inventory/v1"
)

// Scenario 06 (Inventory): Inter-Warehouse Transfer & Cycle Count Shrinkage
func TestPhase2_Scenario06_TransferAndCycleCountShrinkage(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	// Create destination warehouse wh_busan
	if _, err := h.Inv.CreateWarehouse(ctx, &inventoryv1.CreateWarehouseRequest{
		Code:     "WH-BUSAN",
		Name:     "Busan Hub",
		Location: "Busan",
	}); err != nil {
		t.Fatalf("CreateWarehouse failed: %v", err)
	}

	invBefore, _ := h.Registry.Inventories().Get(ctx, "item_hermetic_aeron")
	totalBefore := invBefore.Quantity

	// Boundary checks
	if _, err := h.Inv.InitiateTransfer(ctx, "item_hermetic_aeron", "wh_default", "wh_default", 5, "tester"); err == nil {
		t.Fatal("expected error for same-warehouse transfer")
	}
	if _, err := h.Inv.InitiateTransfer(ctx, "item_hermetic_aeron", "wh_default", "wh_busan", 0, "tester"); err == nil {
		t.Fatal("expected error for zero transfer qty")
	}
	if _, err := h.Inv.InitiateTransfer(ctx, "item_hermetic_aeron", "wh_default", "wh_busan", totalBefore+1, "tester"); !errors.Is(err, db.ErrInsufficientStock) {
		t.Fatalf("expected ErrInsufficientStock, got %v", err)
	}

	// Transfer 10 units: IN_TRANSIT -> RECEIVED
	tr, err := h.Inv.InitiateTransfer(ctx, "item_hermetic_aeron", "wh_default", "wh_busan", 10, "tester")
	if err != nil {
		t.Fatalf("InitiateTransfer failed: %v", err)
	}
	if tr.Status != "IN_TRANSIT" {
		t.Fatalf("expected IN_TRANSIT, got %s", tr.Status)
	}

	doneTr, err := h.Inv.CompleteTransfer(ctx, tr.ID, "tester")
	if err != nil {
		t.Fatalf("CompleteTransfer failed: %v", err)
	}
	if doneTr.Status != "RECEIVED" {
		t.Fatalf("expected RECEIVED, got %s", doneTr.Status)
	}
	// Completing twice must fail
	if _, err := h.Inv.CompleteTransfer(ctx, tr.ID, "tester"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on duplicate CompleteTransfer, got %v", err)
	}

	invAfterXfer, _ := h.Registry.Inventories().Get(ctx, "item_hermetic_aeron")
	if invAfterXfer.Quantity != totalBefore {
		t.Fatalf("expected total quantity invariant %d, got %d", totalBefore, invAfterXfer.Quantity)
	}

	// Boundary: negative cycle count rejected
	if _, _, err := h.Inv.RecordCycleCountAdjustment(ctx, "item_hermetic_aeron", "wh_busan", -1, 10000, "auditor"); err == nil {
		t.Fatal("expected error for negative countedQty")
	}

	// Cycle count shrinkage: 3 units missing @ 10,000 -> Dr. 5002 30,000 / Cr. 1200 30,000
	adjInv, je, err := h.Inv.RecordCycleCountAdjustment(ctx, "item_hermetic_aeron", "wh_busan", totalBefore-3, 10000, "auditor")
	if err != nil {
		t.Fatalf("RecordCycleCountAdjustment failed: %v", err)
	}
	if adjInv.Quantity != totalBefore-3 {
		t.Fatalf("expected quantity=%d, got %d", totalBefore-3, adjInv.Quantity)
	}
	if je == nil || je.TotalAmount != 30000 {
		t.Fatalf("expected shrinkage journal 30000, got %+v", je)
	}
	storedJE, err := h.Registry.Billing().GetJournal(ctx, je.ID)
	if err != nil || storedJE.Lines[0].AccountCode != "5002" || storedJE.Lines[1].AccountCode != "1200" {
		t.Fatalf("unexpected shrinkage journal lines: err=%v je=%+v", err, storedJE)
	}
}

// Scenario 07 (Costing): Moving Average & FIFO COGS Journal Posting
func TestPhase2_Scenario07_MovingAverageAndFIFOCOGS(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	// Create dedicated item for clean cost layers
	itemID := "item_cost_test"
	if err := h.Registry.Items().Create(ctx, &db.Item{
		ID: itemID, SKU: "SKU-COST-1", Name: "Costed Widget", Price: 2000, CreatedBy: "tester", UpdatedBy: "tester",
	}); err != nil {
		t.Fatalf("Items.Create failed: %v", err)
	}

	// Moving Average test: 10 @ 1,000 + 10 @ 1,200 -> avg = 1,100 -> issue 5 -> COGS = 5,500
	if _, err := h.Inv.ReceiveCostedStock(ctx, itemID, "wh_default", 10, 1000, "tester"); err != nil {
		t.Fatalf("ReceiveCostedStock(10@1000) failed: %v", err)
	}
	if _, err := h.Inv.ReceiveCostedStock(ctx, itemID, "wh_default", 10, 1200, "tester"); err != nil {
		t.Fatalf("ReceiveCostedStock(10@1200) failed: %v", err)
	}

	// Boundary checks
	if _, _, err := h.Inv.IssueStockWithCOGS(ctx, itemID, "wh_default", 0, db.CostingMovingAvg, "ref_0", "tester"); !errors.Is(err, db.ErrInvalidFulfillmentQty) {
		t.Fatalf("expected ErrInvalidFulfillmentQty, got %v", err)
	}
	if _, _, err := h.Inv.IssueStockWithCOGS(ctx, itemID, "wh_default", 5, db.CostingMethod("LIFO"), "ref_bad", "tester"); err == nil {
		t.Fatal("expected error for unsupported costing method")
	}
	if _, _, err := h.Inv.IssueStockWithCOGS(ctx, itemID, "wh_default", 25, db.CostingMovingAvg, "ref_over", "tester"); !errors.Is(err, db.ErrInsufficientStock) {
		t.Fatalf("expected ErrInsufficientStock, got %v", err)
	}

	cogsMA, jeMA, err := h.Inv.IssueStockWithCOGS(ctx, itemID, "wh_default", 5, db.CostingMovingAvg, "ord_ma_1", "tester")
	if err != nil {
		t.Fatalf("IssueStockWithCOGS(MOVING_AVG, 5) failed: %v", err)
	}
	if cogsMA != 5500 {
		t.Fatalf("expected Moving Average COGS=5500, got %d", cogsMA)
	}
	if jeMA == nil || jeMA.TotalAmount != 5500 || jeMA.Lines[0].AccountCode != "5001" || jeMA.Lines[1].AccountCode != "1200" {
		t.Fatalf("unexpected COGS journal: %+v", jeMA)
	}

	// FIFO test on fresh item: 10 @ 1,000 + 10 @ 1,200 -> issue 12 -> 10*1,000 + 2*1,200 = 12,400
	fifoItem := "item_fifo_test"
	_ = h.Registry.Items().Create(ctx, &db.Item{
		ID: fifoItem, SKU: "SKU-FIFO-1", Name: "FIFO Widget", Price: 2000, CreatedBy: "tester", UpdatedBy: "tester",
	})
	_, _ = h.Inv.ReceiveCostedStock(ctx, fifoItem, "wh_default", 10, 1000, "tester")
	_, _ = h.Inv.ReceiveCostedStock(ctx, fifoItem, "wh_default", 10, 1200, "tester")

	cogsFIFO, jeFIFO, err := h.Inv.IssueStockWithCOGS(ctx, fifoItem, "wh_default", 12, db.CostingFIFO, "ord_fifo_1", "tester")
	if err != nil {
		t.Fatalf("IssueStockWithCOGS(FIFO, 12) failed: %v", err)
	}
	if cogsFIFO != 12400 || jeFIFO == nil || jeFIFO.TotalAmount != 12400 {
		t.Fatalf("expected FIFO COGS=12400, got %d (je=%+v)", cogsFIFO, jeFIFO)
	}
}

// Scenario 08 (R2R): Fiscal Period Close & Lock
func TestPhase2_Scenario08_FiscalPeriodCloseAndLock(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	fpRepo, ok := h.Registry.Finance().(db.FiscalPeriodRepository)
	if !ok {
		t.Fatal("memoryFinanceRepo must implement FiscalPeriodRepository")
	}

	if _, err := fpRepo.OpenPeriod(ctx, "comp_default", "2026-11", "cfo"); err != nil {
		t.Fatalf("OpenPeriod(2026-11) failed: %v", err)
	}
	if _, err := fpRepo.OpenPeriod(ctx, "comp_default", "2026-12", "cfo"); err != nil {
		t.Fatalf("OpenPeriod(2026-12) failed: %v", err)
	}
	if _, err := fpRepo.ClosePeriod(ctx, "comp_default", "2026-11", "cfo"); err != nil {
		t.Fatalf("ClosePeriod(2026-11) failed: %v", err)
	}

	// Attempt posting into CLOSED 2026-11 -> ErrPeriodClosed
	closedCtx := db.WithScope(ctx, db.ExecutionScope{
		CompanyID:    "comp_default",
		FiscalPeriod: "2026-11",
		ActorID:      "accountant",
	})
	if _, _, err := h.Billing.PostTaxedInvoiceJournal(closedCtx, kr.NewTaxEngine(), l10n.TaxTypeStandard, "inv_closed", 100000, "", "accountant"); !errors.Is(err, db.ErrPeriodClosed) {
		t.Fatalf("expected ErrPeriodClosed for 2026-11, got %v", err)
	}

	// Posting into OPEN 2026-12 -> succeeds
	openCtx := db.WithScope(ctx, db.ExecutionScope{
		CompanyID:    "comp_default",
		FiscalPeriod: "2026-12",
		ActorID:      "accountant",
	})
	je, _, err := h.Billing.PostTaxedInvoiceJournal(openCtx, kr.NewTaxEngine(), l10n.TaxTypeStandard, "inv_open", 100000, "", "accountant")
	if err != nil || je == nil {
		t.Fatalf("expected posting to OPEN 2026-12 to succeed, got err=%v", err)
	}
}

// Scenario 09 (R2R): Trial Balance, Income Statement & Balance Sheet Identity (0 Error)
func TestPhase2_Scenario09_FinancialStatementsIdentity(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	post := func(desc string, amt int64, drCode, drName, crCode, crName string) {
		t.Helper()
		jeID := id.NewWithPrefix("je_")
		err := h.Registry.Billing().CreateJournal(ctx, &db.JournalEntry{
			ID: jeID, Description: desc, TotalAmount: amt, CreatedBy: "tester", UpdatedBy: "tester",
		}, []*db.JournalLine{
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: drCode, AccountName: drName, DebitAmount: amt, CreatedBy: "tester", UpdatedBy: "tester"},
			{ID: id.NewWithPrefix("jl_"), JournalEntryID: jeID, AccountCode: crCode, AccountName: crName, CreditAmount: amt, CreatedBy: "tester", UpdatedBy: "tester"},
		})
		if err != nil {
			t.Fatalf("CreateJournal(%s) failed: %v", desc, err)
		}
	}

	// 1. Capital injection: Dr. Cash(1001) 1,000,000 / Cr. Equity(3100) 1,000,000
	post("Equity", 1000000, "1001", "보통예금", "3100", "자본금")
	// 2. Inventory purchase on AP: Dr. Inventory(1200) 400,000 / Cr. AP(2100) 400,000
	post("Purchase", 400000, "1200", "재고자산", "2100", "외상매입금")
	// 3. Credit sale: Dr. AR(1100) 500,000 / Cr. Revenue(4001) 500,000
	post("Sale", 500000, "1100", "외상매출금", "4001", "상품매출")
	// 4. COGS: Dr. COGS(5001) 250,000 / Cr. Inventory(1200) 250,000
	post("COGS", 250000, "5001", "매출원가", "1200", "재고자산")
	// 5. Operating expense: Dr. Travel(6001) 50,000 / Cr. Cash(1001) 50,000
	post("Expense", 50000, "6001", "여비교통비", "1001", "보통예금")

	fs, err := h.Billing.GenerateFinancialStatements(ctx)
	if err != nil {
		t.Fatalf("GenerateFinancialStatements failed: %v", err)
	}

	// Identity 1: Trial Balance TotalDebit == TotalCredit
	if fs.TotalDebit != fs.TotalCredit || fs.TotalDebit != 2200000 {
		t.Fatalf("trial balance mismatch: Dr=%d Cr=%d", fs.TotalDebit, fs.TotalCredit)
	}
	// Identity 2: Income Statement: Revenue(500k) - COGS(250k) - Expense(50k) = NetIncome(200k)
	if fs.TotalRevenue != 500000 || fs.TotalCOGS != 250000 || fs.TotalOtherExpenses != 50000 || fs.NetIncome != 200000 {
		t.Fatalf("income statement mismatch: %+v", fs)
	}
	// Identity 3: Balance Sheet: Assets == Liabilities + Equity + NetIncome
	// Assets = Cash(950k) + AR(500k) + Inv(150k) = 1,600,000
	// Liabilities(400k) + Equity(1,000k) + NetIncome(200k) = 1,600,000
	if fs.TotalAssets != fs.TotalLiabilities+fs.TotalEquity+fs.NetIncome || fs.TotalAssets != 1600000 {
		t.Fatalf("balance sheet identity broken: Assets=%d Liab=%d Eq=%d NI=%d",
			fs.TotalAssets, fs.TotalLiabilities, fs.TotalEquity, fs.NetIncome)
	}
}

// Scenario 10 (L10N): KR VAT / Modified Tax Invoice & US Sales Tax Ledger Parity
func TestPhase2_Scenario10_KRAndUSTaxLedgerParity(t *testing.T) {
	ctx := context.Background()
	h := setupPhase1Harness(t)

	// Boundary checks
	if _, _, err := h.Billing.PostTaxedInvoiceJournal(ctx, nil, l10n.TaxTypeStandard, "inv_x", 1000, "", "tester"); err == nil {
		t.Fatal("expected error for nil TaxEngine")
	}
	if _, _, err := h.Billing.PostTaxedInvoiceJournal(ctx, kr.NewTaxEngine(), l10n.TaxTypeStandard, "inv_x", 0, "", "tester"); err == nil {
		t.Fatal("expected error for zero base_amount")
	}
	if _, _, err := h.Billing.PostTaxedInvoiceJournal(ctx, kr.NewTaxEngine(), l10n.TaxTypeStandard, "inv_x", -1000, "", "tester"); err == nil {
		t.Fatal("expected error for modified tax invoice without reason_code")
	}

	// 1. KR Standard 10% VAT: 1,000,000 -> VAT 100,000 (Account 2550), Total 1,100,000
	jeKR, resKR, err := h.Billing.PostTaxedInvoiceJournal(ctx, kr.NewTaxEngine(), l10n.TaxTypeStandard, "inv_kr_1", 1000000, "", "tester")
	if err != nil {
		t.Fatalf("KR PostTaxedInvoiceJournal failed: %v", err)
	}
	if resKR.TaxAmount != 100000 || resKR.TaxAccountCode != kr.AccountOutputVAT || jeKR.TotalAmount != 1100000 {
		t.Fatalf("unexpected KR VAT result: res=%+v je=%+v", resKR, jeKR)
	}

	// 2. KR Modified Tax Invoice (수정세금계산서): -200,000 with reason_code="03: 환입" -> VAT -20,000
	jeMod, resMod, err := h.Billing.PostTaxedInvoiceJournal(ctx, kr.NewTaxEngine(), l10n.TaxTypeStandard, "inv_kr_mod", -200000, "03: 환입", "tester")
	if err != nil {
		t.Fatalf("KR Modified Tax Invoice failed: %v", err)
	}
	if resMod.TaxAmount != -20000 || resMod.TotalAmount != -220000 || jeMod.TotalAmount != 220000 {
		t.Fatalf("unexpected KR modified result: res=%+v je=%+v", resMod, jeMod)
	}

	// 3. US Sales Tax (6.25%): 100,000 -> Tax 6,250 (Account 2200), Total 106,250
	jeUS, resUS, err := h.Billing.PostTaxedInvoiceJournal(ctx, us.NewTaxEngine(), l10n.TaxTypeStandard, "inv_us_1", 100000, "", "tester")
	if err != nil {
		t.Fatalf("US PostTaxedInvoiceJournal failed: %v", err)
	}
	if resUS.TaxAmount != 6250 || resUS.TaxAccountCode != us.AccountSalesTaxPayable || jeUS.TotalAmount != 106250 {
		t.Fatalf("unexpected US sales tax result: res=%+v je=%+v", resUS, jeUS)
	}
}
