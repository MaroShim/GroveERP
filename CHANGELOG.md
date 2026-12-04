# Changelog

All notable changes to Grove are documented in this file.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Planned
- `v0.2.0`: Stage 1 (Scenario 01 ~ 10) SME distribution, inventory costing, and R2R close core ([`notes/GROVE_ERP_CORPUS_TEST_EXPANSION_PLAN.ko.md`](notes/GROVE_ERP_CORPUS_TEST_EXPANSION_PLAN.ko.md))
- `v0.3.0`: Stage 2 (Scenario 11 ~ 20) enterprise full-suite expansion (BOM/MRP/WIP, fixed assets, multi-currency/company, approval/SoD/UI)

## [0.1.0] - 2026-12-04

### Added
- **DB-Layer 3-Way & Realistic Workload Benchmarks (`internal/db/tds_pgwire_bench_test.go`, `internal/db/realistic_bench_test.go`, `doc/DB_BENCHMARK_GUIDE.ko.md`)**:
  - Added opt-in 3-way comparison (`TestLive3WayCompare`: 100 SKUs, 100% Write, 50 workers) and realistic production mix benchmark (`TestLiveRealisticERP3WayCompare`: 5,000 SKUs, 80% Read : 20% Write, 50 workers) across Native PostgreSQL 16, LionSQL PGWire (`5433`), and LionSQL TDS (`1433`).
  - Measured Native PostgreSQL 16 baseline: `54,955.3 TPS` (5K-SKU 80:20 Reserve, 0 err), `17,003.9 TPS` (5K-SKU 80:20 E2E, 0 err), and `4,966.1 TPS` (100-SKU 4-Step E2E, 0 err).
  - Reorganized [`doc/BENCHMARK.md`](doc/BENCHMARK.md) into Track A (DB-Layer) and Track B (HTTP API `grove bench`), with [`doc/DB_BENCHMARK_GUIDE.ko.md`](doc/DB_BENCHMARK_GUIDE.ko.md) as the DB-layer SSOT.
- **Pre-Corpus Architecture Hardening (`internal/db/scope.go`, `internal/db/posting_engine.go`, `internal/db/governance.go`)**:
  - Added `ExecutionScope` (`CompanyID`, `Currency`, `FiscalPeriod`, `ActorID`) context propagation with safe defaults (`comp_default`, `KRW`, current `YYYY-MM`, `system`).
  - Added centralized `PostingEngine` enforcing `PeriodLockChecker` (`ErrPeriodClosed`), `ValidateSegregationOfDuties` (`ErrSoDViolation`), WORM `ValidateJournalEntry`, and immutable `AuditSink` emission.
  - Added `TransitionDocumentStatus` state machine (`DRAFT`, `PENDING_APPROVAL`, `APPROVED`, `REJECTED`, `POSTED`, `REVERSED`) and `InMemoryAuditSink`.
- **Scale Indexes & ULID Keyset Pagination (`00012_ledger_and_scale_indexes.sql`, `internal/db/repository.go`)**:
  - Added PostgreSQL and MariaDB `00012` migrations with scale indexes (`idx_orders_created_at`, `idx_journal_entries_created_at`, `idx_journal_lines_account_created`, `idx_invoices_status_created`).
  - Added `sqlc` keyset cursor pagination queries (`ListOrdersByCursor`, `ListJournalEntriesByCursor`, `ListInventoryTransactionsByItemCursor`) and `OrderCursorRepository`, `JournalCursorRepository`, `InventoryTxCursorRepository` routed through CQRS read replicas.
- **Unit & Regression Test Hardening (`internal/db/hardening_test.go`, `internal/db/atomic_regression_test.go`, `internal/db/repo_lionsql_tds_test.go`)**:
  - Added `TestLiveAtomicOrderAndUnnestRegression` (`GROVE_LIVE_REGRESSION=1`), `TestMigrationsParityAndAuditColumnsRegression`, `TestKeysetCursorContractsAndLimitBounds`, `TestExecutionScopeDefaultsAndWithScope`, `TestDocumentTransitionsAndSoD`, `TestRetryOnConflictBehavior`, and `TestPostingEngineEnforcesLocksWORMAndAudit`.
- **Enterprise Corpus Planning & Guardrails (`notes/GROVE_ERP_CORPUS_TEST_EXPANSION_PLAN.ko.md`, `notes/GROVE_PRE_CORPUS_ARCHITECTURE_HARDENING_PLAN.ko.md`, `GEMINI.md`)**:
  - Documented the 20-step enterprise corpus test expansion plan (`v0.2.0` / `v0.3.0`) and propagated performance-preserving guardrails into `GEMINI.md` and `GEMINI.ko.md`.

### Changed
- **PostgreSQL / PGWire & TDS Contention & Batch Optimization (`internal/db/repo_postgres.go`, `internal/db/repo_pg_*.go`, `internal/db/repo_lionsql_tds.go`, `001_core_procedures.sql`)**:
  - Split monolithic `repo_postgres.go` into domain-focused files (`repo_postgres.go`, `repo_pg_catalog.go`, `repo_pg_commerce.go`, `repo_pg_enterprise.go`) with zero behavior change.
  - Unified transient conflict retry (`SQLSTATE 40001`/`40P01`) via `pgRouter.retryOnConflict` across `pgInventoryRepo` contention methods and `pgOrderRepo.CreateWithOutbox`, eliminating PGWire `Reserve` conflict errors.
  - Added `AtomicOrderExecutor` (`CreateOrderAtomic`) for PGWire single-CTE and LionSQL TDS `sp_CreateOrderAtomic`, plus `buildMultiItemOutboxCTE` multi-row `VALUES` 1-roundtrip CTE for multi-item orders.
  - Tuned `sp_CreateOrderAtomic` with `BEGIN TRANSACTION` and `UPDATE inventories`-first ordering to minimize WiredTiger snapshot-isolation conflicts.
- **Dependency Upgrade (`go.mod`, `go.sum`)**:
  - Upgraded `github.com/bytedance/sonic` (`v1.15.0` -> `v1.15.5`) and `github.com/bytedance/sonic/loader` (`v0.5.0` -> `v0.5.3`), resolving the `encoding/json` fallback warning on Go 1.27 (`darwin/arm64`).

### Earlier Pre-v0.1.0 Foundation Milestones

### Added
- **Modular Monolith Core ACID Kernel Refactoring (ADR-0004 & Phase 1~5 Complete)**:
  - Unified core business transactions (`CancelOrderAtomic`, `ReceiveGoodsAtomic`, `ApprovePayrollAtomic`, `CreateOrderAtomic`) within a single ACID transaction boundary via `UnitOfWork` (`internal/db/uow.go`).
  - Implemented true physical stock movement for warehouse transfer (`TransferStock`) with dual inventory transaction logging and location tracking (`services/inventory/service.go`, `FIX-E-1`).
  - Bound real-time B2B customer credit limit assertion (`CheckCreditLimit`) and outstanding balance tracking atomically to order placement (`internal/bridge/orchestrator.go`).
  - Hardened NATS event consumer (`internal/event/consumer.go`) to safely bypass redundant fulfillment operations on empty or notification-only payloads, eliminating duplicate DLQ isolation loops.
  - Achieved **5,050.4 orders/sec** measured throughput on PostgreSQL 16 (`concurrency=20`, `sku-count=100`, `duration=10s`, 50,508 orders accepted, 0 failed, mean latency 3.95ms, P50 3.68ms) with 0ms settlement delay and zero split-brain risk.
  - Formulated comprehensive architectural report comparing legacy asynchronous Outbox/Saga vs Modular Monolith ACID kernel (`notes/PERFORMANCE_AND_STABILITY_REPORT.ko.md`, `doc/BENCHMARK.md`).

### Added
- **High-Throughput 3,018 TPS Hot-Path & Single-Roundtrip CTE Optimization (`internal/db`, `services/inventory`, `services/customer`, `services/order`, `services/billing`, `deploy/docker/docker-compose.yml`)**:
  - Expanded default RDBMS connection pool capacity from 50 to 256 (`DefaultPostgresMaxConns = 256`, `DefaultMariaDBMaxOpenConns = 256`) and configured PostgreSQL/MariaDB container `max_connections=512`.
  - Introduced `InventoryReturningRepository` (`ReserveReturning`, `ReserveWithTxReturning`, `DeductReturning`) collapsing `UPDATE inventories` and `INSERT INTO inventory_transactions` into a single atomic CTE roundtrip while eliminating redundant `SELECT` queries and Valkey lock roundtrips on single-statement conditional updates.
  - Upgraded `CustomerService.AdjustBalance` from cache invalidation (`Delete`) to Write-Through (`Set`) and eliminated redundant pre-update `Get` queries, keeping `CheckCreditLimit` at 100% L1 RAM cache hit rate during concurrent settlement bursts.
  - Converted upfront idempotency `SELECT` checks in `OrderService.CreateOrder` and `BillingService.CreateInvoice` to optimistic `UNIQUE` constraint conflict handling (`errors.Is(err, db.ErrDuplicateKey)`).
  - Implemented single-roundtrip atomic CTE fast paths in `pgOrderRepo.CreateWithOutbox` (`orders` + `order_items` + `outbox_events`) and `pgBillingRepo.CreateJournal` (`journal_entries` + 2 balanced `journal_lines`), reducing 5 network roundtrips (`BEGIN` -> 3 `INSERT`s -> `COMMIT`) to 1 roundtrip.
  - Achieved **3,018.0 orders/sec** sustained measured throughput (`concurrency=80`, `sku-count=100`, `duration=10s`, 30,183 orders accepted, 0 failed, P50 latency 18.08ms, Min latency 1.65ms — a **5.5x increase** from 547.7 TPS) with 100% double-entry ledger balance (`ledger_diff == 0`).
- **Hertz Gateway Gzip HTTP Compression Middleware (`gateway/middleware/compress.go`, `gateway/middleware/compress_test.go`, `gateway/router/router.go`)**:
  - Implemented zero-dependency, high-throughput Gzip compression middleware leveraging Hertz's built-in `common/compress` package.
  - Added 1KB minimum threshold (`MinLength: 1024`) to eliminate compression overhead on tiny payloads (such as htmx partial DOM swaps and micro-healthchecks like `/livez`).
  - Added smart exclusion list (`ExcludedExtensions`) skipping already-compressed binary formats (`.png`, `.jpg`, `.jpeg`, `.webp`, `.zip`, `.gz`, `.pdf`) and WebSocket/SSE streams.
  - Measured 79.6% reduction on `/dashboard` HTML payload (26.1 KB down to 5.3 KB) with standard `Vary: Accept-Encoding` compliance.
- **Multi-SKU Distributed JSON REST Load Benchmark & 1,000+ TPS Validation (`cmd/grove/main.go`, `internal/benchmark/load.go`, `internal/benchmark/load_test.go`)**:
  - Implemented high-throughput load benchmark mode targeting `POST /api/orders` with multi-SKU product distribution across 100 benchmark items (`bench_prod_000` to `bench_prod_099`), eliminating single-SKU Valkey distributed lock serialization.
  - Added CLI flags `--endpoint` (`api` or `dashboard`), `--sku-count` (default 100), and `--customer` (`cust_bench`), supporting automatic admin JWT Bearer token acquisition from `/api/auth/token`.
  - Achieved **1,072.9 orders/sec** sustained measured throughput with 50 concurrent workers over 10 seconds (10,729 orders accepted, 0 failures, mean latency 46.37ms, p50 38.21ms).
  - Verified 100% post-benchmark data integrity: zero negative stock, 100% clean DLQ (`0 CLEAN`), and perfectly balanced accounting ledger with 72,264 journal lines (`diff == 0`).
- **Local Daemon Lifecycle CLI Management (`cmd/grove/lifecycle.go`, `doc/LOCAL_LIFECYCLE_CLI.ko.md`, `notes/GROVE_LIFECYCLE_CLI_PLAN.ko.md`)**:
  - Implemented standard local daemon lifecycle control: `grove start`, `grove stop`, `grove restart`, and `grove status`.
  - Added safe process detach (`Setsid`) without shell injection risk (Rule 3) and XDG-compliant atomic state storage (`$XDG_CACHE_HOME/grove/grove.pid`).
  - Implemented health check wait on startup (probing `/livez` up to 10s) and graceful SIGTERM teardown with 10s SIGKILL escalation (Rule 4, Invariant 10).
  - Explicitly scoped for local development and demo ergonomics while preserving HashiCorp Nomad as the production orchestration standard.
- **Open-Source Community Health & Governance Standards (`README.md`, `SECURITY.md`, `CODE_OF_CONDUCT.md`, `.github/`)**:
  - Embedded standard shields.io status badges (CI Pipeline, Go 1.24+, License GPL-3.0, Hybrid Bridge, Hermetic E2E Latency, groveerp.com) in `README.md`.
  - Added repository root `SECURITY.md` defining supported versions and responsible vulnerability disclosure process.
  - Added Contributor Covenant 2.1 standard `CODE_OF_CONDUCT.md`.
  - Added GitHub issue templates (`.github/ISSUE_TEMPLATE/bug_report.md`, `feature_request.md`, `localization_request.md`) and pull request template (`.github/pull_request_template.md`).
- **Fiscal Localization Engine & US Federal Regulatory Compliance Package (`internal/l10n/us`, `doc/FISCAL_LOCALIZATION_US_TAX.ko.md`, `notes/GROVE_L10N_US_PLAN.ko.md`)**:
  - Implemented US Federal & State fiscal compliance package (`internal/l10n/us`) verifying the pluggable multi-national architecture of `internal/l10n`.
  - Implemented IRS 9-digit Employer Identification Number (EIN) validator (`internal/l10n/us/ein.go`) with official IRS campus prefix lookup tables, zero allocations, and formatting normalization (`XX-XXXXXXX`).
  - Implemented US Sales & Use Tax engine (`internal/l10n/us/tax.go`) supporting 6.25% standard sales tax, resale certificate/interstate zero rate, food/healthcare exemptions, and non-deductible use tax mapped to `2200 Sales Tax Payable` and `1350 Prepaid Sales & Use Tax`.
  - Standardized 4-digit US-GAAP Chart of Accounts master (`internal/l10n/us/coa.go`) spanning 1000s Assets, 2000s Liabilities, 3000s Equity, 4000s Revenue, 5000s COGS, and 6000s OPEX/SG&A.
  - Implemented US payroll deduction rules (`internal/l10n/us/payroll.go`) modeling FICA (Social Security 6.2% + Medicare 1.45% = 7.65%), Section 132/125 pre-tax transit ($315) and meal ($250) allowances, IRS Pub 15-T percentage method Federal Income Tax, and 4.5% State Income Tax with 100% balanced net pay invariants.
  - Validated 100% test pass across real Fortune 500 enterprise EINs (Google, Apple, Microsoft, Amazon, IBM, Tesla, Meta), sales tax edge cases, and multi-country registry lookups (`l10n.Get("KR")` and `l10n.Get("US")`).
- **Fiscal Localization Engine & Korea Regulatory Compliance Package (`internal/l10n`, `internal/l10n/kr`, `doc/FISCAL_LOCALIZATION_AND_KOREA_TAX.ko.md`, `notes/GROVE_L10N_KOREA_PLAN.ko.md`)**:
  - Implemented Country-First fiscal localization framework (`internal/l10n`) decoupling national tax and payroll rules from core accounting engines via clean Go strategy interfaces.
  - Implemented Korean National Tax Service 10-digit Business Registration Number (사업자등록번호) weighted Modulus-10 checksum validator (`internal/l10n/kr/bno.go`) with zero-allocation performance.
  - Implemented Value-Added Tax Act engine (`internal/l10n/kr/tax.go`) supporting 10% standard VAT, zero-rate exports, exemptions, and non-deductible input taxes mapped to statutory output VAT (`2550`) and input VAT (`2560`) accounts.
  - Standardized K-GAAP / K-IFRS 4-digit Chart of Accounts master (`internal/l10n/kr/coa.go`) spanning assets (`1001`~`1460`), liabilities (`2100`~`2560`), equity (`3100`~`3700`), revenue (`4010`~`4040`), and expenses (`5010`~`8310`).
  - Implemented statutory 4-insurance and income tax deduction rules (`internal/l10n/kr/payroll.go`) modeling monthly 200,000 KRW meal allowance tax exemptions, National Pension (4.5%), Health Insurance (3.545%), Long-Term Care (12.95%), Employment Insurance (0.9%), and progressive withholding income tax.
  - Validated 100% test pass with comprehensive unit tests for real Korean enterprise identifiers, tax calculations, and payroll balancing.
- **Grove Ambient Misty Forest Background & Embedded Static Asset Pipeline (`gateway/web`, `gateway/router`, `gateway/web/templates/layout.html`)**:
  - Embedded high-resolution misty evergreen forest wallpaper (`/static/grove_bg.jpg`) in single binary via `//go:embed templates/* static/*`.
  - Added ultra-fast static file serving endpoint `GET /static/:file` with content-type resolution and aggressive HTTP caching headers.
  - Implemented low-opacity atmospheric forest silhouette layer in `layout.html` with radial green gradient overlay, maintaining 100% opaque, high-contrast data panels in both dark and light modes.
- **Core Architecture & Domain Module Specifications (`doc/`, `CONTRIBUTING.md`)**:
  - Authored comprehensive Procurement specification (`doc/MODULE_PROCUREMENT_AND_PURCHASING.ko.md`) detailing Vendor master, PO issuing, goods receipt 3-way matching, and automated AP journal entry.
  - Authored Payroll specification (`doc/MODULE_PAYROLL_AND_COMPENSATION.ko.md`) detailing salary structure contracts, monthly payroll runs, legal deductions, and balanced H2R journal settlement.
  - Authored Hybrid Bridge Architecture guide (`doc/HYBRID_BRIDGE_ARCHITECTURE.ko.md`) explaining 0ms in-memory method dispatch vs Kitex Netpoll RPC dispatch without business logic changes.
  - Created open-source Contribution Guidelines (`CONTRIBUTING.md`) standardizing the 3-Stage Verification Pipeline (Build ➔ Hermetic Test ➔ Conventional Commit), branch conventions, and development workflows.
- **Platform Core Features: Declarative Granular RBAC, Embedded i18n Locales & Real-Time Event Notifications (`internal/module`, `internal/i18n`, `internal/notify`, `services/auth`, `gateway/middleware`, `gateway/handler`)**:
  - Extended `module.Module` interface with `Permissions() []string` and `Locales() fs.FS` (`//go:embed`) across all 6 ERP business modules.
  - Implemented granular RBAC permission matrix in `services/auth` with wildcard support (`*`) and `RequirePermission(perm)` middleware in `gateway/middleware/auth.go`.
  - Built high-performance embedded i18n bundle engine (`internal/i18n`) with Korean and English platform and module dictionaries, cookie-based language switcher (`POST /dashboard/lang`), and top GNB `[LANG: KO/EN]` one-click toggle.
  - Built bounded ring-buffered notification dispatcher (`internal/notify`) with subscriber fan-out and non-blocking backpressure protection, publishing real-time notifications on order dispatch, cancellation, and stock replenishments.
  - Added live notification feed and audit panel to `view_events.html` and REST endpoint `GET /api/notifications`.
  - Extended hermetic test harness (`./bin/grove test --hermetic`) with a 13-step E2E lifecycle validating granular RBAC enforcement, i18n resolution, and real-time notification delivery in ~779µs with 100% balanced ledger.
- **HRM & Organization Master, Employee Management & Attendance Tracking (`services/hrm`, `gateway/handler`, `internal/db`, `internal/hermetic`, `gateway/web/templates`)**:
  - Expanded Protobuf IDL contract (`idl/proto/hrm/v1/hrm.proto`) with `Department`, `Employee`, `Attendance` models and RPCs (`CreateDepartment`, `GetDepartment`, `ListDepartments`, `CreateEmployee`, `GetEmployee`, `GetEmployeeByUserID`, `ListEmployees`, `UpdateEmployeeStatus`, `RecordAttendance`, `ListAttendances`).
  - Implemented dual RDBMS migrations (`00009_hrm_master.sql` for PostgreSQL/LionSQL and MariaDB/MySQL) creating `departments` (with hierarchical `parent_id` and `manager_id`), `employees` (with logical reference `user_id` to PocketBase IdP, `employee_number`, `position`, `hire_date`), and `attendances` (with `work_date`, `check_in`, `check_out`, `status`, `notes`).
  - Generated sqlc queries across PostgreSQL and MariaDB dialects and implemented `HRMRepository` across PostgreSQL/LionSQL (`internal/db/repo_postgres.go`), MariaDB/MySQL (`internal/db/repo_mariadb.go`), and in-memory hermetic registry (`internal/hermetic/registry.go`).
  - Built `services/hrm` domain service featuring monotonic ULID generation (`dept_...`, `emp_...`, `att_...`), Rueidis L1 Client-Side Caching (~100ns) for employee profiles with active cache invalidation, and singleflight stampede suppression.
  - Extended `internal/bridge` (`HRMBridge`) and `internal/module` (`hrmModule`) with local in-memory 0ms dispatch, remote Kitex Netpoll RPC, and REST route registration (`/api/hrm/departments`, `/api/hrm/employees`, `/api/hrm/attendance`).
  - Added dedicated HRM & Org workspace view (`view_hrm.html`), table partials (`departments_table`, `employees_table`, `attendance_table`), form submission handlers, and LNB sidebar integration `[05] HRM & Org`.
  - Extended hermetic test harness (`./bin/grove test --hermetic`) with a 12-step E2E lifecycle verifying department creation, employee onboarding, employee retrieval by ID and PocketBase user ID, attendance check-in/out, and status updating in ~560µs with 100% balanced ledger.
- **Enterprise UI Framework & Navigation Overhaul (`gateway/web/templates`, `gateway/handler`, `gateway/router`)**:
  - Replaced single-column vertical tile dashboard with a full Enterprise Shell featuring a persistent top GNB, 220px left navigation sidebar (LNB), and dynamic `#workspace` viewport.
  - Implemented 5 dedicated modular workspace views (`view_overview.html`, `view_crm.html`, `view_logistics.html`, `view_finance.html`, `view_events.html`) loaded via buildless htmx partial swaps (`hx-get="/dashboard/views/:tab"`, `hx-target="#workspace"`, `hx-push-url="true"`).
  - Designed a CSS semantic token theme system (`:root, [data-theme="dark"]` and `[data-theme="light"]`) with instant one-click toggle button and client-side `localStorage` persistence.
  - Integrated Phase 3 Finance UI panels (Standard Chart of Accounts, Payment Receipts, Vendor Payments, Expense Claim submission and one-click approval) into the dedicated Finance workspace view.
  - Added full test coverage for modular views and theme attributes in `gateway/dashboard_test.go`.
- **Chart of Accounts, AR Receipts, AP Payments & Expense Claims (`services/billing`, `gateway/handler`, `internal/db`, `internal/hermetic`)**:
  - Expanded Protobuf IDL contract (`idl/proto/billing/v1/billing.proto`) with `Account`, `PaymentReceipt`, `VendorPayment`, `ExpenseClaim` models and RPCs (`ListAccounts`, `CreateAccount`, `RecordPaymentReceipt`, `RecordVendorPayment`, `SubmitExpenseClaim`, `ApproveExpenseClaim`, `ListExpenseClaims`).
  - Implemented dual RDBMS migrations (`00008_finance_and_coa.sql` for PostgreSQL/LionSQL and MariaDB/MySQL) creating `chart_of_accounts` with 7 default seeded standard accounts (`1001` 보통예금, `1100` 외상매출금, `2100` 외상매입금, `4001` 상품매출, `5001` 매출원가, `6001` 여비교통비, `6002` 복리후생비), `payment_receipts`, `vendor_payments`, `expense_claims`, and relaxed the invoice foreign key constraint on `journal_entries` for cross-finance transaction support.
  - Added sqlc queries and implemented `FinanceRepository` across PostgreSQL/LionSQL (`internal/db/repo_postgres.go`), MariaDB/MySQL (`internal/db/repo_mariadb.go`), and in-memory hermetic registry (`internal/hermetic/registry.go`).
  - Extended `services/billing` enforcing WORM double-entry balancing laws (`db.ValidateJournalEntry`) for all receipts, payments, and approved expense claims with automatic customer outstanding balance deduction and COA account balance updates.
  - Added REST API routes in `internal/module` (`billingModule.RegisterRoutes`) and HTTP endpoints in `gateway/handler/finance.go` (`GET/POST /api/finance/accounts`, `POST /api/finance/receipts`, `POST /api/finance/payments`, `GET/POST /api/finance/expenses`, `POST /api/finance/expenses/:id/approve`).
  - Extended hermetic test harness (`./bin/grove test --hermetic`) with an 11-step E2E lifecycle validating AR payment receipt with customer balance deduction, AP vendor disbursement, and expense claim approval double-entry balanced journal entry in ~438µs.
- **Multi-Warehouse Master, Safety Stock Alerts & Restock Flow (`services/inventory`, `gateway`, `internal/db`, `internal/hermetic`)**:
  - Expanded Protobuf IDL contract (`idl/proto/inventory/v1/inventory.proto`) with `Warehouse` master entity, `warehouse_id`, `safety_stock_threshold`, `is_low_stock` indicators, `Restock`, `TransferStock`, and `ListWarehouses/CreateWarehouse` RPCs.
  - Implemented dual RDBMS migrations (`00007_warehouses_and_safety_stock.sql` for PostgreSQL/LionSQL and MariaDB/MySQL) adding `warehouses` table, `warehouse_id`, and `safety_stock_threshold` columns to `inventories` and `inventory_transactions`.
  - Added sqlc queries for warehouses and atomic upsert inventory restocking across PostgreSQL and MariaDB dialects.
  - Upgraded `services/inventory` with multi-warehouse CRUD, warehouse-tagged transaction audit logs, and automatic outbox publication of `inventory.low_stock` event when available stock falls below safety threshold.
  - Extended `internal/bridge` (`InventoryBridge`) and `internal/module` (`inventoryModule`) with local and remote Kitex RPC dispatch and REST route registration (`GET /api/inventory/:id`, `POST /api/inventory/:id/restock`, `GET/POST /api/warehouses`).
  - Upgraded Mission Control Dashboard `[INV.04]` panel with dynamic `[WARNING: REORDER NEEDED]` badge for low stock items and inline `[+50 Restock]` one-click htmx button (`POST /dashboard/inventory/:id/restock`).
  - Extended hermetic test harness (`./bin/grove test --hermetic`) with a 10-step E2E lifecycle verifying multi-warehouse registration, low stock threshold trigger on deduction, and one-click restock replenishment in ~318µs with 100% balanced ledger.
- **LionSQL Database Driver Support (`internal/db`, `cmd/grove`)**:
  - Added `DriverLionSQL` ("lionsql") operating in PostgreSQL wire protocol mode, sharing PostgreSQL embedded goose DDL migrations (`migrations/postgres`), pgx/v5 connection pooling, and sqlc repository implementation with PostgreSQL (analogous to the MariaDB and MySQL pair).
  - Introduced driver dialect compatibility helpers `IsPostgresCompatible` and `IsMySQLCompatible` across migration and repository factories.
  - Optimized `pgRouter.readQueries` to pre-instantiate replica query pointers, eliminating dynamic heap allocations on read paths.
  - Enhanced unique violation detection with defensive error wrapping and string matching across PostgreSQL and LionSQL engines.
  - Enabled `--driver=lionsql` CLI flag support for `grove run`, `grove db migrate`, and `grove db seed` with automatic environment fallback to `LIONSQL_DSN`.
- **CRM & B2B Customer Master and Credit Control (`services/customer`, `gateway`, `internal/db`, `internal/hermetic`)**:
  - Expanded Protobuf IDL contract (`idl/proto/customer/v1/customer.proto`) with Tax ID, tier, credit limit, outstanding balance, payment terms, and credit check RPCs (`CheckCreditLimit`, `AdjustBalance`).
  - Implemented dual RDBMS migrations (`00006_customers_and_credit.sql` for PostgreSQL and MariaDB) and sqlc queries with full multi-pool repository integration.
  - Implemented `services/customer` with ULID IDs (`cust_...`), Rueidis L1 CSC caching, singleflight stampede suppression, and in-memory hermetic repository.
  - Extended `internal/bridge` with `CustomerBridge` supporting both 0ms in-memory dispatch and distributed Kitex Netpoll RPC.
  - Integrated customer credit enforcement into order creation (`OrderHandler.CreateOrder`): verifies `outstanding_balance + order_amount <= credit_limit` and rejects with `400 Credit Limit Exceeded` when exceeded.
  - Integrated customer balance adjustment into order fulfillment consumer (`OrderFulfillmentConsumer`) and distributed Saga compensation reversal.
  - Added Web Mission Control Dashboard panel `[CRM.07] B2B Customers & Credit Limit Master` with htmx customer registration and 5s polling.
  - Extended hermetic test harness (`./bin/grove test --hermetic`) with a 9-step E2E lifecycle verifying B2B credit approval, invoice balance increase, cancellation reversal, and credit limit breach refusal in < 1ms (~668µs).

### Fixed
- **Order fulfillment under load (`internal/event`, `services/inventory`, `gateway/handler`)**:
  - Dashboard orders now fail when stock reservation fails and release the reservation if order persistence fails (previously the reserve result was ignored).
  - `DeductStock` is idempotent per order: an existing `OUTBOX` style `OUTBOUND` transaction for the order is detected under the item lock, so redelivered events can no longer consume another order's reservation. Previously about 9% of orders under load never produced an invoice.
  - Inventory transactions now record the order ID as `reference_id`, use ULID identifiers instead of nanosecond timestamps, and surface write failures in logs.
  - Fulfillment consumer redelivery is bounded: `MaxDeliver(5)`, exponential `NakWithDelay`, `Term` on exhaustion, `AckWait` 30s and `max_ack_pending` 256; existing durable consumers are reconciled at startup. Fixes a poison-pill backlog that blocked all newer events.
  - Load benchmark counts only confirmed order dispatches.

### Changed
- **Branding, Official Domain, GitHub URL & License Attribution Standards (`README.md`, `LICENSE`, `NOTICE`, `GEMINI.md`, `GEMINI.ko.md`, `gateway/web/templates/layout.html`, `internal/i18n`, `cmd/grove/main.go`, `gateway/handler/swagger.go`)**:
  - Rebranded platform name to **GroveERP** and linked official web domain `https://groveerp.com` across Web UI, i18n locales, OpenAPI Swagger UI, and CLI banners.
  - Renamed official GitHub repository to `https://github.com/MaroShim/GroveERP`.
  - Added canonical `NOTICE` file documenting copyright and licenses for core third-party open-source components (CloudWeGo, htmx, Uber Zap, NATS, pgx, rueidis, OpenTelemetry, ULID).
  - Aligned `LICENSE` and `README.md` copyright statements with LionSQL institutional standards under `Copyright (c) 2024-2026 Maro Shim and GroveERP Authors. All rights reserved.` and GPL-3.0-or-later.
- **OpenAPI 3.0 Specification & Swagger UI (`gateway/handler/swagger.go`, `gateway/swagger_test.go`)**:
  - Added `POST /api/orders/{id}/cancel` Saga compensation endpoint to OpenAPI 3.0 specification with `BearerAuth` security requirement, path parameters, cancellation reason payload, and HTTP 200/400/401/403/404 responses.
  - Updated `schemas.Order` with status enum values (`PENDING`, `CONFIRMED`, `CANCELLED`) and `updated_at` timestamp.
  - Updated Swagger integration tests to assert the presence of `/api/orders/{id}/cancel`.
- **Engineering Guidelines & Testing Pyramid (`GEMINI.md`)**:
  - Formally codified Rule 12 into a 2-stage testing pyramid: Stage 1 development fast-feedback loop (`grove test --hermetic` / `make test-hermetic` running in ~170µs without Docker infrastructure) and Stage 2 pre-commit verification pipeline (`go build` ➔ `go test -v -race ./...` ➔ Conventional Commit).
  - Mandated that all new ERP domain entities, business logic, and ledger invariants must be accompanied by corresponding test scenarios in `internal/hermetic/registry.go` and `internal/hermetic/harness.go`.
  - Added `internal/hermetic` to directory convention and CLI workflow documentation.

### Added
- **Rueidis Client-Side Caching (CSC) & Data Locality (`internal/cache`, `services/product`, `services/inventory`, `gateway`)**:
  - Implemented extreme data locality engine using Rueidis Client-Side Caching (CSC) with Valkey RESP3 Invalidation sync across nodes, reducing cache lookup latency from ~2ms (network) to ~100ns (in-process RAM).
  - Integrated `golang.org/x/sync/singleflight` into `Cache.GetOrCompute` to prevent cache stampede during cold cache or cluster invalidation bursts.
  - Implemented version-tagged caching (`product:list:...:v<version>`) for complex query lists with atomic cluster-wide invalidation upon mutations (`CreateProduct`).
  - Added in-memory hermetic cache (`MemoryCache`) with full metrics and singleflight support for fast zero-infrastructure testing.
  - Exposed live L1 CSC Locality metrics (`L1 CSC Locality` hit ratio and `Zero-Network Hits`) in the Web Mission Control Dashboard `[SYS.01]` topology panel with 5s htmx polling.
- **RDBMS Read Replica Routing & Multi-Pool Failover (`internal/db`, `cmd/grove`)**:
  - Implemented multi-pool connection routers (`pgRouter` and `mariadbRouter`) supporting round-robin read load balancing across multiple read replicas (`READ_REPLICA_DSNS` / `READ_REPLICA_URLS`).
  - Strict CQRS routing: read queries (`Get`, `List`) route to read replicas, while transaction writes (`Create`, `Update`, Outbox commits) are strictly confined to the primary master.
  - Automatic failover: if read replica health checks fail, queries gracefully degrade to the primary master pool without impacting service availability.
- **Dead Letter Queue (DLQ) & Delayed Auto-Replay Operations Guide (`doc/DEAD_LETTER_QUEUE.md`, `doc/API_REFERENCE.md`, `doc/EVENT_STREAMING_NATS.md`, `README.md`)**:
  - Authored comprehensive operational and architectural specification in `doc/DEAD_LETTER_QUEUE.md` detailing the 3-tiered retry pipeline, error classification heuristics, NATS JetStream stream/KV topology, CLI commands, REST API contracts, Swagger UI playground, and Web Mission Control Dashboard.
  - Documented complete operational runbooks and remediation workflows for transient infrastructure outages, poison-pill format errors, and bulk message inspection.
  - Updated `doc/API_REFERENCE.md` with Section 6 covering all DLQ REST endpoints and RBAC requirements.
  - Updated `doc/EVENT_STREAMING_NATS.md` with cross-references to the DLQ architecture and `README.md` with CLI cheat sheet and documentation links.
- **Dead Letter Queue (DLQ) REST API & Mission Control Dashboard UI (`gateway`, `cmd/grove`)**:
  - Implemented secure REST API endpoints (`GET /api/events/dlq`, `GET /api/events/dlq/:id`, `POST /api/events/dlq/:id/replay`, `DELETE /api/events/dlq`) with role-based access control (Operator role for replay, Admin role for purge).
  - Registered DLQ endpoints and schemas (`DeadLetterRecord`) in OpenAPI 3.0 specification (`/swagger`) and Swagger UI.
  - Implemented interactive Web Mission Control Dashboard panel `[DLQ.06]` with real-time 5s polling, status badge indicators (`PENDING_RETRY`, `FROZEN_MANUAL`, `REPLAYED`), error message inspection, and htmx actions for instant replay and purge.
  - Added live header DLQ status badge (`[DLQ: N ALERT]` / `[DLQ: 0 CLEAN]`) with 5s polling across all dashboard pages.
  - Fixed prefix exemption logic in `gateway/middleware/auth.go` to require exact match for root path (`/`), preventing inadvertent auth bypass on `/api` routes.
  - Added full unit and E2E test coverage in `gateway/dlq_test.go` and `gateway/swagger_test.go`.
- **NATS JetStream Dead Letter Queue (DLQ) & Delayed Auto-Replayer (`internal/event`, `cmd/grove`, `internal/hermetic`)**:
  - Implemented resilient 3-tiered retry pipeline: sub-second exponential backoff (attempts 1-4), delayed auto-replay for transient failures (attempts 5-7), and permanent isolation (`FROZEN_MANUAL`) in `GROVE_EVENTS_DLQ` stream with JetStream KeyValue backing.
  - Implemented error classification engine (`IsPermanentError`) segregating transient infrastructure faults (timeouts, deadlocks, connection refused) from deterministic schema/decoding errors.
  - Implemented background `AutoReplayer` daemon with exponential delayed retry scheduling and max retry bounds.
  - Added CLI management suite `grove events dlq <list|show|replay|purge>` for auditing, inspecting, and re-injecting isolated messages.
  - Extended Hermetic test harness with Step 8 validating DLQ isolation and auto-replay in microseconds (~522µs).
- **Dual Storage MariaDB Parity & OpenTelemetry Tracing (`cmd/grove`, `gateway`, `services/billing`)**:
  - Validated 100% feature parity on MariaDB (`DB_DRIVER=mariadb`): goose migrations (v4 applied), idempotent seeder, live order dispatch, NATS JetStream event-driven fulfillment, stock deduction, and Saga compensation restoration.
  - Added 12-factor environment variable support (`DB_DRIVER`, `DB_DSN`) across `grove run`, `grove db`, `grove dev seed`, and web mission control dashboard.
  - Improved `CancelOrder` compensation resolution to dynamically inspect invoice fulfillment status and accurately invoke `RestoreStock` on deducted inventory.
  - Enabled OpenTelemetry distributed tracing (`--enable-tracer`) with OTLP export to Jaeger (`:16686`), verifying end-to-end trace span collection across HTTP endpoints.
- **Saga Compensation Orchestrator & Order Cancellation (`services/order`, `services/inventory`, `services/billing`, `gateway`)**:
  - Implemented end-to-end Saga compensation pipeline: order status transition (`PENDING` or `CONFIRMED` to `CANCELLED`), inventory restoration, accounting reversal posting, and `order.cancelled` outbox event publishing.
  - Extended Protobuf SSOT contracts (`order.proto`, `inventory.proto`, `billing.proto`) with `CancelOrder`, `RestoreStock`, and `CreateReversal` stubs across Kitex Netpoll and gRPC.
  - Added `RestoreInventory` SQL queries and `InventoryRepository.Restore` implementations across PostgreSQL (`pgx/v5`), MariaDB (`database/sql`), and in-memory Hermetic registry.
  - Integrated compensation orchestration into Hertz API Gateway (`POST /api/orders/:id/cancel` and `POST /dashboard/orders/:id/cancel`) and web mission control dashboard with interactive htmx cancel button and `CANCELLED` badge styling.
  - Extended Hermetic test harness (`internal/hermetic/harness.go`) with Step 7 validating full transactional lifecycle (catalog lookup -> reserve -> order -> outbox -> fulfillment -> ledger -> cancellation -> stock restoration -> reversal balancing) in ~216µs.
- **Ledger Immutability (WORM) & Strict Balancing Laws (`services/billing`, `internal/db`)**:
  - Implemented DB-level triggers in goose migration `00004_immutable_ledger.sql` for PostgreSQL and MariaDB, strictly rejecting all `UPDATE` and `DELETE` operations on `journal_entries` and `journal_lines` to ensure Write Once, Read Many (WORM) audit integrity.
  - Added centralized `db.ValidateJournalEntry` SSOT validator enforcing double-entry invariants (`DebitSum == CreditSum == TotalAmount`, minimum 2 lines, non-negative amounts, purely debit or credit per line) across PostgreSQL, MariaDB, and in-memory Hermetic repositories.
  - Implemented `CreateReversalJournalEntry` in `services/billing` providing the canonical mechanism for accounting corrections by swapping debit and credit amounts instead of modifying past entries.
  - Added unit and integration tests verifying error rejection (`ErrUnbalancedJournalEntry`, `ErrInvalidJournalEntry`), net-zero balance on reversal entries, and database-level trigger blocking.
- **Hermetic In-Memory E2E Test Suite (`grove test --hermetic`, `internal/hermetic`)**:
  - Implemented completely isolated, thread-safe in-memory repository registry (`MemoryRegistry`) implementing `db.RepositoryRegistry` across all domain entities without requiring external Docker containers (Postgres, MariaDB, Valkey, NATS).
  - Built automated E2E transaction lifecycle runner validating product lookup, stock reservation, atomic order/outbox creation, event dispatching, stock deduction, and double-entry balanced accounting ledger in microseconds (~163µs, < 1.0s target).
  - Added CLI command `grove test --hermetic` and Makefile target `make test-hermetic` enabling hermetic regression testing in CI and offline environments.
- **Outbox Concurrency Safety & Partial Indexing (`internal/db`, `internal/event`)**:
  - Applied `FOR UPDATE SKIP LOCKED` to `ListPendingOutboxEvents` across PostgreSQL (`pgx/v5`) and MariaDB (`database/sql`) queries, eliminating duplicate event extraction when running multiple dispatcher instances.
  - Added goose migration `00003_outbox_partial_index.sql` creating partial index on PostgreSQL (`idx_outbox_events_pending ... WHERE status = 'PENDING'`) and composite index on MariaDB (`status, created_at`) for high-volume pending event queries.
  - Added concurrent multi-instance verification test `TestOutboxDispatcher_ConcurrentMultiInstance` ensuring zero duplicate locks or pending leaks across parallel dispatchers.
- **High-Throughput Outbox Pipelining & NATS Worker Pool (`internal/event`)**:
  - Implemented pipelined asynchronous publishing (`js.PublishMsgAsync` + `future.Ok()`) in `OutboxDispatcher` with adaptive polling loop, larger default batch size (50 ➔ 200), and shorter interval (500ms ➔ 100ms).
  - Implemented concurrent worker pool (default 16 workers, `WithWorkerCount`) in `OrderFulfillmentConsumer` reading from a bounded buffer channel, eliminating single-threaded serialization bottleneck.
  - Verified live load benchmark: reduced post-load backlog drain latency from ~30s+ down to ~305ms (100x improvement) with zero dropped events and 100% order-to-invoice parity.
- **Measured Load Benchmark (`grove bench --concurrency`, `internal/benchmark/load.go`)**:
  - Added concurrent load mode (`--concurrency N --duration T --drain-timeout D`) reporting measured TPS, min/mean/p50/p95/p99/max latency, and failure counts instead of formula-based estimates.
  - Added backlog drain measurement: time from load end until the last accepted order appears in the ledger.
  - Bounded worker count (max 1024) and latency sample buffers; hermetic tests via `httptest`.
- **Direct Hertz Ingress & Traefik Profile Isolation (`deploy/docker`, `cmd/grove`)**:
  - Relegated Traefik to an optional `profiles: ["ingress"]` in `deploy/docker/docker-compose.yml`, eliminating local port 80 conflicts and permission barriers on macOS/Linux.
  - Updated `grove dev up` to run 7 core containers by default, with `--ingress` flag support for optional edge router testing.
  - Enabled direct Hertz Gateway HTTP ingress on `:8080` for dashboard, REST API, Swagger, and health endpoints with zero proxy overhead.
  - Added unit test suite `internal/deploy/dev_test.go` and verified root Traefik tag resolution in `internal/registry`.
- **Live Infrastructure Verification & Global Order Listing (`services/order`, `internal/db`)**:
  - Completed live smoke verification across 7 core containers (Postgres, MariaDB, Valkey, NATS, Consul, PocketBase, Jaeger) with 100% health pass in `grove doctor`.
  - Added `ListRecent` to `OrderRepository` across PostgreSQL and MariaDB drivers, enabling the web mission control dashboard to render all recent orders across customers.
  - Executed live end-to-end transaction test: order creation ➔ outbox event dispatch ➔ NATS JetStream ➔ stock deduction & balanced double-entry accounting ledger generation.
- **End-to-End Latency Benchmark Runner & Documentation (`grove bench`, `doc/BENCHMARK.md`)**:
  - Implemented `internal/benchmark/bench.go` and CLI commands `grove bench` and `grove dev bench` measuring microsecond/millisecond latencies across gateway probes, catalog lookups, atomic order transactions, and asynchronous NATS ledger settlement.
  - Recorded official benchmark scorecard and 48-bit monotonic ULID timing breakdown in `doc/BENCHMARK.md` establishing sub-300ms total transaction settlement.

### Planned
- **Phase 2A (Subtractions)**: Gateway internal auth (PocketBase retirement).
- **Phase 2B (Hardening)**: Saga order cancellation & reversal accounting journal, WORM immutable ledger, hermetic in-memory test harness (`grove test --hermetic`).

---

## [0.4.0] - 2026-10-03

### Added
- **Engineering Context & Handover Knowledge Base (`notes/`)**:
  - Established persistent engineering context and handover knowledge base in `notes/` following SQLion handover standards:
    - `notes/README.md`: Directory overview and quick onboarding guide for new machines and AI agents.
    - `notes/ENGINEERING_CONTEXT.md`: Comprehensive rationale for architectural choices (single binary, hybrid bridge, CloudWeGo, single go.mod, Dual SSOT, monotonic ULID) and negative knowledge from rejected alternatives.
    - `notes/PITFALLS_AND_TRICKS.md`: Practical engineering landmines, sandbox network isolation workarounds, Protobuf IDL synchronization, and double-entry balancing invariants.
    - `notes/REFACTORING_AND_ROADMAP.md`: Handover history, pre-domain inspection checklists, and Milestone 2 domain feature candidates.
- **Strategic Roadmap & Execution Checklist Separation (`ROADMAP.md`, `TODO.md`)**:
  - Authored root [`ROADMAP.md`](ROADMAP.md) detailing high-level architectural vision, Subtractions (UDS IPC, in-house Auth, direct ingress) and Additions (Saga compensation, WORM immutable ledger, hermetic test harness), and 4-milestone roadmap.
  - Reorganized root [`TODO.md`](TODO.md) into a clean, developer-centric actionable checklist format (`- [ ]`, `- [x]`) broken down into Phase 2A (Subtractions), Phase 2B (Hardening), Phase 2C (Verification), and Phase 3 (Domain Enrichment).
  - Consolidated `doc/ROADMAP.md` into the root [`ROADMAP.md`](ROADMAP.md) as a single source of truth (SSOT), integrating enterprise domain modules (multi-currency, batch import, safety stock) and cloud-native scaling (multi-tenant RLS, Kafka CDC, ClickHouse BI cubes).
  - Configured `doc/ROADMAP.md` and `README.md` to redirect directly to the consolidated root roadmap.

### Changed
- **Legacy Reference Standardization (`MS2`)**:
  - Standardized all legacy project references across documentation, notes, and ADRs to `MS2` (the foundational origin project), clarifying that `MS2-mac` and `MS2-byte` were exploratory branches.
- **Documentation Verification Rules**:
  - Documented explicit exemption in `notes/ENGINEERING_CONTEXT.md` that pure documentation (`.md`) edits without code or configuration changes bypass the 3-step build and test pipeline.

---

## [0.3.0] - 2026-09-23

### Added
- **Live Inventory Stock Levels & Double-Entry Accounting Ledger Panels (`gateway/web`)**:
  - `[INV.04] Live Inventory Stock Levels`: Real-time stock visibility panel with item ID, total stock, reserved, and available quantities powered by Rueidis CSC L1 caching and 5-second htmx polling.
  - `[ACC.05] Double-Entry Accounting Ledger`: Real-time financial ledger panel visualizing balanced debit (`1100 Accounts Receivable Dr`) and credit (`4100 Sales Revenue Cr`) journal entries for complete audit transparency.
  - Added `ListInventory` to `InventoryBridge` and `InventoryRepository` with PostgreSQL and MariaDB bulk queries.
  - Added `ListInvoices` to `BillingBridge` and `BillingRepository` for audit and ledger entry visualization.
  - Registered `/dashboard/inventory` and `/dashboard/ledger` htmx polling endpoints.
- **One-Click Demo Data Seeder CLI (`grove dev seed` / `grove db seed`)**:
  - Implemented `internal/db/seeder.go` providing idempotent injection of enterprise hardware catalog items (MacBook Pro 16, Dell 4K, Keychron, MX Master, Aeron Chair).
  - Seeded baseline inventory levels (30~150 units per item) and a genesis sales order with balanced double-entry accounting lines (`1100 Accounts Receivable Dr` / `4100 Sales Revenue Cr`).
  - Added CLI flags `--driver=postgres|mariadb` and `--dsn=...` with automatic local development fallback.
- **Self-Diagnostic Health Verification Engine (`grove doctor`, Rule 28)**:
  - Implemented `internal/doctor/doctor.go` with automated probes across Go 1.22+ runtime, Docker daemon, Protobuf (`protoc`), Kitex RPC generator, and Buf toolchains.
  - Added live port probing across 9 core infrastructure endpoints (`:8080`, `:5432`, `:3306`, `:6379`, `:4222`, `:8500`, `:8090`, `:16686`, `:4317`).
- **Multi-Call Binary Architecture Documentation (`doc/MULTI_CALL_BINARY_PATTERN.md`)**:
  - Authored comprehensive architectural guide and lessons learned on the single multi-call binary pattern vs multiple binary fragmentation.
- **Official System Architecture Suite (`doc/`) & Open-Source Licensing (`README.md`, `LICENSE`)**:
  - Authored official `README.md` and `LICENSE` (GNU General Public License v3.0).
  - Established 10-document system architecture suite in `doc/`: `ADR.md` (15 ADRs), `ARCHITECTURE.md`, `OPERATIONS.md`, `API_REFERENCE.md`, `DATA_DICTIONARY.md`, `SECURITY.md`, `HIGH_AVAILABILITY.md`, and `TROUBLESHOOTING.md`.

---

## [0.2.0] - 2026-09-16

### Added
- **High-Throughput Microservice Engineering (Rule 13)**:
  - **Monotonic ULID Standard (`internal/id`)**: Monotonically increasing ULID identifiers (`ord_`, `inv_`, `evt_`, `je_`, `jl_`, `req_`) replacing random UUIDs to eliminate RDBMS B-Tree index fragmentation and enable chronological sorting.
  - **Single Atomic Transaction (`CreateWithOutbox`)**: Consolidated order creation and Transactional Outbox event generation into a single atomic `BEGIN ... COMMIT` database transaction.
  - **Multi-Row Batch Outbox Dispatch**: Implemented bulk SQL updates (`UPDATE outbox_events SET status = 'PUBLISHED' WHERE id = ANY(...)`) in `OutboxDispatcher` to prevent N+1 query overhead.
  - **Non-Blocking Distributed Lock Polling**: Replaced blocking `time.Sleep` with non-blocking timers responsive to `ctx.Done()` during Valkey lock contention.
  - **Sliding-Window Metrics Caching**: Placed in-memory cache (`sync.RWMutex` with 3-second TTL) in dashboard status handler to eliminate database load from continuous 5-second htmx polling.
  - **Structured Logging Standard (`internal/logger`)**: Standardized on Uber Zap with `logger.WithContext(ctx)` for automatic `trace_id` and `span_id` correlation without memory allocations.
  - **Rueidis CSC L1 Cache Integration**: Connected Client-Side Caching (0ms RAM lookup) to inventory and product services for sub-millisecond stock and catalog queries.
  - **Bytedance Sonic SIMD JSON Serialization**: Standardized REST response serialization and NATS JetStream event payload encoding on Sonic SIMD JSON.

---

## [0.1.0] - 2026-09-15

### Added
- **Core Architecture & Hybrid Bridge Pattern**:
  - `internal/bridge`: Dual-mode runtime switching between 0ms In-Memory method dispatch (`--mode=monolith`) and Kitex Netpoll RPC dispatch (`--mode=microservice`) with zero business logic changes.
  - `cmd/grove`: Unified CLI entrypoint for `run`, `deploy`, `dev`, `db`, and `idl`.
- **Infrastructure & Orchestration**:
  - `deploy/docker/docker-compose.yml`: 8-container local infrastructure stack (PostgreSQL, MariaDB, Valkey, NATS JetStream, Consul, Traefik, PocketBase, Jaeger).
  - `deploy/nomad/`: HashiCorp Nomad HCL job specifications for monolith and microservices topologies.
  - `.github/workflows/ci.yml`: Automated CI/CD pipeline verifying Go compile, CLI smoke tests, `go test -v -race`, and Docker container build.
  - `Dockerfile`: Multi-stage Alpine build producing pure static binaries (`CGO_ENABLED=0`) running under non-root UID 10001.
- **Data & Persistence**:
  - `internal/db`: Dual-engine database abstraction supporting PostgreSQL (`jackc/pgx/v5`) and MariaDB (`go-sql-driver/mysql`) via `sqlc` compile-time type-safe queries.
  - Embedded migrations: Pre-packaged DDL schemas using `pressly/goose/v3` with `//go:embed`.
  - Double-entry accounting ledger (`journal_entries`, `journal_lines`) and immutable inventory transaction audit ledger.
- **Protobuf Single Source of Truth (SSOT)**:
  - `idl/proto/`: Domain definitions for `product`, `order`, `inventory`, `billing`, and `customer`.
  - Simultaneous code generation of Kitex Netpoll RPC stubs and standard `grpc-go` stubs via `grove idl gen`.
- **Event Streaming & Concurrency**:
  - `internal/event`: Transactional Outbox dispatcher and NATS JetStream asynchronous fulfillment consumer.
  - `internal/cache`: Valkey distributed mutex locks (`lock:inventory:item:*`) and Rueidis Client-Side Caching.
  - `internal/ipc`: Linux zero-copy shared memory IPC (`shmipc-go`) with graceful Darwin/macOS UDS fallback.
- **API Gateway & Web Dashboard**:
  - `gateway`: CloudWeGo Hertz REST API Gateway with Sonic SIMD JSON acceleration.
  - `gateway/handler/swagger.go`: Embedded interactive OpenAPI 3.0.3 / Swagger UI at `/swagger`.
  - `gateway/web`: Pure HTML5 + htmx server-driven management dashboard with VS Code dark and light themes.
  - `services/auth`: PocketBase isolated IdP integration, cookie/bearer JWT authentication, and 3-tier RBAC (`admin`, `operator`, `viewer`) with in-process testing fallback.
  - `internal/tracer`: OpenTelemetry OTLP gRPC distributed tracing integration with Jaeger All-in-One.
