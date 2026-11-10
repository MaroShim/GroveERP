package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"

	"grove/gateway/handler"
	"grove/gateway/middleware"
	"grove/gateway/router"
	"grove/internal/bridge"
	billingv1 "grove/kitex_gen/billing/v1"
	customerv1 "grove/kitex_gen/customer/v1"
	hrmv1 "grove/kitex_gen/hrm/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	orderv1 "grove/kitex_gen/order/v1"
	procurementv1 "grove/kitex_gen/procurement/v1"
	payrollv1 "grove/kitex_gen/payroll/v1"
	productv1 "grove/kitex_gen/product/v1"
	"grove/services/auth"
)

// mockBridge implements bridge.BridgeRegistry for isolated unit testing
type mockBridge struct {
	products    []*productv1.Product
	orders      []*orderv1.Order
	inventories map[string]int32
	customers   []*customerv1.Customer
	departments []*hrmv1.Department
	employees   []*hrmv1.Employee
	attendances []*hrmv1.Attendance
}

func (m *mockBridge) Product() bridge.ProductBridge     { return &mockProductBridge{m} }
func (m *mockBridge) Inventory() bridge.InventoryBridge { return &mockInventoryBridge{m} }
func (m *mockBridge) Order() bridge.OrderBridge         { return &mockOrderBridge{m} }
func (m *mockBridge) Billing() bridge.BillingBridge     { return &mockBillingBridge{} }
func (m *mockBridge) Customer() bridge.CustomerBridge   { return &mockCustomerBridge{m} }
func (m *mockBridge) HRM() bridge.HRMBridge             { return &mockHRMBridge{m} }
func (m *mockBridge) Procurement() bridge.ProcurementBridge { return &mockProcurementBridge{} }
func (m *mockBridge) Payroll() bridge.PayrollBridge     { return &mockPayrollBridge{} }
func (m *mockBridge) Orchestrator() *bridge.Orchestrator { return nil }
func (m *mockBridge) Mode() string                      { return "monolith" }

type mockPayrollBridge struct{}

func (p *mockPayrollBridge) CreateSalaryStructure(ctx context.Context, req *payrollv1.CreateSalaryStructureRequest) (*payrollv1.CreateSalaryStructureResponse, error) {
	return &payrollv1.CreateSalaryStructureResponse{
		Structure: &payrollv1.SalaryStructure{
			Id:                 "sal_mock",
			EmployeeId:         req.EmployeeId,
			BaseSalary:         req.BaseSalary,
			MealAllowance:      req.MealAllowance,
			TransportAllowance: req.TransportAllowance,
			Status:             "ACTIVE",
		},
	}, nil
}
func (p *mockPayrollBridge) GetSalaryStructure(ctx context.Context, req *payrollv1.GetSalaryStructureRequest) (*payrollv1.GetSalaryStructureResponse, error) {
	return &payrollv1.GetSalaryStructureResponse{
		Structure: &payrollv1.SalaryStructure{
			Id:         "sal_mock",
			EmployeeId: req.EmployeeId,
			BaseSalary: 4000000,
			Status:     "ACTIVE",
		},
	}, nil
}
func (p *mockPayrollBridge) ListSalaryStructures(ctx context.Context, req *payrollv1.ListSalaryStructuresRequest) (*payrollv1.ListSalaryStructuresResponse, error) {
	return &payrollv1.ListSalaryStructuresResponse{
		Structures: []*payrollv1.SalaryStructure{
			{Id: "sal_mock", EmployeeId: "EMP-001", BaseSalary: 4000000, Status: "ACTIVE"},
		},
		Total: 1,
	}, nil
}
func (p *mockPayrollBridge) CreatePayrollRun(ctx context.Context, req *payrollv1.CreatePayrollRunRequest) (*payrollv1.CreatePayrollRunResponse, error) {
	return &payrollv1.CreatePayrollRunResponse{
		Run: &payrollv1.PayrollRun{
			Id:             "run_mock",
			RunNumber:      "PAY-2026-11-001",
			PeriodMonth:    req.PeriodMonth,
			TotalGross:     4300000,
			TotalDeduction: 477800,
			TotalNet:       3822200,
			Status:         "DRAFT",
		},
		Payslips: []*payrollv1.Payslip{
			{
				Id:             "slip_mock",
				PayrollRunId:   "run_mock",
				EmployeeId:     "EMP-001",
				GrossPay:       4300000,
				TotalDeduction: 477800,
				NetPay:         3822200,
				Status:         "GENERATED",
			},
		},
	}, nil
}
func (p *mockPayrollBridge) GetPayrollRun(ctx context.Context, req *payrollv1.GetPayrollRunRequest) (*payrollv1.GetPayrollRunResponse, error) {
	return &payrollv1.GetPayrollRunResponse{
		Run: &payrollv1.PayrollRun{
			Id:          req.Id,
			RunNumber:   "PAY-2026-11-001",
			PeriodMonth: "2026-11",
			Status:      "DRAFT",
		},
	}, nil
}
func (p *mockPayrollBridge) ListPayrollRuns(ctx context.Context, req *payrollv1.ListPayrollRunsRequest) (*payrollv1.ListPayrollRunsResponse, error) {
	return &payrollv1.ListPayrollRunsResponse{
		Runs: []*payrollv1.PayrollRun{
			{Id: "run_mock", RunNumber: "PAY-2026-11-001", PeriodMonth: "2026-11", Status: "DRAFT"},
		},
		Total: 1,
	}, nil
}
func (p *mockPayrollBridge) ApprovePayrollRun(ctx context.Context, req *payrollv1.ApprovePayrollRunRequest) (*payrollv1.ApprovePayrollRunResponse, error) {
	return &payrollv1.ApprovePayrollRunResponse{
		Run: &payrollv1.PayrollRun{
			Id:             req.Id,
			Status:         "APPROVED",
			JournalEntryId: "je_payroll_mock",
		},
		JournalEntryId: "je_payroll_mock",
	}, nil
}
func (p *mockPayrollBridge) ListPayslips(ctx context.Context, req *payrollv1.ListPayslipsRequest) (*payrollv1.ListPayslipsResponse, error) {
	return &payrollv1.ListPayslipsResponse{
		Payslips: []*payrollv1.Payslip{
			{Id: "slip_mock", PayrollRunId: req.PayrollRunId, EmployeeId: "EMP-001", NetPay: 3822200},
		},
		Total: 1,
	}, nil
}

type mockProcurementBridge struct{}

func (p *mockProcurementBridge) CreateVendor(ctx context.Context, req *procurementv1.CreateVendorRequest) (*procurementv1.CreateVendorResponse, error) {
	return &procurementv1.CreateVendorResponse{
		Vendor: &procurementv1.Vendor{
			Id:           "vend_mock",
			Code:         req.Code,
			Name:         req.Name,
			ContactEmail: req.ContactEmail,
			ContactPhone: req.ContactPhone,
			PaymentTerms: req.PaymentTerms,
			Status:       "ACTIVE",
		},
	}, nil
}
func (p *mockProcurementBridge) ListVendors(ctx context.Context, req *procurementv1.ListVendorsRequest) (*procurementv1.ListVendorsResponse, error) {
	return &procurementv1.ListVendorsResponse{Vendors: []*procurementv1.Vendor{}}, nil
}
func (p *mockProcurementBridge) GetVendor(ctx context.Context, req *procurementv1.GetVendorRequest) (*procurementv1.GetVendorResponse, error) {
	return &procurementv1.GetVendorResponse{
		Vendor: &procurementv1.Vendor{Id: req.Id, Code: "VEND-1", Name: "Mock Vendor"},
	}, nil
}
func (p *mockProcurementBridge) CreatePurchaseOrder(ctx context.Context, req *procurementv1.CreatePurchaseOrderRequest) (*procurementv1.CreatePurchaseOrderResponse, error) {
	return &procurementv1.CreatePurchaseOrderResponse{
		Order: &procurementv1.PurchaseOrder{
			Id:          "po_mock",
			PoNumber:    "PO-20261101-0001",
			VendorId:    req.VendorId,
			TotalAmount: 100000,
			Status:      "DRAFT",
		},
	}, nil
}
func (p *mockProcurementBridge) ListPurchaseOrders(ctx context.Context, req *procurementv1.ListPurchaseOrdersRequest) (*procurementv1.ListPurchaseOrdersResponse, error) {
	return &procurementv1.ListPurchaseOrdersResponse{Orders: []*procurementv1.PurchaseOrder{}}, nil
}
func (p *mockProcurementBridge) GetPurchaseOrder(ctx context.Context, req *procurementv1.GetPurchaseOrderRequest) (*procurementv1.GetPurchaseOrderResponse, error) {
	return &procurementv1.GetPurchaseOrderResponse{
		Order: &procurementv1.PurchaseOrder{Id: req.Id, PoNumber: "PO-20261101-0001", Status: "DRAFT"},
	}, nil
}
func (p *mockProcurementBridge) ApprovePurchaseOrder(ctx context.Context, req *procurementv1.ApprovePurchaseOrderRequest) (*procurementv1.ApprovePurchaseOrderResponse, error) {
	return &procurementv1.ApprovePurchaseOrderResponse{
		Order: &procurementv1.PurchaseOrder{
			Id:       req.Id,
			PoNumber: "PO-20261101-0001",
			Status:   "APPROVED",
		},
	}, nil
}
func (p *mockProcurementBridge) ReceiveGoods(ctx context.Context, req *procurementv1.ReceiveGoodsRequest) (*procurementv1.ReceiveGoodsResponse, error) {
	return &procurementv1.ReceiveGoodsResponse{
		Receipt: &procurementv1.GoodsReceipt{
			Id:             "rec_mock",
			PoId:           req.PoId,
			JournalEntryId: "je_mock",
			Status:         "RECEIVED",
		},
		Order: &procurementv1.PurchaseOrder{
			Id:     req.PoId,
			Status: "RECEIVED",
		},
	}, nil
}

type mockProductBridge struct{ m *mockBridge }

func (p *mockProductBridge) GetProduct(ctx context.Context, req *productv1.GetProductRequest) (*productv1.GetProductResponse, error) {
	for _, prod := range p.m.products {
		if prod.Id == req.Id || prod.Sku == req.Sku {
			return &productv1.GetProductResponse{Product: prod}, nil
		}
	}
	return nil, nil
}

func (p *mockProductBridge) ListProducts(ctx context.Context, req *productv1.ListProductsRequest) (*productv1.ListProductsResponse, error) {
	return &productv1.ListProductsResponse{
		Products: p.m.products,
		Total:    int64(len(p.m.products)),
	}, nil
}

func (p *mockProductBridge) CreateProduct(ctx context.Context, req *productv1.CreateProductRequest) (*productv1.CreateProductResponse, error) {
	prod := &productv1.Product{
		Id:    "prod_" + req.Sku,
		Sku:   req.Sku,
		Name:  req.Name,
		Price: req.Price,
	}
	p.m.products = append(p.m.products, prod)
	return &productv1.CreateProductResponse{Product: prod}, nil
}

type mockInventoryBridge struct{ m *mockBridge }

func (i *mockInventoryBridge) GetInventory(ctx context.Context, req *inventoryv1.GetInventoryRequest) (*inventoryv1.GetInventoryResponse, error) {
	return &inventoryv1.GetInventoryResponse{}, nil
}

func (i *mockInventoryBridge) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
	return &inventoryv1.ReserveStockResponse{Success: true}, nil
}

func (i *mockInventoryBridge) DeductStock(ctx context.Context, req *inventoryv1.DeductStockRequest) (*inventoryv1.DeductStockResponse, error) {
	return &inventoryv1.DeductStockResponse{Success: true}, nil
}

func (i *mockInventoryBridge) ReleaseStock(ctx context.Context, req *inventoryv1.ReleaseStockRequest) (*inventoryv1.ReleaseStockResponse, error) {
	return &inventoryv1.ReleaseStockResponse{Success: true}, nil
}

func (i *mockInventoryBridge) ListInventory(ctx context.Context, req *inventoryv1.ListInventoryRequest) (*inventoryv1.ListInventoryResponse, error) {
	var items []*inventoryv1.Inventory
	for itemID, qty := range i.m.inventories {
		items = append(items, &inventoryv1.Inventory{
			ItemId:            itemID,
			Quantity:          qty,
			ReservedQuantity:  0,
			AvailableQuantity: qty,
		})
	}
	return &inventoryv1.ListInventoryResponse{Items: items}, nil
}

func (i *mockInventoryBridge) RestoreStock(ctx context.Context, req *inventoryv1.RestoreStockRequest) (*inventoryv1.RestoreStockResponse, error) {
	if i.m.inventories != nil {
		i.m.inventories[req.ItemId] += req.Quantity
	}
	return &inventoryv1.RestoreStockResponse{Success: true}, nil
}

func (i *mockInventoryBridge) Restock(ctx context.Context, req *inventoryv1.RestockRequest) (*inventoryv1.RestockResponse, error) {
	if i.m.inventories != nil {
		i.m.inventories[req.ItemId] += req.Quantity
	}
	return &inventoryv1.RestockResponse{
		Success: true,
		Inventory: &inventoryv1.Inventory{
			ItemId:            req.ItemId,
			Quantity:          i.m.inventories[req.ItemId],
			AvailableQuantity: i.m.inventories[req.ItemId],
		},
	}, nil
}

func (i *mockInventoryBridge) TransferStock(ctx context.Context, req *inventoryv1.TransferStockRequest) (*inventoryv1.TransferStockResponse, error) {
	return &inventoryv1.TransferStockResponse{Success: true}, nil
}

func (i *mockInventoryBridge) CreateWarehouse(ctx context.Context, req *inventoryv1.CreateWarehouseRequest) (*inventoryv1.CreateWarehouseResponse, error) {
	return &inventoryv1.CreateWarehouseResponse{
		Warehouse: &inventoryv1.Warehouse{
			Id:   "wh_" + req.Code,
			Code: req.Code,
			Name: req.Name,
		},
	}, nil
}

func (i *mockInventoryBridge) ListWarehouses(ctx context.Context, req *inventoryv1.ListWarehousesRequest) (*inventoryv1.ListWarehousesResponse, error) {
	return &inventoryv1.ListWarehousesResponse{}, nil
}

type mockOrderBridge struct{ m *mockBridge }

func (o *mockOrderBridge) CreateOrder(ctx context.Context, req *orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error) {
	var total int64
	var items []*orderv1.OrderItem
	for idx, it := range req.Items {
		total += int64(it.Quantity) * it.UnitPrice
		items = append(items, &orderv1.OrderItem{
			Id:        "item_" + string(rune('0'+idx)),
			ItemId:    it.ItemId,
			Quantity:  it.Quantity,
			UnitPrice: it.UnitPrice,
		})
	}
	ord := &orderv1.Order{
		Id:             "ord_test_99",
		CustomerId:     req.CustomerId,
		TotalAmount:    total,
		Status:         "PENDING",
		IdempotencyKey: req.IdempotencyKey,
		Items:          items,
	}
	o.m.orders = append(o.m.orders, ord)
	return &orderv1.CreateOrderResponse{Order: ord}, nil
}

func (o *mockOrderBridge) GetOrder(ctx context.Context, req *orderv1.GetOrderRequest) (*orderv1.GetOrderResponse, error) {
	for _, ord := range o.m.orders {
		if ord.Id == req.Id {
			return &orderv1.GetOrderResponse{Order: ord}, nil
		}
	}
	return nil, nil
}

func (o *mockOrderBridge) ListOrders(ctx context.Context, req *orderv1.ListOrdersRequest) (*orderv1.ListOrdersResponse, error) {
	return &orderv1.ListOrdersResponse{
		Orders: o.m.orders,
		Total:  int64(len(o.m.orders)),
	}, nil
}

func (o *mockOrderBridge) CancelOrder(ctx context.Context, req *orderv1.CancelOrderRequest) (*orderv1.CancelOrderResponse, error) {
	for _, ord := range o.m.orders {
		if ord.Id == req.Id {
			ord.Status = "CANCELLED"
			return &orderv1.CancelOrderResponse{Order: ord}, nil
		}
	}
	return nil, errors.New("order not found")
}

type mockBillingBridge struct{}

func (b *mockBillingBridge) CreateInvoice(ctx context.Context, req *billingv1.CreateInvoiceRequest) (*billingv1.CreateInvoiceResponse, error) {
	return &billingv1.CreateInvoiceResponse{}, nil
}

func (b *mockBillingBridge) GetInvoice(ctx context.Context, req *billingv1.GetInvoiceRequest) (*billingv1.GetInvoiceResponse, error) {
	return &billingv1.GetInvoiceResponse{}, nil
}

func (b *mockBillingBridge) ListInvoices(ctx context.Context, req *billingv1.ListInvoicesRequest) (*billingv1.ListInvoicesResponse, error) {
	return &billingv1.ListInvoicesResponse{}, nil
}

func (b *mockBillingBridge) CreateReversal(ctx context.Context, req *billingv1.CreateReversalRequest) (*billingv1.CreateReversalResponse, error) {
	return &billingv1.CreateReversalResponse{Success: true, ReversalJournalId: "je_rev_mock"}, nil
}

func (b *mockBillingBridge) ListAccounts(ctx context.Context, req *billingv1.ListAccountsRequest) (*billingv1.ListAccountsResponse, error) {
	return &billingv1.ListAccountsResponse{}, nil
}

func (b *mockBillingBridge) CreateAccount(ctx context.Context, req *billingv1.CreateAccountRequest) (*billingv1.CreateAccountResponse, error) {
	return &billingv1.CreateAccountResponse{}, nil
}

func (b *mockBillingBridge) RecordPaymentReceipt(ctx context.Context, req *billingv1.RecordPaymentReceiptRequest) (*billingv1.RecordPaymentReceiptResponse, error) {
	return &billingv1.RecordPaymentReceiptResponse{Success: true}, nil
}

func (b *mockBillingBridge) RecordVendorPayment(ctx context.Context, req *billingv1.RecordVendorPaymentRequest) (*billingv1.RecordVendorPaymentResponse, error) {
	return &billingv1.RecordVendorPaymentResponse{Success: true}, nil
}

func (b *mockBillingBridge) SubmitExpenseClaim(ctx context.Context, req *billingv1.SubmitExpenseClaimRequest) (*billingv1.SubmitExpenseClaimResponse, error) {
	return &billingv1.SubmitExpenseClaimResponse{}, nil
}

func (b *mockBillingBridge) ApproveExpenseClaim(ctx context.Context, req *billingv1.ApproveExpenseClaimRequest) (*billingv1.ApproveExpenseClaimResponse, error) {
	return &billingv1.ApproveExpenseClaimResponse{Success: true}, nil
}

func (b *mockBillingBridge) ListExpenseClaims(ctx context.Context, req *billingv1.ListExpenseClaimsRequest) (*billingv1.ListExpenseClaimsResponse, error) {
	return &billingv1.ListExpenseClaimsResponse{}, nil
}

type mockCustomerBridge struct {
	m *mockBridge
}

func (c *mockCustomerBridge) GetCustomer(ctx context.Context, req *customerv1.GetCustomerRequest) (*customerv1.GetCustomerResponse, error) {
	for _, cust := range c.m.customers {
		if cust.Id == req.Id {
			return &customerv1.GetCustomerResponse{Item: cust}, nil
		}
	}
	return nil, errors.New("customer not found")
}

func (c *mockCustomerBridge) CreateCustomer(ctx context.Context, req *customerv1.CreateCustomerRequest) (*customerv1.CreateCustomerResponse, error) {
	cust := &customerv1.Customer{
		Id:           "cust_" + req.Name,
		Name:         req.Name,
		TaxId:        req.TaxId,
		Tier:         req.Tier,
		CreditLimit:  req.CreditLimit,
		PaymentTerms: req.PaymentTerms,
		Status:       "ACTIVE",
	}
	c.m.customers = append(c.m.customers, cust)
	return &customerv1.CreateCustomerResponse{Item: cust}, nil
}

func (c *mockCustomerBridge) UpdateCustomer(ctx context.Context, req *customerv1.UpdateCustomerRequest) (*customerv1.UpdateCustomerResponse, error) {
	for _, cust := range c.m.customers {
		if cust.Id == req.Id {
			if req.Name != "" {
				cust.Name = req.Name
			}
			if req.CreditLimit > 0 {
				cust.CreditLimit = req.CreditLimit
			}
			if req.Status != "" {
				cust.Status = req.Status
			}
			return &customerv1.UpdateCustomerResponse{Item: cust}, nil
		}
	}
	return nil, errors.New("customer not found")
}

func (c *mockCustomerBridge) ListCustomers(ctx context.Context, req *customerv1.ListCustomersRequest) (*customerv1.ListCustomersResponse, error) {
	return &customerv1.ListCustomersResponse{
		Items: c.m.customers,
		Total: int64(len(c.m.customers)),
	}, nil
}

func (c *mockCustomerBridge) CheckCreditLimit(ctx context.Context, req *customerv1.CheckCreditLimitRequest) (*customerv1.CheckCreditLimitResponse, error) {
	for _, cust := range c.m.customers {
		if cust.Id == req.CustomerId {
			avail := cust.CreditLimit - cust.OutstandingBalance
			if req.OrderAmount > avail {
				return &customerv1.CheckCreditLimitResponse{
					Allowed:        false,
					CreditLimit:    cust.CreditLimit,
					CurrentBalance: cust.OutstandingBalance,
					Reason:         "credit limit exceeded",
				}, nil
			}
			return &customerv1.CheckCreditLimitResponse{
				Allowed:        true,
				CreditLimit:    cust.CreditLimit,
				CurrentBalance: cust.OutstandingBalance,
			}, nil
		}
	}
	return &customerv1.CheckCreditLimitResponse{
		Allowed: false,
		Reason:  "customer not found",
	}, nil
}

func (c *mockCustomerBridge) AdjustBalance(ctx context.Context, req *customerv1.AdjustBalanceRequest) (*customerv1.AdjustBalanceResponse, error) {
	for _, cust := range c.m.customers {
		if cust.Id == req.CustomerId {
			prev := cust.OutstandingBalance
			cust.OutstandingBalance += req.DeltaAmount
			return &customerv1.AdjustBalanceResponse{
				Item:            cust,
				PreviousBalance: prev,
				NewBalance:      cust.OutstandingBalance,
			}, nil
		}
	}
	return nil, errors.New("customer not found")
}

type mockHRMBridge struct {
	m *mockBridge
}

func (h *mockHRMBridge) CreateDepartment(ctx context.Context, req *hrmv1.CreateDepartmentRequest) (*hrmv1.CreateDepartmentResponse, error) {
	dept := &hrmv1.Department{
		Id:        "dept_" + strings.ToLower(req.Code),
		Code:      req.Code,
		Name:      req.Name,
		ParentId:  req.ParentId,
		ManagerId: req.ManagerId,
	}
	h.m.departments = append(h.m.departments, dept)
	return &hrmv1.CreateDepartmentResponse{Item: dept}, nil
}

func (h *mockHRMBridge) GetDepartment(ctx context.Context, req *hrmv1.GetDepartmentRequest) (*hrmv1.GetDepartmentResponse, error) {
	for _, d := range h.m.departments {
		if d.Id == req.Id {
			return &hrmv1.GetDepartmentResponse{Item: d}, nil
		}
	}
	return nil, errors.New("department not found")
}

func (h *mockHRMBridge) ListDepartments(ctx context.Context, req *hrmv1.ListDepartmentsRequest) (*hrmv1.ListDepartmentsResponse, error) {
	return &hrmv1.ListDepartmentsResponse{
		Items: h.m.departments,
		Total: int64(len(h.m.departments)),
	}, nil
}

func (h *mockHRMBridge) CreateEmployee(ctx context.Context, req *hrmv1.CreateEmployeeRequest) (*hrmv1.CreateEmployeeResponse, error) {
	emp := &hrmv1.Employee{
		Id:             "emp_" + req.EmployeeNumber,
		EmployeeNumber: req.EmployeeNumber,
		UserId:         req.UserId,
		DepartmentId:   req.DepartmentId,
		Name:           req.Name,
		Email:          req.Email,
		Phone:          req.Phone,
		Position:       req.Position,
		Status:         "ACTIVE",
		HireDate:       req.HireDate,
	}
	h.m.employees = append(h.m.employees, emp)
	return &hrmv1.CreateEmployeeResponse{Item: emp}, nil
}

func (h *mockHRMBridge) GetEmployee(ctx context.Context, req *hrmv1.GetEmployeeRequest) (*hrmv1.GetEmployeeResponse, error) {
	for _, e := range h.m.employees {
		if e.Id == req.Id {
			return &hrmv1.GetEmployeeResponse{Item: e}, nil
		}
	}
	return nil, errors.New("employee not found")
}

func (h *mockHRMBridge) GetEmployeeByUserID(ctx context.Context, req *hrmv1.GetEmployeeByUserIDRequest) (*hrmv1.GetEmployeeByUserIDResponse, error) {
	for _, e := range h.m.employees {
		if e.UserId == req.UserId {
			return &hrmv1.GetEmployeeByUserIDResponse{Item: e}, nil
		}
	}
	return nil, errors.New("employee not found")
}

func (h *mockHRMBridge) ListEmployees(ctx context.Context, req *hrmv1.ListEmployeesRequest) (*hrmv1.ListEmployeesResponse, error) {
	return &hrmv1.ListEmployeesResponse{
		Items: h.m.employees,
		Total: int64(len(h.m.employees)),
	}, nil
}

func (h *mockHRMBridge) UpdateEmployeeStatus(ctx context.Context, req *hrmv1.UpdateEmployeeStatusRequest) (*hrmv1.UpdateEmployeeStatusResponse, error) {
	for _, e := range h.m.employees {
		if e.Id == req.Id {
			e.Status = req.Status
			return &hrmv1.UpdateEmployeeStatusResponse{Item: e}, nil
		}
	}
	return nil, errors.New("employee not found")
}

func (h *mockHRMBridge) RecordAttendance(ctx context.Context, req *hrmv1.RecordAttendanceRequest) (*hrmv1.RecordAttendanceResponse, error) {
	att := &hrmv1.Attendance{
		Id:         "att_test",
		EmployeeId: req.EmployeeId,
		WorkDate:   req.WorkDate,
		CheckIn:    req.CheckIn,
		CheckOut:   req.CheckOut,
		Status:     req.Status,
		Notes:      req.Notes,
	}
	h.m.attendances = append(h.m.attendances, att)
	return &hrmv1.RecordAttendanceResponse{Item: att}, nil
}

func (h *mockHRMBridge) ListAttendances(ctx context.Context, req *hrmv1.ListAttendancesRequest) (*hrmv1.ListAttendancesResponse, error) {
	return &hrmv1.ListAttendancesResponse{
		Items: h.m.attendances,
		Total: int64(len(h.m.attendances)),
	}, nil
}


func TestWebDashboardE2E(t *testing.T) {
	mb := &mockBridge{
		products: []*productv1.Product{
			{Id: "p1", Sku: "SKU-INIT", Name: "Initial Server", Price: 1200000},
		},
		inventories: make(map[string]int32),
	}

	h := server.Default(server.WithHostPorts(":0"))
	router.RegisterRoutes(h, mb)

	// 1. Root redirect to /dashboard
	wRoot := ut.PerformRequest(h.Engine, "GET", "/", nil)
	if wRoot.Result().StatusCode() != http.StatusFound {
		t.Errorf("expected 302 redirect from root, got %d", wRoot.Result().StatusCode())
	}

	// 2. GET /dashboard (Full HTML view - Overview default)
	wDash := ut.PerformRequest(h.Engine, "GET", "/dashboard", nil)
	if wDash.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from /dashboard, got %d, body: %s", wDash.Result().StatusCode(), string(wDash.Result().Body()))
	}
	body := string(wDash.Result().Body())
	if !strings.Contains(body, "[GROVE-ERP]") {
		t.Errorf("expected header banner in dashboard body")
	}
	if !strings.Contains(body, "htmx.org") {
		t.Errorf("expected htmx script injection in dashboard")
	}
	if !strings.Contains(body, "JAEGER :16686") {
		t.Errorf("expected Jaeger link in dashboard header")
	}
	if !strings.Contains(body, "[NAVIGATION]") || !strings.Contains(body, "Logistics") {
		t.Errorf("expected enterprise LNB navigation in dashboard shell")
	}
	if !strings.Contains(body, "toggleGroveTheme") {
		t.Errorf("expected theme toggle script in dashboard")
	}
	if !strings.Contains(body, "grove_bg.jpg") {
		t.Errorf("expected atmospheric grove_bg.jpg in dashboard CSS background")
	}

	// 1.1 Verify Static Asset Serving (Rule 1: Embedded pure static binaries)
	wStatic := ut.PerformRequest(h.Engine, "GET", "/static/grove_bg.jpg", nil)
	if wStatic.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from /static/grove_bg.jpg, got %d", wStatic.Result().StatusCode())
	}
	if ct := string(wStatic.Result().Header.ContentType()); !strings.Contains(ct, "image/jpeg") {
		t.Errorf("expected Content-Type image/jpeg for grove_bg.jpg, got %s", ct)
	}

	// 2.1 GET /dashboard?tab=logistics (Full HTML view with logistics active)
	wLogistics := ut.PerformRequest(h.Engine, "GET", "/dashboard?tab=logistics", nil)
	if wLogistics.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from /dashboard?tab=logistics, got %d", wLogistics.Result().StatusCode())
	}
	logisticsBody := string(wLogistics.Result().Body())
	if !strings.Contains(logisticsBody, "Initial Server") {
		t.Errorf("expected initial product in logistics tab")
	}

	// 2.2 Verify Modular View Partials (hx-get /dashboard/views/*)
	views := []struct {
		url      string
		expected string
	}{
		{"/dashboard/views/overview", "[SYS.01] Platform Operational Topology"},
		{"/dashboard/views/crm", "[CRM.01] B2B Customers"},
		{"/dashboard/views/logistics", "[PRD.02] Product Catalog SSOT"},
		{"/dashboard/views/finance", "[FIN.01] Standard Chart of Accounts"},
		{"/dashboard/views/hrm", "[HRM.01] Departments"},
		{"/dashboard/views/events", "[DLQ.06] Dead Letter Queue"},
	}
	for _, v := range views {
		wView := ut.PerformRequest(h.Engine, "GET", v.url, nil)
		if wView.Result().StatusCode() != http.StatusOK {
			t.Errorf("expected 200 from %s, got %d", v.url, wView.Result().StatusCode())
		}
		if !strings.Contains(string(wView.Result().Body()), v.expected) {
			t.Errorf("expected %q in %s body", v.expected, v.url)
		}
	}

	// 3. GET /dashboard/status (HTMX 5s polling fragment)
	wStatus := ut.PerformRequest(h.Engine, "GET", "/dashboard/status", nil)
	if wStatus.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from /dashboard/status, got %d", wStatus.Result().StatusCode())
	}
	statusBody := string(wStatus.Result().Body())
	if !strings.Contains(statusBody, "Runtime Mode") || !strings.Contains(statusBody, "DB Engine") {
		t.Errorf("expected status metrics in partial, got: %s", statusBody)
	}

	// 4. POST /dashboard/products (HTMX form submission)
	prodForm := url.Values{}
	prodForm.Set("sku", "KEYBOARD-RGB")
	prodForm.Set("name", "Mechanical Keyboard")
	prodForm.Set("price", "89000")
	prodForm.Set("description", "Cherry MX Blue switches")

	wProd := ut.PerformRequest(h.Engine, "POST", "/dashboard/products",
		&ut.Body{Body: strings.NewReader(prodForm.Encode()), Len: len(prodForm.Encode())},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
	)
	if wProd.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from POST /dashboard/products, got %d", wProd.Result().StatusCode())
	}
	prodBody := string(wProd.Result().Body())
	if !strings.Contains(prodBody, "KEYBOARD-RGB") || !strings.Contains(prodBody, "Mechanical Keyboard") {
		t.Errorf("expected new product in returned partial, got: %s", prodBody)
	}

	// 5. POST /dashboard/orders (HTMX order dispatch)
	ordForm := url.Values{}
	ordForm.Set("customer_id", "cust_corp_42")
	ordForm.Set("sku", "KEYBOARD-RGB")
	ordForm.Set("quantity", "2")
	ordForm.Set("price", "89000")

	wOrd := ut.PerformRequest(h.Engine, "POST", "/dashboard/orders",
		&ut.Body{Body: strings.NewReader(ordForm.Encode()), Len: len(ordForm.Encode())},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
	)
	if wOrd.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from POST /dashboard/orders, got %d", wOrd.Result().StatusCode())
	}
	ordBody := string(wOrd.Result().Body())
	if !strings.Contains(ordBody, "cust_corp_42") || !strings.Contains(ordBody, "178000") {
		t.Errorf("expected new order in returned partial, got: %s", ordBody)
	}

	// 6. GET /dashboard/inventory (HTMX inventory polling fragment)
	wInv := ut.PerformRequest(h.Engine, "GET", "/dashboard/inventory", nil)
	if wInv.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from /dashboard/inventory, got %d", wInv.Result().StatusCode())
	}
	invBody := string(wInv.Result().Body())
	if !strings.Contains(invBody, "inventory-table-wrapper") {
		t.Errorf("expected inventory table wrapper in partial, got: %s", invBody)
	}

	// 6.1 POST /dashboard/inventory/:id/restock (HTMX one-click restock)
	restockForm := url.Values{}
	restockForm.Set("warehouse_id", "wh_default")
	restockForm.Set("quantity", "50")
	wRestock := ut.PerformRequest(h.Engine, "POST", "/dashboard/inventory/item_hermetic_aeron/restock",
		&ut.Body{Body: strings.NewReader(restockForm.Encode()), Len: len(restockForm.Encode())},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
	)
	if wRestock.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from POST /dashboard/inventory/:id/restock, got %d", wRestock.Result().StatusCode())
	}
	restockBody := string(wRestock.Result().Body())
	if !strings.Contains(restockBody, "inventory-table-wrapper") {
		t.Errorf("expected updated inventory table wrapper in restock partial, got: %s", restockBody)
	}

	// 7. GET /dashboard/ledger (HTMX ledger polling fragment)
	wLedger := ut.PerformRequest(h.Engine, "GET", "/dashboard/ledger", nil)
	if wLedger.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from /dashboard/ledger, got %d", wLedger.Result().StatusCode())
	}
	ledgerBody := string(wLedger.Result().Body())
	if !strings.Contains(ledgerBody, "ledger-table-wrapper") {
		t.Errorf("expected ledger table wrapper in partial, got: %s", ledgerBody)
	}
}


func TestWebDashboardAuthAndRBAC(t *testing.T) {
	mb := &mockBridge{
		products:    []*productv1.Product{},
		inventories: make(map[string]int32),
	}

	h := server.Default(server.WithHostPorts(":0"))
	router.RegisterRoutes(h, mb)

	// 1. GET /dashboard/auth/modal -> 200 OK with modal HTML
	wModal := ut.PerformRequest(h.Engine, "GET", "/dashboard/auth/modal", nil)
	if wModal.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from /dashboard/auth/modal, got %d", wModal.Result().StatusCode())
	}
	modalBody := string(wModal.Result().Body())
	if !strings.Contains(modalBody, "login-modal") || !strings.Contains(modalBody, "Authentication") {
		t.Errorf("expected login modal markup in body: %s", modalBody)
	}

	// 2. POST /dashboard/auth/login with invalid credentials -> returns error alert
	badForm := url.Values{}
	badForm.Set("email", "admin@grove.io")
	badForm.Set("password", "wrongpwd")
	wBadLogin := ut.PerformRequest(h.Engine, "POST", "/dashboard/auth/login",
		&ut.Body{Body: strings.NewReader(badForm.Encode()), Len: len(badForm.Encode())},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
		ut.Header{Key: "HX-Request", Value: "true"},
	)
	if wBadLogin.Result().StatusCode() != http.StatusOK || !strings.Contains(string(wBadLogin.Result().Body()), "Invalid credentials") {
		t.Errorf("expected error alert for bad credentials: %s", string(wBadLogin.Result().Body()))
	}

	// 3. POST /dashboard/auth/login with valid admin credentials -> 200 OK with auth-bar & OOB modal close
	adminForm := url.Values{}
	adminForm.Set("email", "admin@grove.io")
	adminForm.Set("password", "grove1234!")
	wLogin := ut.PerformRequest(h.Engine, "POST", "/dashboard/auth/login",
		&ut.Body{Body: strings.NewReader(adminForm.Encode()), Len: len(adminForm.Encode())},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
		ut.Header{Key: "HX-Request", Value: "true"},
	)
	if wLogin.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from valid login, got %d", wLogin.Result().StatusCode())
	}
	loginBody := string(wLogin.Result().Body())
	if !strings.Contains(loginBody, "admin@grove.io") || !strings.Contains(loginBody, "admin") {
		t.Errorf("expected admin claims in auth-bar: %s", loginBody)
	}
	if !strings.Contains(loginBody, `hx-swap-oob="innerHTML"`) {
		t.Errorf("expected modal close OOB swap in response: %s", loginBody)
	}

	// Verify Set-Cookie header contains grove_token
	setCookie := string(wLogin.Result().Header.Peek("Set-Cookie"))
	if !strings.Contains(setCookie, "grove_token=") {
		t.Errorf("expected Set-Cookie grove_token, got: %s", setCookie)
	}

	// 4. Test RBAC: Generate Viewer token and verify write operations are blocked
	viewerToken, err := auth.GenerateToken("usr_viewer", "viewer@grove.io", auth.RoleViewer, router.DefaultDevJWTSecret, time.Hour)
	if err != nil {
		t.Fatalf("failed to generate viewer token: %v", err)
	}

	// Attempt POST /dashboard/products as Viewer -> Should return Permission Denied alert
	prodForm := url.Values{}
	prodForm.Set("sku", "MONITOR-4K")
	prodForm.Set("name", "4K OLED Monitor")
	prodForm.Set("price", "990000")
	wDeniedProd := ut.PerformRequest(h.Engine, "POST", "/dashboard/products",
		&ut.Body{Body: strings.NewReader(prodForm.Encode()), Len: len(prodForm.Encode())},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
		ut.Header{Key: "Cookie", Value: middleware.CookieTokenName + "=" + viewerToken},
	)
	if wDeniedProd.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 with error alert, got %d", wDeniedProd.Result().StatusCode())
	}
	if !strings.Contains(string(wDeniedProd.Result().Body()), "Permission Denied") {
		t.Errorf("expected permission denied alert for viewer creating product: %s", string(wDeniedProd.Result().Body()))
	}

	// Attempt POST /dashboard/orders as Viewer -> Should return Permission Denied alert
	ordForm := url.Values{}
	ordForm.Set("customer_id", "cust_corp_42")
	ordForm.Set("sku", "MONITOR-4K")
	ordForm.Set("quantity", "1")
	ordForm.Set("price", "990000")
	wDeniedOrd := ut.PerformRequest(h.Engine, "POST", "/dashboard/orders",
		&ut.Body{Body: strings.NewReader(ordForm.Encode()), Len: len(ordForm.Encode())},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
		ut.Header{Key: "Cookie", Value: middleware.CookieTokenName + "=" + viewerToken},
	)
	if wDeniedOrd.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 with error alert, got %d", wDeniedOrd.Result().StatusCode())
	}
	if !strings.Contains(string(wDeniedOrd.Result().Body()), "Permission Denied") {
		t.Errorf("expected permission denied alert for viewer dispatching order: %s", string(wDeniedOrd.Result().Body()))
	}

	// 5. POST /dashboard/auth/logout -> Returns guest auth-bar
	wLogout := ut.PerformRequest(h.Engine, "POST", "/dashboard/auth/logout", nil,
		ut.Header{Key: "HX-Request", Value: "true"},
	)
	if wLogout.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from logout, got %d", wLogout.Result().StatusCode())
	}
	logoutBody := string(wLogout.Result().Body())
	if !strings.Contains(logoutBody, "GUEST") || !strings.Contains(logoutBody, "[LOGIN]") {
		t.Errorf("expected guest auth-bar after logout: %s", logoutBody)
	}

	// 6. Test JSON API /api/auth/login and /api/auth/logout
	wJSONLogin := ut.PerformRequest(h.Engine, "POST", "/api/auth/login",
		&ut.Body{Body: strings.NewReader(`{"email":"operator@grove.io","password":"grove1234!"}`), Len: 56},
		ut.Header{Key: "Content-Type", Value: "application/json"},
	)
	if wJSONLogin.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from JSON login, got %d", wJSONLogin.Result().StatusCode())
	}
	var jsonResp struct {
		Token string           `json:"token"`
		User  *auth.UserClaims `json:"user"`
	}
	if err := json.Unmarshal(wJSONLogin.Result().Body(), &jsonResp); err != nil {
		t.Fatalf("failed to unmarshal JSON login response: %v", err)
	}
	if jsonResp.Token == "" || jsonResp.User.Role != auth.RoleOperator {
		t.Errorf("unexpected JSON login payload: %+v", jsonResp)
	}

	// 7. Test Stage 3 client_hash JSON login
	clientHash := auth.ComputeClientHash("admin@grove.io", "grove1234!")
	bodyStr := fmt.Sprintf(`{"email":"admin@grove.io","client_hash":"%s"}`, clientHash)
	wPreHashLogin := ut.PerformRequest(h.Engine, "POST", "/api/auth/login",
		&ut.Body{Body: strings.NewReader(bodyStr), Len: len(bodyStr)},
		ut.Header{Key: "Content-Type", Value: "application/json"},
	)
	if wPreHashLogin.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 from pre-hash JSON login, got %d, body: %s", wPreHashLogin.Result().StatusCode(), string(wPreHashLogin.Result().Body()))
	}
	var preHashResp struct {
		Token string           `json:"token"`
		User  *auth.UserClaims `json:"user"`
	}
	if err := json.Unmarshal(wPreHashLogin.Result().Body(), &preHashResp); err != nil {
		t.Fatalf("failed to unmarshal pre-hash login response: %v", err)
	}
	if preHashResp.Token == "" || preHashResp.User.Role != auth.RoleAdmin {
		t.Errorf("unexpected pre-hash login payload: %+v", preHashResp)
	}
}

func TestDashboardStatusMetricsCaching(t *testing.T) {
	mb := &mockBridge{
		products: []*productv1.Product{
			{Id: "p1", Sku: "SKU-CACHE-1", Name: "Server 1", Price: 1000},
		},
		orders:      []*orderv1.Order{},
		inventories: make(map[string]int32),
	}

	h := server.Default(server.WithHostPorts(":0"))
	dashHandler, err := handler.NewDashboardHandler(mb, handler.WithStatusTTL(200*time.Millisecond))
	if err != nil {
		t.Fatalf("failed to create dashboard handler: %v", err)
	}

	h.GET("/dashboard/status", dashHandler.GetStatus)
	h.POST("/dashboard/products", dashHandler.CreateProduct)

	// 1. Initial status request
	w1 := ut.PerformRequest(h.Engine, "GET", "/dashboard/status", nil)
	if w1.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200, got %d", w1.Result().StatusCode())
	}
	body1 := string(w1.Result().Body())
	if !strings.Contains(body1, ">1<") {
		t.Fatalf("expected product count 1, got %s", body1)
	}

	// 2. Direct mutation behind the scenes (simulating external DB change)
	mb.products = append(mb.products, &productv1.Product{
		Id: "p2", Sku: "SKU-CACHE-2", Name: "Server 2", Price: 2000,
	})

	// 3. Status request within TTL -> should return cached count (1)
	w2 := ut.PerformRequest(h.Engine, "GET", "/dashboard/status", nil)
	if w2.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200, got %d", w2.Result().StatusCode())
	}
	body2 := string(w2.Result().Body())
	if !strings.Contains(body2, ">1<") {
		t.Fatalf("expected cached product count 1 within TTL, got %s", body2)
	}

	// 4. Invalidate cache via CreateProduct or InvalidateStatusCache
	dashHandler.InvalidateStatusCache()

	// 5. Status request after cache invalidation -> should return fresh count (2)
	w3 := ut.PerformRequest(h.Engine, "GET", "/dashboard/status", nil)
	if w3.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200, got %d", w3.Result().StatusCode())
	}
	body3 := string(w3.Result().Body())
	if !strings.Contains(body3, ">2<") {
		t.Fatalf("expected refreshed product count 2 after invalidation, got %s", body3)
	}

	// 6. Concurrent read safety check
	done := make(chan bool)
	for i := 0; i < 20; i++ {
		go func() {
			w := ut.PerformRequest(h.Engine, "GET", "/dashboard/status", nil)
			if w.Result().StatusCode() != http.StatusOK {
				t.Errorf("concurrent status request failed")
			}
			done <- true
		}()
	}
	for i := 0; i < 20; i++ {
		<-done
	}
}

func TestWebDashboard_Customers(t *testing.T) {
	mb := &mockBridge{
		customers: []*customerv1.Customer{
			{
				Id:                 "cust_demo_1",
				Name:               "Alpha Tech",
				TaxId:              "111-22-33333",
				Tier:               "VIP",
				Status:             "ACTIVE",
				CreditLimit:        10000000,
				OutstandingBalance: 2000000,
				PaymentTerms:       "NET30",
			},
		},
	}

	h := server.Default(server.WithHostPorts(":0"))
	router.RegisterRoutes(h, mb)

	// 1. GET /dashboard/customers
	wList := ut.PerformRequest(h.Engine, "GET", "/dashboard/customers", nil)
	if wList.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 OK for GET /dashboard/customers, got %d", wList.Result().StatusCode())
	}
	body := string(wList.Result().Body())
	if !strings.Contains(body, "Alpha Tech") || !strings.Contains(body, "111-22-33333") {
		t.Errorf("expected customer Alpha Tech in table, got: %s", body)
	}

	// 2. POST /dashboard/customers
	form := url.Values{}
	form.Set("name", "Beta Partner")
	form.Set("tax_id", "444-55-66666")
	form.Set("tier", "ENTERPRISE")
	form.Set("credit_limit", "50000000")
	form.Set("payment_terms", "NET60")

	wPost := ut.PerformRequest(h.Engine, "POST", "/dashboard/customers",
		&ut.Body{Body: strings.NewReader(form.Encode()), Len: len(form.Encode())},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
	)
	if wPost.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 OK for POST /dashboard/customers, got %d", wPost.Result().StatusCode())
	}
	postBody := string(wPost.Result().Body())
	if !strings.Contains(postBody, "Beta Partner") || !strings.Contains(postBody, "registered successfully") {
		t.Errorf("expected newly registered customer in response, got: %s", postBody)
	}

	// Verify in list
	if len(mb.customers) != 2 {
		t.Errorf("expected 2 customers in mock, got %d", len(mb.customers))
	}
}

func TestWebDashboard_HRM(t *testing.T) {
	mb := &mockBridge{
		departments: []*hrmv1.Department{
			{
				Id:   "dept_eng",
				Code: "ENG",
				Name: "Engineering",
			},
		},
		employees: []*hrmv1.Employee{
			{
				Id:             "emp_001",
				EmployeeNumber: "EMP-001",
				UserId:         "usr_admin",
				DepartmentId:   "dept_eng",
				Name:           "Ada Lovelace",
				Email:          "ada@grove.io",
				Position:       "Lead Architect",
				Status:         "ACTIVE",
				HireDate:       "2026-01-01",
			},
		},
	}

	h := server.Default(server.WithHostPorts(":0"))
	router.RegisterRoutes(h, mb)

	// 1. GET /dashboard/views/hrm
	wView := ut.PerformRequest(h.Engine, "GET", "/dashboard/views/hrm", nil)
	if wView.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 OK for GET /dashboard/views/hrm, got %d", wView.Result().StatusCode())
	}
	viewBody := string(wView.Result().Body())
	if !strings.Contains(viewBody, "Engineering") || !strings.Contains(viewBody, "Ada Lovelace") {
		t.Errorf("expected department and employee in HRM view: %s", viewBody)
	}

	// 2. POST /dashboard/hrm/departments
	deptForm := url.Values{}
	deptForm.Set("code", "MKT")
	deptForm.Set("name", "Marketing")

	wDept := ut.PerformRequest(h.Engine, "POST", "/dashboard/hrm/departments",
		&ut.Body{Body: strings.NewReader(deptForm.Encode()), Len: len(deptForm.Encode())},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
	)
	if wDept.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 OK for POST /dashboard/hrm/departments, got %d", wDept.Result().StatusCode())
	}
	deptBody := string(wDept.Result().Body())
	if !strings.Contains(deptBody, "Marketing") || !strings.Contains(deptBody, "MKT") {
		t.Errorf("expected Marketing in department table: %s", deptBody)
	}
	if len(mb.departments) != 2 {
		t.Errorf("expected 2 departments in mock, got %d", len(mb.departments))
	}

	// 3. POST /dashboard/hrm/employees
	empForm := url.Values{}
	empForm.Set("employee_number", "EMP-002")
	empForm.Set("user_id", "usr_alan")
	empForm.Set("department_id", "dept_eng")
	empForm.Set("name", "Alan Turing")
	empForm.Set("email", "alan@grove.io")
	empForm.Set("position", "Senior Research Engineer")
	empForm.Set("hire_date", "2026-02-01")

	wEmp := ut.PerformRequest(h.Engine, "POST", "/dashboard/hrm/employees",
		&ut.Body{Body: strings.NewReader(empForm.Encode()), Len: len(empForm.Encode())},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
	)
	if wEmp.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 OK for POST /dashboard/hrm/employees, got %d", wEmp.Result().StatusCode())
	}
	empBody := string(wEmp.Result().Body())
	if !strings.Contains(empBody, "Alan Turing") || !strings.Contains(empBody, "EMP-002") {
		t.Errorf("expected Alan Turing in employees table: %s", empBody)
	}
	if len(mb.employees) != 2 {
		t.Errorf("expected 2 employees in mock, got %d", len(mb.employees))
	}

	// 4. POST /dashboard/hrm/attendance
	attForm := url.Values{}
	attForm.Set("employee_id", "emp_001")
	attForm.Set("work_date", "2026-11-01")
	attForm.Set("check_in", "09:00:00")
	attForm.Set("check_out", "18:00:00")
	attForm.Set("status", "PRESENT")
	attForm.Set("notes", "On-time arrival")

	wAtt := ut.PerformRequest(h.Engine, "POST", "/dashboard/hrm/attendance",
		&ut.Body{Body: strings.NewReader(attForm.Encode()), Len: len(attForm.Encode())},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
	)
	if wAtt.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 OK for POST /dashboard/hrm/attendance, got %d", wAtt.Result().StatusCode())
	}
	attBody := string(wAtt.Result().Body())
	if !strings.Contains(attBody, "emp_001") || !strings.Contains(attBody, "PRESENT") {
		t.Errorf("expected attendance record in attendance table: %s", attBody)
	}
	if len(mb.attendances) != 1 {
		t.Errorf("expected 1 attendance in mock, got %d", len(mb.attendances))
	}
}

func TestWebDashboard_LangAndNotifications(t *testing.T) {
	mb := &mockBridge{
		products: []*productv1.Product{
			{Id: "p1", Sku: "SKU-LANG", Name: "Multilingual Unit", Price: 50000},
		},
		inventories: make(map[string]int32),
	}

	h := server.Default(server.WithHostPorts(":0"))
	router.RegisterRoutes(h, mb)

	// 1. GET /dashboard/lang?lang=en -> 302 redirect & sets cookie
	wLang := ut.PerformRequest(h.Engine, "GET", "/dashboard/lang?lang=en", nil)
	if wLang.Result().StatusCode() != http.StatusFound {
		t.Fatalf("expected 302 redirect for /dashboard/lang, got %d", wLang.Result().StatusCode())
	}
	cookie := string(wLang.Result().Header.Peek("Set-Cookie"))
	if !strings.Contains(cookie, "grove_lang=en") {
		t.Errorf("expected grove_lang=en cookie, got: %s", cookie)
	}

	// 2. GET /dashboard with lang=en cookie -> renders English Lang toggle
	wDash := ut.PerformRequest(h.Engine, "GET", "/dashboard", nil,
		ut.Header{Key: "Cookie", Value: "grove_lang=en"},
	)
	if wDash.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 OK from /dashboard with lang cookie, got %d", wDash.Result().StatusCode())
	}
	body := string(wDash.Result().Body())
	if !strings.Contains(body, "[LANG: EN]") {
		t.Errorf("expected [LANG: EN] toggle in dashboard, got: %s", body)
	}

	// 3. Trigger order dispatch to produce notification
	ordForm := url.Values{}
	ordForm.Set("customer_id", "cust_corp_42")
	ordForm.Set("sku", "SKU-LANG")
	ordForm.Set("quantity", "1")
	ordForm.Set("price", "50000")

	wOrd := ut.PerformRequest(h.Engine, "POST", "/dashboard/orders",
		&ut.Body{Body: strings.NewReader(ordForm.Encode()), Len: len(ordForm.Encode())},
		ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"},
	)
	if wOrd.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 OK from order dispatch, got %d", wOrd.Result().StatusCode())
	}

	// 4. GET /api/notifications with auth -> returns recent notification list JSON
	adminToken, err := auth.GenerateToken("usr_admin", "admin@grove.io", auth.RoleAdmin, router.DefaultDevJWTSecret, time.Hour)
	if err != nil {
		t.Fatalf("failed to generate admin token: %v", err)
	}

	wNotifJSON := ut.PerformRequest(h.Engine, "GET", "/api/notifications", nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + adminToken},
	)
	if wNotifJSON.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 OK for GET /api/notifications, got %d", wNotifJSON.Result().StatusCode())
	}
	notifBody := string(wNotifJSON.Result().Body())
	if !strings.Contains(notifBody, "ORDER") || !strings.Contains(notifBody, "SKU-LANG") && !strings.Contains(notifBody, "dispatched successfully") {
		t.Errorf("expected dispatched order notification in JSON, got: %s", notifBody)
	}

	// 5. GET /dashboard/notifications -> returns HTML partial
	wNotifPartial := ut.PerformRequest(h.Engine, "GET", "/dashboard/notifications", nil)
	if wNotifPartial.Result().StatusCode() != http.StatusOK {
		t.Fatalf("expected 200 OK for GET /dashboard/notifications, got %d", wNotifPartial.Result().StatusCode())
	}
	partialBody := string(wNotifPartial.Result().Body())
	if !strings.Contains(partialBody, "notifications-table-wrapper") || !strings.Contains(partialBody, "ORDER") {
		t.Errorf("expected notifications table partial in response, got: %s", partialBody)
	}
}




