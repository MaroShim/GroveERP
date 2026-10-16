package bridge

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/kitex/client"
	billingv1 "grove/kitex_gen/billing/v1"
	"grove/kitex_gen/billing/v1/billingservice"
	inventoryv1 "grove/kitex_gen/inventory/v1"
	"grove/kitex_gen/inventory/v1/inventoryservice"
	orderv1 "grove/kitex_gen/order/v1"
	"grove/kitex_gen/order/v1/orderservice"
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
}


// BridgeRegistry aggregates all service bridges for the API Gateway and consumers.
type BridgeRegistry interface {
	Product() ProductBridge
	Inventory() InventoryBridge
	Order() OrderBridge
	Billing() BillingBridge
	Mode() string
}

type Config struct {
	Mode string // "monolith" or "microservice"

	// Local services for Monolith in-memory (0ms) calls
	LocalProduct   productv1.ProductService
	LocalInventory inventoryv1.InventoryService
	LocalOrder     orderv1.OrderService
	LocalBilling   billingv1.BillingService

	// Remote endpoints for Microservice distributed Kitex calls
	ProductAddr   string
	InventoryAddr string
	OrderAddr     string
	BillingAddr   string

	// Client options allowing custom IPC transport (UDS, shmipc) or middleware
	ProductClientOpts   []client.Option
	InventoryClientOpts []client.Option
	OrderClientOpts     []client.Option
	BillingClientOpts   []client.Option
}

type bridgeRegistry struct {
	mode      string
	product   ProductBridge
	inventory InventoryBridge
	order     OrderBridge
	billing   BillingBridge
}

func (b *bridgeRegistry) Product() ProductBridge     { return b.product }
func (b *bridgeRegistry) Inventory() InventoryBridge { return b.inventory }
func (b *bridgeRegistry) Order() OrderBridge         { return b.order }
func (b *bridgeRegistry) Billing() BillingBridge     { return b.billing }
func (b *bridgeRegistry) Mode() string               { return b.mode }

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

