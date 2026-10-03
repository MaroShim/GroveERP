# Changelog

All notable changes to Grove are documented in this file.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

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
- **Official Project Documentation & Open-Source Licensing (`README.md`, `LICENSE`)**:
  - Authored comprehensive official `README.md` including ASCII hybrid bridge topology, 3-minute quickstart guide, 15-port local infrastructure matrix, and CLI workflow reference.
  - Added official Apache License 2.0 (`LICENSE`).
- **Engineering Context & Handover Knowledge Base (`notes/`)**:
  - Created `notes/README.md`, `notes/ENGINEERING_CONTEXT.md`, `notes/PITFALLS_AND_TRICKS.md`, and `notes/REFACTORING_AND_ROADMAP.md` following SQLion handover standards.
  - Documented core invariants (Multi-call binary, Hybrid bridge, Single go.mod, CloudWeGo, Dual SSOT, Monotonic ULID), negative knowledge (discarded multiple binaries, MsgPack caching), code landmines (sandbox loopback isolation, Protobuf SSOT), pre-domain inspection checklist, and Milestone 2 domain backlog.
- **Strategic Roadmap & Execution Checklist Separation & Consolidation (`ROADMAP.md`, `TODO.md`)**:
  - Consolidated `doc/ROADMAP.md` into root [`ROADMAP.md`](ROADMAP.md) as a comprehensive single source of truth (SSOT), integrating enterprise domain modules (multi-currency, batch import, safety stock) and cloud-native scaling (multi-tenant RLS, Kafka CDC, ClickHouse BI cubes).
  - Configured `doc/ROADMAP.md` and `README.md` to redirect directly to the consolidated root roadmap.
  - Reorganized root [`TODO.md`](TODO.md) into a clean, developer-centric actionable checklist format (`- [ ]`, `- [x]`) broken down into Phase 2A (Subtractions), Phase 2B (Hardening), Phase 2C (Verification), and Phase 3 (Domain Enrichment).
- **Legacy Reference Standardization (`MS2`)**:
  - Unified all legacy project references across `notes/` and `doc/` to `MS2` (the foundational origin project), clarifying that `MS2-mac` and `MS2-byte` were exploratory branches.




  - `doc/ADR.md`: 15 Architecture Decision Records covering Hybrid Bridge (0ms vs RPC), CloudWeGo (Hertz & Kitex), Dual Storage (PostgreSQL & MariaDB), Protobuf SSOT, PocketBase IdP, Transactional Outbox, NATS JetStream, Rueidis CSC, Valkey Lock, shmipc-go IPC, and htmx UI.
  - `doc/ARCHITECTURE.md`: Complete system architecture specification, ASCII topology diagrams, 5-step order transaction flow, and technology stack inventory.
  - `doc/MULTI_CALL_BINARY_PATTERN.md`: Architecture guide and historical lessons learned on the single multi-call binary pattern vs multiple binary fragmentation.
  - `doc/OPERATIONS.md`: 15-port mapping matrix, Docker Compose local infra (`grove dev`), database migrations, Nomad cluster deployment, and self-diagnostics (`grove doctor`).

  - `doc/API_REFERENCE.md`: REST API specification, OpenAPI 3.0.3 paths, Swagger UI integration, and JWT RBAC security matrix.
  - `doc/DATA_DICTIONARY.md`: Full relational schema data dictionary for `products`, `orders`, `order_items`, `outbox_events`, `inventory_transactions`, and double-entry accounting ledger (`journal_entries`, `journal_lines`).
  - `doc/SECURITY.md`: Defense-in-depth model, PocketBase IdP isolation, non-root container security (`appuser:appgroup`), and threat mitigations.
  - `doc/HIGH_AVAILABILITY.md`: Fault isolation philosophy, 4-tier layered timeout hierarchy, NATS/Valkey failure degradation, and RTO/RPO targets.
  - `doc/ROADMAP.md`: Multi-milestone evolution roadmap from core backbone to enterprise multi-tenant cloud ERP.
  - `doc/TROUBLESHOOTING.md`: Actionable diagnostic playbooks for port conflicts, migration stalls, outbox backpressure, and auth failures.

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

---

## [0.1.0] - 2026-09-15 (Milestone 1)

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
