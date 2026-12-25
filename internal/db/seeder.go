package db

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// SeedItem defines a catalog item to be seeded.
type SeedItem struct {
	ID    string
	SKU   string
	Name  string
	Price int64
	Stock int32
}

// DefaultDemoItems provides realistic enterprise hardware catalog items.
var DefaultDemoItems = []SeedItem{
	{
		ID:    "prod_mbp16",
		SKU:   "MBP-16-M3MAX",
		Name:  "MacBook Pro 16 (M3 Max / 64GB / 1TB)",
		Price: 4800000,
		Stock: 50,
	},
	{
		ID:    "prod_dell4k",
		SKU:   "DELL-U2723QE",
		Name:  "Dell UltraSharp 27 4K USB-C Hub Monitor",
		Price: 890000,
		Stock: 80,
	},
	{
		ID:    "prod_keychron",
		SKU:   "KEYCHRON-Q1-PRO",
		Name:  "Keychron Q1 Pro Wireless Mechanical Keyboard",
		Price: 269000,
		Stock: 120,
	},
	{
		ID:    "prod_mxmaster",
		SKU:   "LOGI-MX-MASTER-3S",
		Name:  "Logitech MX Master 3S Wireless Mouse",
		Price: 139000,
		Stock: 150,
	},
	{
		ID:    "prod_aeron",
		SKU:   "HERMAN-AERON-B",
		Name:  "Herman Miller Aeron Chair Fully Loaded",
		Price: 2190000,
		Stock: 30,
	},
}

// SeedResult summarizes the records created or skipped during seeding.
type SeedResult struct {
	ItemsCreated            int
	ItemsSkipped            int
	InventoriesCreated      int
	InventoriesSkipped      int
	InvoicesCreated         int
	InvoicesSkipped         int
	CustomersCreated        int
	CustomersSkipped        int
	VendorsCreated          int
	VendorsSkipped          int
	PurchaseOrdersCreated   int
	PurchaseOrdersSkipped   int
	DepartmentsCreated      int
	DepartmentsSkipped      int
	EmployeesCreated        int
	EmployeesSkipped        int
	SalaryStructuresCreated int
	SalaryStructuresSkipped int
	PayrollRunsCreated      int
	PayrollRunsSkipped      int
	PayslipsCreated         int
	PayslipsSkipped         int
	KRLaborCreated          int
	KRLaborSkipped          int
}

// SeedDemoData inserts foundational catalog items, initial inventory levels, and a sample ledger entry.
// It is completely idempotent; executing it multiple times will not duplicate records.
func SeedDemoData(ctx context.Context, repo RepositoryRegistry) (*SeedResult, error) {
	if repo == nil {
		return nil, errors.New("repository registry cannot be nil")
	}

	result := &SeedResult{}
	now := time.Now()

	// 1. Seed Product Items and Initial Inventory
	for _, it := range DefaultDemoItems {
		// Check if product exists by SKU
		existing, err := repo.Items().GetBySKU(ctx, it.SKU)
		if err == nil && existing != nil {
			result.ItemsSkipped++
		} else {
			item := &Item{
				ID:        it.ID,
				SKU:       it.SKU,
				Name:      it.Name,
				Price:     it.Price,
				CreatedAt: now,
				CreatedBy: "seeder",
				UpdatedAt: now,
				UpdatedBy: "seeder",
			}
			if err := repo.Items().Create(ctx, item); err != nil {
				if errors.Is(err, ErrDuplicateKey) {
					result.ItemsSkipped++
				} else {
					return nil, fmt.Errorf("failed to seed item %s: %w", it.SKU, err)
				}
			} else {
				result.ItemsCreated++
			}
		}

		// Check and seed inventory
		invExisting, err := repo.Inventories().Get(ctx, it.ID)
		if err == nil && invExisting != nil {
			result.InventoriesSkipped++
		} else {
			inv := &Inventory{
				ItemID:            it.ID,
				Quantity:          it.Stock,
				ReservedQuantity:  0,
				AvailableQuantity: it.Stock,
				CreatedAt:         now,
				CreatedBy:         "seeder",
				UpdatedAt:         now,
				UpdatedBy:         "seeder",
			}
			if err := repo.Inventories().Create(ctx, inv); err != nil {
				if errors.Is(err, ErrDuplicateKey) {
					result.InventoriesSkipped++
				} else {
					return nil, fmt.Errorf("failed to seed inventory for %s: %w", it.ID, err)
				}
			} else {
				result.InventoriesCreated++
			}
		}
	}

	// 2. Seed a sample Baseline Order & Double-Entry Ledger Entry
	demoInvID := "inv_demo_genesis"
	existingInv, err := repo.Billing().GetInvoice(ctx, demoInvID)
	if err == nil && existingInv != nil {
		result.InvoicesSkipped++
	} else {
		sampleAmount := int64(5690000)
		demoInvoice := &Invoice{
			ID:             demoInvID,
			OrderID:        "ord_demo_genesis",
			IdempotencyKey: "ik_demo_genesis",
			Amount:         sampleAmount,
			Status:         "POSTED",
			CreatedAt:      now,
			CreatedBy:      "seeder",
			UpdatedAt:      now,
			UpdatedBy:      "seeder",
		}
		if err := repo.Billing().CreateInvoice(ctx, demoInvoice); err != nil {
			if errors.Is(err, ErrDuplicateKey) {
				result.InvoicesSkipped++
			} else {
				return nil, fmt.Errorf("failed to seed demo invoice: %w", err)
			}
		} else {
			result.InvoicesCreated++

			// Create matching balanced double-entry journal (Rule 10 & 13)
			je := &JournalEntry{
				ID:          "je_demo_genesis",
				InvoiceID:   demoInvID,
				Description: "Initial Sales Order #ord_demo_genesis (cust_acme_corp)",
				TotalAmount: sampleAmount,
				CreatedAt:   now,
				CreatedBy:   "seeder",
				UpdatedAt:   now,
				UpdatedBy:   "seeder",
			}
			lines := []*JournalLine{
				{
					ID:             "jl_demo_genesis_dr",
					JournalEntryID: je.ID,
					AccountCode:    "1100",
					AccountName:    "Accounts Receivable (매출채권)",
					DebitAmount:    sampleAmount,
					CreditAmount:   0,
					CreatedAt:      now,
					CreatedBy:      "seeder",
					UpdatedAt:      now,
					UpdatedBy:      "seeder",
				},
				{
					ID:             "jl_demo_genesis_cr",
					JournalEntryID: je.ID,
					AccountCode:    "4100",
					AccountName:    "Sales Revenue (상품매출)",
					DebitAmount:    0,
					CreditAmount:   sampleAmount,
					CreatedAt:      now,
					CreatedBy:      "seeder",
					UpdatedAt:      now,
					UpdatedBy:      "seeder",
				},
			}
			if err := repo.Billing().CreateJournal(ctx, je, lines); err != nil {
				// Don't fail seeding if journal creation fails due to duplicate
				if !errors.Is(err, ErrDuplicateKey) {
					return nil, fmt.Errorf("failed to seed demo journal: %w", err)
				}
			}
		}
	}

	// 4. Seed B2B Customers (CRM & Credit)
	demoCustomers := []*Customer{
		{
			ID:                 "cust_corp_42",
			Name:               "주식회사 그로브테크",
			TaxID:              "1248100998",
			Tier:               "ENTERPRISE",
			Status:             "ACTIVE",
			CreditLimit:        50000000,
			OutstandingBalance: 0,
			PaymentTerms:       "NET30",
			ContactEmail:       "ap@grovetech.kr",
			ContactPhone:       "02-555-0142",
			CreatedAt:          now,
			CreatedBy:          "seeder",
			UpdatedAt:          now,
			UpdatedBy:          "seeder",
		},
		{
			ID:                 "cust_acme_corp",
			Name:               "주식회사 에이씨엠이",
			TaxID:              "2208162517",
			Tier:               "VIP",
			Status:             "ACTIVE",
			CreditLimit:        20000000,
			OutstandingBalance: 0,
			PaymentTerms:       "NET60",
			ContactEmail:       "finance@acme.co.kr",
			ContactPhone:       "02-555-0199",
			CreatedAt:          now,
			CreatedBy:          "seeder",
			UpdatedAt:          now,
			UpdatedBy:          "seeder",
		},
	}
	for _, cust := range demoCustomers {
		existing, err := repo.Customers().GetByTaxID(ctx, cust.TaxID)
		if err == nil && existing != nil {
			result.CustomersSkipped++
			continue
		}
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("failed to check customer %s: %w", cust.TaxID, err)
		}
		if err := repo.Customers().Create(ctx, cust); err != nil {
			if errors.Is(err, ErrDuplicateKey) {
				result.CustomersSkipped++
			} else {
				return nil, fmt.Errorf("failed to seed customer %s: %w", cust.ID, err)
			}
		} else {
			result.CustomersCreated++
		}
	}

	// 5. Seed Procurement Vendors & Sample Purchase Order
	demoVendors := []*Vendor{
		{
			ID:           "vend_demo_samsung",
			Code:         "VEND-SAMSUNG",
			Name:         "삼성전자 B2B",
			ContactEmail: "b2b@samsung.com",
			ContactPhone: "02-2255-0114",
			PaymentTerms: "NET30",
			Status:       "ACTIVE",
			CreatedAt:    now,
			CreatedBy:    "seeder",
			UpdatedAt:    now,
			UpdatedBy:    "seeder",
		},
		{
			ID:           "vend_demo_lg",
			Code:         "VEND-LG",
			Name:         "LG전자 기업영업",
			ContactEmail: "corp@lge.com",
			ContactPhone: "02-3777-1114",
			PaymentTerms: "NET60",
			Status:       "ACTIVE",
			CreatedAt:    now,
			CreatedBy:    "seeder",
			UpdatedAt:    now,
			UpdatedBy:    "seeder",
		},
	}
	primaryVendorID := "vend_demo_samsung"
	for i, v := range demoVendors {
		existing, err := repo.Procurement().GetVendorByCode(ctx, v.Code)
		if err == nil && existing != nil {
			if i == 0 {
				primaryVendorID = existing.ID
			}
			result.VendorsSkipped++
			continue
		}
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("failed to check vendor %s: %w", v.Code, err)
		}
		if err := repo.Procurement().CreateVendor(ctx, v); err != nil {
			if errors.Is(err, ErrDuplicateKey) {
				result.VendorsSkipped++
			} else {
				return nil, fmt.Errorf("failed to seed vendor %s: %w", v.Code, err)
			}
		} else {
			if i == 0 {
				primaryVendorID = v.ID
			}
			result.VendorsCreated++
		}
	}

	const demoPONumber = "PO-2026-DEMO-01"
	existingPO, err := repo.Procurement().GetPurchaseOrderByNumber(ctx, demoPONumber)
	if err == nil && existingPO != nil {
		result.PurchaseOrdersSkipped++
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("failed to check purchase order %s: %w", demoPONumber, err)
	} else {
		po := &PurchaseOrder{
			ID:          "po_demo_01",
			PONumber:    demoPONumber,
			VendorID:    primaryVendorID,
			TotalAmount: 1500000,
			Status:      "APPROVED",
			CreatedAt:   now,
			CreatedBy:   "seeder",
			UpdatedAt:   now,
			UpdatedBy:   "seeder",
		}
		poItems := []*PurchaseOrderItem{
			{
				ID:               "poi_demo_01",
				POID:             po.ID,
				ItemID:           "item_macbook_pro",
				Quantity:         1,
				ReceivedQuantity: 0,
				UnitPrice:        1500000,
				Subtotal:         1500000,
				CreatedAt:        now,
				CreatedBy:        "seeder",
			},
		}
		if err := repo.Procurement().CreatePurchaseOrder(ctx, po, poItems); err != nil {
			if errors.Is(err, ErrDuplicateKey) {
				result.PurchaseOrdersSkipped++
			} else {
				return nil, fmt.Errorf("failed to seed purchase order %s: %w", demoPONumber, err)
			}
		} else {
			result.PurchaseOrdersCreated++
		}
	}

	// 6. Seed HRM Department & Employees
	techDeptID := "dept_tech"
	existingDept, err := repo.HRM().GetDepartmentByCode(ctx, "TECH")
	if err == nil && existingDept != nil {
		techDeptID = existingDept.ID
		result.DepartmentsSkipped++
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("failed to check department TECH: %w", err)
	} else {
		dept := &Department{
			ID:        techDeptID,
			Code:      "TECH",
			Name:      "기술연구소",
			CreatedAt: now,
			CreatedBy: "seeder",
			UpdatedAt: now,
			UpdatedBy: "seeder",
		}
		if err := repo.HRM().CreateDepartment(ctx, dept); err != nil {
			if errors.Is(err, ErrDuplicateKey) {
				result.DepartmentsSkipped++
			} else {
				return nil, fmt.Errorf("failed to seed department TECH: %w", err)
			}
		} else {
			result.DepartmentsCreated++
		}
	}

	demoEmployees := []*Employee{
		{
			ID:             "emp_admin",
			UserID:         "usr_admin",
			EmployeeNumber: "EMP-2026-001",
			Name:           "시스템관리자",
			Email:          "admin@grove.io",
			Phone:          "010-1000-0001",
			DepartmentID:   techDeptID,
			Position:       "LEAD",
			Status:         "ACTIVE",
			HireDate:       time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC),
			CreatedAt:      now,
			CreatedBy:      "seeder",
			UpdatedAt:      now,
			UpdatedBy:      "seeder",
		},
		{
			ID:             "emp_demo_dev",
			UserID:         "usr_demo_dev",
			EmployeeNumber: "EMP-2026-002",
			Name:           "김그로브",
			Email:          "kim.grove@grove.io",
			Phone:          "010-2000-0002",
			DepartmentID:   techDeptID,
			Position:       "SENIOR",
			Status:         "ACTIVE",
			HireDate:       time.Date(2024, 3, 4, 0, 0, 0, 0, time.UTC),
			CreatedAt:      now,
			CreatedBy:      "seeder",
			UpdatedAt:      now,
			UpdatedBy:      "seeder",
		},
	}
	seededEmpIDs := make([]string, 0, len(demoEmployees))
	for _, emp := range demoEmployees {
		existing, err := repo.HRM().GetEmployeeByNumber(ctx, emp.EmployeeNumber)
		if err == nil && existing != nil {
			seededEmpIDs = append(seededEmpIDs, existing.ID)
			result.EmployeesSkipped++
			continue
		}
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("failed to check employee %s: %w", emp.EmployeeNumber, err)
		}
		if err := repo.HRM().CreateEmployee(ctx, emp); err != nil {
			if errors.Is(err, ErrDuplicateKey) {
				seededEmpIDs = append(seededEmpIDs, emp.ID)
				result.EmployeesSkipped++
			} else {
				return nil, fmt.Errorf("failed to seed employee %s: %w", emp.EmployeeNumber, err)
			}
		} else {
			seededEmpIDs = append(seededEmpIDs, emp.ID)
			result.EmployeesCreated++
		}
	}

	// 7. Seed Payroll Salary Structures, Sample Payroll Run & Payslips
	for idx, empID := range seededEmpIDs {
		existingSal, err := repo.Payroll().GetSalaryStructureByEmployee(ctx, empID)
		if err == nil && existingSal != nil {
			result.SalaryStructuresSkipped++
			continue
		}
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("failed to check salary structure for %s: %w", empID, err)
		}
		baseSalary := int64(5000000)
		if idx > 0 {
			baseSalary = 4500000
		}
		sal := &SalaryStructure{
			ID:                 fmt.Sprintf("sal_demo_%s", empID),
			EmployeeID:         empID,
			BaseSalary:         baseSalary,
			MealAllowance:      200000,
			TransportAllowance: 100000,
			Status:             "ACTIVE",
			CreatedAt:          now,
			CreatedBy:          "seeder",
			UpdatedAt:          now,
			UpdatedBy:          "seeder",
		}
		if err := repo.Payroll().CreateSalaryStructure(ctx, sal); err != nil {
			if errors.Is(err, ErrDuplicateKey) {
				result.SalaryStructuresSkipped++
			} else {
				return nil, fmt.Errorf("failed to seed salary structure for %s: %w", empID, err)
			}
		} else {
			result.SalaryStructuresCreated++
		}
	}

	const demoRunID = "pr_demo_2026_12"
	existingRun, err := repo.Payroll().GetPayrollRun(ctx, demoRunID)
	if err == nil && existingRun != nil {
		result.PayrollRunsSkipped++
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("failed to check payroll run %s: %w", demoRunID, err)
	} else {
		run := &PayrollRun{
			ID:             demoRunID,
			RunNumber:      "PR-2026-12",
			PeriodMonth:    "2026-12",
			TotalGross:     5300000,
			TotalDeduction: 690000,
			TotalNet:       4610000,
			Status:         "APPROVED",
			CreatedAt:      now,
			CreatedBy:      "seeder",
			UpdatedAt:      now,
			UpdatedBy:      "seeder",
		}
		if err := repo.Payroll().CreatePayrollRun(ctx, run); err != nil {
			if errors.Is(err, ErrDuplicateKey) {
				result.PayrollRunsSkipped++
			} else {
				return nil, fmt.Errorf("failed to seed payroll run %s: %w", demoRunID, err)
			}
		} else {
			result.PayrollRunsCreated++
		}
	}

	if len(seededEmpIDs) > 0 {
		existingSlips, err := repo.Payroll().ListPayslipsByRun(ctx, demoRunID)
		if err != nil {
			return nil, fmt.Errorf("failed to check payslips for %s: %w", demoRunID, err)
		}
		if len(existingSlips) > 0 {
			result.PayslipsSkipped += len(existingSlips)
		} else {
			slip := &Payslip{
				ID:                  "ps_demo_2026_12_01",
				PayrollRunID:        demoRunID,
				EmployeeID:          seededEmpIDs[0],
				BaseSalary:          5000000,
				MealAllowance:       200000,
				TransportAllowance:  100000,
				GrossPay:            5300000,
				NationalPension:     225000,
				HealthInsurance:     177250,
				EmploymentInsurance: 47700,
				IncomeTax:           240050,
				TotalDeduction:      690000,
				NetPay:              4610000,
				Status:              "APPROVED",
				CreatedAt:           now,
				CreatedBy:           "seeder",
			}
			if err := repo.Payroll().CreatePayslip(ctx, slip); err != nil {
				if errors.Is(err, ErrDuplicateKey) {
					result.PayslipsSkipped++
				} else {
					return nil, fmt.Errorf("failed to seed payslip %s: %w", slip.ID, err)
				}
			} else {
				result.PayslipsCreated++
			}
		}
	}

	// 8. Seed KR Labor Leave Balances & Overtime Log (if supported by engine)
	if krRepo, ok := repo.(KRLaborProvider); ok && len(seededEmpIDs) > 0 {
		const fiscalYear = int32(2026)
		for _, empID := range seededEmpIDs {
			existingLB, err := krRepo.KRLabor().GetLeaveBalance(ctx, empID, fiscalYear)
			if err == nil && existingLB != nil {
				result.KRLaborSkipped++
				continue
			}
			if err != nil && !errors.Is(err, ErrNotFound) {
				return nil, fmt.Errorf("failed to check leave balance for %s: %w", empID, err)
			}
			lb := &LeaveBalance{
				ID:            fmt.Sprintf("lb_demo_2026_%s", empID),
				EmployeeID:    empID,
				FiscalYear:    fiscalYear,
				AccruedDays:   15,
				UsedDays:      2,
				RemainingDays: 13,
				CreatedAt:     now,
				CreatedBy:     "seeder",
				UpdatedAt:     now,
				UpdatedBy:     "seeder",
			}
			if err := krRepo.KRLabor().UpsertLeaveBalance(ctx, lb); err != nil {
				return nil, fmt.Errorf("failed to seed leave balance for %s: %w", empID, err)
			}
			result.KRLaborCreated++
		}

		const demoOTID = "ot_demo_2026_12_01"
		existingOT, err := krRepo.KRLabor().GetOvertimeLog(ctx, demoOTID)
		if err == nil && existingOT != nil {
			result.KRLaborSkipped++
		} else if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("failed to check overtime log %s: %w", demoOTID, err)
		} else {
			ot := &OvertimeLog{
				ID:                 demoOTID,
				EmployeeID:         seededEmpIDs[0],
				WorkDate:           "2026-12-10",
				PeriodMonth:        "2026-12",
				OvertimeMinutes:    120,
				WeeklyTotalMinutes: 2520,
				Weekly52hExceeded:  false,
				ComputedPay:        71770,
				Status:             "APPROVED",
				ApprovedBy:         "seeder",
				CreatedAt:          now,
				CreatedBy:          "seeder",
				UpdatedAt:          now,
				UpdatedBy:          "seeder",
			}
			if err := krRepo.KRLabor().CreateOvertimeLog(ctx, ot); err != nil {
				if errors.Is(err, ErrDuplicateKey) {
					result.KRLaborSkipped++
				} else {
					return nil, fmt.Errorf("failed to seed overtime log %s: %w", demoOTID, err)
				}
			} else {
				result.KRLaborCreated++
			}
		}
	}

	return result, nil
}
