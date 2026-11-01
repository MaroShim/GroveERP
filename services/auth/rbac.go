package auth

import "strings"

// Standard Granular Permissions
const (
	PermAll = "*"

	// Product
	PermProductRead  = "product.read"
	PermProductWrite = "product.write"

	// Inventory
	PermInventoryRead    = "inventory.read"
	PermInventoryWrite   = "inventory.write"
	PermInventoryRestock = "inventory.restock"

	// Order
	PermOrderRead   = "order.read"
	PermOrderCreate = "order.create"
	PermOrderCancel = "order.cancel"

	// Customer
	PermCustomerRead        = "customer.read"
	PermCustomerWrite       = "customer.write"
	PermCustomerCreditCheck = "customer.credit.check"

	// Finance
	PermFinanceRead           = "finance.read"
	PermFinanceWrite          = "finance.write"
	PermFinanceReceipt        = "finance.receipt"
	PermFinancePayment        = "finance.payment"
	PermFinanceExpenseSubmit  = "finance.expense.submit"
	PermFinanceExpenseApprove = "finance.expense.approve"
	PermFinanceJournalReverse = "finance.journal.reverse"

	// HRM
	PermHRMRead             = "hrm.read"
	PermHRMDepartmentCreate = "hrm.department.create"
	PermHRMEmployeeCreate   = "hrm.employee.create"
	PermHRMEmployeeUpdate   = "hrm.employee.update"
	PermHRMAttendanceRecord = "hrm.attendance.record"

	// Procurement
	PermProcurementRead         = "procurement.read"
	PermProcurementVendorCreate = "procurement.vendor.create"
	PermProcurementOrderCreate  = "procurement.order.create"
	PermProcurementOrderApprove = "procurement.order.approve"
	PermProcurementGoodsReceive = "procurement.goods.receive"

	// Payroll
	PermPayrollRead            = "payroll.read"
	PermPayrollStructureCreate = "payroll.structure.create"
	PermPayrollRunCreate       = "payroll.run.create"
	PermPayrollRunApprove      = "payroll.run.approve"
)

// DefaultRolePermissions maps standard roles to their default granted permissions.
var DefaultRolePermissions = map[string][]string{
	RoleAdmin: {
		PermAll,
	},
	RoleOperator: {
		PermProductRead, PermProductWrite,
		PermInventoryRead, PermInventoryWrite, PermInventoryRestock,
		PermOrderRead, PermOrderCreate,
		PermCustomerRead, PermCustomerWrite, PermCustomerCreditCheck,
		PermFinanceRead, PermFinanceWrite, PermFinanceReceipt, PermFinancePayment, PermFinanceExpenseSubmit,
		PermHRMRead, PermHRMDepartmentCreate, PermHRMEmployeeCreate, PermHRMAttendanceRecord,
		PermProcurementRead, PermProcurementVendorCreate, PermProcurementOrderCreate, PermProcurementOrderApprove, PermProcurementGoodsReceive,
		PermPayrollRead, PermPayrollStructureCreate, PermPayrollRunCreate, PermPayrollRunApprove,
	},
	RoleViewer: {
		PermProductRead,
		PermInventoryRead,
		PermOrderRead,
		PermCustomerRead, PermCustomerCreditCheck,
		PermFinanceRead,
		PermHRMRead,
		PermProcurementRead,
		PermPayrollRead,
	},
}

// HasPermission checks if the given user role possesses the required permission.
// Admin role unconditionally satisfies all permissions.
func HasPermission(userRole string, requiredPerm string) bool {
	if userRole == RoleAdmin {
		return true
	}
	perms, ok := DefaultRolePermissions[userRole]
	if !ok {
		return false
	}
	for _, p := range perms {
		if p == PermAll || p == requiredPerm {
			return true
		}
		if strings.HasSuffix(p, ".*") {
			prefix := strings.TrimSuffix(p, ".*")
			if strings.HasPrefix(requiredPerm, prefix+".") {
				return true
			}
		}
	}
	return false
}
