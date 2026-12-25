package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/nats-io/nats.go"

	"grove/gateway/router"
	"grove/internal/benchmark"
	"grove/internal/bridge"
	"grove/internal/cache"
	"grove/internal/db"
	"grove/internal/deploy"
	"grove/internal/doctor"
	"grove/internal/event"
	"grove/internal/hermetic"
	"grove/internal/ipc"
	_ "grove/internal/l10n/kr"
	_ "grove/internal/l10n/us"
	"grove/internal/module"
	"grove/internal/registry"
	"grove/internal/scaffold"
	"grove/internal/tracer"
	billingv1 "grove/kitex_gen/billing/v1/billingservice"
	customerv1 "grove/kitex_gen/customer/v1/customerservice"
	hrmv1 "grove/kitex_gen/hrm/v1/hrmservice"
	inventoryv1 "grove/kitex_gen/inventory/v1/inventoryservice"
	orderv1 "grove/kitex_gen/order/v1/orderservice"
	procurementv1 "grove/kitex_gen/procurement/v1/procurementservice"
	payrollv1 "grove/kitex_gen/payroll/v1/payrollservice"
	productv1 "grove/kitex_gen/product/v1/productservice"
	"grove/services/billing"
	"grove/services/customer"
	"grove/services/hrm"
	"grove/services/inventory"
	"grove/services/order"
	"grove/services/payroll"
	"grove/services/procurement"
	"grove/services/product"
)

const (
	defaultPostgresDSN   = "postgres://postgres:postgrespassword@localhost:5432/grove_db?sslmode=disable"
	defaultMariaDBDSN    = "grove:grovepassword@tcp(localhost:3306)/grove_db?parseTime=true"
	defaultLionSQLTDSDSN = "sqlserver://sa:lionsql@localhost:1433?database=grove_db&encrypt=disable"
	defaultNatsURL       = "nats://localhost:4222"
	defaultConsulURL     = "http://localhost:8500"
	defaultServiceHost   = "host.docker.internal"
)

// resolveDBDriverAndDSN resolves the effective database driver and DSN using the
// precedence: CLI Flag > Environment Variable (DB_DRIVER / DB_DSN / LIONSQL_*) > Defaults.
func resolveDBDriverAndDSN(driverFlagVal, dsnFlagVal string) (string, string, error) {
	driver := strings.ToLower(strings.TrimSpace(driverFlagVal))
	if envDriver := os.Getenv("DB_DRIVER"); envDriver != "" && driver == "postgres" {
		driver = strings.ToLower(strings.TrimSpace(envDriver))
	}

	dsn := strings.TrimSpace(dsnFlagVal)
	if dsn == "" {
		if envDSN := os.Getenv("DB_DSN"); envDSN != "" {
			dsn = envDSN
		} else if db.IsPostgresCompatible(driver) {
			if driver == db.DriverLionSQL && os.Getenv("LIONSQL_DSN") != "" {
				dsn = os.Getenv("LIONSQL_DSN")
			} else {
				dsn = defaultPostgresDSN
			}
		} else if db.IsTDSCompatible(driver) {
			if envTDS := os.Getenv("LIONSQL_TDS_DSN"); envTDS != "" {
				dsn = envTDS
			} else {
				dsn = defaultLionSQLTDSDSN
			}
		} else if db.IsMySQLCompatible(driver) {
			dsn = defaultMariaDBDSN
		} else {
			return "", "", fmt.Errorf("unsupported driver %q (supported: postgres, mariadb, mysql, lionsql, lionsql-tds)", driver)
		}
	}

	return driver, dsn, nil
}

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "new":
		handleNewCli(os.Args[2:])
	case "run":
		handleRunCli(os.Args[2:])
	case "start":
		handleStartCli(os.Args[2:])
	case "stop":
		handleStopCli(os.Args[2:])
	case "restart":
		handleRestartCli(os.Args[2:])
	case "status":
		handleStatusCli(os.Args[2:])
	case "db":
		handleDBCli(os.Args[2:])
	case "idl":
		handleIDLCli(os.Args[2:])
	case "deploy":
		handleDeployCli(os.Args[2:])
	case "dev":
		handleDevCli(os.Args[2:])
	case "doctor", "--doctor":
		handleDoctorCli(os.Args[2:])
	case "bench", "--bench":
		handleBenchCli(os.Args[2:])
	case "test":
		handleTestCli(os.Args[2:])
	case "events":
		handleEventsCli(os.Args[2:])
	case "help", "--help", "-h":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println("GroveERP CLI - Cloud-Native Hybrid Microservice Platform (https://groveerp.com)")
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  grove <command> [subcommand] [flags]")
	fmt.Println()
	fmt.Println("Available Commands:")
	fmt.Println("  new service   Scaffold a new microservice boilerplate with Proto IDL and dual RPC stubs")
	fmt.Println("  run           Run Grove platform in monolith or microservice mode")
	fmt.Println("  start         Start Grove in the background (local dev/demo; same flags as run)")
	fmt.Println("  stop          Gracefully stop the background Grove (SIGTERM, then SIGKILL after 10s)")
	fmt.Println("  restart       Stop and start again, reusing previous flags unless new ones are given")
	fmt.Println("  status        Show background Grove pid, uptime, and health (exit 3 if not running)")
	fmt.Println("  db migrate    Run database schema migrations")
	fmt.Println("  db seed       Inject idempotent demo catalog, stock, and double-entry ledger data")
	fmt.Println("  idl gen       Generate Kitex RPC and gRPC stubs from Protobuf SSOT")
	fmt.Println("  deploy        Deploy Grove platform to HashiCorp Nomad cluster (Rule 12)")
	fmt.Println("  dev           Manage local infrastructure (up, down, status, seed, bench)")
	fmt.Println("  doctor        Self-diagnostic verification of toolchain, ports, and health (Rule 28)")
	fmt.Println("  bench         Execute live end-to-end transactional latency benchmark")
	fmt.Println("  test          Execute hermetic in-memory end-to-end regression test suite (--hermetic)")
	fmt.Println("  events dlq    Manage NATS JetStream Dead Letter Queue (list, show, replay, purge)")
	fmt.Println("  help          Show help information")
}



func handleRunCli(args []string) {
	runCmd := flag.NewFlagSet("run", flag.ExitOnError)
	modeFlag := runCmd.String("mode", "monolith", "Run mode: monolith | microservice")
	serviceFlag := runCmd.String("service", "gateway", "Target service when mode=microservice (gateway | product | inventory | order | billing | customer | hrm | procurement | payroll)")
	portFlag := runCmd.String("port", "", "Port to bind (defaults: monolith/gateway=8080, product=8881, inventory=8882, order=8883, billing=8884, customer=8885, hrm=8886, procurement=8887, payroll=8888)")
	driverFlag := runCmd.String("driver", "postgres", "Database driver (postgres | mariadb | mysql | lionsql | lionsql-tds)")
	dsnFlag := runCmd.String("dsn", "", "Database connection string")
	natsFlag := runCmd.String("nats", defaultNatsURL, "NATS JetStream URL")
	consulFlag := runCmd.String("consul", defaultConsulURL, "Consul agent URL")
	hostFlag := runCmd.String("service-host", defaultServiceHost, "Service advertised host for Consul and Traefik")
	enableConsulFlag := runCmd.Bool("enable-consul", true, "Enable dynamic service discovery with Consul")
	transportFlag := runCmd.String("transport", "tcp", "IPC Transport mode: tcp | uds | shmipc")
	enableShmFlag := runCmd.Bool("enable-shmipc", false, "Enable zero-copy shared memory IPC (Rule 5)")
	ipcDirFlag := runCmd.String("ipc-dir", ipc.DefaultIPCDir, "Directory path for socket files")
	enableTracerFlag := runCmd.Bool("enable-tracer", false, "Enable OpenTelemetry distributed tracing (Rule 9)")
	otelEndpointFlag := runCmd.String("otel-endpoint", "", "OpenTelemetry OTLP endpoint (default from $OTEL_EXPORTER_OTLP_ENDPOINT)")

	_ = runCmd.Parse(args)

	mode := strings.ToLower(strings.TrimSpace(*modeFlag))
	driver, dsn, err := resolveDBDriverAndDSN(*driverFlag, *dsnFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Initialize OpenTelemetry Tracer (Rule 9)
	svcName := "grove-" + mode
	if mode == "microservice" {
		svcName = "grove-" + *serviceFlag
	}
	_, shutdownTracer, err := tracer.InitTracer(ctx, tracer.Config{
		ServiceName: svcName,
		Environment: "prod",
		Endpoint:    *otelEndpointFlag,
		Enabled:     *enableTracerFlag,
	})
	if err == nil && shutdownTracer != nil {
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = shutdownTracer(shutdownCtx)
		}()
	}

	if mode == "monolith" {
		runMonolith(ctx, driver, dsn, *natsFlag, *portFlag, *consulFlag, *hostFlag, *enableConsulFlag)
	} else if mode == "microservice" {
		runMicroservice(ctx, *serviceFlag, driver, dsn, *portFlag, *consulFlag, *hostFlag, *enableConsulFlag, ipc.TransportMode(*transportFlag), *enableShmFlag, *ipcDirFlag)
	} else {
		fmt.Fprintf(os.Stderr, "Unknown mode %q (supported: monolith, microservice)\n", mode)
		os.Exit(1)
	}
}

const defaultShadowLionSQLDSN = "postgres://postgres:1234567890@localhost:5433/grove_db?sslmode=disable"

func resolveShadowConfig(primaryDriver string) (*db.RepositoryConfig, db.ShadowMode) {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("GROVE_SHADOW_ENABLED")), "false") {
		return nil, db.ShadowModeSync
	}
	shadowDSN := strings.TrimSpace(os.Getenv("GROVE_SHADOW_DSN"))
	if strings.EqualFold(shadowDSN, "off") || strings.EqualFold(shadowDSN, "none") {
		return nil, db.ShadowModeSync
	}
	shadowDriver := strings.TrimSpace(os.Getenv("GROVE_SHADOW_DRIVER"))
	if shadowDriver == "" {
		shadowDriver = db.DriverLionSQL
	}
	if shadowDSN == "" {
		// Default to local LionSQL PGWire when running Postgres primary.
		if strings.EqualFold(strings.TrimSpace(primaryDriver), db.DriverPostgres) {
			shadowDSN = defaultShadowLionSQLDSN
		} else {
			return nil, db.ShadowModeSync
		}
	}
	mode := db.ShadowModeSync
	if strings.EqualFold(strings.TrimSpace(os.Getenv("GROVE_SHADOW_MODE")), "async") {
		mode = db.ShadowModeAsync
	}
	return &db.RepositoryConfig{
		Driver:    shadowDriver,
		MasterDSN: shadowDSN,
	}, mode
}

func initRepository(ctx context.Context, driver, dsn string) (db.RepositoryRegistry, error) {
	replicaDSNsStr := os.Getenv("READ_REPLICA_DSNS")
	if replicaDSNsStr == "" {
		replicaDSNsStr = os.Getenv("READ_REPLICA_URLS")
	}
	var replicas []string
	if replicaDSNsStr != "" {
		for _, s := range strings.Split(replicaDSNsStr, ",") {
			s = strings.TrimSpace(s)
			if s != "" {
				replicas = append(replicas, s)
			}
		}
	}
	primaryCfg := db.RepositoryConfig{
		Driver:          driver,
		MasterDSN:       dsn,
		ReadReplicaDSNs: replicas,
		TDSDSN:          strings.TrimSpace(os.Getenv("LIONSQL_TDS_DSN")),
	}
	shadowCfg, shadowMode := resolveShadowConfig(driver)
	if shadowCfg == nil {
		return db.NewRepositoryWithConfig(ctx, primaryCfg)
	}
	return db.NewRepositoryWithShadow(ctx, primaryCfg, shadowCfg, db.WithShadowMode(shadowMode))
}

func runMonolith(ctx context.Context, driver, dsn, natsURL, port, consulURL, serviceHost string, enableConsul bool) {
	if port == "" {
		port = "8080"
	}

	fmt.Println("==================================================================")
	fmt.Println(" Starting Grove Platform - Monolith Mode (Hybrid Bridge 0ms)     ")
	fmt.Println("==================================================================")

	// 1. Connect to SSOT Database
	repo, err := initRepository(ctx, driver, dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Fatal: failed to connect to database (%s): %v\n", driver, err)
		os.Exit(1)
	}
	defer repo.Close()
	fmt.Printf("[Grove] Database connected (driver=%s)\n", driver)

	// 2. Instantiate Cache & Local Domain Services
	valkeyAddr := os.Getenv("VALKEY_URL")
	if valkeyAddr == "" {
		valkeyAddr = "127.0.0.1:6379"
	}

	var appCache cache.Cache
	if c, cErr := cache.NewCache(cache.Config{
		Addrs:       []string{valkeyAddr},
		EnableCSC:   true,
		L1MaxMemory: 64 * 1024 * 1024,
	}); cErr == nil {
		appCache = c
		fmt.Printf("[Grove] Valkey L1 Client-Side Caching (CSC) active (%s)\n", valkeyAddr)
		defer appCache.Close()
	} else {
		appCache = cache.NewMemoryCache()
		fmt.Println("[Grove] Notice: Valkey not reachable, using in-memory L1 cache with Singleflight")
		defer appCache.Close()
	}

	productSvc := product.NewService(repo.Items(), product.WithCache(appCache))
	inventorySvc := inventory.NewService(
		repo.Inventories(),
		inventory.WithTransactionRepo(repo.InventoryTransactions()),
		inventory.WithWarehouseRepo(repo.Warehouses()),
		inventory.WithOutbox(repo.Outbox()),
		inventory.WithCache(appCache),
	)
	orderSvc := order.NewService(repo.Orders(), repo.Outbox())
	billingSvc := billing.NewService(
		billing.WithRepository(repo.Billing()),
		billing.WithFinanceRepo(repo.Finance()),
		billing.WithCustomerRepo(repo.Customers()),
	)
	customerSvc := customer.NewService(repo.Customers(), customer.WithCache(appCache))
	hrmSvc := hrm.NewService(repo.HRM(), hrm.WithCache(appCache))

	// 3. Configure In-Memory Hybrid Bridge
	b, err := bridge.NewBridge(bridge.Config{
		Mode:           bridge.ModeMonolith,
		LocalProduct:   productSvc,
		LocalInventory: inventorySvc,
		LocalOrder:     orderSvc,
		LocalBilling:   billingSvc,
		LocalCustomer:  customerSvc,
		LocalHRM:       hrmSvc,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Fatal: failed to initialize hybrid bridge: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("[Grove] Hybrid Bridge initialized (mode=monolith, in-memory=0ms)")

	// 4. Start NATS JetStream Outbox Dispatcher, DLQ Auto-Replayer & Fulfillment Consumer (Rule 7, Rule 8)
	var dlqManager event.DLQManager
	nc, err := nats.Connect(natsURL)
	if err == nil {
		dispatcher, dErr := event.NewOutboxDispatcher(repo.Outbox(), nc)
		if dErr == nil {
			dispatcher.Start(ctx)
			fmt.Printf("[Grove] NATS JetStream Outbox Dispatcher active (%s)\n", natsURL)
			defer dispatcher.Stop()
		}

		var consumerOpts []event.ConsumerOption
		if js, jsErr := nc.JetStream(); jsErr == nil {
			if dlq, dlqErr := event.EnsureDLQManager(js); dlqErr == nil {
				dlqManager = dlq
				consumerOpts = append(consumerOpts, event.WithDLQManager(dlq))
				autoReplayer := event.NewAutoReplayer(dlq, 30*time.Second)
				autoReplayer.Start(ctx)
				fmt.Printf("[Grove] NATS JetStream DLQ & Delayed Auto-Replayer active (stream=%s)\n", event.DefaultDLQStreamName)
				defer autoReplayer.Stop()
			}
		}

		consumer, cErr := event.NewOrderFulfillmentConsumer(nc, b.Inventory(), b.Billing(), consumerOpts...)
		if cErr == nil {
			_ = consumer.Start(ctx)
			fmt.Printf("[Grove] NATS Order Fulfillment Consumer active (%s)\n", event.OrderCreatedSubject)
			defer consumer.Stop()
		}
		defer nc.Close()
	} else {
		fmt.Printf("[Grove] Notice: NATS not reachable at %s, outbox events will remain queued\n", natsURL)
	}

	// 5. Register with HashiCorp Consul & Traefik (Rule 5)
	if enableConsul {
		cleanupConsul := registerGatewayWithConsul(consulURL, serviceHost, port)
		defer cleanupConsul()
	}

	// 6. Start Hertz API Gateway
	hlog.SetLevel(hlog.LevelInfo)
	addr := ":" + port
	h := server.Default(server.WithHostPorts(addr))
	router.RegisterRoutesWithConfig(h, b, router.RouterConfig{
		DLQManager: dlqManager,
		Cache:      appCache,
	})
	for _, m := range module.DefaultRegistry().List() {
		m.RegisterRoutes(h, b)
	}

	fmt.Printf("[GroveERP] Hertz API Gateway listening on http://localhost:%s (Direct Ingress | https://groveerp.com)\n", port)
	fmt.Println("[GroveERP] Endpoints:")
	fmt.Println("  - Health:    GET  /livez, GET /readyz")
	fmt.Println("  - Dashboard: GET  /dashboard, GET /")
	fmt.Println("  - Swagger:   GET  /swagger")
	fmt.Println("  - Catalog:   GET  /api/products, POST /api/products, GET /api/products/:id")
	fmt.Println("  - Customers: GET  /api/customers, POST /api/customers, GET /api/customers/:id")
	fmt.Println("  - Orders:    POST /api/orders, GET /api/orders/:id")
	fmt.Println("  - DLQ API:   GET  /api/events/dlq, POST /api/events/dlq/:id/replay")
	fmt.Println("------------------------------------------------------------------")

	go func() {
		<-ctx.Done()
		fmt.Println("\n[Grove] Shutting down gracefully (SIGTERM/SIGINT received)...")
		_ = h.Shutdown(context.Background())
	}()

	h.Spin()
}

func registerGatewayWithConsul(consulURL, serviceHost, port string) func() {
	portInt, err := strconv.Atoi(port)
	if err != nil {
		portInt = 8080
	}
	reg := registry.NewConsulRegistry(consulURL)
	svcID := fmt.Sprintf("grove-gateway-%d", portInt)
	tags := registry.BuildTraefikTags("grove-gateway", "/", portInt)

	svcReg := registry.ServiceRegistration{
		ID:      svcID,
		Name:    "grove-gateway",
		Tags:    tags,
		Address: serviceHost,
		Port:    portInt,
		Check: &registry.ServiceCheck{
			HTTP:                           fmt.Sprintf("http://%s:%d/livez", serviceHost, portInt),
			Interval:                       "5s",
			Timeout:                        "2s",
			DeregisterCriticalServiceAfter: "30s",
		},
	}

	regCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if err := reg.Register(regCtx, svcReg); err != nil {
		fmt.Printf("[Grove] Notice: Consul registration skipped (%v)\n", err)
		return func() {}
	}
	fmt.Printf("[Grove] Registered service with Consul (name=grove-gateway, host=%s:%d, traefik=enabled)\n", serviceHost, portInt)

	return func() {
		deregCtx, deregCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer deregCancel()
		if err := reg.Deregister(deregCtx, svcID); err == nil {
			fmt.Println("[Grove] Deregistered service from Consul")
		}
	}
}

func runMicroservice(ctx context.Context, svcName, driver, dsn, port, consulURL, serviceHost string, enableConsul bool, transport ipc.TransportMode, enableShm bool, ipcDir string) {
	fmt.Printf("[Grove] Starting Standalone Microservice: %s\n", svcName)

	switch svcName {
	case "gateway":
		if port == "" {
			port = "8080"
		}
		if enableConsul {
			cleanupConsul := registerGatewayWithConsul(consulURL, serviceHost, port)
			defer cleanupConsul()
		}

		prodCli, err := ipc.ConfigureClient(ipc.ClientConfig{
			ServiceName:     "product",
			DefaultHostPort: "127.0.0.1:8881",
			Transport:       transport,
			EnableShm:       enableShm,
			SocketDir:       ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure product client: %v\n", err)
			os.Exit(1)
		}

		invCli, err := ipc.ConfigureClient(ipc.ClientConfig{
			ServiceName:     "inventory",
			DefaultHostPort: "127.0.0.1:8882",
			Transport:       transport,
			EnableShm:       enableShm,
			SocketDir:       ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure inventory client: %v\n", err)
			os.Exit(1)
		}

		ordCli, err := ipc.ConfigureClient(ipc.ClientConfig{
			ServiceName:     "order",
			DefaultHostPort: "127.0.0.1:8883",
			Transport:       transport,
			EnableShm:       enableShm,
			SocketDir:       ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure order client: %v\n", err)
			os.Exit(1)
		}

		billCli, err := ipc.ConfigureClient(ipc.ClientConfig{
			ServiceName:     "billing",
			DefaultHostPort: "127.0.0.1:8884",
			Transport:       transport,
			EnableShm:       enableShm,
			SocketDir:       ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure billing client: %v\n", err)
			os.Exit(1)
		}

		custCli, err := ipc.ConfigureClient(ipc.ClientConfig{
			ServiceName:     "customer",
			DefaultHostPort: "127.0.0.1:8885",
			Transport:       transport,
			EnableShm:       enableShm,
			SocketDir:       ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure customer client: %v\n", err)
			os.Exit(1)
		}

		hrmCli, err := ipc.ConfigureClient(ipc.ClientConfig{
			ServiceName:     "hrm",
			DefaultHostPort: "127.0.0.1:8886",
			Transport:       transport,
			EnableShm:       enableShm,
			SocketDir:       ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure hrm client: %v\n", err)
			os.Exit(1)
		}

		procCli, err := ipc.ConfigureClient(ipc.ClientConfig{
			ServiceName:     "procurement",
			DefaultHostPort: "127.0.0.1:8887",
			Transport:       transport,
			EnableShm:       enableShm,
			SocketDir:       ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure procurement client: %v\n", err)
			os.Exit(1)
		}

		payCli, err := ipc.ConfigureClient(ipc.ClientConfig{
			ServiceName:     "payroll",
			DefaultHostPort: "127.0.0.1:8888",
			Transport:       transport,
			EnableShm:       enableShm,
			SocketDir:       ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure payroll client: %v\n", err)
			os.Exit(1)
		}

		b, err := bridge.NewBridge(bridge.Config{
			Mode:                  bridge.ModeMicroservice,
			ProductAddr:           prodCli.Endpoint,
			ProductClientOpts:     prodCli.Options,
			InventoryAddr:         invCli.Endpoint,
			InventoryClientOpts:   invCli.Options,
			OrderAddr:             ordCli.Endpoint,
			OrderClientOpts:       ordCli.Options,
			BillingAddr:           billCli.Endpoint,
			BillingClientOpts:     billCli.Options,
			CustomerAddr:          custCli.Endpoint,
			CustomerClientOpts:    custCli.Options,
			HRMAddr:               hrmCli.Endpoint,
			HRMClientOpts:         hrmCli.Options,
			ProcurementAddr:       procCli.Endpoint,
			ProcurementClientOpts: procCli.Options,
			PayrollAddr:           payCli.Endpoint,
			PayrollClientOpts:     payCli.Options,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to create microservice bridge: %v\n", err)
			os.Exit(1)
		}
		h := server.Default(server.WithHostPorts(":" + port))
		router.RegisterRoutes(h, b)
		for _, m := range module.DefaultRegistry().List() {
			m.RegisterRoutes(h, b)
		}
		fmt.Printf("[GroveERP Gateway] Listening on http://localhost:%s (Direct Ingress, IPC transport=%s | https://groveerp.com)\n", port, prodCli.Transport)
		fmt.Println("[GroveERP Gateway] Endpoints:")
		fmt.Println("  - Health:    GET  /livez, GET /readyz")
		fmt.Println("  - Dashboard: GET  /dashboard, GET /")
		fmt.Println("  - Swagger:   GET  /swagger")
		fmt.Println("  - Catalog:   GET  /api/products, POST /api/products, GET /api/products/:id")
		fmt.Println("  - Customers: GET  /api/customers, POST /api/customers, GET /api/customers/:id")
		fmt.Println("  - Orders:    POST /api/orders, GET /api/orders/:id")
		fmt.Println("------------------------------------------------------------------")
		h.Spin()

	case "product":
		repo, err := initRepository(ctx, driver, dsn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: %v\n", err)
			os.Exit(1)
		}
		defer repo.Close()
		svc := product.NewService(repo.Items())

		srvCfg, err := ipc.ConfigureServer(ipc.ServerConfig{
			ServiceName: "product",
			TCPPort:     port,
			Transport:   transport,
			EnableShm:   enableShm,
			SocketDir:   ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure server transport: %v\n", err)
			os.Exit(1)
		}
		defer srvCfg.Cleanup()

		svr := productv1.NewServer(svc, srvCfg.Options...)
		fmt.Printf("[Kitex ProductService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
		if err := svr.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "RPC Server error: %v\n", err)
		}

	case "inventory":
		repo, err := initRepository(ctx, driver, dsn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: %v\n", err)
			os.Exit(1)
		}
		defer repo.Close()
		svc := inventory.NewService(
			repo.Inventories(),
			inventory.WithTransactionRepo(repo.InventoryTransactions()),
			inventory.WithWarehouseRepo(repo.Warehouses()),
			inventory.WithOutbox(repo.Outbox()),
		)

		srvCfg, err := ipc.ConfigureServer(ipc.ServerConfig{
			ServiceName: "inventory",
			TCPPort:     port,
			Transport:   transport,
			EnableShm:   enableShm,
			SocketDir:   ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure server transport: %v\n", err)
			os.Exit(1)
		}
		defer srvCfg.Cleanup()

		svr := inventoryv1.NewServer(svc, srvCfg.Options...)
		fmt.Printf("[Kitex InventoryService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
		if err := svr.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "RPC Server error: %v\n", err)
		}

	case "order":
		repo, err := initRepository(ctx, driver, dsn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: %v\n", err)
			os.Exit(1)
		}
		defer repo.Close()
		svc := order.NewService(repo.Orders(), repo.Outbox())

		srvCfg, err := ipc.ConfigureServer(ipc.ServerConfig{
			ServiceName: "order",
			TCPPort:     port,
			Transport:   transport,
			EnableShm:   enableShm,
			SocketDir:   ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure server transport: %v\n", err)
			os.Exit(1)
		}
		defer srvCfg.Cleanup()

		svr := orderv1.NewServer(svc, srvCfg.Options...)
		fmt.Printf("[Kitex OrderService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
		if err := svr.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "RPC Server error: %v\n", err)
		}

	case "billing":
		repo, err := initRepository(ctx, driver, dsn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: %v\n", err)
			os.Exit(1)
		}
		defer repo.Close()
		svc := billing.NewService(
			billing.WithRepository(repo.Billing()),
			billing.WithFinanceRepo(repo.Finance()),
			billing.WithCustomerRepo(repo.Customers()),
		)

		srvCfg, err := ipc.ConfigureServer(ipc.ServerConfig{
			ServiceName: "billing",
			TCPPort:     port,
			Transport:   transport,
			EnableShm:   enableShm,
			SocketDir:   ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure server transport: %v\n", err)
			os.Exit(1)
		}
		defer srvCfg.Cleanup()

		svr := billingv1.NewServer(svc, srvCfg.Options...)
		fmt.Printf("[Kitex BillingService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
		if err := svr.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "RPC Server error: %v\n", err)
		}

	case "customer":
		repo, err := initRepository(ctx, driver, dsn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: %v\n", err)
			os.Exit(1)
		}
		defer repo.Close()
		svc := customer.NewService(repo.Customers())

		srvCfg, err := ipc.ConfigureServer(ipc.ServerConfig{
			ServiceName: "customer",
			TCPPort:     port,
			Transport:   transport,
			EnableShm:   enableShm,
			SocketDir:   ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure server transport: %v\n", err)
			os.Exit(1)
		}
		defer srvCfg.Cleanup()

		svr := customerv1.NewServer(svc, srvCfg.Options...)
		fmt.Printf("[Kitex CustomerService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
		if err := svr.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "RPC Server error: %v\n", err)
		}

	case "hrm":
		if port == "" {
			port = "8886"
		}
		repo, err := initRepository(ctx, driver, dsn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: %v\n", err)
			os.Exit(1)
		}
		defer repo.Close()
		svc := hrm.NewService(repo.HRM())

		srvCfg, err := ipc.ConfigureServer(ipc.ServerConfig{
			ServiceName: "hrm",
			TCPPort:     port,
			Transport:   transport,
			EnableShm:   enableShm,
			SocketDir:   ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure server transport: %v\n", err)
			os.Exit(1)
		}
		defer srvCfg.Cleanup()

		svr := hrmv1.NewServer(svc, srvCfg.Options...)
		fmt.Printf("[Kitex HRMService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
		if err := svr.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "RPC Server error: %v\n", err)
		}

	case "procurement":
		if port == "" {
			port = "8887"
		}
		repo, err := initRepository(ctx, driver, dsn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: %v\n", err)
			os.Exit(1)
		}
		defer repo.Close()
		svc := procurement.NewService(repo.Procurement())

		srvCfg, err := ipc.ConfigureServer(ipc.ServerConfig{
			ServiceName: "procurement",
			TCPPort:     port,
			Transport:   transport,
			EnableShm:   enableShm,
			SocketDir:   ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure server transport: %v\n", err)
			os.Exit(1)
		}
		defer srvCfg.Cleanup()

		svr := procurementv1.NewServer(svc, srvCfg.Options...)
		fmt.Printf("[Kitex ProcurementService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
		if err := svr.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "RPC Server error: %v\n", err)
		}

	case "payroll":
		if port == "" {
			port = "8888"
		}
		repo, err := initRepository(ctx, driver, dsn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: %v\n", err)
			os.Exit(1)
		}
		defer repo.Close()
		svc := payroll.NewService(repo.Payroll(), payroll.WithBillingRepo(repo.Billing()))

		srvCfg, err := ipc.ConfigureServer(ipc.ServerConfig{
			ServiceName: "payroll",
			TCPPort:     port,
			Transport:   transport,
			EnableShm:   enableShm,
			SocketDir:   ipcDir,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: failed to configure server transport: %v\n", err)
			os.Exit(1)
		}
		defer srvCfg.Cleanup()

		svr := payrollv1.NewServer(svc, srvCfg.Options...)
		fmt.Printf("[Kitex PayrollService] Listening on %s (transport=%s)\n", srvCfg.Endpoint, srvCfg.Transport)
		if err := svr.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "RPC Server error: %v\n", err)
		}

	default:
		fmt.Fprintf(os.Stderr, "Unknown service %q (supported: gateway, product, inventory, order, billing, customer, hrm, procurement, payroll)\n", svcName)
		os.Exit(1)
	}
}

func handleDBCli(args []string) {
	if len(args) < 1 {
		fmt.Println("Usage: grove db <subcommand> [flags]")
		fmt.Println("Subcommands: migrate")
		os.Exit(1)
	}

	switch args[0] {
	case "migrate":
		migrateCmd := flag.NewFlagSet("migrate", flag.ExitOnError)
		driverFlag := migrateCmd.String("driver", "postgres", "Database driver (postgres | mariadb | mysql | lionsql | lionsql-tds)")
		dsnFlag := migrateCmd.String("dsn", "", "Database DSN (optional, defaults to local dev container)")
		actionFlag := migrateCmd.String("cmd", "up", "Goose action (up, down, status, reset, redo, version)")
		timeoutFlag := migrateCmd.Duration("timeout", 30*time.Second, "Migration timeout duration")

		_ = migrateCmd.Parse(args[1:])

		driver, dsn, err := resolveDBDriverAndDSN(*driverFlag, *dsnFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		ctx, cancel := context.WithTimeout(context.Background(), *timeoutFlag)
		defer cancel()

		if db.IsTDSCompatible(driver) {
			fmt.Println("[Grove DB] Bootstrapping LionSQL T-SQL Stored Procedures via TDS...")
			if err := db.RunTDSProcedures(ctx, dsn); err != nil {
				fmt.Fprintf(os.Stderr, "[Grove DB] TDS Stored Procedure bootstrap failed: %v\n", err)
				os.Exit(1)
			}
			fmt.Println("[Grove DB] TDS Stored Procedures bootstrapped successfully.")
			return
		}

		fmt.Printf("[Grove DB] Running migration for driver=%s action=%s...\n", driver, *actionFlag)
		cfg := db.MigrationConfig{
			Driver:  driver,
			DSN:     dsn,
			Command: *actionFlag,
		}

		if err := db.Run(ctx, cfg); err != nil {
			fmt.Fprintf(os.Stderr, "[Grove DB] Migration failed: %v\n", err)
			os.Exit(1)
		}

		if tdsDSN := strings.TrimSpace(os.Getenv("LIONSQL_TDS_DSN")); tdsDSN != "" && driver == db.DriverLionSQL {
			fmt.Println("[Grove DB] Bootstrapping LionSQL T-SQL Stored Procedures via LIONSQL_TDS_DSN...")
			if err := db.RunTDSProcedures(ctx, tdsDSN); err != nil {
				fmt.Fprintf(os.Stderr, "[Grove DB] TDS Stored Procedure bootstrap failed: %v\n", err)
				os.Exit(1)
			}
		}

		fmt.Println("[Grove DB] Migration completed successfully.")
	case "seed":
		handleSeedCli(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "Unknown db subcommand: %s (available: migrate, seed)\n", args[0])
		os.Exit(1)
	}
}


func handleIDLCli(args []string) {
	if len(args) < 1 {
		fmt.Println("Usage: grove idl <subcommand> [flags]")
		fmt.Println("Subcommands: gen")
		os.Exit(1)
	}

	switch args[0] {
	case "gen":
		idlDir := "idl/proto"
		fmt.Println("[Grove IDL] Discovering Protobuf files under", idlDir, "...")

		var protoFiles []string
		err := filepath.WalkDir(idlDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && strings.HasSuffix(d.Name(), ".proto") {
				protoFiles = append(protoFiles, path)
			}
			return nil
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "[Grove IDL] Failed to scan proto directory: %v\n", err)
			os.Exit(1)
		}

		if len(protoFiles) == 0 {
			fmt.Println("[Grove IDL] No .proto files found.")
			return
		}

		currPath := os.Getenv("PATH")
		absBin, _ := filepath.Abs("bin")
		if !strings.Contains(currPath, absBin) {
			if err := os.Setenv("PATH", absBin+":"+currPath); err != nil {
				fmt.Fprintf(os.Stderr, "[Grove IDL] Warning: failed to update PATH: %v\n", err)
			}
		}

		kitexBin := findExecutable("kitex", "bin/kitex")
		protocBin := findExecutable("protoc", "/opt/homebrew/bin/protoc")

		for _, pf := range protoFiles {
			fmt.Printf("[Grove IDL] Generating stubs for %s\n", pf)

			// 1. Generate Kitex RPC stubs
			cmdKitex := exec.Command(kitexBin, "-module", "grove", "-type", "protobuf", "-I", idlDir, pf)
			cmdKitex.Stdout = os.Stdout
			cmdKitex.Stderr = os.Stderr
			if err := cmdKitex.Run(); err != nil {
				fmt.Fprintf(os.Stderr, "[Grove IDL] Kitex generation failed for %s: %v\n", pf, err)
				os.Exit(1)
			}

			// 2. Generate gRPC stubs
			cmdGrpc := exec.Command(protocBin, "--go-grpc_out=.", "--go-grpc_opt=module=grove", "-I", idlDir, pf)
			cmdGrpc.Stdout = os.Stdout
			cmdGrpc.Stderr = os.Stderr
			if err := cmdGrpc.Run(); err != nil {
				fmt.Fprintf(os.Stderr, "[Grove IDL] gRPC generation failed for %s: %v\n", pf, err)
				os.Exit(1)
			}
		}

		fmt.Println("[Grove IDL] Protobuf SSOT code generation completed successfully.")
	default:
		fmt.Fprintf(os.Stderr, "Unknown idl subcommand: %s\n", args[0])
		os.Exit(1)
	}
}

func findExecutable(name string, localFallback string) string {
	if localFallback != "" {
		if _, err := os.Stat(localFallback); err == nil {
			abs, err := filepath.Abs(localFallback)
			if err == nil {
				return abs
			}
		}
	}
	if path, err := exec.LookPath(name); err == nil {
		return path
	}
	return name
}

func handleNewCli(args []string) {
	if len(args) < 1 {
		fmt.Println("Usage: grove new <subcommand> [flags]")
		fmt.Println()
		fmt.Println("Available Subcommands:")
		fmt.Println("  service <name>   Generate new microservice boilerplate")
		os.Exit(1)
	}

	switch args[0] {
	case "service":
		handleNewServiceCli(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "Unknown subcommand %q for 'grove new'\n", args[0])
		os.Exit(1)
	}
}

func handleNewServiceCli(args []string) {
	newCmd := flag.NewFlagSet("new service", flag.ExitOnError)
	forceFlag := newCmd.Bool("force", false, "Overwrite existing service files")
	skipGenFlag := newCmd.Bool("skip-idl-gen", false, "Skip automatic IDL code generation")

	_ = newCmd.Parse(args)
	remaining := newCmd.Args()
	if len(remaining) < 1 {
		fmt.Fprintf(os.Stderr, "Error: service name is required. Usage: grove new service <name> [--force] [--skip-idl-gen]\n")
		os.Exit(1)
	}

	svcName := remaining[0]
	cfg, err := scaffold.NewServiceConfig(".", svcName, *forceFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("[Grove Scaffold] Creating new microservice %q...\n", cfg.PackageName)
	files, err := cfg.Generate()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error generating service: %v\n", err)
		os.Exit(1)
	}

	for _, f := range files {
		fmt.Printf("  + created %s\n", f)
	}

	if !*skipGenFlag {
		fmt.Println("[Grove Scaffold] Running 'grove idl gen' to build Kitex Netpoll and gRPC stubs...")
		handleIDLCli([]string{"gen"})
	}

	fmt.Println()
	fmt.Printf("[Grove Scaffold] Service %q created successfully!\n", cfg.PackageName)
	fmt.Println("Next steps:")
	fmt.Printf("  1. Review Protobuf contract: idl/proto/%s/v1/%s.proto\n", cfg.PackageName, cfg.PackageName)
	fmt.Printf("  2. Implement business logic: services/%s/service.go\n", cfg.PackageName)
	fmt.Printf("  3. Run unit tests:           go test -v ./services/%s/...\n", cfg.PackageName)
}

func handleDeployCli(args []string) {
	deployCmd := flag.NewFlagSet("deploy", flag.ExitOnError)
	modeFlag := deployCmd.String("mode", "monolith", "Target deployment mode: monolith | microservice")
	envFlag := deployCmd.String("env", "prod", "Target environment: prod | staging | dev")
	hclFlag := deployCmd.String("hcl", "", "Path to custom Nomad HCL job specification file")
	nomadAddrFlag := deployCmd.String("nomad-addr", "", "Nomad agent address (default http://localhost:4646 or $NOMAD_ADDR)")
	dryRunFlag := deployCmd.Bool("dry-run", false, "Validate HCL specification without dispatching to Nomad")

	_ = deployCmd.Parse(args)

	cfg := deploy.DeployConfig{
		Env:       *envFlag,
		Mode:      *modeFlag,
		HCLPath:   *hclFlag,
		NomadAddr: *nomadAddrFlag,
		DryRun:    *dryRunFlag,
	}

	fmt.Println("==================================================================")
	fmt.Printf(" Grove Platform Deployment - Target: Nomad (%s, %s)\n", strings.ToUpper(cfg.Env), strings.ToUpper(cfg.Mode))
	fmt.Println("==================================================================")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	res, err := deploy.DeployJob(ctx, cfg)
	if err != nil {
		if res != nil {
			fmt.Printf("HCL Path:   %s\n", res.HCLPath)
			fmt.Printf("Job Name:   %s\n", res.JobName)
			fmt.Printf("Groups:     %v\n", res.TaskGroups)
			fmt.Printf("Status:     %s\n", res.Status)
		}
		fmt.Fprintf(os.Stderr, "\nDeployment Notice: %v\n", err)
		if cfg.DryRun {
			os.Exit(1)
		}
		return
	}

	fmt.Printf("HCL Path:    %s\n", res.HCLPath)
	fmt.Printf("Job Name:    %s\n", res.JobName)
	fmt.Printf("Datacenters: %v\n", res.Datacenters)
	fmt.Printf("Task Groups: %v\n", res.TaskGroups)
	fmt.Printf("Status:      %s\n\n", res.Status)
	fmt.Println(res.Output)
}

func handleDevCli(args []string) {
	if len(args) < 1 {
		fmt.Println("Usage: grove dev <up | down | status> [--compose-file=...]")
		os.Exit(1)
	}

	sub := args[0]
	devCmd := flag.NewFlagSet("dev "+sub, flag.ExitOnError)
	composeFlag := devCmd.String("compose-file", "", "Custom path to docker-compose.yml")
	ingressFlag := devCmd.Bool("ingress", false, "Include optional edge Ingress router (Traefik)")
	_ = devCmd.Parse(args[1:])

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	switch sub {
	case "up":
		var profiles []string
		if *ingressFlag {
			profiles = append(profiles, "ingress")
			fmt.Println("[Grove Dev] Starting local infrastructure with edge Ingress (Postgres, MariaDB, Valkey, NATS, Consul, Traefik, PocketBase, Jaeger)...")
		} else {
			fmt.Println("[Grove Dev] Starting local infrastructure (Postgres, MariaDB, Valkey, NATS, Consul, PocketBase, Jaeger)...")
		}
		out, err := deploy.DevUp(ctx, *composeFlag, profiles...)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error starting infrastructure: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(out)
		fmt.Println("[Grove Dev] Infrastructure started successfully. Verifying ports...")
		status, _ := deploy.DevStatus(ctx, *composeFlag)
		fmt.Println(status)
	case "down":
		var profiles []string
		if *ingressFlag {
			profiles = append(profiles, "ingress")
		}
		fmt.Println("[Grove Dev] Stopping local infrastructure...")
		out, err := deploy.DevDown(ctx, *composeFlag, profiles...)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error stopping infrastructure: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(out)
		fmt.Println("[Grove Dev] Infrastructure stopped.")
	case "status":
		status, err := deploy.DevStatus(ctx, *composeFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error getting status: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(status)
	case "seed":
		handleSeedCli(args[1:])
	case "bench":
		handleBenchCli(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "Unknown subcommand for 'grove dev': %s (available: up, down, status, seed, bench)\n", sub)
		os.Exit(1)
	}
}

func handleBenchCli(args []string) {
	benchCmd := flag.NewFlagSet("bench", flag.ExitOnError)
	targetURL := benchCmd.String("url", "http://localhost:8080", "Target Grove Gateway base URL")
	timeout := benchCmd.Duration("timeout", 15*time.Second, "Benchmark execution timeout (single-shot mode)")
	concurrency := benchCmd.Int("concurrency", 0, "Concurrent workers; >0 enables measured load mode")
	duration := benchCmd.Duration("duration", 10*time.Second, "Load phase duration (load mode)")
	drain := benchCmd.Duration("drain-timeout", 30*time.Second, "Max wait for last order to settle after load (load mode)")
	endpoint := benchCmd.String("endpoint", "api", "Target endpoint (api: JSON REST multi-SKU | dashboard: HTML form single-SKU)")
	skuCount := benchCmd.Int("sku-count", 100, "Number of SKUs to distribute across in api mode")
	customerID := benchCmd.String("customer", "cust_bench", "Customer ID for orders in api mode")
	soak := benchCmd.Bool("soak", false, "Run sustained goroutine/heap stability soak check against /livez")
	_ = benchCmd.Parse(args)

	if *soak {
		workers := *concurrency
		if workers <= 0 {
			workers = 4
		}
		fmt.Printf("[Grove Bench] Soak mode: %d workers for %s against %s/livez...\n", workers, *duration, *targetURL)
		cli := &http.Client{Timeout: 3 * time.Second}
		rep, err := benchmark.RunSoakCheck(context.Background(), *duration, 500*time.Millisecond, workers, 32, func(ctx context.Context) error {
			req, rErr := http.NewRequestWithContext(ctx, http.MethodGet, *targetURL+"/livez", nil)
			if rErr != nil {
				return rErr
			}
			resp, dErr := cli.Do(req)
			if dErr != nil {
				return dErr
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("unexpected status %d", resp.StatusCode)
			}
			return nil
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Soak check failed: %v (report=%+v)\n", err, rep)
			os.Exit(1)
		}
		fmt.Printf("[Grove Bench] Soak PASS: iters=%d errs=%d goroutines=%d->%d (peak=%d) heap=%.2fMB\n",
			rep.Iterations, rep.Errors, rep.InitialGoroutines, rep.FinalGoroutines, rep.PeakGoroutines, rep.FinalHeapMB)
		return
	}

	if *concurrency > 0 {
		fmt.Printf("[Grove Bench] Load mode: %d workers for %s against %s (endpoint: %s, skus: %d)...\n",
			*concurrency, *duration, *targetURL, *endpoint, *skuCount)
		ctx, cancel := context.WithTimeout(context.Background(), *duration+*drain+10*time.Second)
		defer cancel()
		cfg := benchmark.LoadConfig{
			TargetURL:    *targetURL,
			Concurrency:  *concurrency,
			Duration:     *duration,
			DrainTimeout: *drain,
			Endpoint:     *endpoint,
			SKUCount:     *skuCount,
			CustomerID:   *customerID,
		}
		lres, err := benchmark.RunLoadBenchmarkWithConfig(ctx, cfg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Load benchmark failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Print(benchmark.FormatLoadReport(lres))
		return
	}

	fmt.Printf("[Grove Bench] Executing end-to-end transactional latency benchmark against %s...\n", *targetURL)
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	res, err := benchmark.RunLiveBenchmark(ctx, *targetURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Benchmark failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Print(benchmark.FormatBenchmarkReport(res))
}

func handleSeedCli(args []string) {
	seedCmd := flag.NewFlagSet("seed", flag.ExitOnError)
	driverFlag := seedCmd.String("driver", "postgres", "Database driver (postgres | mariadb | mysql | lionsql | lionsql-tds)")
	dsnFlag := seedCmd.String("dsn", "", "Database DSN (optional, defaults to local dev container)")
	timeoutFlag := seedCmd.Duration("timeout", 15*time.Second, "Seeding timeout duration")
	_ = seedCmd.Parse(args)

	driver, dsn, err := resolveDBDriverAndDSN(*driverFlag, *dsnFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeoutFlag)
	defer cancel()

	fmt.Printf("[Grove Seed] Connecting to %s database...\n", driver)
	repo, err := db.NewRepository(ctx, driver, dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[Grove Seed] Connection failed: %v\n", err)
		os.Exit(1)
	}
	defer repo.Close()

	fmt.Printf("[Grove Seed] Injecting foundational demo catalog, inventory, and accounting ledger...\n")
	res, err := db.SeedDemoData(ctx, repo)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[Grove Seed] Seeding failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("[Grove Seed] Seeding completed successfully (idempotent):\n")
	fmt.Printf("  - Catalog Items:       %d created, %d skipped\n", res.ItemsCreated, res.ItemsSkipped)
	fmt.Printf("  - Inventory Records:   %d created, %d skipped\n", res.InventoriesCreated, res.InventoriesSkipped)
	fmt.Printf("  - Accounting Invoices: %d created, %d skipped\n", res.InvoicesCreated, res.InvoicesSkipped)
	fmt.Printf("  - B2B Customers:       %d created, %d skipped\n", res.CustomersCreated, res.CustomersSkipped)
	fmt.Printf("  - Vendors:             %d created, %d skipped\n", res.VendorsCreated, res.VendorsSkipped)
	fmt.Printf("  - Purchase Orders:     %d created, %d skipped\n", res.PurchaseOrdersCreated, res.PurchaseOrdersSkipped)
	fmt.Printf("  - HRM Departments:     %d created, %d skipped\n", res.DepartmentsCreated, res.DepartmentsSkipped)
	fmt.Printf("  - HRM Employees:       %d created, %d skipped\n", res.EmployeesCreated, res.EmployeesSkipped)
	fmt.Printf("  - Salary Structures:   %d created, %d skipped\n", res.SalaryStructuresCreated, res.SalaryStructuresSkipped)
	fmt.Printf("  - Payroll Runs:        %d created, %d skipped\n", res.PayrollRunsCreated, res.PayrollRunsSkipped)
	fmt.Printf("  - Payslips:            %d created, %d skipped\n", res.PayslipsCreated, res.PayslipsSkipped)
	fmt.Printf("  - KR Labor Records:    %d created, %d skipped\n", res.KRLaborCreated, res.KRLaborSkipped)
}

func handleDoctorCli(args []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	fmt.Println("[Grove Doctor] Probing environment, runtime toolchains, and infrastructure ports...")
	report := doctor.RunDiagnostics(ctx)
	fmt.Print(doctor.FormatReport(report))
	if report.Failures > 0 {
		os.Exit(1)
	}
}

func handleTestCli(args []string) {
	testCmd := flag.NewFlagSet("test", flag.ExitOnError)
	hermeticFlag := testCmd.Bool("hermetic", false, "Run fully isolated in-memory end-to-end regression tests")
	_ = testCmd.Parse(args)

	if !*hermeticFlag && len(args) > 0 && args[0] != "--hermetic" {
		fmt.Printf("Usage: grove test --hermetic\n")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	fmt.Println("==================================================================")
	fmt.Println(" Starting Grove Hermetic E2E Test Suite (Zero-Docker In-Memory)   ")
	fmt.Println("==================================================================")

	harness, err := hermetic.NewHarness()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Fatal: failed to initialize in-memory test harness: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("[Hermetic] Initializing in-memory registry, domain bridges, and catalog...")
	if err := harness.SeedDemoData(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "Fatal: failed to seed demo data: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("[Hermetic] Executing full transactional lifecycle:")
	fmt.Println("  1. Catalog product lookup")
	fmt.Println("  2. Stock reservation with balance assertion")
	fmt.Println("  3. Atomic order + outbox persistence")
	fmt.Println("  4. Asynchronous event dispatch simulation")
	fmt.Println("  5. Consumer fulfillment: stock deduction & invoice generation")
	fmt.Println("  6. Double-entry balanced accounting ledger verification")
	fmt.Println("  7. Distributed Saga compensation: order cancellation, stock restoration & ledger reversal")
	fmt.Println("  8. Dead Letter Queue (DLQ) isolation & delayed auto-replay")
	fmt.Println("  9. B2B Customer CRM credit limit enforcement")
	fmt.Println(" 10. Multi-warehouse inventory, safety stock alerts & one-click restock")
	fmt.Println(" 11. Chart of Accounts, AR payment receipts, AP disbursements & expense claims")
	fmt.Println(" 12. HRM organization hierarchy, employee directory & daily attendance logs")
	fmt.Println(" 13. Platform core invariants: Declarative RBAC, embedded i18n & real-time notification engine")
	fmt.Println(" 14. Procurement vendor onboarding & PO inbound 3-way matching (PO ➔ Restock ➔ AP Journal)")
	fmt.Println(" 15. Payroll compensation master, monthly run & double-entry journal (H2R Settlement)")

	res, err := harness.RunCycle(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "\n[Hermetic] FAILED: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("------------------------------------------------------------------")
	fmt.Printf("[Hermetic] PASS: %s\n", res.Message)
	fmt.Printf("[Hermetic] Order ID:   %s\n", res.OrderID)
	fmt.Printf("[Hermetic] Invoice ID: %s\n", res.InvoiceID)
	fmt.Printf("[Hermetic] Wall Clock: %v (Hermetic Target: < 1.0s)\n", res.Duration)
	fmt.Println("==================================================================")
}

func handleEventsCli(args []string) {
	if len(args) < 1 {
		fmt.Println("Usage: grove events <subcommand>")
		fmt.Println("Subcommands:")
		fmt.Println("  dlq list              List dead-lettered messages in GROVE_EVENTS_DLQ")
		fmt.Println("  dlq show <id>         Inspect a specific dead-lettered message")
		fmt.Println("  dlq replay <id>       Replay a message to its original subject")
		fmt.Println("  dlq purge             Purge all records in DLQ")
		os.Exit(1)
	}

	natsURL := os.Getenv("NATS_URL")
	if natsURL == "" {
		natsURL = defaultNatsURL
	}

	nc, err := nats.Connect(natsURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to connect to NATS at %s: %v\n", natsURL, err)
		os.Exit(1)
	}
	defer nc.Close()

	js, err := nc.JetStream()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to get JetStream context: %v\n", err)
		os.Exit(1)
	}

	dlq, err := event.EnsureDLQManager(js)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to initialize DLQ manager: %v\n", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	switch args[0] {
	case "dlq":
		if len(args) < 2 {
			fmt.Println("Usage: grove events dlq <list|show|replay|purge>")
			os.Exit(1)
		}
		switch args[1] {
		case "list":
			records, err := dlq.List(ctx)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error listing DLQ: %v\n", err)
				os.Exit(1)
			}
			if len(records) == 0 {
				fmt.Println("No records in Dead Letter Queue (Queue is clean).")
				return
			}
			fmt.Printf("%-24s | %-14s | %-10s | %-10s | %-28s | %s\n", "ID", "STATUS", "TYPE", "RETRIES", "ORIGINAL SUBJECT", "ERROR")
			fmt.Println(strings.Repeat("-", 110))
			for _, r := range records {
				errMsg := r.ErrorMessage
				if len(errMsg) > 30 {
					errMsg = errMsg[:27] + "..."
				}
				fmt.Printf("%-24s | %-14s | %-10s | %-10s | %-28s | %s\n",
					r.ID, r.Status, r.ErrorType, fmt.Sprintf("%d/%d", r.AutoReplayCount, r.MaxAutoReplays), r.OriginalSubject, errMsg)
			}
		case "show":
			if len(args) < 3 {
				fmt.Println("Usage: grove events dlq show <id>")
				os.Exit(1)
			}
			rec, err := dlq.Get(ctx, args[2])
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}
			data, _ := sonic.MarshalIndent(rec, "", "  ")
			fmt.Println(string(data))
		case "replay":
			if len(args) < 3 {
				fmt.Println("Usage: grove events dlq replay <id>")
				os.Exit(1)
			}
			if err := dlq.Replay(ctx, args[2]); err != nil {
				fmt.Fprintf(os.Stderr, "Error replaying message: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf("Successfully replayed message %s\n", args[2])
		case "purge":
			if err := dlq.Purge(ctx); err != nil {
				fmt.Fprintf(os.Stderr, "Error purging DLQ: %v\n", err)
				os.Exit(1)
			}
			fmt.Println("Successfully purged all DLQ records.")
		default:
			fmt.Fprintf(os.Stderr, "Unknown dlq subcommand: %s\n", args[1])
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "Unknown events subcommand: %s\n", args[0])
		os.Exit(1)
	}
}



