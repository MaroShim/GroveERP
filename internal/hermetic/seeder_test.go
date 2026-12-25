package hermetic

import (
	"context"
	"testing"

	"grove/internal/db"
)

func TestSeedDemoData_FullIdempotentDomains(t *testing.T) {
	ctx := context.Background()
	reg := NewMemoryRegistry()

	res1, err := db.SeedDemoData(ctx, reg)
	if err != nil {
		t.Fatalf("first SeedDemoData failed: %v", err)
	}
	if res1.ItemsCreated == 0 || res1.InventoriesCreated == 0 || res1.InvoicesCreated == 0 {
		t.Fatalf("expected core catalog/inventory/invoice records created, got %+v", res1)
	}
	if res1.CustomersCreated != 2 {
		t.Fatalf("expected 2 customers created, got %d", res1.CustomersCreated)
	}
	if res1.VendorsCreated != 2 || res1.PurchaseOrdersCreated != 1 {
		t.Fatalf("expected 2 vendors and 1 PO created, got vendors=%d po=%d", res1.VendorsCreated, res1.PurchaseOrdersCreated)
	}
	if res1.DepartmentsCreated+res1.DepartmentsSkipped != 1 || res1.EmployeesCreated+res1.EmployeesSkipped != 2 {
		t.Fatalf("expected 1 dept and 2 employees total (created+skipped), got dept=%d/%d emp=%d/%d",
			res1.DepartmentsCreated, res1.DepartmentsSkipped, res1.EmployeesCreated, res1.EmployeesSkipped)
	}
	if res1.SalaryStructuresCreated != 2 || res1.PayrollRunsCreated != 1 || res1.PayslipsCreated != 1 {
		t.Fatalf("expected 2 salary structures, 1 payroll run, 1 payslip created, got sal=%d run=%d slip=%d",
			res1.SalaryStructuresCreated, res1.PayrollRunsCreated, res1.PayslipsCreated)
	}
	if res1.KRLaborCreated != 3 {
		t.Fatalf("expected 3 KR labor records (2 leave balances + 1 overtime) created, got %d", res1.KRLaborCreated)
	}

	// Second run must be 100% idempotent (0 created across every domain).
	res2, err := db.SeedDemoData(ctx, reg)
	if err != nil {
		t.Fatalf("second SeedDemoData failed: %v", err)
	}
	if res2.ItemsCreated != 0 || res2.InventoriesCreated != 0 || res2.InvoicesCreated != 0 ||
		res2.CustomersCreated != 0 || res2.VendorsCreated != 0 || res2.PurchaseOrdersCreated != 0 ||
		res2.DepartmentsCreated != 0 || res2.EmployeesCreated != 0 ||
		res2.SalaryStructuresCreated != 0 || res2.PayrollRunsCreated != 0 || res2.PayslipsCreated != 0 ||
		res2.KRLaborCreated != 0 {
		t.Fatalf("expected 0 created on idempotent re-run, got %+v", res2)
	}
	if res2.CustomersSkipped != 2 || res2.VendorsSkipped != 2 || res2.PurchaseOrdersSkipped != 1 ||
		res2.DepartmentsSkipped != 1 || res2.EmployeesSkipped != 2 ||
		res2.SalaryStructuresSkipped != 2 || res2.PayrollRunsSkipped != 1 || res2.PayslipsSkipped != 1 ||
		res2.KRLaborSkipped != 3 {
		t.Fatalf("unexpected skipped counts on idempotent re-run: %+v", res2)
	}
}
