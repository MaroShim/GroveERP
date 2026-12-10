package docgen

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"grove/internal/db"
)

// TradeDocLine represents a single line item on a commercial PDF document (Scenario 31).
type TradeDocLine struct {
	ItemName  string
	Quantity  int32
	UnitPrice int64
	Amount    int64
}

// TradeDocument represents a Quote, Order, Delivery Note, PO, or Tax Invoice for PDF rendering (Scenario 31).
type TradeDocument struct {
	DocType      string // "QUOTE", "ORDER", "DELIVERY_NOTE", "PO", "INVOICE"
	DocNumber    string
	IssueDate    string
	SupplierName string
	SupplierBNO  string
	BuyerName    string
	BuyerBNO     string
	StampLabel   string
	Lines        []TradeDocLine
	SupplyAmount int64
	TaxAmount    int64
	TotalAmount  int64
}

// RenderTradeDocumentPDF validates line-item/tax/total arithmetic (0 error) and renders a valid PDF 1.4 byte stream.
func RenderTradeDocumentPDF(doc TradeDocument) ([]byte, error) {
	if doc.DocType == "" || doc.DocNumber == "" || len(doc.Lines) == 0 {
		return nil, errors.New("doc_type, doc_number, and at least one line are required")
	}
	var sumLines int64
	for _, l := range doc.Lines {
		if l.Quantity <= 0 || l.UnitPrice < 0 {
			return nil, errors.New("line quantity must be positive and unit_price non-negative")
		}
		if l.Amount != int64(l.Quantity)*l.UnitPrice {
			return nil, fmt.Errorf("line amount mismatch for %s: got %d want %d", l.ItemName, l.Amount, int64(l.Quantity)*l.UnitPrice)
		}
		sumLines += l.Amount
	}
	if sumLines != doc.SupplyAmount {
		return nil, fmt.Errorf("supply_amount mismatch: sum=%d doc=%d", sumLines, doc.SupplyAmount)
	}
	if doc.SupplyAmount+doc.TaxAmount != doc.TotalAmount {
		return nil, fmt.Errorf("total_amount mismatch: supply+tax=%d doc=%d", doc.SupplyAmount+doc.TaxAmount, doc.TotalAmount)
	}

	var lines []string
	lines = append(lines, fmt.Sprintf("GROVE ERP - %s (%s)", doc.DocType, doc.DocNumber))
	lines = append(lines, fmt.Sprintf("Date: %s | Supplier: %s (%s) [Stamp: %s]", doc.IssueDate, doc.SupplierName, doc.SupplierBNO, doc.StampLabel))
	lines = append(lines, fmt.Sprintf("Buyer: %s (%s)", doc.BuyerName, doc.BuyerBNO))
	for i, l := range doc.Lines {
		lines = append(lines, fmt.Sprintf("%d. %s x%d @ %d = %d", i+1, l.ItemName, l.Quantity, l.UnitPrice, l.Amount))
	}
	lines = append(lines, fmt.Sprintf("Supply: %d | Tax: %d | Total: %d", doc.SupplyAmount, doc.TaxAmount, doc.TotalAmount))
	return buildMinimalPDF(lines), nil
}

// RenderPayslipPDF validates 4-insurance/tax deduction math and renders a printable payslip PDF (Scenario 32).
func RenderPayslipPDF(p *db.Payslip, empName string) ([]byte, error) {
	if p == nil || p.ID == "" {
		return nil, errors.New("payslip is required")
	}
	sumDed := p.NationalPension + p.HealthInsurance + p.EmploymentInsurance + p.IncomeTax
	if sumDed != p.TotalDeduction {
		return nil, fmt.Errorf("deduction sum mismatch: sum=%d total=%d", sumDed, p.TotalDeduction)
	}
	if p.GrossPay-p.TotalDeduction != p.NetPay {
		return nil, fmt.Errorf("net pay mismatch: gross-ded=%d net=%d", p.GrossPay-p.TotalDeduction, p.NetPay)
	}
	lines := []string{
		fmt.Sprintf("GROVE ERP PAYSLIP - %s (%s)", empName, p.EmployeeID),
		fmt.Sprintf("GrossPay: %d | Base: %d | Meal: %d | Transport: %d", p.GrossPay, p.BaseSalary, p.MealAllowance, p.TransportAllowance),
		fmt.Sprintf("NP: %d | HI: %d | EI: %d | IncomeTax: %d", p.NationalPension, p.HealthInsurance, p.EmploymentInsurance, p.IncomeTax),
		fmt.Sprintf("TotalDeduction: %d | NetPay: %d", p.TotalDeduction, p.NetPay),
	}
	return buildMinimalPDF(lines), nil
}

// RenderFinancialStatementsPDF validates Trial Balance & Balance Sheet identities and renders a printable PDF (Scenario 32).
func RenderFinancialStatementsPDF(fs *db.FinancialStatements, companyName, period string) ([]byte, error) {
	if fs == nil {
		return nil, errors.New("financial statements are required")
	}
	if fs.TotalDebit != fs.TotalCredit {
		return nil, fmt.Errorf("trial balance unbalanced: dr=%d cr=%d", fs.TotalDebit, fs.TotalCredit)
	}
	if fs.TotalAssets != fs.TotalLiabilities+fs.TotalEquity+fs.NetIncome {
		return nil, fmt.Errorf("balance sheet identity broken: assets=%d rhs=%d", fs.TotalAssets, fs.TotalLiabilities+fs.TotalEquity+fs.NetIncome)
	}
	lines := []string{
		fmt.Sprintf("GROVE ERP FINANCIAL STATEMENTS - %s (%s)", companyName, period),
		fmt.Sprintf("Trial Balance: Dr=%d == Cr=%d", fs.TotalDebit, fs.TotalCredit),
		fmt.Sprintf("Income Statement: Rev=%d COGS=%d Exp=%d NetIncome=%d", fs.TotalRevenue, fs.TotalCOGS, fs.TotalOtherExpenses, fs.NetIncome),
		fmt.Sprintf("Balance Sheet: Assets=%d == Liab(%d) + Eq(%d) + NI(%d)", fs.TotalAssets, fs.TotalLiabilities, fs.TotalEquity, fs.NetIncome),
	}
	return buildMinimalPDF(lines), nil
}

// buildMinimalPDF constructs a standards-compliant PDF 1.4 byte stream with valid xref offsets.
func buildMinimalPDF(textLines []string) []byte {
	var streamBuf bytes.Buffer
	streamBuf.WriteString("BT\n/F1 10 Tf\n50 760 Td\n14 TL\n")
	for _, l := range textLines {
		esc := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(l)
		streamBuf.WriteString(fmt.Sprintf("(%s) Tj T*\n", esc))
	}
	streamBuf.WriteString("ET\n")
	streamBytes := streamBuf.Bytes()

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 6)

	writeObj := func(idx int, body string) {
		offsets[idx] = pdf.Len()
		pdf.WriteString(fmt.Sprintf("%d 0 obj\n%s\nendobj\n", idx, body))
	}

	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	writeObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>")
	writeObj(4, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	writeObj(5, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(streamBytes), string(streamBytes)))

	xrefOffset := pdf.Len()
	pdf.WriteString("xref\n0 6\n0000000000 65535 f \n")
	for i := 1; i <= 5; i++ {
		pdf.WriteString(fmt.Sprintf("%010d 00000 n \n", offsets[i]))
	}
	pdf.WriteString(fmt.Sprintf("trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefOffset))
	return pdf.Bytes()
}
