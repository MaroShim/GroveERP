package handler

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol"
	"go.uber.org/zap"
	"grove/internal/id"
	"grove/internal/logger"

	"grove/gateway/middleware"
	"grove/gateway/web"
	"grove/internal/bridge"
	"grove/internal/cache"
	"grove/internal/event"
	"grove/internal/i18n"
	"grove/internal/ipc"
	"grove/internal/notify"
	billingv1 "grove/kitex_gen/billing/v1"
	customerv1 "grove/kitex_gen/customer/v1"
	hrmv1 "grove/kitex_gen/hrm/v1"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	orderv1 "grove/kitex_gen/order/v1"
	procurementv1 "grove/kitex_gen/procurement/v1"
	payrollv1 "grove/kitex_gen/payroll/v1"
	productv1 "grove/kitex_gen/product/v1"
	"grove/internal/tracer"
	"grove/services/auth"
)

type DashboardOption func(*DashboardHandler)

// WithStatusTTL configures the in-memory cache TTL for dashboard aggregate status metrics.
func WithStatusTTL(ttl time.Duration) DashboardOption {
	return func(h *DashboardHandler) {
		h.statusTTL = ttl
	}
}

// WithDashboardDLQManager configures the Dead Letter Queue manager for dashboard monitoring.
func WithDashboardDLQManager(dlq event.DLQManager) DashboardOption {
	return func(h *DashboardHandler) {
		h.dlq = dlq
	}
}

// WithDashboardCache configures the cache layer for dashboard locality metrics.
func WithDashboardCache(c cache.Cache) DashboardOption {
	return func(h *DashboardHandler) {
		h.cache = c
	}
}

// WithI18nBundle configures the internationalization bundle for the dashboard.
func WithI18nBundle(b *i18n.Bundle) DashboardOption {
	return func(h *DashboardHandler) {
		h.i18n = b
	}
}

// WithNotifyDispatcher configures the notification dispatcher for the dashboard.
func WithNotifyDispatcher(d notify.Dispatcher) DashboardOption {
	return func(h *DashboardHandler) {
		h.notify = d
	}
}

type DashboardHandler struct {
	bridge      bridge.BridgeRegistry
	templates   *template.Template
	dlq         event.DLQManager
	cache       cache.Cache
	i18n        *i18n.Bundle
	notify      notify.Dispatcher
	statusMu    sync.RWMutex
	statusCache StatusViewData
	cacheExpiry time.Time
	statusTTL   time.Duration

	dlqMu     sync.RWMutex
	dlqCache  []*DLQRecordViewData
	dlqCount  int
	dlqExpiry time.Time
}

func NewDashboardHandler(b bridge.BridgeRegistry, opts ...DashboardOption) (*DashboardHandler, error) {
	tmpl, err := web.LoadTemplates()
	if err != nil {
		return nil, fmt.Errorf("failed to initialize dashboard templates: %w", err)
	}
	h := &DashboardHandler{
		bridge:    b,
		templates: tmpl,
		dlq:       event.NewMemoryDLQManager(),
		statusTTL: 3 * time.Second, // default 3s sliding window TTL to eliminate 5s polling DB load
		i18n:      i18n.NewBundle("ko"),
		notify:    notify.NewMemoryDispatcher(100),
	}
	for _, opt := range opts {
		opt(h)
	}
	return h, nil
}

type AlertData struct {
	Type    string // "success" or "error"
	Message string
}

type StatusViewData struct {
	Mode          string
	Transport     string
	DBDriver      string
	ProductCount  int
	OrderCount    int
	Timestamp     string
	CacheL1Hits   uint64
	CacheHitRatio string
	ZeroNetwork   uint64
}

type ProductTableViewData struct {
	Products []*productv1.Product
	Alert    *AlertData
}

type OrderTableViewData struct {
	Orders []*orderv1.Order
	Alert  *AlertData
}

type InventoryTableViewData struct {
	Items []*inventoryv1.Inventory
	Alert *AlertData
}

type LedgerEntryViewData struct {
	ID         string
	OrderID    string
	CustomerID string
	Amount     int64
	Status     string
	DebitLine  string
	CreditLine string
	CreatedAt  string
}

type LedgerTableViewData struct {
	Entries []*LedgerEntryViewData
	Alert   *AlertData
}

type DLQRecordViewData struct {
	ID              string
	OriginalSubject string
	ErrorMessage    string
	ErrorType       string
	DeliverAttempts uint64
	AutoReplayCount int
	MaxAutoReplays  int
	NextRetry       string
	Status          string
	FailedAt        string
}

type DLQTableViewData struct {
	Records []*DLQRecordViewData
	Alert   *AlertData
}

type DLQBadgeViewData struct {
	Count int
}

type CustomerViewData struct {
	ID                 string
	Name               string
	TaxID              string
	Tier               string
	Status             string
	CreditLimit        string
	OutstandingBalance string
	AvailableCredit    string
	PaymentTerms       string
}

type CustomerTableViewData struct {
	Customers []*CustomerViewData
	Alert     *AlertData
}

type FinanceTableViewData struct {
	Accounts []*billingv1.Account
	Claims   []*billingv1.ExpenseClaim
	Alert    *AlertData
}

type HRMTableViewData struct {
	Departments []*hrmv1.Department
	Employees   []*hrmv1.Employee
	Attendances []*hrmv1.Attendance
	Alert       *AlertData
}

type ProcurementTableViewData struct {
	Vendors []*procurementv1.Vendor
	Orders  []*procurementv1.PurchaseOrder
	Alert   *AlertData
}

type PayrollTableViewData struct {
	Structures []*payrollv1.SalaryStructure
	Runs       []*payrollv1.PayrollRun
	Payslips   []*payrollv1.Payslip
	Alert      *AlertData
}

type NotificationTableViewData struct {
	Notifications []notify.Notification
	Alert         *AlertData
}

type DashboardFullViewData struct {
	Mode             string
	ActiveTab        string
	Lang             string
	Status           StatusViewData
	ProductData      ProductTableViewData
	OrderData        OrderTableViewData
	InventoryData    InventoryTableViewData
	LedgerData       LedgerTableViewData
	DLQData          DLQTableViewData
	DLQBadge         DLQBadgeViewData
	CustomerData     CustomerTableViewData
	FinanceData      FinanceTableViewData
	HRMData          HRMTableViewData
	ProcurementData  ProcurementTableViewData
	PayrollData      PayrollTableViewData
	NotificationData NotificationTableViewData
	User             *auth.UserClaims
}

func (h *DashboardHandler) getLang(c *app.RequestContext) string {
	lang := strings.TrimSpace(string(c.Cookie("grove_lang")))
	if lang == "" {
		lang = "ko"
	}
	return lang
}

func (h *DashboardHandler) collectFullViewData(ctx context.Context, tab string, lang string) DashboardFullViewData {
	return h.collectTabViewData(ctx, tab, lang, true)
}

func (h *DashboardHandler) collectTabViewData(ctx context.Context, tab string, lang string, includeAll bool) DashboardFullViewData {
	if lang == "" {
		lang = "ko"
	}
	data := DashboardFullViewData{
		Mode:      strings.ToUpper(h.bridge.Mode()),
		ActiveTab: tab,
		Lang:      lang,
		Status:    h.collectStatus(ctx),
		User:      middleware.GetCurrentUser(ctx),
	}

	if includeAll || tab == "overview" || tab == "" {
		data.ProductData = ProductTableViewData{Products: h.fetchProducts(ctx)}
		data.OrderData = OrderTableViewData{Orders: h.fetchOrders(ctx)}
		data.InventoryData = InventoryTableViewData{Items: h.fetchInventory(ctx)}
		data.LedgerData = LedgerTableViewData{Entries: h.fetchLedger(ctx)}
	}
	if includeAll || tab == "crm" {
		data.CustomerData = CustomerTableViewData{Customers: h.fetchCustomers(ctx)}
	}
	if includeAll || tab == "logistics" {
		if len(data.ProductData.Products) == 0 {
			data.ProductData = ProductTableViewData{Products: h.fetchProducts(ctx)}
		}
		if len(data.InventoryData.Items) == 0 {
			data.InventoryData = InventoryTableViewData{Items: h.fetchInventory(ctx)}
		}
	}
	if includeAll || tab == "finance" {
		if len(data.LedgerData.Entries) == 0 {
			data.LedgerData = LedgerTableViewData{Entries: h.fetchLedger(ctx)}
		}
		accounts, claims := h.fetchFinance(ctx)
		data.FinanceData = FinanceTableViewData{Accounts: accounts, Claims: claims}
	}
	if includeAll || tab == "hrm" {
		departments, employees, attendances := h.fetchHRM(ctx)
		data.HRMData = HRMTableViewData{Departments: departments, Employees: employees, Attendances: attendances}
	}
	if includeAll || tab == "events" {
		dlqRecords, dlqCount := h.fetchDLQRecords(ctx)
		data.DLQData = DLQTableViewData{Records: dlqRecords}
		data.DLQBadge = DLQBadgeViewData{Count: dlqCount}
		data.NotificationData = NotificationTableViewData{Notifications: h.notify.ListRecent(20)}
	}
	if includeAll || tab == "procurement" {
		vendors, poOrders := h.fetchProcurement(ctx)
		data.ProcurementData = ProcurementTableViewData{Vendors: vendors, Orders: poOrders}
	}
	if includeAll || tab == "payroll" {
		structures, runs, payslips := h.fetchPayroll(ctx)
		data.PayrollData = PayrollTableViewData{Structures: structures, Runs: runs, Payslips: payslips}
	}
	return data
}

// Index renders the full HTML dashboard shell and initial panels.
func (h *DashboardHandler) Index(ctx context.Context, c *app.RequestContext) {
	tab := strings.TrimSpace(c.Query("tab"))
	if tab == "" {
		tab = "overview"
	}
	lang := h.getLang(c)
	data := h.collectFullViewData(ctx, tab, lang)

	if err := web.Render(c, h.templates, "layout", data); err != nil {
		c.String(http.StatusInternalServerError, "Render error: %v", err)
	}
}


// GetStatus returns the status card HTML fragment for htmx live polling.
func (h *DashboardHandler) GetStatus(ctx context.Context, c *app.RequestContext) {
	status := h.collectStatus(ctx)
	if err := web.Render(c, h.templates, "status_card", status); err != nil {
		c.String(http.StatusInternalServerError, "Render error: %v", err)
	}
}

// GetProducts returns the product table HTML fragment.
func (h *DashboardHandler) GetProducts(ctx context.Context, c *app.RequestContext) {
	products := h.fetchProducts(ctx)
	data := ProductTableViewData{Products: products}
	if err := web.Render(c, h.templates, "product_table", data); err != nil {
		c.String(http.StatusInternalServerError, "Render error: %v", err)
	}
}

// CreateProduct creates a new catalog item and returns the refreshed product table partial.
func (h *DashboardHandler) CreateProduct(ctx context.Context, c *app.RequestContext) {
	sku := strings.TrimSpace(string(c.PostForm("sku")))
	name := strings.TrimSpace(string(c.PostForm("name")))
	priceStr := strings.TrimSpace(string(c.PostForm("price")))

	price, err := strconv.ParseInt(priceStr, 10, 64)
	if err != nil || sku == "" || name == "" {
		products := h.fetchProducts(ctx)
		_ = web.Render(c, h.templates, "product_table", ProductTableViewData{
			Products: products,
			Alert:    &AlertData{Type: "error", Message: "Invalid product parameters. SKU, Name, and numeric Price are required."},
		})
		return
	}

	user := middleware.GetCurrentUser(ctx)
	if user != nil && !auth.HasRole(user.Role, auth.RoleOperator) {
		products := h.fetchProducts(ctx)
		_ = web.Render(c, h.templates, "product_table", ProductTableViewData{
			Products: products,
			Alert:    &AlertData{Type: "error", Message: fmt.Sprintf("Permission Denied: User '%s' with role '%s' has read-only access. Operator or Admin role required.", user.Email, user.Role)},
		})
		return
	}

	creator := "web-dashboard"
	if user != nil {
		creator = user.Email
	}

	_, err = h.bridge.Product().CreateProduct(ctx, &productv1.CreateProductRequest{
		Sku:       sku,
		Name:      name,
		Price:     price,
		CreatedBy: creator,
	})

	if err == nil {
		h.InvalidateStatusCache()
	}

	products := h.fetchProducts(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "product_table", ProductTableViewData{
			Products: products,
			Alert:    &AlertData{Type: "error", Message: fmt.Sprintf("Failed to create product: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "product_table", ProductTableViewData{
		Products: products,
		Alert:    &AlertData{Type: "success", Message: fmt.Sprintf("Product %s (%s) cataloged successfully.", name, sku)},
	})
}

// GetOrders returns the order table HTML fragment.
func (h *DashboardHandler) GetOrders(ctx context.Context, c *app.RequestContext) {
	orders := h.fetchOrders(ctx)
	data := OrderTableViewData{Orders: orders}
	if err := web.Render(c, h.templates, "order_table", data); err != nil {
		c.String(http.StatusInternalServerError, "Render error: %v", err)
	}
}

// CreateOrder processes an order through the backbone flow and returns the refreshed order table.
func (h *DashboardHandler) CreateOrder(ctx context.Context, c *app.RequestContext) {
	customerID := strings.TrimSpace(string(c.PostForm("customer_id")))
	sku := strings.TrimSpace(string(c.PostForm("sku")))
	qtyStr := strings.TrimSpace(string(c.PostForm("quantity")))
	priceStr := strings.TrimSpace(string(c.PostForm("price")))

	qty, qErr := strconv.Atoi(qtyStr)
	price, pErr := strconv.ParseInt(priceStr, 10, 64)
	if qErr != nil || pErr != nil || customerID == "" || sku == "" || qty <= 0 {
		orders := h.fetchOrders(ctx)
		_ = web.Render(c, h.templates, "order_table", OrderTableViewData{
			Orders: orders,
			Alert:  &AlertData{Type: "error", Message: "Invalid order input. Please verify customer ID, SKU, quantity and price."},
		})
		return
	}

	// 1. Resolve product
	prodRes, err := h.bridge.Product().GetProduct(ctx, &productv1.GetProductRequest{Sku: sku})
	var itemID string
	var unitPrice int64 = price
	if err == nil && prodRes != nil && prodRes.Product != nil {
		itemID = prodRes.Product.Id
		unitPrice = prodRes.Product.Price
	} else {
		// Fallback to SKU as item identifier
		itemID = sku
	}

	user := middleware.GetCurrentUser(ctx)
	if user != nil && !auth.HasRole(user.Role, auth.RoleOperator) {
		orders := h.fetchOrders(ctx)
		_ = web.Render(c, h.templates, "order_table", OrderTableViewData{
			Orders: orders,
			Alert:  &AlertData{Type: "error", Message: fmt.Sprintf("Permission Denied: User '%s' with role '%s' has read-only access. Operator or Admin role required.", user.Email, user.Role)},
		})
		return
	}

	operator := "web-dashboard"
	if user != nil {
		operator = user.Email
	}

	// 2. Reserve stock (Backbone Step 3). A failed reservation must reject the order;
	// otherwise the fulfillment consumer has nothing to deduct and the event fails permanently.
	resvRes, resvErr := h.bridge.Inventory().ReserveStock(ctx, &inventoryv1.ReserveStockRequest{
		ItemId:   itemID,
		Quantity: int32(qty),
		Operator: operator,
	})
	if resvErr != nil || resvRes == nil || !resvRes.Success {
		reason := "insufficient inventory stock"
		if resvErr != nil {
			reason = resvErr.Error()
		} else if resvRes != nil && resvRes.ErrorMessage != "" {
			reason = resvRes.ErrorMessage
		}
		orders := h.fetchOrders(ctx)
		_ = web.Render(c, h.templates, "order_table", OrderTableViewData{
			Orders: orders,
			Alert:  &AlertData{Type: "error", Message: fmt.Sprintf("Stock reservation rejected for %s: %s", itemID, reason)},
		})
		return
	}

	// 3. Persist Order with Outbox Event (Backbone Step 4 & 5)
	idempotencyKey := id.NewWithPrefix("ik_")
	res, err := h.bridge.Order().CreateOrder(ctx, &orderv1.CreateOrderRequest{
		CustomerId: customerID,
		Items: []*orderv1.CreateOrderItemInput{
			{
				ItemId:    itemID,
				Quantity:  int32(qty),
				UnitPrice: unitPrice,
			},
		},
		IdempotencyKey: idempotencyKey,
		Operator:       operator,
	})

	if err == nil {
		h.InvalidateStatusCache()
	}

	orders := h.fetchOrders(ctx)
	if err != nil {
		// Compensate: release the reservation taken above.
		if _, relErr := h.bridge.Inventory().ReleaseStock(ctx, &inventoryv1.ReleaseStockRequest{
			ItemId:   itemID,
			Quantity: int32(qty),
			Operator: "dashboard:compensation",
		}); relErr != nil {
			logger.WithContext(ctx).Error("failed to release stock after order failure", zap.String("item_id", itemID), zap.Error(relErr))
		}
		_ = web.Render(c, h.templates, "order_table", OrderTableViewData{
			Orders: orders,
			Alert:  &AlertData{Type: "error", Message: fmt.Sprintf("Order transaction failed: %v", err)},
		})
		return
	}

	msg := fmt.Sprintf("Order %s dispatched successfully. Total: ₩%d. Outbox event published.", res.Order.Id, res.Order.TotalAmount)
	if traceID := tracer.TraceIDFromContext(ctx); traceID != "" {
		msg = fmt.Sprintf("%s Trace ID: %s", msg, traceID)
	}

	_ = h.notify.Publish(ctx, notify.Notification{
		Type:    "ORDER",
		Subject: "grove.events.order.created",
		Message: fmt.Sprintf("Order %s dispatched successfully for customer %s (₩%d)", res.Order.Id, customerID, res.Order.TotalAmount),
		Level:   notify.LevelInfo,
	})

	_ = web.Render(c, h.templates, "order_table", OrderTableViewData{
		Orders: orders,
		Alert: &AlertData{
			Type:    "success",
			Message: msg,
		},
	})
}

// InvalidateStatusCache expires the in-memory dashboard status metrics cache.
func (h *DashboardHandler) InvalidateStatusCache() {
	h.statusMu.Lock()
	h.cacheExpiry = time.Time{}
	h.statusMu.Unlock()
}

func (h *DashboardHandler) collectStatus(ctx context.Context) StatusViewData {
	now := time.Now()
	h.statusMu.RLock()
	if h.statusTTL > 0 && now.Before(h.cacheExpiry) {
		cached := h.statusCache
		cached.Timestamp = now.Format("15:04:05 MST")
		h.statusMu.RUnlock()
		return cached
	}
	h.statusMu.RUnlock()

	h.statusMu.Lock()
	defer h.statusMu.Unlock()

	// Double-checked locking to avoid duplicate queries during concurrency
	now = time.Now()
	if h.statusTTL > 0 && now.Before(h.cacheExpiry) {
		cached := h.statusCache
		cached.Timestamp = now.Format("15:04:05 MST")
		return cached
	}

	mode := strings.ToUpper(h.bridge.Mode())
	transport := string(ipc.ResolveTransport("", false))
	if transport == "" {
		transport = "tcp"
	}
	transport = strings.ToUpper(transport)

	driver := strings.ToUpper(os.Getenv("GROVE_DB_DRIVER"))
	if driver == "" {
		driver = strings.ToUpper(os.Getenv("DB_DRIVER"))
	}
	if driver == "" {
		driver = "POSTGRESQL"
	}

	products := h.fetchProducts(ctx)
	orders := h.fetchOrders(ctx)

	var l1Hits uint64
	hitRatio := "100.0%"
	if h.cache != nil {
		stats := h.cache.Stats()
		l1Hits = stats.L1Hits
		if stats.TotalRequests() > 0 {
			hitRatio = fmt.Sprintf("%.1f%%", stats.L1HitRatio())
		}
	}

	status := StatusViewData{
		Mode:          mode,
		Transport:     transport,
		DBDriver:      driver,
		ProductCount:  len(products),
		OrderCount:    len(orders),
		Timestamp:     now.Format("15:04:05 MST"),
		CacheL1Hits:   l1Hits,
		CacheHitRatio: hitRatio,
		ZeroNetwork:   l1Hits,
	}

	if h.statusTTL > 0 {
		h.statusCache = status
		h.cacheExpiry = now.Add(h.statusTTL)
	}

	return status
}

func (h *DashboardHandler) fetchProducts(ctx context.Context) []*productv1.Product {
	if h.bridge.Product() == nil {
		return nil
	}
	res, err := h.bridge.Product().ListProducts(ctx, &productv1.ListProductsRequest{Limit: 20})
	if err != nil || res == nil {
		return nil
	}
	return res.Products
}

func (h *DashboardHandler) fetchOrders(ctx context.Context) []*orderv1.Order {
	if h.bridge.Order() == nil {
		return nil
	}
	res, err := h.bridge.Order().ListOrders(ctx, &orderv1.ListOrdersRequest{Limit: 20})
	if err != nil || res == nil {
		return nil
	}
	return res.Orders
}

// GetInventory returns the inventory table HTML fragment for htmx live polling.
func (h *DashboardHandler) GetInventory(ctx context.Context, c *app.RequestContext) {
	items := h.fetchInventory(ctx)
	data := InventoryTableViewData{Items: items}
	if err := web.Render(c, h.templates, "inventory_table", data); err != nil {
		c.String(http.StatusInternalServerError, "Render error: %v", err)
	}
}

// RestockItem handles one-click restock from the dashboard inventory table.
func (h *DashboardHandler) RestockItem(ctx context.Context, c *app.RequestContext) {
	itemID := c.Param("id")
	if itemID == "" {
		c.String(http.StatusBadRequest, "item_id required")
		return
	}
	qty := int32(50)
	if qtyStr := c.PostForm("quantity"); qtyStr != "" {
		if q, err := strconv.Atoi(qtyStr); err == nil && q > 0 {
			qty = int32(q)
		}
	}
	whID := c.PostForm("warehouse_id")
	if whID == "" {
		whID = "wh_default"
	}

	_, err := h.bridge.Inventory().Restock(ctx, &inventoryv1.RestockRequest{
		ItemId:      itemID,
		Quantity:    qty,
		WarehouseId: whID,
		Operator:    "dashboard",
	})
	if err != nil {
		c.String(http.StatusInternalServerError, "Restock failed: %v", err)
		return
	}

	h.GetInventory(ctx, c)
}

// GetLedger returns the double-entry accounting ledger table HTML fragment for htmx live polling.
func (h *DashboardHandler) GetLedger(ctx context.Context, c *app.RequestContext) {
	entries := h.fetchLedger(ctx)
	data := LedgerTableViewData{Entries: entries}
	if err := web.Render(c, h.templates, "ledger_table", data); err != nil {
		c.String(http.StatusInternalServerError, "Render error: %v", err)
	}
}

func (h *DashboardHandler) fetchInventory(ctx context.Context) []*inventoryv1.Inventory {
	if h.bridge.Inventory() == nil {
		return nil
	}
	res, err := h.bridge.Inventory().ListInventory(ctx, &inventoryv1.ListInventoryRequest{Limit: 50})
	if err != nil || res == nil {
		return nil
	}
	return res.Items
}

func (h *DashboardHandler) fetchLedger(ctx context.Context) []*LedgerEntryViewData {
	if h.bridge.Billing() == nil {
		return nil
	}
	res, err := h.bridge.Billing().ListInvoices(ctx, &billingv1.ListInvoicesRequest{Limit: 50})
	if err != nil || res == nil {
		return nil
	}
	entries := make([]*LedgerEntryViewData, 0, len(res.Invoices))
	for _, inv := range res.Invoices {
		entries = append(entries, &LedgerEntryViewData{
			ID:         inv.Id,
			OrderID:    inv.OrderId,
			CustomerID: inv.CustomerId,
			Amount:     inv.Amount,
			Status:     inv.Status,
			DebitLine:  fmt.Sprintf("1100 Accounts Receivable (매출채권) Dr ₩%d", inv.Amount),
			CreditLine: fmt.Sprintf("4100 Sales Revenue (상품매출) Cr ₩%d", inv.Amount),
			CreatedAt:  inv.CreatedAt,
		})
	}
	return entries
}

func (h *DashboardHandler) fetchCustomers(ctx context.Context) []*CustomerViewData {
	if h.bridge.Customer() == nil {
		return nil
	}
	res, err := h.bridge.Customer().ListCustomers(ctx, &customerv1.ListCustomersRequest{Limit: 50})
	if err != nil || res == nil {
		return nil
	}
	views := make([]*CustomerViewData, 0, len(res.Items))
	for _, c := range res.Items {
		avail := c.CreditLimit - c.OutstandingBalance
		if avail < 0 {
			avail = 0
		}
		views = append(views, &CustomerViewData{
			ID:                 c.Id,
			Name:               c.Name,
			TaxID:              c.TaxId,
			Tier:               c.Tier,
			Status:             c.Status,
			CreditLimit:        fmt.Sprintf("₩%d", c.CreditLimit),
			OutstandingBalance: fmt.Sprintf("₩%d", c.OutstandingBalance),
			AvailableCredit:    fmt.Sprintf("₩%d", avail),
			PaymentTerms:       c.PaymentTerms,
		})
	}
	return views
}

// GetCustomers returns the customer table HTML fragment for htmx live polling.
func (h *DashboardHandler) GetCustomers(ctx context.Context, c *app.RequestContext) {
	customers := h.fetchCustomers(ctx)
	data := CustomerTableViewData{Customers: customers}
	if err := web.Render(c, h.templates, "customer_table", data); err != nil {
		c.String(http.StatusInternalServerError, "Render error: %v", err)
	}
}

// CreateCustomer registers a new B2B customer from web dashboard.
func (h *DashboardHandler) CreateCustomer(ctx context.Context, c *app.RequestContext) {
	name := strings.TrimSpace(string(c.PostForm("name")))
	taxID := strings.TrimSpace(string(c.PostForm("tax_id")))
	tier := strings.TrimSpace(string(c.PostForm("tier")))
	terms := strings.TrimSpace(string(c.PostForm("payment_terms")))
	limitStr := strings.TrimSpace(string(c.PostForm("credit_limit")))

	if tier == "" {
		tier = "STANDARD"
	}
	if terms == "" {
		terms = "NET30"
	}

	limit, err := strconv.ParseInt(limitStr, 10, 64)
	if err != nil || name == "" || taxID == "" {
		customers := h.fetchCustomers(ctx)
		_ = web.Render(c, h.templates, "customer_table", CustomerTableViewData{
			Customers: customers,
			Alert:     &AlertData{Type: "error", Message: "Company name, valid Tax ID, and numeric credit limit are required."},
		})
		return
	}

	user := middleware.GetCurrentUser(ctx)
	creator := "web-dashboard"
	if user != nil {
		creator = user.Email
	}

	res, err := h.bridge.Customer().CreateCustomer(ctx, &customerv1.CreateCustomerRequest{
		Name:         name,
		TaxId:        taxID,
		Tier:         tier,
		CreditLimit:  limit,
		PaymentTerms: terms,
		CreatedBy:    creator,
	})

	customers := h.fetchCustomers(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "customer_table", CustomerTableViewData{
			Customers: customers,
			Alert:     &AlertData{Type: "error", Message: fmt.Sprintf("Failed to register customer: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "customer_table", CustomerTableViewData{
		Customers: customers,
		Alert:     &AlertData{Type: "success", Message: fmt.Sprintf("Customer %s (Tax ID: %s) registered successfully with ID %s.", name, taxID, res.Item.Id)},
	})
}

// CancelOrder handles POST /dashboard/orders/:id/cancel and executes compensating transactions.
func (h *DashboardHandler) CancelOrder(ctx context.Context, c *app.RequestContext) {
	orderID := strings.TrimSpace(c.Param("id"))
	if orderID == "" {
		orders := h.fetchOrders(ctx)
		_ = web.Render(c, h.templates, "order_table", OrderTableViewData{
			Orders: orders,
			Alert:  &AlertData{Type: "error", Message: "Order ID is required for cancellation"},
		})
		return
	}

	user := middleware.GetCurrentUser(ctx)
	if user != nil && !auth.HasRole(user.Role, auth.RoleOperator) {
		orders := h.fetchOrders(ctx)
		_ = web.Render(c, h.templates, "order_table", OrderTableViewData{
			Orders: orders,
			Alert:  &AlertData{Type: "error", Message: fmt.Sprintf("Permission Denied: User '%s' with role '%s' has read-only access. Operator or Admin role required.", user.Email, user.Role)},
		})
		return
	}

	operator := "web-dashboard"
	if user != nil {
		operator = user.Email
	}

	// 1. Fetch current order to check status and retrieve items
	orderRes, err := h.bridge.Order().GetOrder(ctx, &orderv1.GetOrderRequest{Id: orderID})
	if err != nil || orderRes.Order == nil {
		orders := h.fetchOrders(ctx)
		_ = web.Render(c, h.templates, "order_table", OrderTableViewData{
			Orders: orders,
			Alert:  &AlertData{Type: "error", Message: fmt.Sprintf("Order %s not found: %v", orderID, err)},
		})
		return
	}

	prevStatus := orderRes.Order.Status
	if prevStatus == "CANCELLED" {
		orders := h.fetchOrders(ctx)
		_ = web.Render(c, h.templates, "order_table", OrderTableViewData{
			Orders: orders,
			Alert:  &AlertData{Type: "error", Message: fmt.Sprintf("Order %s is already cancelled", orderID)},
		})
		return
	}

	// 2. Execute cancellation
	if orch := h.bridge.Orchestrator(); orch != nil {
		// Atomic Modular Monolith Path: Order Cancel + Stock Restore + Reversal Journal in single ACID TX
		_, cancelErr := orch.CancelOrderAtomic(ctx, orderID, "dashboard_manual_cancellation", operator)
		if cancelErr != nil {
			orders := h.fetchOrders(ctx)
			_ = web.Render(c, h.templates, "order_table", OrderTableViewData{
				Orders: orders,
				Alert:  &AlertData{Type: "error", Message: fmt.Sprintf("Failed to cancel order %s: %v", orderID, cancelErr)},
			})
			return
		}
	} else {
		// Legacy / Pure Microservice Path with distributed calls
		_, cancelErr := h.bridge.Order().CancelOrder(ctx, &orderv1.CancelOrderRequest{
			Id:       orderID,
			Reason:   "dashboard_manual_cancellation",
			Operator: operator,
		})
		if cancelErr != nil {
			orders := h.fetchOrders(ctx)
			_ = web.Render(c, h.templates, "order_table", OrderTableViewData{
				Orders: orders,
				Alert:  &AlertData{Type: "error", Message: fmt.Sprintf("Failed to cancel order %s: %v", orderID, cancelErr)},
			})
			return
		}

		isFulfilled := prevStatus == "CONFIRMED"
		if !isFulfilled && h.bridge.Billing() != nil {
			if invRes, err := h.bridge.Billing().GetInvoice(ctx, &billingv1.GetInvoiceRequest{Id: fmt.Sprintf("inv_auto_%s", orderID)}); err == nil && invRes != nil && invRes.Invoice != nil {
				isFulfilled = true
			}
		}

		for _, it := range orderRes.Order.Items {
			if isFulfilled {
				_, _ = h.bridge.Inventory().RestoreStock(ctx, &inventoryv1.RestoreStockRequest{
					ItemId:   it.ItemId,
					Quantity: it.Quantity,
					OrderId:  orderID,
					Operator: operator,
				})
			} else {
				_, _ = h.bridge.Inventory().ReleaseStock(ctx, &inventoryv1.ReleaseStockRequest{
					ItemId:   it.ItemId,
					Quantity: it.Quantity,
					OrderId:  orderID,
					Operator: operator,
				})
			}
		}

		if isFulfilled && h.bridge.Billing() != nil {
			_, _ = h.bridge.Billing().CreateReversal(ctx, &billingv1.CreateReversalRequest{
				OrderId:  orderID,
				Reason:   "Order " + orderID + " cancellation",
				Operator: operator,
			})
		}
	}

	h.InvalidateStatusCache()
	_ = h.notify.Publish(ctx, notify.Notification{
		Type:    "ORDER",
		Subject: "grove.events.order.cancelled",
		Message: fmt.Sprintf("Order %s cancelled and compensations executed", orderID),
		Level:   notify.LevelWarn,
	})
	orders := h.fetchOrders(ctx)
	_ = web.Render(c, h.templates, "order_table", OrderTableViewData{
		Orders: orders,
		Alert:  &AlertData{Type: "success", Message: fmt.Sprintf("Order %s successfully cancelled. Saga compensation (inventory restored, accounting reversal posted) complete.", orderID)},
	})
}

func (h *DashboardHandler) fetchDLQRecords(ctx context.Context) ([]*DLQRecordViewData, int) {
	if h.dlq == nil {
		return []*DLQRecordViewData{}, 0
	}

	now := time.Now()
	h.dlqMu.RLock()
	if now.Before(h.dlqExpiry) && h.dlqCache != nil {
		cached, cnt := h.dlqCache, h.dlqCount
		h.dlqMu.RUnlock()
		return cached, cnt
	}
	h.dlqMu.RUnlock()

	// Bound NATS JetStream KV lookup to 100ms so dashboard rendering never stalls when NATS is slow/offline.
	qctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()

	records, err := h.dlq.List(qctx)
	if err != nil {
		h.dlqMu.Lock()
		if h.dlqCache == nil {
			h.dlqCache = []*DLQRecordViewData{}
		}
		h.dlqExpiry = time.Now().Add(15 * time.Second)
		cached, cnt := h.dlqCache, h.dlqCount
		h.dlqMu.Unlock()
		return cached, cnt
	}
	activeCount := 0
	views := make([]*DLQRecordViewData, 0, len(records))
	for _, r := range records {
		if r.Status != event.DLQStatusReplayed {
			activeCount++
		}
		nextRetryStr := "-"
		if !r.NextRetryAt.IsZero() {
			nextRetryStr = r.NextRetryAt.Format("15:04:05")
		}
		views = append(views, &DLQRecordViewData{
			ID:              r.ID,
			OriginalSubject: r.OriginalSubject,
			ErrorMessage:    r.ErrorMessage,
			ErrorType:       r.ErrorType,
			DeliverAttempts: r.DeliverAttempts,
			AutoReplayCount: r.AutoReplayCount,
			MaxAutoReplays:  r.MaxAutoReplays,
			NextRetry:       nextRetryStr,
			Status:          r.Status,
			FailedAt:        r.FailedAt.Format("2006-01-02 15:04:05"),
		})
	}

	h.dlqMu.Lock()
	h.dlqCache = views
	h.dlqCount = activeCount
	h.dlqExpiry = time.Now().Add(5 * time.Second)
	h.dlqMu.Unlock()

	return views, activeCount
}

// GetDLQTable renders the dynamic HTML table of DLQ messages.
func (h *DashboardHandler) GetDLQTable(ctx context.Context, c *app.RequestContext) {
	records, _ := h.fetchDLQRecords(ctx)
	_ = web.Render(c, h.templates, "dlq_table", DLQTableViewData{
		Records: records,
	})
}

// GetDLQBadge renders the top-banner DLQ status badge for 5s polling.
func (h *DashboardHandler) GetDLQBadge(ctx context.Context, c *app.RequestContext) {
	_, count := h.fetchDLQRecords(ctx)
	_ = web.Render(c, h.templates, "dlq_badge", DLQBadgeViewData{
		Count: count,
	})
}

func (h *DashboardHandler) invalidateDLQCache() {
	h.dlqMu.Lock()
	h.dlqExpiry = time.Time{}
	h.dlqCache = nil
	h.dlqMu.Unlock()
}

// ReplayDLQ handles POST /dashboard/events/dlq/:id/replay from the web UI.
func (h *DashboardHandler) ReplayDLQ(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		records, _ := h.fetchDLQRecords(ctx)
		_ = web.Render(c, h.templates, "dlq_table", DLQTableViewData{
			Records: records,
			Alert:   &AlertData{Type: "error", Message: "Missing DLQ record ID"},
		})
		return
	}

	if err := h.dlq.Replay(ctx, id); err != nil {
		records, _ := h.fetchDLQRecords(ctx)
		_ = web.Render(c, h.templates, "dlq_table", DLQTableViewData{
			Records: records,
			Alert:   &AlertData{Type: "error", Message: fmt.Sprintf("Failed to replay DLQ record %s: %v", id, err)},
		})
		return
	}

	h.invalidateDLQCache()
	records, _ := h.fetchDLQRecords(ctx)
	_ = web.Render(c, h.templates, "dlq_table", DLQTableViewData{
		Records: records,
		Alert:   &AlertData{Type: "success", Message: fmt.Sprintf("Successfully replayed message %s back to original subject", id)},
	})
}

// PurgeDLQ handles POST /dashboard/events/dlq/purge from the web UI.
func (h *DashboardHandler) PurgeDLQ(ctx context.Context, c *app.RequestContext) {
	if err := h.dlq.Purge(ctx); err != nil {
		records, _ := h.fetchDLQRecords(ctx)
		_ = web.Render(c, h.templates, "dlq_table", DLQTableViewData{
			Records: records,
			Alert:   &AlertData{Type: "error", Message: fmt.Sprintf("Failed to purge DLQ: %v", err)},
		})
		return
	}

	h.invalidateDLQCache()
	_ = web.Render(c, h.templates, "dlq_table", DLQTableViewData{
		Records: []*DLQRecordViewData{},
		Alert:   &AlertData{Type: "success", Message: "Successfully purged all DLQ records"},
	})
}

func (h *DashboardHandler) fetchFinance(ctx context.Context) ([]*billingv1.Account, []*billingv1.ExpenseClaim) {
	var accounts []*billingv1.Account
	var claims []*billingv1.ExpenseClaim
	if h.bridge.Billing() != nil {
		if res, err := h.bridge.Billing().ListAccounts(ctx, &billingv1.ListAccountsRequest{Limit: 50}); err == nil && res != nil {
			accounts = res.Accounts
		}
		if res, err := h.bridge.Billing().ListExpenseClaims(ctx, &billingv1.ListExpenseClaimsRequest{Limit: 50}); err == nil && res != nil {
			claims = res.Claims
		}
	}
	return accounts, claims
}

// View Endpoints for htmx LNB partial swap

func (h *DashboardHandler) GetViewOverview(ctx context.Context, c *app.RequestContext) {
	data := h.collectTabViewData(ctx, "overview", h.getLang(c), false)
	_ = web.Render(c, h.templates, "view_overview", data)
}

func (h *DashboardHandler) GetViewCRM(ctx context.Context, c *app.RequestContext) {
	data := h.collectTabViewData(ctx, "crm", h.getLang(c), false)
	_ = web.Render(c, h.templates, "view_crm", data)
}

func (h *DashboardHandler) GetViewLogistics(ctx context.Context, c *app.RequestContext) {
	data := h.collectTabViewData(ctx, "logistics", h.getLang(c), false)
	_ = web.Render(c, h.templates, "view_logistics", data)
}

func (h *DashboardHandler) GetViewFinance(ctx context.Context, c *app.RequestContext) {
	data := h.collectTabViewData(ctx, "finance", h.getLang(c), false)
	_ = web.Render(c, h.templates, "view_finance", data)
}

func (h *DashboardHandler) GetViewHRM(ctx context.Context, c *app.RequestContext) {
	data := h.collectTabViewData(ctx, "hrm", h.getLang(c), false)
	_ = web.Render(c, h.templates, "view_hrm", data)
}

func (h *DashboardHandler) GetViewEvents(ctx context.Context, c *app.RequestContext) {
	data := h.collectTabViewData(ctx, "events", h.getLang(c), false)
	_ = web.Render(c, h.templates, "view_events", data)
}

func (h *DashboardHandler) GetViewProcurement(ctx context.Context, c *app.RequestContext) {
	data := h.collectTabViewData(ctx, "procurement", h.getLang(c), false)
	_ = web.Render(c, h.templates, "view_procurement", data)
}

func (h *DashboardHandler) GetViewPayroll(ctx context.Context, c *app.RequestContext) {
	data := h.collectTabViewData(ctx, "payroll", h.getLang(c), false)
	_ = web.Render(c, h.templates, "view_payroll", data)
}

// SetLang handles one-click language toggle (ko <-> en) via cookie.
func (h *DashboardHandler) SetLang(ctx context.Context, c *app.RequestContext) {
	targetLang := strings.TrimSpace(c.Query("lang"))
	if targetLang == "" {
		targetLang = strings.TrimSpace(string(c.PostForm("lang")))
	}
	if targetLang != "en" && targetLang != "ko" {
		targetLang = "ko"
	}
	c.SetCookie("grove_lang", targetLang, 3600*24*30, "/", "", protocol.CookieSameSiteLaxMode, false, false)
	c.Redirect(http.StatusFound, []byte("/dashboard"))
}

// GetNotifications returns recent system notifications as JSON.
func (h *DashboardHandler) GetNotifications(ctx context.Context, c *app.RequestContext) {
	recent := h.notify.ListRecent(50)
	c.JSON(http.StatusOK, recent)
}

// GetNotificationsPartial renders the notifications table fragment for htmx live updates.
func (h *DashboardHandler) GetNotificationsPartial(ctx context.Context, c *app.RequestContext) {
	recent := h.notify.ListRecent(20)
	_ = web.Render(c, h.templates, "notifications_table", NotificationTableViewData{
		Notifications: recent,
	})
}

// Dashboard Finance Actions

func (h *DashboardHandler) CreateAccount(ctx context.Context, c *app.RequestContext) {
	code := strings.TrimSpace(string(c.PostForm("code")))
	name := strings.TrimSpace(string(c.PostForm("name")))
	accType := strings.TrimSpace(string(c.PostForm("type")))

	if code == "" || name == "" || accType == "" {
		accounts, claims := h.fetchFinance(ctx)
		_ = web.Render(c, h.templates, "accounts_table", FinanceTableViewData{
			Accounts: accounts,
			Claims:   claims,
			Alert:    &AlertData{Type: "error", Message: "Account code, name, and type are required."},
		})
		return
	}

	user := middleware.GetCurrentUser(ctx)
	operator := "web-dashboard"
	if user != nil {
		operator = user.Email
	}

	_, err := h.bridge.Billing().CreateAccount(ctx, &billingv1.CreateAccountRequest{
		Code:     code,
		Name:     name,
		Type:     accType,
		Operator: operator,
	})

	accounts, claims := h.fetchFinance(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "accounts_table", FinanceTableViewData{
			Accounts: accounts,
			Claims:   claims,
			Alert:    &AlertData{Type: "error", Message: fmt.Sprintf("Failed to create account: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "accounts_table", FinanceTableViewData{
		Accounts: accounts,
		Claims:   claims,
		Alert:    &AlertData{Type: "success", Message: fmt.Sprintf("Account %s (%s) registered successfully.", code, name)},
	})
}

func (h *DashboardHandler) RecordPaymentReceipt(ctx context.Context, c *app.RequestContext) {
	custID := strings.TrimSpace(string(c.PostForm("customer_id")))
	amtStr := strings.TrimSpace(string(c.PostForm("amount")))
	method := strings.TrimSpace(string(c.PostForm("payment_method")))

	amt, err := strconv.ParseInt(amtStr, 10, 64)
	if err != nil || custID == "" || amt <= 0 {
		c.String(http.StatusOK, `<div class="alert alert-error">Valid Customer ID and positive amount required.</div>`)
		return
	}

	user := middleware.GetCurrentUser(ctx)
	operator := "web-dashboard"
	if user != nil {
		operator = user.Email
	}

	res, err := h.bridge.Billing().RecordPaymentReceipt(ctx, &billingv1.RecordPaymentReceiptRequest{
		CustomerId:    custID,
		Amount:        amt,
		PaymentMethod: method,
		Operator:      operator,
	})
	if err != nil {
		c.String(http.StatusOK, fmt.Sprintf(`<div class="alert alert-error">Receipt failed: %v</div>`, err))
		return
	}

	c.String(http.StatusOK, fmt.Sprintf(`<div class="alert alert-success">Payment Receipt %s posted! Journal: %s</div>`, res.Receipt.Id, res.JournalEntryId))
}

func (h *DashboardHandler) RecordVendorPayment(ctx context.Context, c *app.RequestContext) {
	vendorID := strings.TrimSpace(string(c.PostForm("vendor_id")))
	amtStr := strings.TrimSpace(string(c.PostForm("amount")))

	amt, err := strconv.ParseInt(amtStr, 10, 64)
	if err != nil || vendorID == "" || amt <= 0 {
		c.String(http.StatusOK, `<div class="alert alert-error">Valid Vendor ID and positive amount required.</div>`)
		return
	}

	user := middleware.GetCurrentUser(ctx)
	operator := "web-dashboard"
	if user != nil {
		operator = user.Email
	}

	res, err := h.bridge.Billing().RecordVendorPayment(ctx, &billingv1.RecordVendorPaymentRequest{
		VendorId:      vendorID,
		Amount:        amt,
		PaymentMethod: "BANK_TRANSFER",
		Operator:      operator,
	})
	if err != nil {
		c.String(http.StatusOK, fmt.Sprintf(`<div class="alert alert-error">Vendor payment failed: %v</div>`, err))
		return
	}

	c.String(http.StatusOK, fmt.Sprintf(`<div class="alert alert-success">Vendor Payment %s disbursed! Journal: %s</div>`, res.Payment.Id, res.JournalEntryId))
}

func (h *DashboardHandler) SubmitExpenseClaim(ctx context.Context, c *app.RequestContext) {
	empID := strings.TrimSpace(string(c.PostForm("employee_id")))
	accCode := strings.TrimSpace(string(c.PostForm("account_code")))
	desc := strings.TrimSpace(string(c.PostForm("description")))
	amtStr := strings.TrimSpace(string(c.PostForm("amount")))

	amt, err := strconv.ParseInt(amtStr, 10, 64)
	if err != nil || empID == "" || accCode == "" || amt <= 0 {
		accounts, claims := h.fetchFinance(ctx)
		_ = web.Render(c, h.templates, "expenses_table", FinanceTableViewData{
			Accounts: accounts,
			Claims:   claims,
			Alert:    &AlertData{Type: "error", Message: "Employee ID, account code, positive amount, and description are required."},
		})
		return
	}

	user := middleware.GetCurrentUser(ctx)
	operator := empID
	if user != nil {
		operator = user.Email
	}

	_, err = h.bridge.Billing().SubmitExpenseClaim(ctx, &billingv1.SubmitExpenseClaimRequest{
		EmployeeId:  empID,
		AccountCode: accCode,
		Amount:      amt,
		Description: desc,
		Operator:    operator,
	})

	accounts, claims := h.fetchFinance(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "expenses_table", FinanceTableViewData{
			Accounts: accounts,
			Claims:   claims,
			Alert:    &AlertData{Type: "error", Message: fmt.Sprintf("Failed to submit claim: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "expenses_table", FinanceTableViewData{
		Accounts: accounts,
		Claims:   claims,
		Alert:    &AlertData{Type: "success", Message: "Expense claim submitted successfully (status: PENDING)."},
	})
}

func (h *DashboardHandler) ApproveExpenseClaim(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		accounts, claims := h.fetchFinance(ctx)
		_ = web.Render(c, h.templates, "expenses_table", FinanceTableViewData{
			Accounts: accounts,
			Claims:   claims,
			Alert:    &AlertData{Type: "error", Message: "Claim ID is required."},
		})
		return
	}

	user := middleware.GetCurrentUser(ctx)
	operator := "manager"
	if user != nil {
		operator = user.Email
	}

	res, err := h.bridge.Billing().ApproveExpenseClaim(ctx, &billingv1.ApproveExpenseClaimRequest{
		Id:       id,
		Operator: operator,
	})

	accounts, claims := h.fetchFinance(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "expenses_table", FinanceTableViewData{
			Accounts: accounts,
			Claims:   claims,
			Alert:    &AlertData{Type: "error", Message: fmt.Sprintf("Failed to approve claim: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "expenses_table", FinanceTableViewData{
		Accounts: accounts,
		Claims:   claims,
		Alert:    &AlertData{Type: "success", Message: fmt.Sprintf("Expense claim %s approved! Journal entry %s generated.", id, res.JournalEntryId)},
	})
}

// Dashboard HRM Actions

func (h *DashboardHandler) fetchHRM(ctx context.Context) ([]*hrmv1.Department, []*hrmv1.Employee, []*hrmv1.Attendance) {
	if h.bridge.HRM() == nil {
		return nil, nil, nil
	}
	var depts []*hrmv1.Department
	var emps []*hrmv1.Employee
	var atts []*hrmv1.Attendance

	if res, err := h.bridge.HRM().ListDepartments(ctx, &hrmv1.ListDepartmentsRequest{Limit: 50}); err == nil && res != nil {
		depts = res.Items
	}
	if res, err := h.bridge.HRM().ListEmployees(ctx, &hrmv1.ListEmployeesRequest{Limit: 50}); err == nil && res != nil {
		emps = res.Items
	}
	if res, err := h.bridge.HRM().ListAttendances(ctx, &hrmv1.ListAttendancesRequest{Limit: 50}); err == nil && res != nil {
		atts = res.Items
	}
	return depts, emps, atts
}

func (h *DashboardHandler) CreateDepartment(ctx context.Context, c *app.RequestContext) {
	code := strings.TrimSpace(string(c.PostForm("code")))
	name := strings.TrimSpace(string(c.PostForm("name")))
	parentID := strings.TrimSpace(string(c.PostForm("parent_id")))

	depts, emps, atts := h.fetchHRM(ctx)
	if code == "" || name == "" {
		_ = web.Render(c, h.templates, "departments_table", HRMTableViewData{
			Departments: depts,
			Employees:   emps,
			Attendances: atts,
			Alert:       &AlertData{Type: "error", Message: "Department code and name are required."},
		})
		return
	}

	user := middleware.GetCurrentUser(ctx)
	creator := "web-dashboard"
	if user != nil {
		creator = user.Email
	}

	res, err := h.bridge.HRM().CreateDepartment(ctx, &hrmv1.CreateDepartmentRequest{
		Code:      code,
		Name:      name,
		ParentId:  parentID,
		CreatedBy: creator,
	})
	depts, emps, atts = h.fetchHRM(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "departments_table", HRMTableViewData{
			Departments: depts,
			Employees:   emps,
			Attendances: atts,
			Alert:       &AlertData{Type: "error", Message: fmt.Sprintf("Failed to create department: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "departments_table", HRMTableViewData{
		Departments: depts,
		Employees:   emps,
		Attendances: atts,
		Alert:       &AlertData{Type: "success", Message: fmt.Sprintf("Department %s (%s) registered successfully with ID %s.", name, code, res.Item.Id)},
	})
}

func (h *DashboardHandler) CreateEmployee(ctx context.Context, c *app.RequestContext) {
	empNum := strings.TrimSpace(string(c.PostForm("employee_number")))
	name := strings.TrimSpace(string(c.PostForm("name")))
	email := strings.TrimSpace(string(c.PostForm("email")))
	phone := strings.TrimSpace(string(c.PostForm("phone")))
	deptID := strings.TrimSpace(string(c.PostForm("department_id")))
	position := strings.TrimSpace(string(c.PostForm("position")))
	userID := strings.TrimSpace(string(c.PostForm("user_id")))
	hireDate := strings.TrimSpace(string(c.PostForm("hire_date")))

	depts, emps, atts := h.fetchHRM(ctx)
	if empNum == "" || name == "" {
		_ = web.Render(c, h.templates, "employees_table", HRMTableViewData{
			Departments: depts,
			Employees:   emps,
			Attendances: atts,
			Alert:       &AlertData{Type: "error", Message: "Employee number and name are required."},
		})
		return
	}

	user := middleware.GetCurrentUser(ctx)
	creator := "web-dashboard"
	if user != nil {
		creator = user.Email
	}

	res, err := h.bridge.HRM().CreateEmployee(ctx, &hrmv1.CreateEmployeeRequest{
		UserId:         userID,
		EmployeeNumber: empNum,
		Name:           name,
		Email:          email,
		Phone:          phone,
		DepartmentId:   deptID,
		Position:       position,
		HireDate:       hireDate,
		CreatedBy:      creator,
	})
	depts, emps, atts = h.fetchHRM(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "employees_table", HRMTableViewData{
			Departments: depts,
			Employees:   emps,
			Attendances: atts,
			Alert:       &AlertData{Type: "error", Message: fmt.Sprintf("Failed to register employee: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "employees_table", HRMTableViewData{
		Departments: depts,
		Employees:   emps,
		Attendances: atts,
		Alert:       &AlertData{Type: "success", Message: fmt.Sprintf("Employee %s (%s) registered successfully with ID %s.", name, empNum, res.Item.Id)},
	})
}

func (h *DashboardHandler) RecordAttendance(ctx context.Context, c *app.RequestContext) {
	empID := strings.TrimSpace(string(c.PostForm("employee_id")))
	workDate := strings.TrimSpace(string(c.PostForm("work_date")))
	checkIn := strings.TrimSpace(string(c.PostForm("check_in")))
	checkOut := strings.TrimSpace(string(c.PostForm("check_out")))
	status := strings.TrimSpace(string(c.PostForm("status")))
	notes := strings.TrimSpace(string(c.PostForm("notes")))

	depts, emps, atts := h.fetchHRM(ctx)
	if empID == "" {
		_ = web.Render(c, h.templates, "attendance_table", HRMTableViewData{
			Departments: depts,
			Employees:   emps,
			Attendances: atts,
			Alert:       &AlertData{Type: "error", Message: "Employee ID is required."},
		})
		return
	}

	user := middleware.GetCurrentUser(ctx)
	creator := "web-dashboard"
	if user != nil {
		creator = user.Email
	}

	res, err := h.bridge.HRM().RecordAttendance(ctx, &hrmv1.RecordAttendanceRequest{
		EmployeeId: empID,
		WorkDate:   workDate,
		CheckIn:    checkIn,
		CheckOut:   checkOut,
		Status:     status,
		Notes:      notes,
		CreatedBy:  creator,
	})
	depts, emps, atts = h.fetchHRM(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "attendance_table", HRMTableViewData{
			Departments: depts,
			Employees:   emps,
			Attendances: atts,
			Alert:       &AlertData{Type: "error", Message: fmt.Sprintf("Failed to record attendance: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "attendance_table", HRMTableViewData{
		Departments: depts,
		Employees:   emps,
		Attendances: atts,
		Alert:       &AlertData{Type: "success", Message: fmt.Sprintf("Attendance recorded for employee %s on %s.", empID, res.Item.WorkDate)},
	})
}

// Dashboard Procurement Actions

func (h *DashboardHandler) fetchProcurement(ctx context.Context) ([]*procurementv1.Vendor, []*procurementv1.PurchaseOrder) {
	if h.bridge.Procurement() == nil {
		return nil, nil
	}
	var vendors []*procurementv1.Vendor
	var orders []*procurementv1.PurchaseOrder

	if res, err := h.bridge.Procurement().ListVendors(ctx, &procurementv1.ListVendorsRequest{Limit: 50}); err == nil && res != nil {
		vendors = res.Vendors
	}
	if res, err := h.bridge.Procurement().ListPurchaseOrders(ctx, &procurementv1.ListPurchaseOrdersRequest{Limit: 50}); err == nil && res != nil {
		orders = res.Orders
	}
	return vendors, orders
}

func (h *DashboardHandler) CreateVendor(ctx context.Context, c *app.RequestContext) {
	code := strings.TrimSpace(string(c.PostForm("code")))
	name := strings.TrimSpace(string(c.PostForm("name")))
	email := strings.TrimSpace(string(c.PostForm("contact_email")))
	phone := strings.TrimSpace(string(c.PostForm("contact_phone")))
	terms := strings.TrimSpace(string(c.PostForm("payment_terms")))

	vendors, orders := h.fetchProcurement(ctx)
	if code == "" || name == "" || email == "" {
		_ = web.Render(c, h.templates, "vendors_table", ProcurementTableViewData{
			Vendors: vendors,
			Orders:  orders,
			Alert:   &AlertData{Type: "error", Message: "Vendor code, name, and contact email are required."},
		})
		return
	}

	operator := "web-dashboard"
	if user := middleware.GetCurrentUser(ctx); user != nil {
		operator = user.Email
	}

	res, err := h.bridge.Procurement().CreateVendor(ctx, &procurementv1.CreateVendorRequest{
		Code:         code,
		Name:         name,
		ContactEmail: email,
		ContactPhone: phone,
		PaymentTerms: terms,
		Operator:     operator,
	})
	vendors, orders = h.fetchProcurement(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "vendors_table", ProcurementTableViewData{
			Vendors: vendors,
			Orders:  orders,
			Alert:   &AlertData{Type: "error", Message: fmt.Sprintf("Failed to register vendor: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "vendors_table", ProcurementTableViewData{
		Vendors: vendors,
		Orders:  orders,
		Alert:   &AlertData{Type: "success", Message: fmt.Sprintf("Vendor %s (%s) registered successfully.", res.Vendor.Code, res.Vendor.Name)},
	})
}

func (h *DashboardHandler) CreatePurchaseOrder(ctx context.Context, c *app.RequestContext) {
	vendorID := strings.TrimSpace(string(c.PostForm("vendor_id")))
	itemID := strings.TrimSpace(string(c.PostForm("item_id")))
	qtyStr := strings.TrimSpace(string(c.PostForm("quantity")))
	priceStr := strings.TrimSpace(string(c.PostForm("unit_price")))

	vendors, orders := h.fetchProcurement(ctx)
	qty, err := strconv.Atoi(qtyStr)
	if err != nil || qty <= 0 {
		_ = web.Render(c, h.templates, "purchase_orders_table", ProcurementTableViewData{
			Vendors: vendors,
			Orders:  orders,
			Alert:   &AlertData{Type: "error", Message: "Valid positive quantity is required."},
		})
		return
	}

	price, err := strconv.ParseInt(priceStr, 10, 64)
	if err != nil || price <= 0 {
		_ = web.Render(c, h.templates, "purchase_orders_table", ProcurementTableViewData{
			Vendors: vendors,
			Orders:  orders,
			Alert:   &AlertData{Type: "error", Message: "Valid positive unit price is required."},
		})
		return
	}

	operator := "web-dashboard"
	if user := middleware.GetCurrentUser(ctx); user != nil {
		operator = user.Email
	}

	res, err := h.bridge.Procurement().CreatePurchaseOrder(ctx, &procurementv1.CreatePurchaseOrderRequest{
		VendorId: vendorID,
		Items: []*procurementv1.CreatePOItemRequest{
			{
				ItemId:    itemID,
				Quantity:  int32(qty),
				UnitPrice: price,
			},
		},
		Operator: operator,
	})
	vendors, orders = h.fetchProcurement(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "purchase_orders_table", ProcurementTableViewData{
			Vendors: vendors,
			Orders:  orders,
			Alert:   &AlertData{Type: "error", Message: fmt.Sprintf("Failed to draft PO: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "purchase_orders_table", ProcurementTableViewData{
		Vendors: vendors,
		Orders:  orders,
		Alert:   &AlertData{Type: "success", Message: fmt.Sprintf("PO %s created successfully (%d KRW).", res.Order.PoNumber, res.Order.TotalAmount)},
	})
}

func (h *DashboardHandler) ApprovePurchaseOrder(ctx context.Context, c *app.RequestContext) {
	poID := c.Param("id")
	operator := "web-dashboard"
	if user := middleware.GetCurrentUser(ctx); user != nil {
		operator = user.Email
	}

	res, err := h.bridge.Procurement().ApprovePurchaseOrder(ctx, &procurementv1.ApprovePurchaseOrderRequest{
		Id:       poID,
		Operator: operator,
	})
	vendors, orders := h.fetchProcurement(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "purchase_orders_table", ProcurementTableViewData{
			Vendors: vendors,
			Orders:  orders,
			Alert:   &AlertData{Type: "error", Message: fmt.Sprintf("Failed to approve PO: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "purchase_orders_table", ProcurementTableViewData{
		Vendors: vendors,
		Orders:  orders,
		Alert:   &AlertData{Type: "success", Message: fmt.Sprintf("PO %s has been APPROVED.", res.Order.PoNumber)},
	})
}

func (h *DashboardHandler) ReceiveGoods(ctx context.Context, c *app.RequestContext) {
	poID := c.Param("id")
	whID := strings.TrimSpace(string(c.PostForm("warehouse_id")))
	if whID == "" {
		whID = "wh_central"
	}

	operator := "web-dashboard"
	if user := middleware.GetCurrentUser(ctx); user != nil {
		operator = user.Email
	}

	var res *procurementv1.ReceiveGoodsResponse
	var err error
	if orch := h.bridge.Orchestrator(); orch != nil {
		res, err = orch.ReceiveGoodsAtomic(ctx, poID, whID, operator)
	} else {
		res, err = h.bridge.Procurement().ReceiveGoods(ctx, &procurementv1.ReceiveGoodsRequest{
			PoId:        poID,
			WarehouseId: whID,
			Operator:    operator,
		})
	}
	vendors, orders := h.fetchProcurement(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "purchase_orders_table", ProcurementTableViewData{
			Vendors: vendors,
			Orders:  orders,
			Alert:   &AlertData{Type: "error", Message: fmt.Sprintf("3-Way Matching failed: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "purchase_orders_table", ProcurementTableViewData{
		Vendors: vendors,
		Orders:  orders,
		Alert:   &AlertData{Type: "success", Message: fmt.Sprintf("3-Way Matching Complete: Inbound Goods Received, Stock Restocked, and AP Journal #%s Posted.", res.Receipt.JournalEntryId)},
	})
}

// Dashboard Payroll Actions

func (h *DashboardHandler) fetchPayroll(ctx context.Context) ([]*payrollv1.SalaryStructure, []*payrollv1.PayrollRun, []*payrollv1.Payslip) {
	if h.bridge.Payroll() == nil {
		return nil, nil, nil
	}
	var structures []*payrollv1.SalaryStructure
	var runs []*payrollv1.PayrollRun
	var payslips []*payrollv1.Payslip

	if res, err := h.bridge.Payroll().ListSalaryStructures(ctx, &payrollv1.ListSalaryStructuresRequest{Limit: 50}); err == nil && res != nil {
		structures = res.Structures
	}
	if res, err := h.bridge.Payroll().ListPayrollRuns(ctx, &payrollv1.ListPayrollRunsRequest{Limit: 50}); err == nil && res != nil {
		runs = res.Runs
	}
	if len(runs) > 0 {
		if res, err := h.bridge.Payroll().ListPayslips(ctx, &payrollv1.ListPayslipsRequest{PayrollRunId: runs[0].Id, Limit: 50}); err == nil && res != nil {
			payslips = res.Payslips
		}
	}
	return structures, runs, payslips
}

func (h *DashboardHandler) CreateSalaryStructure(ctx context.Context, c *app.RequestContext) {
	empID := strings.TrimSpace(string(c.PostForm("employee_id")))
	baseStr := strings.TrimSpace(string(c.PostForm("base_salary")))
	mealStr := strings.TrimSpace(string(c.PostForm("meal_allowance")))
	transStr := strings.TrimSpace(string(c.PostForm("transport_allowance")))

	structures, runs, payslips := h.fetchPayroll(ctx)
	base, err := strconv.ParseInt(baseStr, 10, 64)
	if err != nil || base <= 0 {
		_ = web.Render(c, h.templates, "salary_structures_table", PayrollTableViewData{
			Structures: structures,
			Runs:       runs,
			Payslips:   payslips,
			Alert:      &AlertData{Type: "error", Message: "Valid positive base salary is required."},
		})
		return
	}

	meal, _ := strconv.ParseInt(mealStr, 10, 64)
	trans, _ := strconv.ParseInt(transStr, 10, 64)

	operator := "web-dashboard"
	if user := middleware.GetCurrentUser(ctx); user != nil {
		operator = user.Email
	}

	res, err := h.bridge.Payroll().CreateSalaryStructure(ctx, &payrollv1.CreateSalaryStructureRequest{
		EmployeeId:         empID,
		BaseSalary:         base,
		MealAllowance:      meal,
		TransportAllowance: trans,
		Operator:           operator,
	})
	structures, runs, payslips = h.fetchPayroll(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "salary_structures_table", PayrollTableViewData{
			Structures: structures,
			Runs:       runs,
			Payslips:   payslips,
			Alert:      &AlertData{Type: "error", Message: fmt.Sprintf("Failed to register salary structure: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "salary_structures_table", PayrollTableViewData{
		Structures: structures,
		Runs:       runs,
		Payslips:   payslips,
		Alert:      &AlertData{Type: "success", Message: fmt.Sprintf("Salary structure for employee %s registered successfully.", res.Structure.EmployeeId)},
	})
}

func (h *DashboardHandler) CreatePayrollRun(ctx context.Context, c *app.RequestContext) {
	periodMonth := strings.TrimSpace(string(c.PostForm("period_month")))
	structures, runs, payslips := h.fetchPayroll(ctx)
	if periodMonth == "" {
		_ = web.Render(c, h.templates, "payroll_runs_table", PayrollTableViewData{
			Structures: structures,
			Runs:       runs,
			Payslips:   payslips,
			Alert:      &AlertData{Type: "error", Message: "Period month (e.g. 2026-11) is required."},
		})
		return
	}

	operator := "web-dashboard"
	if user := middleware.GetCurrentUser(ctx); user != nil {
		operator = user.Email
	}

	res, err := h.bridge.Payroll().CreatePayrollRun(ctx, &payrollv1.CreatePayrollRunRequest{
		PeriodMonth: periodMonth,
		Operator:    operator,
	})
	structures, runs, payslips = h.fetchPayroll(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "payroll_runs_table", PayrollTableViewData{
			Structures: structures,
			Runs:       runs,
			Payslips:   payslips,
			Alert:      &AlertData{Type: "error", Message: fmt.Sprintf("Failed to create payroll run: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "payroll_runs_table", PayrollTableViewData{
		Structures: structures,
		Runs:       runs,
		Payslips:   payslips,
		Alert:      &AlertData{Type: "success", Message: fmt.Sprintf("Payroll batch %s calculated successfully (Gross: %d KRW, Net: %d KRW).", res.Run.RunNumber, res.Run.TotalGross, res.Run.TotalNet)},
	})
}

func (h *DashboardHandler) ApprovePayrollRun(ctx context.Context, c *app.RequestContext) {
	runID := c.Param("id")
	operator := "web-dashboard"
	if user := middleware.GetCurrentUser(ctx); user != nil {
		operator = user.Email
	}

	var res *payrollv1.ApprovePayrollRunResponse
	var err error
	if orch := h.bridge.Orchestrator(); orch != nil {
		res, err = orch.ApprovePayrollAtomic(ctx, runID, operator)
	} else {
		res, err = h.bridge.Payroll().ApprovePayrollRun(ctx, &payrollv1.ApprovePayrollRunRequest{
			Id:       runID,
			Operator: operator,
		})
	}
	structures, runs, payslips := h.fetchPayroll(ctx)
	if err != nil {
		_ = web.Render(c, h.templates, "payroll_runs_table", PayrollTableViewData{
			Structures: structures,
			Runs:       runs,
			Payslips:   payslips,
			Alert:      &AlertData{Type: "error", Message: fmt.Sprintf("Failed to approve payroll run: %v", err)},
		})
		return
	}

	_ = web.Render(c, h.templates, "payroll_runs_table", PayrollTableViewData{
		Structures: structures,
		Runs:       runs,
		Payslips:   payslips,
		Alert:      &AlertData{Type: "success", Message: fmt.Sprintf("Payroll Run %s APPROVED. Double-entry accounting journal #%s posted.", res.Run.RunNumber, res.JournalEntryId)},
	})
}





