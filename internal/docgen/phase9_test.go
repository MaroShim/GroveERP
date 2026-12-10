package docgen

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"grove/internal/db"
	"grove/internal/hermetic"
	"grove/internal/id"
)

// Scenario 31 (Document PDF): Trade Document PDF Stream & Zero-Error Arithmetic
func TestPhase9_Scenario31_TradeDocumentPDF(t *testing.T) {
	// Boundary: mismatched supply_amount rejected
	_, err := RenderTradeDocumentPDF(TradeDocument{
		DocType: "INVOICE", DocNumber: "INV-BAD",
		Lines:        []TradeDocLine{{ItemName: "Chair", Quantity: 2, UnitPrice: 100000, Amount: 200000}},
		SupplyAmount: 199999, TaxAmount: 20000, TotalAmount: 219999,
	})
	if err == nil {
		t.Fatal("expected supply_amount mismatch error")
	}

	pdfBytes, err := RenderTradeDocumentPDF(TradeDocument{
		DocType: "INVOICE", DocNumber: "INV-2026-001", IssueDate: "2026-12-10",
		SupplierName: "Grove Corp", SupplierBNO: "124-81-00998",
		BuyerName: "Partner Co", BuyerBNO: "220-81-62517", StampLabel: "OFFICIAL",
		Lines: []TradeDocLine{
			{ItemName: "Aeron Chair", Quantity: 2, UnitPrice: 1000000, Amount: 2000000},
			{ItemName: "Monitor Arm", Quantity: 1, UnitPrice: 300000, Amount: 300000},
		},
		SupplyAmount: 2300000, TaxAmount: 230000, TotalAmount: 2530000,
	})
	if err != nil {
		t.Fatalf("RenderTradeDocumentPDF failed: %v", err)
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-1.4")) || !bytes.Contains(pdfBytes, []byte("%%EOF")) || !bytes.Contains(pdfBytes, []byte("xref")) {
		t.Fatal("invalid PDF 1.4 byte stream structure")
	}
}

// Scenario 32 (Finance/HR PDF): Payslip & Financial Statements PDF
func TestPhase9_Scenario32_PayslipAndFinancialStatementsPDF(t *testing.T) {
	payslipPDF, err := RenderPayslipPDF(&db.Payslip{
		ID: "ps_1", EmployeeID: "emp_1", BaseSalary: 4000000, MealAllowance: 200000, TransportAllowance: 100000,
		GrossPay: 4300000, NationalPension: 180000, HealthInsurance: 140000, EmploymentInsurance: 35000, IncomeTax: 145000,
		TotalDeduction: 500000, NetPay: 3800000,
	}, "Hong Gil-dong")
	if err != nil || !bytes.HasPrefix(payslipPDF, []byte("%PDF-1.4")) {
		t.Fatalf("RenderPayslipPDF failed: err=%v", err)
	}

	fsPDF, err := RenderFinancialStatementsPDF(&db.FinancialStatements{
		TotalDebit: 1000000, TotalCredit: 1000000,
		TotalRevenue: 500000, TotalCOGS: 200000, TotalOtherExpenses: 100000, NetIncome: 200000,
		TotalAssets: 700000, TotalLiabilities: 200000, TotalEquity: 300000,
	}, "Grove Corp", "2026-12")
	if err != nil || !bytes.HasPrefix(fsPDF, []byte("%PDF-1.4")) {
		t.Fatalf("RenderFinancialStatementsPDF failed: err=%v", err)
	}

	// Boundary: unbalanced trial balance rejected
	if _, err := RenderFinancialStatementsPDF(&db.FinancialStatements{TotalDebit: 100, TotalCredit: 99}, "Grove", "2026-12"); err == nil {
		t.Fatal("expected error for unbalanced trial balance PDF")
	}
}

// Scenario 33 (Bulk Import): CSV Dry-Run Validation & Atomic Rollback on Row Errors
func TestPhase9_Scenario33_BulkImportDryRunAndAtomicity(t *testing.T) {
	ctx := context.Background()
	mem := hermetic.NewMemoryRegistry()

	// 1. Invalid CSV (row 3 has negative price, row 4 has duplicate SKU) -> 0 rows committed!
	badCSV := []byte("sku,name,price\nSKU-A,Desk,500000\nSKU-B,BadPrice,-10\nSKU-A,DupSKU,100000\n")
	repBad, err := DryRunAndImportItemsCSV(ctx, mem.Items(), badCSV, false, "importer")
	if err != nil {
		t.Fatalf("DryRunAndImportItemsCSV(bad) unexpected err: %v", err)
	}
	if repBad.Committed || repBad.ImportedRows != 0 || len(repBad.Errors) != 2 {
		t.Fatalf("expected 0 committed and 2 row errors, got %+v", repBad)
	}
	existing, _ := mem.Items().List(ctx, 10, 0)
	if len(existing) != 0 {
		t.Fatalf("expected 0 items persisted on failed batch, got %d", len(existing))
	}

	// 2. Valid CSV (with UTF-8 BOM) -> all rows committed atomically
	goodCSV := append([]byte{0xEF, 0xBB, 0xBF}, []byte("sku,name,price\nSKU-A,Desk,500000\nSKU-C,Chair,350000\n")...)
	repGood, err := DryRunAndImportItemsCSV(ctx, mem.Items(), goodCSV, false, "importer")
	if err != nil || !repGood.Committed || repGood.ImportedRows != 2 {
		t.Fatalf("DryRunAndImportItemsCSV(good) failed: err=%v rep=%+v", err, repGood)
	}
}

// Scenario 34 (Bulk Export): Keyset Cursor Streaming CSV Export with UTF-8 BOM
func TestPhase9_Scenario34_BulkExportKeysetStreamingCSV(t *testing.T) {
	ctx := context.Background()
	mem := hermetic.NewMemoryRegistry()

	for i := 0; i < 7; i++ {
		ordID := id.NewWithPrefix("ord_")
		_ = mem.Orders().Create(ctx, &db.Order{
			ID: ordID, CustomerID: "cust_1", TotalAmount: 10000 * int64(i+1), Status: "FULFILLED",
			CreatedAt: time.Now(), CreatedBy: "tester", UpdatedBy: "tester",
		}, nil)
	}

	cursorRepo := mem.Orders().(db.OrderCursorRepository)
	var out bytes.Buffer
	exported, err := StreamExportOrdersCSV(ctx, cursorRepo, &out, 3) // pageSize=3 forces 3 cursor pages (3+3+1)
	if err != nil {
		t.Fatalf("StreamExportOrdersCSV failed: %v", err)
	}
	if exported != 7 {
		t.Fatalf("expected 7 exported rows, got %d", exported)
	}
	raw := out.Bytes()
	if !bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("expected UTF-8 BOM prefix for Excel Korean compatibility")
	}
	lines := strings.Split(strings.TrimSpace(string(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}))), "\n")
	if len(lines) != 8 { // 1 header + 7 rows
		t.Fatalf("expected 8 CSV lines, got %d", len(lines))
	}
}
