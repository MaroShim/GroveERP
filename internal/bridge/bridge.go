package bridge

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/kitex/client"
	"grove/internal/db"
	billingv1 "grove/kitex_gen/billing/v1"
	"grove/kitex_gen/billing/v1/billingservice"
	customerv1 "grove/kitex_gen/customer/v1"
	"grove/kitex_gen/customer/v1/customerservice"
	hrmv1 "grove/kitex_gen/hrm/v1"
	"grove/kitex_gen/hrm/v1/hrmservice"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	"grove/kitex_gen/inventory/v1/inventoryservice"
	orderv1 "grove/kitex_gen/order/v1"
	"grove/kitex_gen/order/v1/orderservice"
	procurementv1 "grove/kitex_gen/procurement/v1"
	"grove/kitex_gen/procurement/v1/procurementservice"
	payrollv1 "grove/kitex_gen/payroll/v1"
	"grove/kitex_gen/payroll/v1/payrollservice"
	productv1 "grove/kitex_gen/product/v1"
	"grove/kitex_gen/product/v1/productservice"
)

const (
	ModeMonolith     = "monolith"
	ModeMicroservice = "microservice"
)

// ProductBridge abstracts in-memory vs Kitex RPC calls for product domain.
type ProductBridge interface {
	GetProduct(ctx context.Context, req *productv1.GetProductRequest) (*productv1.GetProductResponse, error)
	ListProducts(ctx context.Context, req *productv1.ListProductsRequest) (*productv1.ListProductsResponse, error)
	CreateProduct(ctx context.Context, req *productv1.CreateProductRequest) (*productv1.CreateProductResponse, error)
}

// InventoryBridge abstracts in-memory vs Kitex RPC calls for inventory domain.
type InventoryBridge interface {
	GetInventory(ctx context.Context, req *inventoryv1.GetInventoryRequest) (*inventoryv1.GetInventoryResponse, error)
	ListInventory(ctx context.Context, req *inventoryv1.ListInventoryRequest) (*inventoryv1.ListInventoryResponse, error)
	ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error)
	DeductStock(ctx context.Context, req *inventoryv1.DeductStockRequest) (*inventoryv1.DeductStockResponse, error)
	ReleaseStock(ctx context.Context, req *inventoryv1.ReleaseStockRequest) (*inventoryv1.ReleaseStockResponse, error)
	RestoreStock(ctx context.Context, req *inventoryv1.RestoreStockRequest) (*inventoryv1.RestoreStockResponse, error)
	Restock(ctx context.Context, req *inventoryv1.RestockRequest) (*inventoryv1.RestockResponse, error)
	TransferStock(ctx context.Context, req *inventoryv1.TransferStockRequest) (*inventoryv1.TransferStockResponse, error)
	CreateWarehouse(ctx context.Context, req *inventoryv1.CreateWarehouseRequest) (*inventoryv1.CreateWarehouseResponse, error)
	ListWarehouses(ctx context.Context, req *inventoryv1.ListWarehousesRequest) (*inventoryv1.ListWarehousesResponse, error)
}

// OrderBridge abstracts in-memory vs Kitex RPC calls for order domain.
type OrderBridge interface {
	CreateOrder(ctx context.Context, req *orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error)
	GetOrder(ctx context.Context, req *orderv1.GetOrderRequest) (*orderv1.GetOrderResponse, error)
	ListOrders(ctx context.Context, req *orderv1.ListOrdersRequest) (*orderv1.ListOrdersResponse, error)
	CancelOrder(ctx context.Context, req *orderv1.CancelOrderRequest) (*orderv1.CancelOrderResponse, error)
}

// BillingBridge abstracts in-memory vs Kitex RPC calls for billing domain.
type BillingBridge interface {
	CreateInvoice(ctx context.Context, req *billingv1.CreateInvoiceRequest) (*billingv1.CreateInvoiceResponse, error)
	GetInvoice(ctx context.Context, req *billingv1.GetInvoiceRequest) (*billingv1.GetInvoiceResponse, error)
	ListInvoices(ctx context.Context, req *billingv1.ListInvoicesRequest) (*billingv1.ListInvoicesResponse, error)
	CreateReversal(ctx context.Context, req *billingv1.CreateReversalRequest) (*billingv1.CreateReversalResponse, error)
	ListAccounts(ctx context.Context, req *billingv1.ListAccountsRequest) (*billingv1.ListAccountsResponse, error)
	CreateAccount(ctx context.Context, req *billingv1.CreateAccountRequest) (*billingv1.CreateAccountResponse, error)
	RecordPaymentReceipt(ctx context.Context, req *billingv1.RecordPaymentReceiptRequest) (*billingv1.RecordPaymentReceiptResponse, error)
	RecordVendorPayment(ctx context.Context, req *billingv1.RecordVendorPaymentRequest) (*billingv1.RecordVendorPaymentResponse, error)
	SubmitExpenseClaim(ctx context.Context, req *billingv1.SubmitExpenseClaimRequest) (*billingv1.SubmitExpenseClaimResponse, error)
	ApproveExpenseClaim(ctx context.Context, req *billingv1.ApproveExpenseClaimRequest) (*billingv1.ApproveExpenseClaimResponse, error)
	ListExpenseClaims(ctx context.Context, req *billingv1.ListExpenseClaimsRequest) (*billingv1.ListExpenseClaimsResponse, error)
}

// CustomerBridge abstracts in-memory vs Kitex RPC calls for customer/CRM domain.
type CustomerBridge interface {
	GetCustomer(ctx context.Context, req *customerv1.GetCustomerRequest) (*customerv1.GetCustomerResponse, error)
	CreateCustomer(ctx context.Context, req *customerv1.CreateCustomerRequest) (*customerv1.CreateCustomerResponse, error)
	UpdateCustomer(ctx context.Context, req *customerv1.UpdateCustomerRequest) (*customerv1.UpdateCustomerResponse, error)
	ListCustomers(ctx context.Context, req *customerv1.ListCustomersRequest) (*customerv1.ListCustomersResponse, error)
	CheckCreditLimit(ctx context.Context, req *customerv1.CheckCreditLimitRequest) (*customerv1.CheckCreditLimitResponse, error)
	AdjustBalance(ctx context.Context, req *customerv1.AdjustBalanceRequest) (*customerv1.AdjustBalanceResponse, error)
}

// HRMBridge abstracts in-memory vs Kitex RPC calls for HRM/Org domain.
type HRMBridge interface {
	CreateDepartment(ctx context.Context, req *hrmv1.CreateDepartmentRequest) (*hrmv1.CreateDepartmentResponse, error)
	GetDepartment(ctx context.Context, req *hrmv1.GetDepartmentRequest) (*hrmv1.GetDepartmentResponse, error)
	ListDepartments(ctx context.Context, req *hrmv1.ListDepartmentsRequest) (*hrmv1.ListDepartmentsResponse, error)

	CreateEmployee(ctx context.Context, req *hrmv1.CreateEmployeeRequest) (*hrmv1.CreateEmployeeResponse, error)
	GetEmployee(ctx context.Context, req *hrmv1.GetEmployeeRequest) (*hrmv1.GetEmployeeResponse, error)
	GetEmployeeByUserID(ctx context.Context, req *hrmv1.GetEmployeeByUserIDRequest) (*hrmv1.GetEmployeeByUserIDResponse, error)
	ListEmployees(ctx context.Context, req *hrmv1.ListEmployeesRequest) (*hrmv1.ListEmployeesResponse, error)
	UpdateEmployeeStatus(ctx context.Context, req *hrmv1.UpdateEmployeeStatusRequest) (*hrmv1.UpdateEmployeeStatusResponse, error)

	RecordAttendance(ctx context.Context, req *hrmv1.RecordAttendanceRequest) (*hrmv1.RecordAttendanceResponse, error)
	ListAttendances(ctx context.Context, req *hrmv1.ListAttendancesRequest) (*hrmv1.ListAttendancesResponse, error)
}

// ProcurementBridge abstracts in-memory vs Kitex RPC calls for procurement/purchasing domain.
type ProcurementBridge interface {
	CreateVendor(ctx context.Context, req *procurementv1.CreateVendorRequest) (*procurementv1.CreateVendorResponse, error)
	ListVendors(ctx context.Context, req *procurementv1.ListVendorsRequest) (*procurementv1.ListVendorsResponse, error)
	GetVendor(ctx context.Context, req *procurementv1.GetVendorRequest) (*procurementv1.GetVendorResponse, error)

	CreatePurchaseOrder(ctx context.Context, req *procurementv1.CreatePurchaseOrderRequest) (*procurementv1.CreatePurchaseOrderResponse, error)
	ListPurchaseOrders(ctx context.Context, req *procurementv1.ListPurchaseOrdersRequest) (*procurementv1.ListPurchaseOrdersResponse, error)
	GetPurchaseOrder(ctx context.Context, req *procurementv1.GetPurchaseOrderRequest) (*procurementv1.GetPurchaseOrderResponse, error)
	ApprovePurchaseOrder(ctx context.Context, req *procurementv1.ApprovePurchaseOrderRequest) (*procurementv1.ApprovePurchaseOrderResponse, error)

	ReceiveGoods(ctx context.Context, req *procurementv1.ReceiveGoodsRequest) (*procurementv1.ReceiveGoodsResponse, error)
}

// PayrollBridge abstracts in-memory vs Kitex RPC calls for payroll/salary domain.
type PayrollBridge interface {
	CreateSalaryStructure(ctx context.Context, req *payrollv1.CreateSalaryStructureRequest) (*payrollv1.CreateSalaryStructureResponse, error)
	GetSalaryStructure(ctx context.Context, req *payrollv1.GetSalaryStructureRequest) (*payrollv1.GetSalaryStructureResponse, error)
	ListSalaryStructures(ctx context.Context, req *payrollv1.ListSalaryStructuresRequest) (*payrollv1.ListSalaryStructuresResponse, error)

	CreatePayrollRun(ctx context.Context, req *payrollv1.CreatePayrollRunRequest) (*payrollv1.CreatePayrollRunResponse, error)
	GetPayrollRun(ctx context.Context, req *payrollv1.GetPayrollRunRequest) (*payrollv1.GetPayrollRunResponse, error)
	ListPayrollRuns(ctx context.Context, req *payrollv1.ListPayrollRunsRequest) (*payrollv1.ListPayrollRunsResponse, error)
	ApprovePayrollRun(ctx context.Context, req *payrollv1.ApprovePayrollRunRequest) (*payrollv1.ApprovePayrollRunResponse, error)

	ListPayslips(ctx context.Context, req *payrollv1.ListPayslipsRequest) (*payrollv1.ListPayslipsResponse, error)
}

// BridgeRegistry aggregates all service bridges for the API Gateway and consumers.
type BridgeRegistry interface {
	Product() ProductBridge
	Inventory() InventoryBridge
	Order() OrderBridge
	Billing() BillingBridge
	Customer() CustomerBridge
	HRM() HRMBridge
	Procurement() ProcurementBridge
	Payroll() PayrollBridge
	Orchestrator() *Orchestrator
	Mode() string
}

type Config struct {
	Mode string // "monolith" or "microservice"
	UOW  db.UnitOfWork

	// Local services for Monolith in-memory (0ms) calls
	LocalProduct     productv1.ProductService
	LocalInventory   inventoryv1.InventoryService
	LocalOrder       orderv1.OrderService
	LocalBilling     billingv1.BillingService
	LocalCustomer    customerv1.CustomerService
	LocalHRM         hrmv1.HRMService
	LocalProcurement procurementv1.ProcurementService
	LocalPayroll     payrollv1.PayrollService

	// Remote endpoints for Microservice distributed Kitex calls
	ProductAddr     string
	InventoryAddr   string
	OrderAddr       string
	BillingAddr     string
	CustomerAddr    string
	HRMAddr         string
	ProcurementAddr string
	PayrollAddr     string

	// Client options allowing custom IPC transport (UDS, shmipc) or middleware
	ProductClientOpts     []client.Option
	InventoryClientOpts   []client.Option
	OrderClientOpts       []client.Option
	BillingClientOpts     []client.Option
	CustomerClientOpts    []client.Option
	HRMClientOpts         []client.Option
	ProcurementClientOpts []client.Option
	PayrollClientOpts     []client.Option
}

type bridgeRegistry struct {
	mode         string
	product      ProductBridge
	inventory    InventoryBridge
	order        OrderBridge
	billing      BillingBridge
	customer     CustomerBridge
	hrm          HRMBridge
	procurement  ProcurementBridge
	payroll      PayrollBridge
	orchestrator *Orchestrator
}

func (b *bridgeRegistry) Product() ProductBridge           { return b.product }
func (b *bridgeRegistry) Inventory() InventoryBridge       { return b.inventory }
func (b *bridgeRegistry) Order() OrderBridge               { return b.order }
func (b *bridgeRegistry) Billing() BillingBridge           { return b.billing }
func (b *bridgeRegistry) Customer() CustomerBridge         { return b.customer }
func (b *bridgeRegistry) HRM() HRMBridge                   { return b.hrm }
func (b *bridgeRegistry) Procurement() ProcurementBridge   { return b.procurement }
func (b *bridgeRegistry) Payroll() PayrollBridge           { return b.payroll }
func (b *bridgeRegistry) Orchestrator() *Orchestrator     { return b.orchestrator }
func (b *bridgeRegistry) Mode() string                     { return b.mode }

// NewBridge creates a new BridgeRegistry switching seamlessly between local in-memory and remote Kitex RPC.
func NewBridge(cfg Config) (BridgeRegistry, error) {
	normMode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if normMode == "" {
		normMode = ModeMonolith
	}

	reg := &bridgeRegistry{mode: normMode}

	if normMode == ModeMonolith {
		if cfg.LocalProduct != nil {
			reg.product = &localProductBridge{svc: cfg.LocalProduct}
		}
		if cfg.LocalInventory != nil {
			reg.inventory = &localInventoryBridge{svc: cfg.LocalInventory}
		}
		if cfg.LocalOrder != nil {
			reg.order = &localOrderBridge{svc: cfg.LocalOrder}
		}
		if cfg.LocalBilling != nil {
			reg.billing = &localBillingBridge{svc: cfg.LocalBilling}
		}
		if cfg.LocalCustomer != nil {
			reg.customer = &localCustomerBridge{svc: cfg.LocalCustomer}
		}
		if cfg.LocalHRM != nil {
			reg.hrm = &localHRMBridge{svc: cfg.LocalHRM}
		}
		if cfg.LocalProcurement != nil {
			reg.procurement = &localProcurementBridge{svc: cfg.LocalProcurement}
		}
		if cfg.LocalPayroll != nil {
			reg.payroll = &localPayrollBridge{svc: cfg.LocalPayroll}
		}

		if cfg.UOW != nil {
			reg.orchestrator = NewOrchestrator(
				cfg.UOW,
				reg.order,
				reg.inventory,
				reg.billing,
				reg.customer,
				reg.procurement,
				reg.payroll,
			)
		}
		return reg, nil
	}

	// Microservice mode: instantiate remote Kitex RPC clients
	if cfg.ProductAddr != "" {
		opts := append([]client.Option{client.WithHostPorts(cfg.ProductAddr)}, cfg.ProductClientOpts...)
		cli, err := productservice.NewClient("product-service", opts...)
		if err != nil {
			return nil, fmt.Errorf("failed to create remote product client: %w", err)
		}
		reg.product = &remoteProductBridge{cli: cli}
	}

	if cfg.InventoryAddr != "" {
		opts := append([]client.Option{client.WithHostPorts(cfg.InventoryAddr)}, cfg.InventoryClientOpts...)
		cli, err := inventoryservice.NewClient("inventory-service", opts...)
		if err != nil {
			return nil, fmt.Errorf("failed to create remote inventory client: %w", err)
		}
		reg.inventory = &remoteInventoryBridge{cli: cli}
	}

	if cfg.OrderAddr != "" {
		opts := append([]client.Option{client.WithHostPorts(cfg.OrderAddr)}, cfg.OrderClientOpts...)
		cli, err := orderservice.NewClient("order-service", opts...)
		if err != nil {
			return nil, fmt.Errorf("failed to create remote order client: %w", err)
		}
		reg.order = &remoteOrderBridge{cli: cli}
	}

	if cfg.BillingAddr != "" {
		opts := append([]client.Option{client.WithHostPorts(cfg.BillingAddr)}, cfg.BillingClientOpts...)
		cli, err := billingservice.NewClient("billing-service", opts...)
		if err != nil {
			return nil, fmt.Errorf("failed to create remote billing client: %w", err)
		}
		reg.billing = &remoteBillingBridge{cli: cli}
	}

	if cfg.CustomerAddr != "" {
		opts := append([]client.Option{client.WithHostPorts(cfg.CustomerAddr)}, cfg.CustomerClientOpts...)
		cli, err := customerservice.NewClient("customer-service", opts...)
		if err != nil {
			return nil, fmt.Errorf("failed to create remote customer client: %w", err)
		}
		reg.customer = &remoteCustomerBridge{cli: cli}
	}

	if cfg.HRMAddr != "" {
		opts := append([]client.Option{client.WithHostPorts(cfg.HRMAddr)}, cfg.HRMClientOpts...)
		cli, err := hrmservice.NewClient("hrm-service", opts...)
		if err != nil {
			return nil, fmt.Errorf("failed to create remote hrm client: %w", err)
		}
		reg.hrm = &remoteHRMBridge{cli: cli}
	}

	if cfg.ProcurementAddr != "" {
		opts := append([]client.Option{client.WithHostPorts(cfg.ProcurementAddr)}, cfg.ProcurementClientOpts...)
		cli, err := procurementservice.NewClient("procurement-service", opts...)
		if err != nil {
			return nil, fmt.Errorf("failed to create remote procurement client: %w", err)
		}
		reg.procurement = &remoteProcurementBridge{cli: cli}
	}

	if cfg.PayrollAddr != "" {
		opts := append([]client.Option{client.WithHostPorts(cfg.PayrollAddr)}, cfg.PayrollClientOpts...)
		cli, err := payrollservice.NewClient("payroll-service", opts...)
		if err != nil {
			return nil, fmt.Errorf("failed to create remote payroll client: %w", err)
		}
		reg.payroll = &remotePayrollBridge{cli: cli}
	}

	reg.orchestrator = NewOrchestrator(
		cfg.UOW,
		reg.order,
		reg.inventory,
		reg.billing,
		reg.customer,
		reg.procurement,
		reg.payroll,
	)

	return reg, nil
}

// --- Local Implementations (0ms In-Memory) ---

type localProductBridge struct{ svc productv1.ProductService }

func (b *localProductBridge) GetProduct(ctx context.Context, req *productv1.GetProductRequest) (*productv1.GetProductResponse, error) {
	return b.svc.GetProduct(ctx, req)
}
func (b *localProductBridge) ListProducts(ctx context.Context, req *productv1.ListProductsRequest) (*productv1.ListProductsResponse, error) {
	return b.svc.ListProducts(ctx, req)
}
func (b *localProductBridge) CreateProduct(ctx context.Context, req *productv1.CreateProductRequest) (*productv1.CreateProductResponse, error) {
	return b.svc.CreateProduct(ctx, req)
}

type localInventoryBridge struct{ svc inventoryv1.InventoryService }

func (b *localInventoryBridge) GetInventory(ctx context.Context, req *inventoryv1.GetInventoryRequest) (*inventoryv1.GetInventoryResponse, error) {
	return b.svc.GetInventory(ctx, req)
}
func (b *localInventoryBridge) ListInventory(ctx context.Context, req *inventoryv1.ListInventoryRequest) (*inventoryv1.ListInventoryResponse, error) {
	return b.svc.ListInventory(ctx, req)
}
func (b *localInventoryBridge) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
	return b.svc.ReserveStock(ctx, req)
}
func (b *localInventoryBridge) DeductStock(ctx context.Context, req *inventoryv1.DeductStockRequest) (*inventoryv1.DeductStockResponse, error) {
	return b.svc.DeductStock(ctx, req)
}
func (b *localInventoryBridge) ReleaseStock(ctx context.Context, req *inventoryv1.ReleaseStockRequest) (*inventoryv1.ReleaseStockResponse, error) {
	return b.svc.ReleaseStock(ctx, req)
}
func (b *localInventoryBridge) RestoreStock(ctx context.Context, req *inventoryv1.RestoreStockRequest) (*inventoryv1.RestoreStockResponse, error) {
	return b.svc.RestoreStock(ctx, req)
}
func (b *localInventoryBridge) Restock(ctx context.Context, req *inventoryv1.RestockRequest) (*inventoryv1.RestockResponse, error) {
	return b.svc.Restock(ctx, req)
}
func (b *localInventoryBridge) TransferStock(ctx context.Context, req *inventoryv1.TransferStockRequest) (*inventoryv1.TransferStockResponse, error) {
	return b.svc.TransferStock(ctx, req)
}
func (b *localInventoryBridge) CreateWarehouse(ctx context.Context, req *inventoryv1.CreateWarehouseRequest) (*inventoryv1.CreateWarehouseResponse, error) {
	return b.svc.CreateWarehouse(ctx, req)
}
func (b *localInventoryBridge) ListWarehouses(ctx context.Context, req *inventoryv1.ListWarehousesRequest) (*inventoryv1.ListWarehousesResponse, error) {
	return b.svc.ListWarehouses(ctx, req)
}

type localOrderBridge struct{ svc orderv1.OrderService }

func (b *localOrderBridge) CreateOrder(ctx context.Context, req *orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error) {
	return b.svc.CreateOrder(ctx, req)
}
func (b *localOrderBridge) GetOrder(ctx context.Context, req *orderv1.GetOrderRequest) (*orderv1.GetOrderResponse, error) {
	return b.svc.GetOrder(ctx, req)
}
func (b *localOrderBridge) ListOrders(ctx context.Context, req *orderv1.ListOrdersRequest) (*orderv1.ListOrdersResponse, error) {
	return b.svc.ListOrders(ctx, req)
}
func (b *localOrderBridge) CancelOrder(ctx context.Context, req *orderv1.CancelOrderRequest) (*orderv1.CancelOrderResponse, error) {
	return b.svc.CancelOrder(ctx, req)
}

type localBillingBridge struct{ svc billingv1.BillingService }

func (b *localBillingBridge) CreateInvoice(ctx context.Context, req *billingv1.CreateInvoiceRequest) (*billingv1.CreateInvoiceResponse, error) {
	return b.svc.CreateInvoice(ctx, req)
}
func (b *localBillingBridge) GetInvoice(ctx context.Context, req *billingv1.GetInvoiceRequest) (*billingv1.GetInvoiceResponse, error) {
	return b.svc.GetInvoice(ctx, req)
}
func (b *localBillingBridge) ListInvoices(ctx context.Context, req *billingv1.ListInvoicesRequest) (*billingv1.ListInvoicesResponse, error) {
	return b.svc.ListInvoices(ctx, req)
}
func (b *localBillingBridge) CreateReversal(ctx context.Context, req *billingv1.CreateReversalRequest) (*billingv1.CreateReversalResponse, error) {
	return b.svc.CreateReversal(ctx, req)
}
func (b *localBillingBridge) ListAccounts(ctx context.Context, req *billingv1.ListAccountsRequest) (*billingv1.ListAccountsResponse, error) {
	return b.svc.ListAccounts(ctx, req)
}
func (b *localBillingBridge) CreateAccount(ctx context.Context, req *billingv1.CreateAccountRequest) (*billingv1.CreateAccountResponse, error) {
	return b.svc.CreateAccount(ctx, req)
}
func (b *localBillingBridge) RecordPaymentReceipt(ctx context.Context, req *billingv1.RecordPaymentReceiptRequest) (*billingv1.RecordPaymentReceiptResponse, error) {
	return b.svc.RecordPaymentReceipt(ctx, req)
}
func (b *localBillingBridge) RecordVendorPayment(ctx context.Context, req *billingv1.RecordVendorPaymentRequest) (*billingv1.RecordVendorPaymentResponse, error) {
	return b.svc.RecordVendorPayment(ctx, req)
}
func (b *localBillingBridge) SubmitExpenseClaim(ctx context.Context, req *billingv1.SubmitExpenseClaimRequest) (*billingv1.SubmitExpenseClaimResponse, error) {
	return b.svc.SubmitExpenseClaim(ctx, req)
}
func (b *localBillingBridge) ApproveExpenseClaim(ctx context.Context, req *billingv1.ApproveExpenseClaimRequest) (*billingv1.ApproveExpenseClaimResponse, error) {
	return b.svc.ApproveExpenseClaim(ctx, req)
}
func (b *localBillingBridge) ListExpenseClaims(ctx context.Context, req *billingv1.ListExpenseClaimsRequest) (*billingv1.ListExpenseClaimsResponse, error) {
	return b.svc.ListExpenseClaims(ctx, req)
}


// --- Remote Implementations (Kitex RPC Distributed) ---

type remoteProductBridge struct{ cli productservice.Client }

func (b *remoteProductBridge) GetProduct(ctx context.Context, req *productv1.GetProductRequest) (*productv1.GetProductResponse, error) {
	return b.cli.GetProduct(ctx, req)
}
func (b *remoteProductBridge) ListProducts(ctx context.Context, req *productv1.ListProductsRequest) (*productv1.ListProductsResponse, error) {
	return b.cli.ListProducts(ctx, req)
}
func (b *remoteProductBridge) CreateProduct(ctx context.Context, req *productv1.CreateProductRequest) (*productv1.CreateProductResponse, error) {
	return b.cli.CreateProduct(ctx, req)
}

type remoteInventoryBridge struct{ cli inventoryservice.Client }

func (b *remoteInventoryBridge) GetInventory(ctx context.Context, req *inventoryv1.GetInventoryRequest) (*inventoryv1.GetInventoryResponse, error) {
	return b.cli.GetInventory(ctx, req)
}
func (b *remoteInventoryBridge) ListInventory(ctx context.Context, req *inventoryv1.ListInventoryRequest) (*inventoryv1.ListInventoryResponse, error) {
	return b.cli.ListInventory(ctx, req)
}
func (b *remoteInventoryBridge) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
	return b.cli.ReserveStock(ctx, req)
}
func (b *remoteInventoryBridge) DeductStock(ctx context.Context, req *inventoryv1.DeductStockRequest) (*inventoryv1.DeductStockResponse, error) {
	return b.cli.DeductStock(ctx, req)
}
func (b *remoteInventoryBridge) ReleaseStock(ctx context.Context, req *inventoryv1.ReleaseStockRequest) (*inventoryv1.ReleaseStockResponse, error) {
	return b.cli.ReleaseStock(ctx, req)
}
func (b *remoteInventoryBridge) RestoreStock(ctx context.Context, req *inventoryv1.RestoreStockRequest) (*inventoryv1.RestoreStockResponse, error) {
	return b.cli.RestoreStock(ctx, req)
}
func (b *remoteInventoryBridge) Restock(ctx context.Context, req *inventoryv1.RestockRequest) (*inventoryv1.RestockResponse, error) {
	return b.cli.Restock(ctx, req)
}
func (b *remoteInventoryBridge) TransferStock(ctx context.Context, req *inventoryv1.TransferStockRequest) (*inventoryv1.TransferStockResponse, error) {
	return b.cli.TransferStock(ctx, req)
}
func (b *remoteInventoryBridge) CreateWarehouse(ctx context.Context, req *inventoryv1.CreateWarehouseRequest) (*inventoryv1.CreateWarehouseResponse, error) {
	return b.cli.CreateWarehouse(ctx, req)
}
func (b *remoteInventoryBridge) ListWarehouses(ctx context.Context, req *inventoryv1.ListWarehousesRequest) (*inventoryv1.ListWarehousesResponse, error) {
	return b.cli.ListWarehouses(ctx, req)
}

type remoteOrderBridge struct{ cli orderservice.Client }

func (b *remoteOrderBridge) CreateOrder(ctx context.Context, req *orderv1.CreateOrderRequest) (*orderv1.CreateOrderResponse, error) {
	return b.cli.CreateOrder(ctx, req)
}
func (b *remoteOrderBridge) GetOrder(ctx context.Context, req *orderv1.GetOrderRequest) (*orderv1.GetOrderResponse, error) {
	return b.cli.GetOrder(ctx, req)
}
func (b *remoteOrderBridge) ListOrders(ctx context.Context, req *orderv1.ListOrdersRequest) (*orderv1.ListOrdersResponse, error) {
	return b.cli.ListOrders(ctx, req)
}
func (b *remoteOrderBridge) CancelOrder(ctx context.Context, req *orderv1.CancelOrderRequest) (*orderv1.CancelOrderResponse, error) {
	return b.cli.CancelOrder(ctx, req)
}

type remoteBillingBridge struct{ cli billingservice.Client }

func (b *remoteBillingBridge) CreateInvoice(ctx context.Context, req *billingv1.CreateInvoiceRequest) (*billingv1.CreateInvoiceResponse, error) {
	return b.cli.CreateInvoice(ctx, req)
}
func (b *remoteBillingBridge) GetInvoice(ctx context.Context, req *billingv1.GetInvoiceRequest) (*billingv1.GetInvoiceResponse, error) {
	return b.cli.GetInvoice(ctx, req)
}
func (b *remoteBillingBridge) ListInvoices(ctx context.Context, req *billingv1.ListInvoicesRequest) (*billingv1.ListInvoicesResponse, error) {
	return b.cli.ListInvoices(ctx, req)
}
func (b *remoteBillingBridge) CreateReversal(ctx context.Context, req *billingv1.CreateReversalRequest) (*billingv1.CreateReversalResponse, error) {
	return b.cli.CreateReversal(ctx, req)
}
func (b *remoteBillingBridge) ListAccounts(ctx context.Context, req *billingv1.ListAccountsRequest) (*billingv1.ListAccountsResponse, error) {
	return b.cli.ListAccounts(ctx, req)
}
func (b *remoteBillingBridge) CreateAccount(ctx context.Context, req *billingv1.CreateAccountRequest) (*billingv1.CreateAccountResponse, error) {
	return b.cli.CreateAccount(ctx, req)
}
func (b *remoteBillingBridge) RecordPaymentReceipt(ctx context.Context, req *billingv1.RecordPaymentReceiptRequest) (*billingv1.RecordPaymentReceiptResponse, error) {
	return b.cli.RecordPaymentReceipt(ctx, req)
}
func (b *remoteBillingBridge) RecordVendorPayment(ctx context.Context, req *billingv1.RecordVendorPaymentRequest) (*billingv1.RecordVendorPaymentResponse, error) {
	return b.cli.RecordVendorPayment(ctx, req)
}
func (b *remoteBillingBridge) SubmitExpenseClaim(ctx context.Context, req *billingv1.SubmitExpenseClaimRequest) (*billingv1.SubmitExpenseClaimResponse, error) {
	return b.cli.SubmitExpenseClaim(ctx, req)
}
func (b *remoteBillingBridge) ApproveExpenseClaim(ctx context.Context, req *billingv1.ApproveExpenseClaimRequest) (*billingv1.ApproveExpenseClaimResponse, error) {
	return b.cli.ApproveExpenseClaim(ctx, req)
}
func (b *remoteBillingBridge) ListExpenseClaims(ctx context.Context, req *billingv1.ListExpenseClaimsRequest) (*billingv1.ListExpenseClaimsResponse, error) {
	return b.cli.ListExpenseClaims(ctx, req)
}

type localCustomerBridge struct{ svc customerv1.CustomerService }

func (b *localCustomerBridge) GetCustomer(ctx context.Context, req *customerv1.GetCustomerRequest) (*customerv1.GetCustomerResponse, error) {
	return b.svc.GetCustomer(ctx, req)
}
func (b *localCustomerBridge) CreateCustomer(ctx context.Context, req *customerv1.CreateCustomerRequest) (*customerv1.CreateCustomerResponse, error) {
	return b.svc.CreateCustomer(ctx, req)
}
func (b *localCustomerBridge) UpdateCustomer(ctx context.Context, req *customerv1.UpdateCustomerRequest) (*customerv1.UpdateCustomerResponse, error) {
	return b.svc.UpdateCustomer(ctx, req)
}
func (b *localCustomerBridge) ListCustomers(ctx context.Context, req *customerv1.ListCustomersRequest) (*customerv1.ListCustomersResponse, error) {
	return b.svc.ListCustomers(ctx, req)
}
func (b *localCustomerBridge) CheckCreditLimit(ctx context.Context, req *customerv1.CheckCreditLimitRequest) (*customerv1.CheckCreditLimitResponse, error) {
	return b.svc.CheckCreditLimit(ctx, req)
}
func (b *localCustomerBridge) AdjustBalance(ctx context.Context, req *customerv1.AdjustBalanceRequest) (*customerv1.AdjustBalanceResponse, error) {
	return b.svc.AdjustBalance(ctx, req)
}

type remoteCustomerBridge struct{ cli customerservice.Client }

func (b *remoteCustomerBridge) GetCustomer(ctx context.Context, req *customerv1.GetCustomerRequest) (*customerv1.GetCustomerResponse, error) {
	return b.cli.GetCustomer(ctx, req)
}
func (b *remoteCustomerBridge) CreateCustomer(ctx context.Context, req *customerv1.CreateCustomerRequest) (*customerv1.CreateCustomerResponse, error) {
	return b.cli.CreateCustomer(ctx, req)
}
func (b *remoteCustomerBridge) UpdateCustomer(ctx context.Context, req *customerv1.UpdateCustomerRequest) (*customerv1.UpdateCustomerResponse, error) {
	return b.cli.UpdateCustomer(ctx, req)
}
func (b *remoteCustomerBridge) ListCustomers(ctx context.Context, req *customerv1.ListCustomersRequest) (*customerv1.ListCustomersResponse, error) {
	return b.cli.ListCustomers(ctx, req)
}
func (b *remoteCustomerBridge) CheckCreditLimit(ctx context.Context, req *customerv1.CheckCreditLimitRequest) (*customerv1.CheckCreditLimitResponse, error) {
	return b.cli.CheckCreditLimit(ctx, req)
}
func (b *remoteCustomerBridge) AdjustBalance(ctx context.Context, req *customerv1.AdjustBalanceRequest) (*customerv1.AdjustBalanceResponse, error) {
	return b.cli.AdjustBalance(ctx, req)
}

// --- HRM Bridge Implementations ---

type localHRMBridge struct{ svc hrmv1.HRMService }

func (b *localHRMBridge) CreateDepartment(ctx context.Context, req *hrmv1.CreateDepartmentRequest) (*hrmv1.CreateDepartmentResponse, error) {
	return b.svc.CreateDepartment(ctx, req)
}
func (b *localHRMBridge) GetDepartment(ctx context.Context, req *hrmv1.GetDepartmentRequest) (*hrmv1.GetDepartmentResponse, error) {
	return b.svc.GetDepartment(ctx, req)
}
func (b *localHRMBridge) ListDepartments(ctx context.Context, req *hrmv1.ListDepartmentsRequest) (*hrmv1.ListDepartmentsResponse, error) {
	return b.svc.ListDepartments(ctx, req)
}
func (b *localHRMBridge) CreateEmployee(ctx context.Context, req *hrmv1.CreateEmployeeRequest) (*hrmv1.CreateEmployeeResponse, error) {
	return b.svc.CreateEmployee(ctx, req)
}
func (b *localHRMBridge) GetEmployee(ctx context.Context, req *hrmv1.GetEmployeeRequest) (*hrmv1.GetEmployeeResponse, error) {
	return b.svc.GetEmployee(ctx, req)
}
func (b *localHRMBridge) GetEmployeeByUserID(ctx context.Context, req *hrmv1.GetEmployeeByUserIDRequest) (*hrmv1.GetEmployeeByUserIDResponse, error) {
	return b.svc.GetEmployeeByUserID(ctx, req)
}
func (b *localHRMBridge) ListEmployees(ctx context.Context, req *hrmv1.ListEmployeesRequest) (*hrmv1.ListEmployeesResponse, error) {
	return b.svc.ListEmployees(ctx, req)
}
func (b *localHRMBridge) UpdateEmployeeStatus(ctx context.Context, req *hrmv1.UpdateEmployeeStatusRequest) (*hrmv1.UpdateEmployeeStatusResponse, error) {
	return b.svc.UpdateEmployeeStatus(ctx, req)
}
func (b *localHRMBridge) RecordAttendance(ctx context.Context, req *hrmv1.RecordAttendanceRequest) (*hrmv1.RecordAttendanceResponse, error) {
	return b.svc.RecordAttendance(ctx, req)
}
func (b *localHRMBridge) ListAttendances(ctx context.Context, req *hrmv1.ListAttendancesRequest) (*hrmv1.ListAttendancesResponse, error) {
	return b.svc.ListAttendances(ctx, req)
}

type remoteHRMBridge struct{ cli hrmservice.Client }

func (b *remoteHRMBridge) CreateDepartment(ctx context.Context, req *hrmv1.CreateDepartmentRequest) (*hrmv1.CreateDepartmentResponse, error) {
	return b.cli.CreateDepartment(ctx, req)
}
func (b *remoteHRMBridge) GetDepartment(ctx context.Context, req *hrmv1.GetDepartmentRequest) (*hrmv1.GetDepartmentResponse, error) {
	return b.cli.GetDepartment(ctx, req)
}
func (b *remoteHRMBridge) ListDepartments(ctx context.Context, req *hrmv1.ListDepartmentsRequest) (*hrmv1.ListDepartmentsResponse, error) {
	return b.cli.ListDepartments(ctx, req)
}
func (b *remoteHRMBridge) CreateEmployee(ctx context.Context, req *hrmv1.CreateEmployeeRequest) (*hrmv1.CreateEmployeeResponse, error) {
	return b.cli.CreateEmployee(ctx, req)
}
func (b *remoteHRMBridge) GetEmployee(ctx context.Context, req *hrmv1.GetEmployeeRequest) (*hrmv1.GetEmployeeResponse, error) {
	return b.cli.GetEmployee(ctx, req)
}
func (b *remoteHRMBridge) GetEmployeeByUserID(ctx context.Context, req *hrmv1.GetEmployeeByUserIDRequest) (*hrmv1.GetEmployeeByUserIDResponse, error) {
	return b.cli.GetEmployeeByUserID(ctx, req)
}
func (b *remoteHRMBridge) ListEmployees(ctx context.Context, req *hrmv1.ListEmployeesRequest) (*hrmv1.ListEmployeesResponse, error) {
	return b.cli.ListEmployees(ctx, req)
}
func (b *remoteHRMBridge) UpdateEmployeeStatus(ctx context.Context, req *hrmv1.UpdateEmployeeStatusRequest) (*hrmv1.UpdateEmployeeStatusResponse, error) {
	return b.cli.UpdateEmployeeStatus(ctx, req)
}
func (b *remoteHRMBridge) RecordAttendance(ctx context.Context, req *hrmv1.RecordAttendanceRequest) (*hrmv1.RecordAttendanceResponse, error) {
	return b.cli.RecordAttendance(ctx, req)
}
func (b *remoteHRMBridge) ListAttendances(ctx context.Context, req *hrmv1.ListAttendancesRequest) (*hrmv1.ListAttendancesResponse, error) {
	return b.cli.ListAttendances(ctx, req)
}

// --- Procurement Bridge Implementations ---

type localProcurementBridge struct{ svc procurementv1.ProcurementService }

func (b *localProcurementBridge) CreateVendor(ctx context.Context, req *procurementv1.CreateVendorRequest) (*procurementv1.CreateVendorResponse, error) {
	return b.svc.CreateVendor(ctx, req)
}
func (b *localProcurementBridge) ListVendors(ctx context.Context, req *procurementv1.ListVendorsRequest) (*procurementv1.ListVendorsResponse, error) {
	return b.svc.ListVendors(ctx, req)
}
func (b *localProcurementBridge) GetVendor(ctx context.Context, req *procurementv1.GetVendorRequest) (*procurementv1.GetVendorResponse, error) {
	return b.svc.GetVendor(ctx, req)
}
func (b *localProcurementBridge) CreatePurchaseOrder(ctx context.Context, req *procurementv1.CreatePurchaseOrderRequest) (*procurementv1.CreatePurchaseOrderResponse, error) {
	return b.svc.CreatePurchaseOrder(ctx, req)
}
func (b *localProcurementBridge) ListPurchaseOrders(ctx context.Context, req *procurementv1.ListPurchaseOrdersRequest) (*procurementv1.ListPurchaseOrdersResponse, error) {
	return b.svc.ListPurchaseOrders(ctx, req)
}
func (b *localProcurementBridge) GetPurchaseOrder(ctx context.Context, req *procurementv1.GetPurchaseOrderRequest) (*procurementv1.GetPurchaseOrderResponse, error) {
	return b.svc.GetPurchaseOrder(ctx, req)
}
func (b *localProcurementBridge) ApprovePurchaseOrder(ctx context.Context, req *procurementv1.ApprovePurchaseOrderRequest) (*procurementv1.ApprovePurchaseOrderResponse, error) {
	return b.svc.ApprovePurchaseOrder(ctx, req)
}
func (b *localProcurementBridge) ReceiveGoods(ctx context.Context, req *procurementv1.ReceiveGoodsRequest) (*procurementv1.ReceiveGoodsResponse, error) {
	return b.svc.ReceiveGoods(ctx, req)
}

type remoteProcurementBridge struct{ cli procurementservice.Client }

func (b *remoteProcurementBridge) CreateVendor(ctx context.Context, req *procurementv1.CreateVendorRequest) (*procurementv1.CreateVendorResponse, error) {
	return b.cli.CreateVendor(ctx, req)
}
func (b *remoteProcurementBridge) ListVendors(ctx context.Context, req *procurementv1.ListVendorsRequest) (*procurementv1.ListVendorsResponse, error) {
	return b.cli.ListVendors(ctx, req)
}
func (b *remoteProcurementBridge) GetVendor(ctx context.Context, req *procurementv1.GetVendorRequest) (*procurementv1.GetVendorResponse, error) {
	return b.cli.GetVendor(ctx, req)
}
func (b *remoteProcurementBridge) CreatePurchaseOrder(ctx context.Context, req *procurementv1.CreatePurchaseOrderRequest) (*procurementv1.CreatePurchaseOrderResponse, error) {
	return b.cli.CreatePurchaseOrder(ctx, req)
}
func (b *remoteProcurementBridge) ListPurchaseOrders(ctx context.Context, req *procurementv1.ListPurchaseOrdersRequest) (*procurementv1.ListPurchaseOrdersResponse, error) {
	return b.cli.ListPurchaseOrders(ctx, req)
}
func (b *remoteProcurementBridge) GetPurchaseOrder(ctx context.Context, req *procurementv1.GetPurchaseOrderRequest) (*procurementv1.GetPurchaseOrderResponse, error) {
	return b.cli.GetPurchaseOrder(ctx, req)
}
func (b *remoteProcurementBridge) ApprovePurchaseOrder(ctx context.Context, req *procurementv1.ApprovePurchaseOrderRequest) (*procurementv1.ApprovePurchaseOrderResponse, error) {
	return b.cli.ApprovePurchaseOrder(ctx, req)
}
func (b *remoteProcurementBridge) ReceiveGoods(ctx context.Context, req *procurementv1.ReceiveGoodsRequest) (*procurementv1.ReceiveGoodsResponse, error) {
	return b.cli.ReceiveGoods(ctx, req)
}

// --- Payroll Bridge Implementations ---

type localPayrollBridge struct{ svc payrollv1.PayrollService }

func (b *localPayrollBridge) CreateSalaryStructure(ctx context.Context, req *payrollv1.CreateSalaryStructureRequest) (*payrollv1.CreateSalaryStructureResponse, error) {
	return b.svc.CreateSalaryStructure(ctx, req)
}
func (b *localPayrollBridge) GetSalaryStructure(ctx context.Context, req *payrollv1.GetSalaryStructureRequest) (*payrollv1.GetSalaryStructureResponse, error) {
	return b.svc.GetSalaryStructure(ctx, req)
}
func (b *localPayrollBridge) ListSalaryStructures(ctx context.Context, req *payrollv1.ListSalaryStructuresRequest) (*payrollv1.ListSalaryStructuresResponse, error) {
	return b.svc.ListSalaryStructures(ctx, req)
}
func (b *localPayrollBridge) CreatePayrollRun(ctx context.Context, req *payrollv1.CreatePayrollRunRequest) (*payrollv1.CreatePayrollRunResponse, error) {
	return b.svc.CreatePayrollRun(ctx, req)
}
func (b *localPayrollBridge) GetPayrollRun(ctx context.Context, req *payrollv1.GetPayrollRunRequest) (*payrollv1.GetPayrollRunResponse, error) {
	return b.svc.GetPayrollRun(ctx, req)
}
func (b *localPayrollBridge) ListPayrollRuns(ctx context.Context, req *payrollv1.ListPayrollRunsRequest) (*payrollv1.ListPayrollRunsResponse, error) {
	return b.svc.ListPayrollRuns(ctx, req)
}
func (b *localPayrollBridge) ApprovePayrollRun(ctx context.Context, req *payrollv1.ApprovePayrollRunRequest) (*payrollv1.ApprovePayrollRunResponse, error) {
	return b.svc.ApprovePayrollRun(ctx, req)
}
func (b *localPayrollBridge) ListPayslips(ctx context.Context, req *payrollv1.ListPayslipsRequest) (*payrollv1.ListPayslipsResponse, error) {
	return b.svc.ListPayslips(ctx, req)
}

type remotePayrollBridge struct{ cli payrollservice.Client }

func (b *remotePayrollBridge) CreateSalaryStructure(ctx context.Context, req *payrollv1.CreateSalaryStructureRequest) (*payrollv1.CreateSalaryStructureResponse, error) {
	return b.cli.CreateSalaryStructure(ctx, req)
}
func (b *remotePayrollBridge) GetSalaryStructure(ctx context.Context, req *payrollv1.GetSalaryStructureRequest) (*payrollv1.GetSalaryStructureResponse, error) {
	return b.cli.GetSalaryStructure(ctx, req)
}
func (b *remotePayrollBridge) ListSalaryStructures(ctx context.Context, req *payrollv1.ListSalaryStructuresRequest) (*payrollv1.ListSalaryStructuresResponse, error) {
	return b.cli.ListSalaryStructures(ctx, req)
}
func (b *remotePayrollBridge) CreatePayrollRun(ctx context.Context, req *payrollv1.CreatePayrollRunRequest) (*payrollv1.CreatePayrollRunResponse, error) {
	return b.cli.CreatePayrollRun(ctx, req)
}
func (b *remotePayrollBridge) GetPayrollRun(ctx context.Context, req *payrollv1.GetPayrollRunRequest) (*payrollv1.GetPayrollRunResponse, error) {
	return b.cli.GetPayrollRun(ctx, req)
}
func (b *remotePayrollBridge) ListPayrollRuns(ctx context.Context, req *payrollv1.ListPayrollRunsRequest) (*payrollv1.ListPayrollRunsResponse, error) {
	return b.cli.ListPayrollRuns(ctx, req)
}
func (b *remotePayrollBridge) ApprovePayrollRun(ctx context.Context, req *payrollv1.ApprovePayrollRunRequest) (*payrollv1.ApprovePayrollRunResponse, error) {
	return b.cli.ApprovePayrollRun(ctx, req)
}
func (b *remotePayrollBridge) ListPayslips(ctx context.Context, req *payrollv1.ListPayslipsRequest) (*payrollv1.ListPayslipsResponse, error) {
	return b.cli.ListPayslips(ctx, req)
}




