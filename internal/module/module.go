package module

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/nats-io/nats.go"

	"grove/gateway/handler"
	"grove/gateway/middleware"
	"grove/internal/bridge"
	"grove/internal/cache"
	"grove/internal/db"
	"grove/internal/event"
	"grove/internal/ipc"
	billingv1 "grove/kitex_gen/billing/v1/billingservice"
	customerv1 "grove/kitex_gen/customer/v1/customerservice"
	hrmv1 "grove/kitex_gen/hrm/v1/hrmservice"
	inventoryv1 "grove/kitex_gen/inventory/v1/inventoryservice"
	orderv1 "grove/kitex_gen/order/v1/orderservice"
	procurementv1 "grove/kitex_gen/procurement/v1/procurementservice"
	payrollv1 "grove/kitex_gen/payroll/v1/payrollservice"
	productv1 "grove/kitex_gen/product/v1/productservice"
	"grove/services/auth"
	"grove/services/billing"
	"grove/services/customer"
	"grove/services/hrm"
	"grove/services/inventory"
	"grove/services/order"
	"grove/services/payroll"
	"grove/services/procurement"
	"grove/services/product"
)

//go:embed locales/*.json
var moduleLocales embed.FS

// Dependencies aggregates shared infrastructure dependencies provided to modules during initialization.
type Dependencies struct {
	Repo   db.RepositoryRegistry
	Cache  cache.Cache
	NATS   *nats.Conn
	DLQ    event.DLQManager
	Bridge bridge.BridgeRegistry
}

// WorkerStopper is a cleanup function that stops background module workers gracefully.
type WorkerStopper func()

// Module defines a self-contained ERP business domain capable of running either in-process
// within a modular monolith (0ms calls) or as an isolated microservice on a separate machine.
type Module interface {
	// Name returns the unique canonical identifier of the module (e.g. "product", "order").
	Name() string
	// DefaultPort returns the default TCP port when running as a standalone RPC microservice.
	DefaultPort() string
	// InitLocal initializes the in-memory domain service and binds it into bridge.Config.
	InitLocal(deps Dependencies, cfg *bridge.Config) error
	// StartWorkers starts background workers (e.g., Outbox Dispatcher, NATS JetStream Consumers)
	// owned by this module in either monolith or standalone microservice mode.
	StartWorkers(ctx context.Context, deps Dependencies) (WorkerStopper, error)
	// RunRPCServer starts the dedicated Kitex RPC server for this module (blocking until stopped).
	RunRPCServer(ctx context.Context, deps Dependencies, srvCfg *ipc.ServerTransportResult) error
	// RegisterRoutes attaches module-specific HTTP routes to the Hertz engine (optional).
	RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry)
	// Permissions declares granular RBAC permissions owned by this module.
	Permissions() []string
	// Locales returns the embedded filesystem containing translation JSON dictionaries.
	Locales() fs.FS
}

// Registry manages registered ERP domain modules and their lifecycles.
type Registry struct {
	mu      sync.RWMutex
	order   []string
	modules map[string]Module
}

// NewRegistry creates a new Module Registry populated with the given modules.
func NewRegistry(mods ...Module) *Registry {
	r := &Registry{
		modules: make(map[string]Module, len(mods)),
	}
	for _, m := range mods {
		r.Register(m)
	}
	return r
}

// DefaultRegistry returns a Registry preloaded with all built-in Grove ERP modules.
func DefaultRegistry() *Registry {
	return NewRegistry(
		NewProductModule(),
		NewInventoryModule(),
		NewOrderModule(),
		NewBillingModule(),
		NewCustomerModule(),
		NewHRMModule(),
		NewProcurementModule(),
		NewPayrollModule(),
	)
}

// Register adds or replaces a module in the registry.
func (r *Registry) Register(m Module) {
	if m == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	name := strings.ToLower(strings.TrimSpace(m.Name()))
	if _, exists := r.modules[name]; !exists {
		r.order = append(r.order, name)
	}
	r.modules[name] = m
}

// Get retrieves a module by name.
func (r *Registry) Get(name string) (Module, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.modules[strings.ToLower(strings.TrimSpace(name))]
	return m, ok
}

// List returns all registered modules in registration order.
func (r *Registry) List() []Module {
	r.mu.RLock()
	defer r.mu.RUnlock()
	res := make([]Module, 0, len(r.order))
	for _, name := range r.order {
		if m, ok := r.modules[name]; ok {
			res = append(res, m)
		}
	}
	return res
}

// Select returns the subset of modules matching commaSeparatedNames (or all if empty/"all").
func (r *Registry) Select(commaSeparatedNames string) ([]Module, error) {
	trimmed := strings.TrimSpace(commaSeparatedNames)
	if trimmed == "" || strings.EqualFold(trimmed, "all") {
		return r.List(), nil
	}

	parts := strings.Split(trimmed, ",")
	selected := make([]Module, 0, len(parts))
	seen := make(map[string]bool, len(parts))

	for _, p := range parts {
		name := strings.ToLower(strings.TrimSpace(p))
		if name == "" || seen[name] {
			continue
		}
		m, ok := r.Get(name)
		if !ok {
			return nil, fmt.Errorf("unknown module %q", name)
		}
		seen[name] = true
		selected = append(selected, m)
	}
	return selected, nil
}

// --- Built-in ERP Domain Modules ---

// 1. Product Module
type productModule struct {
	svc *product.Service
}

func NewProductModule() Module { return &productModule{} }

func (m *productModule) Name() string        { return "product" }
func (m *productModule) DefaultPort() string { return "8881" }

func (m *productModule) InitLocal(deps Dependencies, cfg *bridge.Config) error {
	var opts []product.ServiceOption
	if deps.Cache != nil {
		opts = append(opts, product.WithCache(deps.Cache))
	}
	m.svc = product.NewService(deps.Repo.Items(), opts...)
	cfg.LocalProduct = m.svc
	return nil
}

func (m *productModule) StartWorkers(_ context.Context, _ Dependencies) (WorkerStopper, error) {
	return func() {}, nil
}

func (m *productModule) RunRPCServer(_ context.Context, deps Dependencies, srvCfg *ipc.ServerTransportResult) error {
	var opts []product.ServiceOption
	if deps.Cache != nil {
		opts = append(opts, product.WithCache(deps.Cache))
	}
	svc := product.NewService(deps.Repo.Items(), opts...)
	svr := productv1.NewServer(svc, srvCfg.Options...)
	fmt.Printf("[Kitex ProductService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
	return svr.Run()
}

func (m *productModule) RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry) {
	if b == nil || b.Product() == nil {
		return
	}
	prodHandler := handler.NewProductHandler(b.Product())
	api := h.Group("/api")
	{
		api.GET("/products", prodHandler.ListProducts)
		api.GET("/products/:id", prodHandler.GetProduct)
		api.POST("/products", middleware.RequireRole(auth.RoleOperator), prodHandler.CreateProduct)
	}
}

func (m *productModule) Permissions() []string {
	return []string{auth.PermProductRead, auth.PermProductWrite}
}

func (m *productModule) Locales() fs.FS {
	return moduleLocales
}

// 2. Inventory Module
type inventoryModule struct {
	svc *inventory.Service
}

func NewInventoryModule() Module { return &inventoryModule{} }

func (m *inventoryModule) Name() string        { return "inventory" }
func (m *inventoryModule) DefaultPort() string { return "8882" }

func (m *inventoryModule) InitLocal(deps Dependencies, cfg *bridge.Config) error {
	opts := []inventory.ServiceOption{
		inventory.WithTransactionRepo(deps.Repo.InventoryTransactions()),
		inventory.WithWarehouseRepo(deps.Repo.Warehouses()),
		inventory.WithOutbox(deps.Repo.Outbox()),
	}
	if deps.Cache != nil {
		opts = append(opts, inventory.WithCache(deps.Cache))
	}
	m.svc = inventory.NewService(deps.Repo.Inventories(), opts...)
	cfg.LocalInventory = m.svc
	return nil
}

func (m *inventoryModule) StartWorkers(_ context.Context, _ Dependencies) (WorkerStopper, error) {
	return func() {}, nil
}

func (m *inventoryModule) RunRPCServer(_ context.Context, deps Dependencies, srvCfg *ipc.ServerTransportResult) error {
	opts := []inventory.ServiceOption{
		inventory.WithTransactionRepo(deps.Repo.InventoryTransactions()),
		inventory.WithWarehouseRepo(deps.Repo.Warehouses()),
		inventory.WithOutbox(deps.Repo.Outbox()),
	}
	if deps.Cache != nil {
		opts = append(opts, inventory.WithCache(deps.Cache))
	}
	svc := inventory.NewService(deps.Repo.Inventories(), opts...)
	svr := inventoryv1.NewServer(svc, srvCfg.Options...)
	fmt.Printf("[Kitex InventoryService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
	return svr.Run()
}

func (m *inventoryModule) RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry) {
	if b == nil || b.Inventory() == nil {
		return
	}
	invHandler := handler.NewInventoryHandler(b.Inventory())
	api := h.Group("/api")
	{
		api.GET("/inventory/:id", invHandler.GetInventory)
		api.POST("/inventory/:id/restock", invHandler.RestockItem)
		api.GET("/warehouses", invHandler.ListWarehouses)
		api.POST("/warehouses", invHandler.CreateWarehouse)
	}
}

func (m *inventoryModule) Permissions() []string {
	return []string{auth.PermInventoryRead, auth.PermInventoryWrite, auth.PermInventoryRestock}
}

func (m *inventoryModule) Locales() fs.FS {
	return moduleLocales
}

// 3. Order Module (Owns Order Service + Transactional Outbox Dispatcher)
type orderModule struct {
	svc *order.Service
}

func NewOrderModule() Module { return &orderModule{} }

func (m *orderModule) Name() string        { return "order" }
func (m *orderModule) DefaultPort() string { return "8883" }

func (m *orderModule) InitLocal(deps Dependencies, cfg *bridge.Config) error {
	m.svc = order.NewService(deps.Repo.Orders(), deps.Repo.Outbox())
	cfg.LocalOrder = m.svc
	return nil
}

// StartWorkers launches the Transactional Outbox Dispatcher for the Order module.
// This ensures order.created events are published whether Order runs in monolith or standalone microservice mode.
func (m *orderModule) StartWorkers(ctx context.Context, deps Dependencies) (WorkerStopper, error) {
	if deps.NATS == nil || deps.Repo == nil {
		return func() {}, nil
	}
	dispatcher, err := event.NewOutboxDispatcher(deps.Repo.Outbox(), deps.NATS)
	if err != nil {
		return nil, err
	}
	dispatcher.Start(ctx)
	return func() {
		dispatcher.Stop()
	}, nil
}

func (m *orderModule) RunRPCServer(ctx context.Context, deps Dependencies, srvCfg *ipc.ServerTransportResult) error {
	stopWorkers, err := m.StartWorkers(ctx, deps)
	if err != nil {
		return fmt.Errorf("failed to start order outbox worker: %w", err)
	}
	defer stopWorkers()

	svc := order.NewService(deps.Repo.Orders(), deps.Repo.Outbox())
	svr := orderv1.NewServer(svc, srvCfg.Options...)
	fmt.Printf("[Kitex OrderService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
	return svr.Run()
}

func (m *orderModule) RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry) {
	if b == nil || b.Order() == nil {
		return
	}
	orderHandler := handler.NewOrderHandler(b)
	api := h.Group("/api")
	{
		api.POST("/orders", middleware.RequireRole(auth.RoleOperator), orderHandler.CreateOrder)
		api.GET("/orders/:id", orderHandler.GetOrder)
		api.POST("/orders/:id/cancel", middleware.RequireRole(auth.RoleOperator), orderHandler.CancelOrder)
	}
}

func (m *orderModule) Permissions() []string {
	return []string{auth.PermOrderRead, auth.PermOrderCreate, auth.PermOrderCancel}
}

func (m *orderModule) Locales() fs.FS {
	return moduleLocales
}

// 4. Billing Module (Owns Billing Service + Order Fulfillment Consumer when NATS & Bridge are bound)
type billingModule struct {
	svc *billing.Service
}

func NewBillingModule() Module { return &billingModule{} }

func (m *billingModule) Name() string        { return "billing" }
func (m *billingModule) DefaultPort() string { return "8884" }

func (m *billingModule) InitLocal(deps Dependencies, cfg *bridge.Config) error {
	var opts []billing.ServiceOption
	if deps.Repo != nil {
		if deps.Repo.Billing() != nil {
			opts = append(opts, billing.WithRepository(deps.Repo.Billing()))
		}
		if deps.Repo.Finance() != nil {
			opts = append(opts, billing.WithFinanceRepo(deps.Repo.Finance()))
		}
		if deps.Repo.Customers() != nil {
			opts = append(opts, billing.WithCustomerRepo(deps.Repo.Customers()))
		}
	}
	m.svc = billing.NewService(opts...)
	cfg.LocalBilling = m.svc
	return nil
}

func (m *billingModule) StartWorkers(ctx context.Context, deps Dependencies) (WorkerStopper, error) {
	if deps.NATS == nil || deps.Bridge == nil || deps.Bridge.Inventory() == nil || deps.Bridge.Billing() == nil {
		return func() {}, nil
	}

	var stoppers []func()
	var consumerOpts []event.ConsumerOption
	if deps.DLQ != nil {
		consumerOpts = append(consumerOpts, event.WithDLQManager(deps.DLQ))
		autoReplayer := event.NewAutoReplayer(deps.DLQ, 30*time.Second)
		autoReplayer.Start(ctx)
		stoppers = append(stoppers, autoReplayer.Stop)
	}
	if deps.Bridge != nil && deps.Bridge.Customer() != nil {
		consumerOpts = append(consumerOpts, event.WithCustomer(deps.Bridge.Customer()))
	}

	consumer, err := event.NewOrderFulfillmentConsumer(deps.NATS, deps.Bridge.Inventory(), deps.Bridge.Billing(), consumerOpts...)
	if err != nil {
		for _, s := range stoppers {
			s()
		}
		return nil, err
	}
	if err := consumer.Start(ctx); err != nil {
		for _, s := range stoppers {
			s()
		}
		return nil, err
	}
	stoppers = append(stoppers, func() {
		_ = consumer.Stop()
	})

	return func() {
		for i := len(stoppers) - 1; i >= 0; i-- {
			stoppers[i]()
		}
	}, nil
}

func (m *billingModule) RunRPCServer(ctx context.Context, deps Dependencies, srvCfg *ipc.ServerTransportResult) error {
	stopWorkers, err := m.StartWorkers(ctx, deps)
	if err != nil {
		return fmt.Errorf("failed to start billing fulfillment workers: %w", err)
	}
	defer stopWorkers()

	var opts []billing.ServiceOption
	if deps.Repo != nil {
		if deps.Repo.Billing() != nil {
			opts = append(opts, billing.WithRepository(deps.Repo.Billing()))
		}
		if deps.Repo.Finance() != nil {
			opts = append(opts, billing.WithFinanceRepo(deps.Repo.Finance()))
		}
		if deps.Repo.Customers() != nil {
			opts = append(opts, billing.WithCustomerRepo(deps.Repo.Customers()))
		}
	}
	svc := billing.NewService(opts...)
	svr := billingv1.NewServer(svc, srvCfg.Options...)
	fmt.Printf("[Kitex BillingService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
	return svr.Run()
}

func (m *billingModule) RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry) {
	if b == nil || b.Billing() == nil {
		return
	}
	finHandler := handler.NewFinanceHandler(b.Billing())
	api := h.Group("/api/finance")
	{
		api.GET("/accounts", finHandler.ListAccounts)
		api.POST("/accounts", middleware.RequireRole(auth.RoleOperator), finHandler.CreateAccount)
		api.POST("/receipts", middleware.RequireRole(auth.RoleOperator), finHandler.RecordPaymentReceipt)
		api.POST("/payments", middleware.RequireRole(auth.RoleOperator), finHandler.RecordVendorPayment)
		api.POST("/expenses", finHandler.SubmitExpenseClaim)
		api.POST("/expenses/:id/approve", middleware.RequireRole(auth.RoleOperator), finHandler.ApproveExpenseClaim)
		api.GET("/expenses", finHandler.ListExpenseClaims)
	}
}

func (m *billingModule) Permissions() []string {
	return []string{
		auth.PermFinanceRead,
		auth.PermFinanceWrite,
		auth.PermFinanceReceipt,
		auth.PermFinancePayment,
		auth.PermFinanceExpenseSubmit,
		auth.PermFinanceExpenseApprove,
		auth.PermFinanceJournalReverse,
	}
}

func (m *billingModule) Locales() fs.FS {
	return moduleLocales
}

// 5. Customer Module
type customerModule struct {
	svc *customer.Service
}

func NewCustomerModule() Module { return &customerModule{} }

func (m *customerModule) Name() string        { return "customer" }
func (m *customerModule) DefaultPort() string { return "8885" }

func (m *customerModule) InitLocal(deps Dependencies, cfg *bridge.Config) error {
	var opts []customer.Option
	if deps.Cache != nil {
		opts = append(opts, customer.WithCache(deps.Cache))
	}
	m.svc = customer.NewService(deps.Repo.Customers(), opts...)
	cfg.LocalCustomer = m.svc
	return nil
}

func (m *customerModule) StartWorkers(_ context.Context, _ Dependencies) (WorkerStopper, error) {
	return func() {}, nil
}

func (m *customerModule) RunRPCServer(_ context.Context, deps Dependencies, srvCfg *ipc.ServerTransportResult) error {
	var opts []customer.Option
	if deps.Cache != nil {
		opts = append(opts, customer.WithCache(deps.Cache))
	}
	svc := customer.NewService(deps.Repo.Customers(), opts...)
	svr := customerv1.NewServer(svc, srvCfg.Options...)
	fmt.Printf("[Kitex CustomerService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
	return svr.Run()
}

func (m *customerModule) RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry) {
	if b == nil || b.Customer() == nil {
		return
	}
	custHandler := handler.NewCustomerHandler(b.Customer())
	api := h.Group("/api")
	{
		api.GET("/customers", custHandler.ListCustomers)
		api.GET("/customers/:id", custHandler.GetCustomer)
		api.POST("/customers", middleware.RequireRole(auth.RoleOperator), custHandler.CreateCustomer)
		api.PUT("/customers/:id", middleware.RequireRole(auth.RoleOperator), custHandler.UpdateCustomer)
		api.POST("/customers/:id/check-credit", custHandler.CheckCreditLimit)
	}
}

func (m *customerModule) Permissions() []string {
	return []string{
		auth.PermCustomerRead,
		auth.PermCustomerWrite,
		auth.PermCustomerCreditCheck,
	}
}

func (m *customerModule) Locales() fs.FS {
	return moduleLocales
}

// 6. HRM Module
type hrmModule struct {
	svc *hrm.Service
}

func NewHRMModule() Module { return &hrmModule{} }

func (m *hrmModule) Name() string        { return "hrm" }
func (m *hrmModule) DefaultPort() string { return "8886" }

func (m *hrmModule) InitLocal(deps Dependencies, cfg *bridge.Config) error {
	var opts []hrm.Option
	if deps.Cache != nil {
		opts = append(opts, hrm.WithCache(deps.Cache))
	}
	m.svc = hrm.NewService(deps.Repo.HRM(), opts...)
	cfg.LocalHRM = m.svc
	return nil
}

func (m *hrmModule) StartWorkers(_ context.Context, _ Dependencies) (WorkerStopper, error) {
	return func() {}, nil
}

func (m *hrmModule) RunRPCServer(_ context.Context, deps Dependencies, srvCfg *ipc.ServerTransportResult) error {
	var opts []hrm.Option
	if deps.Cache != nil {
		opts = append(opts, hrm.WithCache(deps.Cache))
	}
	svc := hrm.NewService(deps.Repo.HRM(), opts...)
	svr := hrmv1.NewServer(svc, srvCfg.Options...)
	fmt.Printf("[Kitex HRMService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
	return svr.Run()
}

func (m *hrmModule) RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry) {
	if b == nil || b.HRM() == nil {
		return
	}
	hrmHandler := handler.NewHRMHandler(b.HRM())
	api := h.Group("/api/hrm")
	{
		api.GET("/departments", hrmHandler.ListDepartments)
		api.POST("/departments", middleware.RequireRole(auth.RoleOperator), hrmHandler.CreateDepartment)
		api.GET("/employees", hrmHandler.ListEmployees)
		api.GET("/employees/:id", hrmHandler.GetEmployee)
		api.POST("/employees", middleware.RequireRole(auth.RoleOperator), hrmHandler.CreateEmployee)
		api.PUT("/employees/:id/status", middleware.RequireRole(auth.RoleOperator), hrmHandler.UpdateEmployeeStatus)
		api.POST("/attendance", hrmHandler.RecordAttendance)
		api.GET("/attendance", hrmHandler.ListAttendances)
	}
}

func (m *hrmModule) Permissions() []string {
	return []string{
		auth.PermHRMRead,
		auth.PermHRMDepartmentCreate,
		auth.PermHRMEmployeeCreate,
		auth.PermHRMEmployeeUpdate,
		auth.PermHRMAttendanceRecord,
	}
}

func (m *hrmModule) Locales() fs.FS {
	return moduleLocales
}

// 7. Procurement Module
type procurementModule struct {
	svc *procurement.Service
}

func NewProcurementModule() Module { return &procurementModule{} }

func (m *procurementModule) Name() string        { return "procurement" }
func (m *procurementModule) DefaultPort() string { return "8887" }

func (m *procurementModule) InitLocal(deps Dependencies, cfg *bridge.Config) error {
	var opts []procurement.Option
	if deps.Bridge != nil {
		if deps.Bridge.Inventory() != nil {
			opts = append(opts, procurement.WithInventory(deps.Bridge.Inventory()))
		}
		if deps.Bridge.Billing() != nil {
			opts = append(opts, procurement.WithBilling(deps.Bridge.Billing()))
		}
	}
	m.svc = procurement.NewService(deps.Repo.Procurement(), opts...)
	cfg.LocalProcurement = m.svc
	return nil
}

func (m *procurementModule) StartWorkers(_ context.Context, _ Dependencies) (WorkerStopper, error) {
	return func() {}, nil
}

func (m *procurementModule) RunRPCServer(_ context.Context, deps Dependencies, srvCfg *ipc.ServerTransportResult) error {
	var opts []procurement.Option
	if deps.Bridge != nil {
		if deps.Bridge.Inventory() != nil {
			opts = append(opts, procurement.WithInventory(deps.Bridge.Inventory()))
		}
		if deps.Bridge.Billing() != nil {
			opts = append(opts, procurement.WithBilling(deps.Bridge.Billing()))
		}
	}
	svc := procurement.NewService(deps.Repo.Procurement(), opts...)
	svr := procurementv1.NewServer(svc, srvCfg.Options...)
	fmt.Printf("[Kitex ProcurementService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
	return svr.Run()
}

func (m *procurementModule) RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry) {
	if b == nil || b.Procurement() == nil {
		return
	}
	procHandler := handler.NewProcurementHandler(b.Procurement())
	api := h.Group("/api/procurement")
	{
		api.GET("/vendors", procHandler.ListVendors)
		api.GET("/vendors/:id", procHandler.GetVendor)
		api.POST("/vendors", middleware.RequireRole(auth.RoleOperator), procHandler.CreateVendor)
		api.GET("/orders", procHandler.ListPurchaseOrders)
		api.GET("/orders/:id", procHandler.GetPurchaseOrder)
		api.POST("/orders", middleware.RequireRole(auth.RoleOperator), procHandler.CreatePurchaseOrder)
		api.POST("/orders/:id/approve", middleware.RequireRole(auth.RoleOperator), procHandler.ApprovePurchaseOrder)
		api.POST("/orders/:id/receive", middleware.RequireRole(auth.RoleOperator), procHandler.ReceiveGoods)
	}
}

func (m *procurementModule) Permissions() []string {
	return []string{
		auth.PermProcurementRead,
		auth.PermProcurementVendorCreate,
		auth.PermProcurementOrderCreate,
		auth.PermProcurementOrderApprove,
		auth.PermProcurementGoodsReceive,
	}
}

func (m *procurementModule) Locales() fs.FS {
	return moduleLocales
}

// 8. Payroll Module
type payrollModule struct {
	svc *payroll.Service
}

func NewPayrollModule() Module { return &payrollModule{} }

func (m *payrollModule) Name() string        { return "payroll" }
func (m *payrollModule) DefaultPort() string { return "8888" }

func (m *payrollModule) InitLocal(deps Dependencies, cfg *bridge.Config) error {
	var opts []payroll.Option
	if deps.Repo != nil && deps.Repo.Billing() != nil {
		opts = append(opts, payroll.WithBillingRepo(deps.Repo.Billing()))
	}
	if deps.Bridge != nil && deps.Bridge.Billing() != nil {
		opts = append(opts, payroll.WithBilling(deps.Bridge.Billing()))
	}
	m.svc = payroll.NewService(deps.Repo.Payroll(), opts...)
	cfg.LocalPayroll = m.svc
	return nil
}

func (m *payrollModule) StartWorkers(_ context.Context, _ Dependencies) (WorkerStopper, error) {
	return func() {}, nil
}

func (m *payrollModule) RunRPCServer(_ context.Context, deps Dependencies, srvCfg *ipc.ServerTransportResult) error {
	var opts []payroll.Option
	if deps.Repo != nil && deps.Repo.Billing() != nil {
		opts = append(opts, payroll.WithBillingRepo(deps.Repo.Billing()))
	}
	if deps.Bridge != nil && deps.Bridge.Billing() != nil {
		opts = append(opts, payroll.WithBilling(deps.Bridge.Billing()))
	}
	svc := payroll.NewService(deps.Repo.Payroll(), opts...)
	svr := payrollv1.NewServer(svc, srvCfg.Options...)
	fmt.Printf("[Kitex PayrollService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
	return svr.Run()
}

func (m *payrollModule) RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry) {
	if b == nil || b.Payroll() == nil {
		return
	}
	payHandler := handler.NewPayrollHandler(b.Payroll())
	api := h.Group("/api/payroll")
	{
		api.GET("/structures", payHandler.ListSalaryStructures)
		api.GET("/structures/:employee_id", payHandler.GetSalaryStructure)
		api.POST("/structures", middleware.RequireRole(auth.RoleOperator), payHandler.CreateSalaryStructure)
		api.GET("/runs", payHandler.ListPayrollRuns)
		api.GET("/runs/:id", payHandler.GetPayrollRun)
		api.POST("/runs", middleware.RequireRole(auth.RoleOperator), payHandler.CreatePayrollRun)
		api.POST("/runs/:id/approve", middleware.RequireRole(auth.RoleOperator), payHandler.ApprovePayrollRun)
		api.GET("/payslips", payHandler.ListPayslips)
	}
}

func (m *payrollModule) Permissions() []string {
	return []string{
		auth.PermPayrollRead,
		auth.PermPayrollStructureCreate,
		auth.PermPayrollRunCreate,
		auth.PermPayrollRunApprove,
	}
}

func (m *payrollModule) Locales() fs.FS {
	return moduleLocales
}




