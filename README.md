# GroveERP

[![CI Pipeline](https://github.com/MaroShim/GroveERP/actions/workflows/ci.yml/badge.svg)](https://github.com/MaroShim/GroveERP/actions)
[![Go Version](https://img.shields.io/badge/Go-1.26%2B-00ADD8.svg?logo=go&logoColor=white)](go.mod)
[![License: GPL-3.0](https://img.shields.io/badge/License-GPL--3.0-green.svg)](LICENSE)
[![Architecture](https://img.shields.io/badge/Architecture-Hybrid%20Bridge%20(0ms%20%7C%20Kitex)-blueviolet)](doc/HYBRID_BRIDGE_ARCHITECTURE.ko.md)
[![Throughput](https://img.shields.io/badge/Throughput-3%2C018%20TPS%20(P50%2018ms)-success)](doc/BENCHMARK.md)
[![Hermetic E2E](https://img.shields.io/badge/E2E%20Latency-%3C%201ms%20Hermetic-brightgreen)](doc/HERMETIC_TESTING_GUIDE.ko.md)
[![Website](https://img.shields.io/badge/Website-groveerp.com-1b5e20)](https://groveerp.com)

> **한국어**: [README.ko.md](README.ko.md)  
> **Website**: [groveerp.com](https://groveerp.com) | **GitHub**: [github.com/MaroShim/GroveERP](https://github.com/MaroShim/GroveERP)  
> **Motto**: Grow services together  
> **Core Philosophy**: Develop as a Monolith, Deploy as Microservices (Hybrid Bridge Pattern)

GroveERP is a high-performance, cloud-native hybrid microservice ERP platform written in Go. It combines the Bytedance CloudWeGo stack (Hertz, Kitex, Netpoll, Sonic) with HashiCorp infrastructure (Nomad, Consul) to achieve sub-millisecond transaction throughput while maintaining the developer ergonomics of a unified monolith.

---

## Architectural Philosophy

```
+---------------------------------------------------------------------------------+
|                                 Grove Gateway                                   |
|               Traefik Ingress  -->  Hertz (Netpoll I/O + Sonic JSON)            |
|               htmx Server-Driven Web UI & OpenAPI 3.0 Interactive Swagger       |
+---------------------------------------------------------------------------------+
                                         |
                       Hybrid Bridge Registry [INVARIANT:SingleGoModMonorepo]
             [APP_MODE=monolith]                 [APP_MODE=microservice]
                      |                                     |
       In-Memory Function Calls (0ms)              Kitex Netpoll RPC (TCP/UDS)
                      |                                     |
+---------------------------------------------------------------------------------+
|                               Domain Services & Modules                         |
|   Product Catalog  |  Inventory & Lock  |  Order & Outbox  |  Billing | Customer |
+---------------------------------------------------------------------------------+
           |                        |                    |         |         |
     Rueidis CSC L1           Valkey DistLock      Transactional Double  Credit Limit
     (~100ns RAM Hit)      (lock:inventory:item)       Outbox    Ledger    Control
           |                        |                    |         |         |
           +------------------------+--------------------+---------+---------+
                                         |
+---------------------------------------------------------------------------------+
|                        Persistence & Streaming Infrastructure                   |
|       Dual SSOT: PostgreSQL 16 / LionSQL (pgx/v5) | MariaDB 11 (Dual Engine)    |
|       Read Replica CQRS Routing & Circuit-Broken Master Fallback                  |
|       Event Broker: NATS JetStream & 3-Tiered DLQ Auto-Replayer                 |
|       Identity Provider: PocketBase Isolated IdP (Local JWT Verification)         |
|       Observability: OpenTelemetry OTLP Tracer & Jaeger APM (:16686)            |
+---------------------------------------------------------------------------------+
```

### 1. Develop as a Monolith, Deploy as Microservices
Switch between in-memory direct method dispatch (sub-microsecond) and distributed Kitex Netpoll RPC via the `--mode=monolith` or `--mode=microservice` flag (using ACID `UnitOfWork` in monolith mode and explicit Saga compensation in distributed mode).

### 2. Single-Roundtrip Atomic CTE & Transactional Outbox [INVARIANT:HighThroughputBaseline] (3,018 TPS Baseline)
Orders, line items, and outbox event records (`CreateWithOutbox`), as well as double-entry journal headers and debit/credit lines (`CreateJournal`), are persisted in a **single 1-roundtrip atomic PostgreSQL CTE (`WITH ... INSERT ... SELECT`)**. Combined with Rueidis L1 RAM Write-Through caching (~100ns), optimistic idempotency on `UNIQUE` constraints, and conditional `UPDATE ... RETURNING *` inventory reservations, Grove sustains **3,018.0 orders/sec (P50 18.08ms, Min 1.65ms)** with 100% double-entry ledger balance and zero distributed two-phase commits.

### 3. Multi-Engine Storage SSOT with sqlc & goose (PostgreSQL, LionSQL & MariaDB)
Zero ORM overhead. Type-safe SQL generation for **PostgreSQL 16 / [LionSQL](https://lionsql.com)** ([GitHub](https://github.com/MaroShim/LionSQL), `pgx/v5` PGWire & TDS) and **MariaDB 11** (`mysql`). LionSQL operates in full PostgreSQL-compatible mode sharing the same schemas, migrations, and repository pipelines. Embedded DDL migrations via `//go:embed` allow single-binary execution with automatic schema upgrades.

### 4. Buildless Server-Driven UI [INVARIANT:BuildlessFrontend]
Pure HTML5 and Go `html/template` paired with `htmx` for 5-second live polling and instantaneous partial DOM swaps. No Node.js, Webpack, or heavy JavaScript framework overhead.

---

## High-Throughput Technology Stack

| Component | Technology | Purpose |
|---|---|---|
| **API Gateway** | CloudWeGo Hertz | Multi-core Netpoll I/O multiplexing & Sonic SIMD JSON |
| **RPC Engine** | CloudWeGo Kitex | High-throughput protobuf RPC with UDS / shmipc fallback |
| **Persistence** | PostgreSQL 16 / [LionSQL](https://lionsql.com) & MariaDB 11 | Relational SSOT with multi-dialect sqlc code generation (PGWire, TDS & MySQL) |
| **Migrations** | goose (`//go:embed`) | In-binary hermetic DDL schema migration |
| **L1/L2 Caching** | Rueidis (Client-Side Caching) | 0ms in-process RAM caching for hot catalog & stock lookups |
| **Distributed Lock** | Valkey 7 (Redis Protocol) | Non-blocking item-level concurrency control |
| **Event Broker** | NATS JetStream | High-throughput distributed event streaming |
| **Identity Provider** | PocketBase (Isolated IdP) | Zero-hop JWT authentication with RBAC (`admin`, `operator`, `viewer`) |
| **APM Observability** | OpenTelemetry & Jaeger | Distributed context propagation (`trace_id`, `span_id`) |
| **Orchestration** | HashiCorp Nomad & Consul | Zero-downtime blue/green deployment & service discovery |

---

## 3-Minute Quickstart

### Prerequisites
- Go 1.26 or higher (`go.mod`: `go 1.26.6`)
- Docker & Docker Compose
- Protobuf compiler (`protoc`), `kitex`, `buf` (optional for IDL generation)

### 1. Start Local Infrastructure
Launch the 8-container local development stack (Postgres, MariaDB, Valkey, NATS, Consul, Traefik, PocketBase, Jaeger):
```bash
make dev-up
```

### 2. Run Database Migrations
Apply embedded Goose migrations to the local PostgreSQL database:
```bash
make migrate-pg
# Or for LionSQL:
# ./bin/grove db migrate --driver=lionsql
# Or for MariaDB:
# make migrate-mariadb
```

### 3. Seed Demo Data
Inject foundational enterprise hardware catalog items, initial stock levels, and a double-entry ledger entry:
```bash
./bin/grove dev seed
```

### 4. Verify System Health
Run the self-diagnostic environment verification probe:
```bash
./bin/grove doctor
```

### 5. Launch the Platform
Start the unified monolith runtime:
```bash
./bin/grove run --mode=monolith
```
Access the services:
- **Web Dashboard**: http://localhost:8080/dashboard
- **Swagger Interactive API**: http://localhost:8080/swagger
- **Jaeger Tracing UI**: http://localhost:16686
- **PocketBase Admin UI**: http://localhost:8090/_/

---

## Local Infrastructure Port Matrix

| Port | Service | Protocol | Description |
|---|---|---|---|
| `:8080` | Grove Gateway | HTTP | REST API, OpenAPI Swagger UI, and htmx Dashboard |
| `:5432` | PostgreSQL 16 | TCP | Primary ERP relational SSOT database |
| `:5433` / `:1433` | LionSQL | PGWire / TDS | Optional PostgreSQL-compatible & T-SQL high-concurrency OLTP engine |
| `:3306` | MariaDB 11 | TCP | Secondary dual-engine relational database |
| `:6379` | Valkey 7 | RESP | L1/L2 client-side cache and distributed locking |
| `:4222` | NATS JetStream | TCP | Event streaming broker and outbox dispatcher |
| `:8222` | NATS Monitoring | HTTP | NATS JetStream management and metrics UI |
| `:8500` | HashiCorp Consul | HTTP/DNS | Service registration, health checks, and discovery |
| `:8090` | PocketBase | HTTP | Isolated IdP authentication server |
| `:80` | Traefik Reverse Proxy | HTTP | Dynamic routing ingress |
| `:8082` | Traefik Dashboard | HTTP | Traefik traffic management dashboard |
| `:16686`| Jaeger UI | HTTP | Distributed trace inspection console |
| `:4317` | OTLP gRPC | gRPC | OpenTelemetry collector trace receiver |
| `:8881` | Product RPC | Kitex | Microservice mode: Product service endpoint |
| `:8882` | Inventory RPC | Kitex | Microservice mode: Inventory service endpoint |
| `:8883` | Order RPC | Kitex | Microservice mode: Order service endpoint |
| `:8884` | Billing RPC | Kitex | Microservice mode: Billing service endpoint |

---

## CLI Command Reference

```bash
# 1. System Self-Diagnostic
grove doctor

# 2. Local Infrastructure Management
grove dev up                    # Start 8-container local stack
grove dev status                # Inspect container health & port bindings
grove dev seed                  # Inject idempotent demo catalog and stock
grove dev down                  # Gracefully stop infrastructure

# 3. Database Schema Operations
grove db migrate --driver=postgres   # Apply PostgreSQL migrations
grove db migrate --driver=lionsql    # Apply migrations to LionSQL (PGWire)
grove db migrate --driver=mariadb    # Apply MariaDB migrations
grove db seed --driver=postgres      # Seed target PostgreSQL database
grove db seed --driver=lionsql       # Seed target LionSQL database

# 4. Runtime Execution Modes
grove run --mode=monolith                           # 0ms In-memory unified binary (:8080)
grove run --mode=microservice --service=gateway     # Hertz API Gateway
grove run --mode=microservice --service=product     # Kitex Product RPC server (:8881)
grove run --mode=microservice --service=inventory   # Kitex Inventory RPC server (:8882)
grove run --mode=microservice --service=order       # Kitex Order RPC server (:8883)
grove run --mode=microservice --service=billing     # Kitex Billing RPC server (:8884)

# 5. Local Daemon Lifecycle (Local Dev & Demo)
grove start                     # Start background daemon with /livez health check wait
grove status                    # Inspect daemon PID, uptime, and HTTP health
grove restart                   # Graceful restart reusing flags
grove stop                      # Clean SIGTERM shutdown with 10s SIGKILL escalation

# 6. IDL & Code Generation [INVARIANT:ProtobufSSOT]
grove idl gen                   # Generate Kitex & gRPC stubs from idl/proto/*.proto

# 7. Service Scaffolding
grove new service <name>        # Generate new domain microservice boilerplate

# 7. Cluster Deployment
grove deploy --env=prod --mode=monolith --dry-run   # Validate Nomad HCL job spec
grove deploy --env=prod --mode=monolith             # Deploy monolith job to Nomad
grove deploy --env=prod --mode=microservice         # Deploy distributed services to Nomad

# 8. Dead Letter Queue & Event Safety Net
grove events dlq list           # List trapped dead-letter records
grove events dlq show <id>      # Inspect payload and error diagnostic
grove events dlq replay <id>    # Re-publish message to original subject
grove events dlq purge          # Clean all DLQ records
```

---

## Complete Documentation Suite

Comprehensive architecture specifications, standards, and playbooks are available in the `doc/` directory:

- [End-User Dashboard Manual (Korean)](doc/USER_MANUAL.ko.md): Step-by-step web dashboard guide for daily ERP operations, PDF/CSV exports, and Day-1 setup.
- [ADR (Architecture Decision Records)](doc/ADR.md): 15 structural decision records.
- [System Architecture Specification](doc/ARCHITECTURE.md): Deep-dive topology, 5-step order backbone, and component design.
- [Multi-call Binary Pattern](doc/MULTI_CALL_BINARY_PATTERN.md): Single binary deployment architecture vs legacy multiple binary fragmentation.
- [Operations & Runbook Guide](doc/OPERATIONS.md): Container operations, port mapping, and Nomad cluster deployment.
- [Dead Letter Queue (DLQ) & Delayed Auto-Replay Guide](doc/DEAD_LETTER_QUEUE.md): 3-tier resilience pipeline, error classification, CLI/API/htmx operations, and recovery runbook.
- [REST API Reference](doc/API_REFERENCE.md): Full REST API endpoints, request/response contracts, and RBAC matrix.
- [Data Dictionary](doc/DATA_DICTIONARY.md): Complete schema documentation for dual relational engines.
- [Security & Threat Model](doc/SECURITY.md): PocketBase IdP isolation, defense-in-depth, and container hardening.
- [High Availability & Resilience](doc/HIGH_AVAILABILITY.md): 4-tier timeout hierarchy, graceful shutdown, and circuit breaking.
- [Product Roadmap](ROADMAP.md): Multi-phase evolution from core backbone to enterprise multi-tenant ERP.
- [High-Throughput Event Settlement Architecture](doc/archive/EVENT_SETTLEMENT_TUNING.md): Outbox async pipelining, adaptive polling, and NATS fulfillment worker pool.
- [Distributed Idempotency & Atomic Transactions](doc/IDEMPOTENCY_AND_TRANSACTIONS.md): 4-layer idempotency defense, `CreateWithOutbox`, and reservation theft prevention.
- [Event Streaming & NATS JetStream Operations](doc/EVENT_STREAMING_NATS.md): Subject topology, durable consumer invariants, worker pools, and CLI diagnostics.
- [Dual Database Parity & Multi-Engine SQL](doc/DUAL_DATABASE_PARITY.md): PostgreSQL/MariaDB runtime switching, sqlc multi-engine, and dialect nuances.
- [Performance & Latency Benchmark](doc/BENCHMARK.md): End-to-end transactional latency measurements and benchmark reproduction guide.
- [Troubleshooting Playbook](doc/TROUBLESHOOTING.md): Actionable remediation playbooks for common operational failures.
- [Local Lifecycle CLI Guide](doc/LOCAL_LIFECYCLE_CLI.ko.md): Local development background daemon management (`start`, `stop`, `restart`, `status`).
- [Fiscal Localization & Korea Tax Specification](doc/FISCAL_LOCALIZATION_AND_KOREA_TAX.ko.md): Country-First fiscal localization framework, VAT calculation, 4-insurance payroll rules, and Modulus-10 BNO checksum.
- [Fiscal Localization & US Tax Specification](doc/FISCAL_LOCALIZATION_US_TAX.ko.md): US Federal sales & use tax engine, IRS EIN validator, US-GAAP chart of accounts, and FICA payroll rules.
- [Hybrid Bridge Architecture](doc/HYBRID_BRIDGE_ARCHITECTURE.ko.md): 0ms in-memory method dispatch vs Kitex Netpoll RPC deep-dive.
- [Procurement & Purchasing Specification](doc/MODULE_PROCUREMENT_AND_PURCHASING.ko.md): Vendor master, PO issuing, and 3-way matching AP journal.
- [Payroll & Compensation Specification](doc/MODULE_PAYROLL_AND_COMPENSATION.ko.md): Salary structures, monthly payroll runs, and balanced H2R journal settlement.
- [Contribution Guidelines](CONTRIBUTING.md): 3-stage pre-commit pipeline, hermetic testing, and development workflows.

---

## License & Copyright

### Copyright
Copyright (c) 2024-2026 Maro Shim and GroveERP Authors. All rights reserved.

### Open Source License
GroveERP is free open-source software licensed under the **GNU General Public License v3 (GPL-3.0-or-later)**. See [LICENSE](LICENSE) for the full canonical license text.

### Third-Party Software & Attribution
GroveERP incorporates and builds upon high-performance open-source software under compatible permissive licenses:
- **Bytedance CloudWeGo** (Hertz, Kitex, Netpoll, Sonic): Apache License 2.0
- **htmx** (Big Sky Software): BSD 2-Clause License
- **Uber Zap Logger**: MIT License
- **NATS Go Client & JetStream** (Synadia Communications): Apache License 2.0
- **pgx Toolkit** (Jack Christensen): MIT License
- **Rueidis Client** (Rueian): Apache License 2.0
- **OpenTelemetry Go SDK**: Apache License 2.0

See [NOTICE](NOTICE) for the complete third-party copyright declarations and attribution details.
