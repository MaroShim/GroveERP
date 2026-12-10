# GroveERP Architecture & Engineering Guidelines (`GEMINI.md`)

> **Website**: [groveerp.com](https://groveerp.com) | **GitHub**: [github.com/MaroShim/GroveERP](https://github.com/MaroShim/GroveERP)  
> **Project Motto**: Grow services together  
> **Core Architecture**: Cloud-Native Hybrid Microservice Platform in Go  
> **Guiding Principle**: Radical KISS, Deletion-First & High-Throughput Engineering (Inherited from SQLion & MS2)  
> **Full Korean Specification**: [`GEMINI.ko.md`](GEMINI.ko.md)

---

## 1. Project Overview & Philosophy

GroveERP is a cloud-native hybrid microservice ERP platform combining the Bytedance CloudWeGo stack (Hertz, Kitex, Netpoll, Sonic) with HashiCorp infrastructure (Nomad, Consul).

- **Develop as a Monolith, Deploy as Microservices (Hybrid Bridge Pattern)**:
  - Transparent switching between 0ms in-memory method dispatch and distributed Kitex Netpoll RPC without business logic changes via `--mode=monolith` or `--mode=microservice`.
- **Self-Contained Module Architecture**:
  - Each domain module embeds its own lifecycle (`Module`), route delegation (`RegisterRoutes`), background workers (`StartWorkers`), and RPC server (`RunRPCServer`) for seamless deployment in monolith or isolated microservice mode.
- **Dual RDBMS SSOT & Zero ORM (PostgreSQL/LionSQL & MariaDB/MySQL)**:
  - PostgreSQL 16 / LionSQL (`pgx/v5`) and MariaDB 11 / MySQL (`mysql`) dual-dialect sqlc code generation with goose `//go:embed` migration in a single self-contained Go binary. LionSQL operates in high-throughput PostgreSQL-compatible mode sharing PostgreSQL schemas, migrations, and repository pipelines.

---

## 2. Core Architectural Invariants

> **Rule Reference Policy (Immutable Slug & Name Primacy)**:
> Sequential numbers in this document are purely editorial layout indexes subject to insertion, deletion, and reordering shifts.
> In all source code comments, ADRs, commit messages, code reviews, and technical documentation:
> **NEVER cite rules solely by volatile sequence numbers** (e.g. `Rule 1`, `Rule 4`, or `Rule 13`).
> **ALWAYS cite rules by their immutable slug or canonical title** (e.g. `[INVARIANT:HighThroughputBaseline]`, `[INVARIANT:PocketBaseIsolatedIdP]`, or `[INVARIANT:ProtobufSSOT]`).

---

### Invariant 1: [INVARIANT:PocketBaseIsolatedIdP] PocketBase Isolated IdP
1. **SQLite Storage Boundary**: PocketBase internal SQLite holds strictly account (email, password, roles) and JWT metadata. Never persist ERP business entities (orders, inventory, ledger) in PocketBase.
2. **Zero-Hop Coupling**: Hertz Gateway verifies issued JWT signatures locally without runtime dependencies on PocketBase code or DB.

### Invariant 2: [INVARIANT:RdbmsSsotCqrs] RDBMS SSOT & CQRS Read Replica Routing
1. **Relational SSOT**: All ERP domain models and immutable accounting ledgers reside strictly in PostgreSQL or MariaDB.
2. **DIP Repository Interfaces**: Domain services depend solely on Go interfaces (`ItemRepository`, `OrderRepository`), never concrete SQL implementations.
3. **CQRS Read Replica Routing**: Read queries (`Get`, `List`) round-robin across read replicas (`READ_REPLICA_DSNS`), while writes (`Create`, `Update`, Outbox) strictly route to Master with automatic failover to Master on replica failure.

### Invariant 3: [INVARIANT:GooseEmbeddedMigrations] goose Embedded Migrations (`//go:embed`)
1. Embedded DDL migrations unified via goose for zero-dependency runtime schema bootstrap:
   - `internal/db/migrations/postgres/*.sql` (PostgreSQL dialect)
   - `internal/db/migrations/mariadb/*.sql` (MariaDB dialect)
2. Every migration file must maintain pair-balanced `+goose Up` and `+goose Down`.

### Invariant 4: [INVARIANT:ProtobufSSOT] IDL Protobuf SSOT
1. All domain models and RPC contracts standardize strictly on Protobuf (`idl/proto/*.proto`).
2. Run `grove idl gen` to simultaneously produce Kitex Netpoll stubs and standard grpc-go stubs.

### Invariant 5: [INVARIANT:NetworkDecoupling] Network Decoupling & Graceful IPC Fallbacks
1. **External**: Traefik Ingress, Hertz Gateway (Netpoll I/O + Sonic SIMD JSON), grpc-go.
2. **Internal**: Kitex Netpoll RPC.
3. **IPC Adaptation**:
   - macOS / Local Dev: POSIX Unix Domain Socket (UDS) / Loopback TCP graceful fallback.
   - Linux Production (Nomad): Zero-copy shared memory acceleration via `shmipc-go` (`--enable-shmipc`).

### Invariant 6: [INVARIANT:SingleGoModMonorepo] Single `go.mod` Monorepo
No nested `go.mod` across services. A single root `go.mod` prevents dependency hell and enables instant 0ms bridge switching.

### Invariant 7: [INVARIANT:MultiTierCaching] Multi-Tier Caching (L1 CSC ~100ns) & Event Streaming
1. **Rueidis L1 Client-Side Caching (CSC)**: In-process RAM caching (~100ns latency) with Valkey RESP3 Invalidation cluster broadcast.
2. **Singleflight Stampede Suppression**: `Cache.GetOrCompute` coalesces duplicate concurrent queries on cold cache or invalidation bursts.
3. **Valkey Distributed Lock**: Acquire `lock:inventory:item:*` for concurrent stock deduction.
4. **Transactional Outbox & NATS JetStream**: Persist business writes and outbox events in a single atomic transaction (`CreateWithOutbox`), then dispatch to NATS JetStream.
5. **3-Tiered DLQ & AutoReplayer**: Exponential retry (attempts 1-4) -> delayed AutoReplayer (5-7) -> isolation in `GROVE_EVENTS_DLQ`.

### Invariant 8: [INVARIANT:BackboneFirst] Single Transaction Vertical Slice First (Backbone First)
Prioritize end-to-end verification of the core transactional backbone:
`POST /api/orders` -> Item lookup (0ms/Kitex) -> Stock lock (Valkey) -> Atomic persist & outbox (sqlc) -> JetStream streaming -> Stock deduction & WORM double-entry journal entry.

### Invariant 9: [INVARIANT:ObservabilityByContext] Observability by Context (Code Hook First, Infra Later)
1. Pass `context.Context` as 1st parameter across all handlers, services, and repositories.
2. Gateway generates monotonic ULID (`X-Request-ID`) and propagates via Kitex RPC metadata.
3. Uber Zap (`internal/logger`) binds `trace_id` and `service_name` to all log records.
4. OpenTelemetry SDK tracer (`--enable-tracer`) connects to context for Jaeger (`:16686`) APM waterfall tracing.

### Invariant 10: [INVARIANT:ProductionSkeletons] Production Skeletons (6 Live Invariants)
- Specification: [`doc/PRODUCTION_SKELETONS.md`](doc/PRODUCTION_SKELETONS.md)
1. **Unified AppError**: Consistent domain error codes and HTTP status mapping.
2. **Idempotency-Key**: Required header on critical write endpoints.
3. **Zero-Downtime Rolling Deployment**: 10s graceful shutdown on SIGTERM and standardized `/livez`, `/readyz`.
4. **Audit Trail**: Required `created_at`, `created_by`, `updated_at`, `updated_by` columns on all business DDLs.
5. **Tiered Timeout Isolation**: Gateway (5s) > RPC (2s) > DB (1.5s) > Cache (0.2s) to prevent cascading failures.
6. **12-Factor Config**: Flag > Environment (`GROVE_*`) > `config.yaml` > Defaults.

### Invariant 11: [INVARIANT:BuildlessFrontend] Frontend Standard (Buildless Pure HTML & htmx)
Zero Node.js/Webpack build tools. Pure HTML5 + Go `html/template` + `htmx` partial DOM swaps embedded in binary (`//go:embed`).

### Invariant 12: [INVARIANT:TestingPyramid] 2-Tier Testing Pyramid & Verification Pipeline
1. **Tier 1 (Fast-Path Hermetic In-Memory Test)**:
   - Run: `grove test --hermetic` or `make test-hermetic`
   - Complete 8-step E2E transactional lifecycle, Saga compensation, and DLQ replay in < 1ms (~300µs) with zero external Docker infrastructure.
2. **Tier 2 (Pre-Commit 3-Stage Pipeline)**:
   - Build: `go build -buildvcs=false -o bin/grove ./cmd/grove`
   - Test: `go test -v -race ./...` (100% PASS, 0 data races)
   - Commit: Conventional Commits with zero decorative emojis.

### Invariant 13: [INVARIANT:HighThroughputBaseline] High-Throughput Engineering Baseline (3,000+ TPS Baseline)
1. **Single-Roundtrip Atomic CTE (`1-Roundtrip CTE`)**: Collapse multi-table writes (`CreateWithOutbox`: `orders` + `order_items` + `outbox_events`; `CreateJournal`: `journal_entries` + `journal_lines`; `ReserveWithTxReturning`: `inventories` + `inventory_transactions`) into a single `WITH ... INSERT/UPDATE ... SELECT` CTE roundtrip instead of multi-statement `BEGIN ... COMMIT` chains.
2. **L1 CSC (~100ns) & Write-Through Caching**: Serve hot master/credit lookups from Rueidis L1 RAM cache. On mutations (`AdjustBalance`, `ReserveStock`), update cache via **Write-Through (`Cache.Set`)** from `UPDATE ... RETURNING *` rather than `Cache.Delete` to prevent cache-miss storms on hot paths.
3. **Optimistic Idempotency & Conditional `UPDATE ... RETURNING`**: Never execute upfront `SELECT GetByIdempotencyKey` before `INSERT`; handle duplicates strictly on `UNIQUE` constraint violation (`errors.Is(err, db.ErrDuplicateKey)`). Execute stock/balance reservations via single conditional `UPDATE ... WHERE available >= $qty RETURNING *`, eliminating redundant `SELECT` and distributed lock roundtrips.
4. **Bytedance Sonic SIMD JSON**: Standardized high-performance JSON encoding/decoding.
5. **Monotonic ULID SSOT**: ULID (`internal/id`) prevents RDBMS B-Tree fragmentation.
6. **Uber Zap Logging**: Zero-allocation structured logging.
7. **Sliding-Window Cache**: Short in-memory cache (TTL 3s) buffers htmx polling against database spikes.
8. **Leak-Free Resource Hygiene & 256 Connection Pool**: Default `pgxpool` / MariaDB max connections set to `256` (`max_connections=512`), paired with multi-row batch queries (`ANY($1)`) and context-cancellable lock loops.
9. **Native Gzip Compression**: Hertz `common/compress` with 1KB threshold (`MinLength: 1024`) and pre-compressed asset exclusion (79.6% WAN bandwidth reduction).

#### Content Expansion Guardrails (`v0.2.0` / `v0.3.0`)
- Route all new accounting postings through [`PostingEngine`](internal/db/posting_engine.go) with [`ExecutionScope`](internal/db/scope.go) and [`Governance`](internal/db/governance.go) (Period Lock, SoD, WORM balancing, Audit).
- Keep low-frequency batch workloads (Period Close, Depreciation, Consolidation, MRP) out of the real-time order/inventory hot path.
- Cache metadata checks (period locks, FX rates, tax rates, RBAC) in Rueidis L1 CSC (`~100ns`); offload heavy audit JSON diffs and rollups via Outbox.
- Use set-based 1-roundtrip queries (`VALUES (...)` / `ANY($1)`) for multi-item/Lot/BOM paths instead of `N+1` loops, and re-verify throughput on Phase completion (`TestLiveRealisticERP3WayCompare` / `TestLive3WayCompare`).
- Require isolated unit tests (error paths, boundary/negative inputs, forbidden state transitions) plus PostgreSQL/MariaDB migration parity and `-race` regression tests for every `v0.2.0`/`v0.3.0` scenario (never ship happy-path-only tests).
- **[INVARIANT:LionSQLCompatibility] Mandatory LionSQL Compatibility**: Every new feature, DDL migration, SQL query, and Writable CTE MUST remain 100% compatible with LionSQL (PGWire & TDS) and pass `ShadowRegistry` / `TestLiveShadowParityPG16VsLionSQL` parity verification (`total mismatches = 0`). Avoid unsupported dialects (e.g., use multi-row `VALUES` instead of multi-array `UNNEST`, and keep `COALESCE` in the outer `SELECT` rather than `UPDATE ... RETURNING`).
- **Thin Transaction Executor Boundary (Writable CTE / T-SQL SP)**: Keep domain decisions, tax/cost/FX calculations, Period Lock, SoD, and debit/credit balancing (`PostingEngine` / `Governance`) strictly in Go as the single SSOT. Limit DB-side 1-roundtrip executors (single Writable CTEs for PG/PGWire and selective T-SQL Stored Procedures for high-contention LionSQL TDS hot paths) strictly to thin atomic transaction execution (conditional guard + multi-table persist + Outbox) without duplicating business logic; keep low-contention read-heavy paths on PGWire.

---

## 3. Explicit Spec-Out Decisions (Engine Simplicity & Radical KISS)

The following features are permanently **Spec-Out** to preserve low latency and single-binary simplicity (see [`notes/ENGINEERING_CONTEXT.md`](notes/ENGINEERING_CONTEXT.md)):

1. **Multi-Binary Separate Deployment (MS2 Anti-Pattern)**: Excluded in favor of unified multi-call binary (`bin/grove`).
2. **Heavy ORMs (GORM, Ent)**: Excluded to prevent implicit query allocations and N+1 queries; standardized on `sqlc`.
3. **Thrift IDL**: Excluded; unified exclusively on Protobuf SSOT.
4. **Heavy Frontend SPA Frameworks (React, Vue, NPM)**: Excluded; standardized on buildless `html/template` + `htmx`.
5. **Cross-Domain Physical Foreign Keys**: Excluded; cross-service integrity is managed via application and transactional events.
6. **Distributed 2PC Coordinators (XA/DTC)**: Excluded; transactional consistency relies on Transactional Outbox + Saga compensation.
7. **ERP Business Data in PocketBase**: Strictly prohibited; PocketBase holds identity credentials only.

---

## 4. Engineering Guidelines & Development Pipeline

### 3-Stage Verification Pipeline (Build ➔ Test ➔ Commit)
1. **Build**: `go build -buildvcs=false -o bin/grove ./cmd/grove`
2. **Test**: `./bin/grove test --hermetic && go test -v -race ./...` (100% PASS, 0 data races)
3. **Commit**: Conventional Commits (`feat(...)`, `fix(...)`, `docs(...)`) with zero emojis.
> *Exception*: Pure documentation commits (`*.md`, `*.ko.md`) without Go source changes may bypass builds and tests.

### Continuous Backlog Discipline (`TODO.md` Auto-Sync)
Never retain tasks solely in conversation memory. Proactively register them in [`TODO.md`](TODO.md) and mark completed (`[x]`) upon verification pass.

### Documentation Naming & Language Suffix Invariance (`*.ko.md`)
- **Korean Markdown Files**: Must strictly use `*.ko.md` (e.g. `notes/*_PLAN.ko.md`, `GEMINI.ko.md`).
- **English Markdown Files**: Reserved exclusively for pure `*.md` files.

### Dual-Agent Cross-Audit Protocol (Antigravity & Claude)
To guarantee enterprise ERP business integrity, ledger balancing laws, and high-throughput architectural invariance, critical milestones and releases enforce an asymmetric dual-agent cross-audit:
1. **Division of Responsibility**:
   - **Antigravity (Gemini)**: Fast implementation, toolchain/build/test orchestration (`grove test --hermetic`), load benchmarking, and automated refactoring.
   - **Claude**: Deep architectural review, WORM double-entry ledger invariant verification, concurrency deadlock & Saga compensation edge-case stress audit (Red Teaming).
2. **Incremental Baseline Scope (Targeted Diff)**:
   - Audits do not blindly rescan the entire legacy codebase; audits target strictly the incremental diff since the previous verified baseline/audit point (`git diff <last_audit_commit>..HEAD --name-only`).
3. **Core ERP Audit Checklist**:
   - **Double-Entry Ledger Balancing**: Zero rounding leakage, strict debit/credit equality (`sum(dr) == sum(cr)`), WORM trigger compliance.
   - **Transactional Integrity & Saga**: Outbox + Saga compensation idempotency (`RestoreStock`, `CreateReversal`), DLQ replay safety.
   - **High-Throughput Invariance (`[INVARIANT:HighThroughputBaseline]`)**: Preservation of single-roundtrip atomic CTEs, write-through caching (`Cache.Set`), and optimistic uniqueness checks without upfront `SELECT`.
   - **Boundary Decoupling**: Zero cross-domain direct imports and zero cross-domain physical database foreign keys.

### Unconditional `/plan` Disk-First Persistence Discipline
1. Persist plans immediately to disk in `notes/` (`notes/*_PLAN.ko.md` for Korean, `notes/*_PLAN.md` for English).
2. Header format: Title H1 followed immediately by `> - **최초 작성일**: YYYY-MM-DD` or `> - **Created**: YYYY-MM-DD`.
3. Never unilaterally delete or prune plan documents; leave archival strictly to user discretion.

---

## 5. Directory Structure Convention

```text
grove/
├── cmd/grove/        # Multi-call CLI entrypoint (main.go: run, deploy, dev, db, idl, new, doctor, bench, test)
├── gateway/          # Traefik routing, Hertz API Gateway, middleware, htmx web UI (//go:embed)
├── services/         # Self-contained domain services (auth, product, inventory, order, billing, customer)
├── idl/proto/        # Protobuf IDL SSOT contracts
├── internal/         # Shared core packages (single go.mod monorepo)
│   ├── bridge/       # Hybrid Bridge (0ms in-memory vs Kitex Netpoll RPC)
│   ├── cache/        # Rueidis CSC L1/L2 cache & Valkey distributed lock
│   ├── config/       # 12-Factor layered configuration loader
│   ├── db/           # sqlc dual engine (PostgreSQL/MariaDB) & goose migrations (//go:embed)
│   ├── doctor/       # Self-diagnostic health engine (9 ports & toolchain)
│   ├── event/        # NATS JetStream, Outbox dispatcher, DLQ & AutoReplayer
│   ├── hermetic/     # Microsecond in-memory E2E test harness (< 1ms)
│   ├── id/           # Monotonic ULID generator
│   ├── ipc/          # Linux shmipc-go zero-copy shared memory & macOS UDS fallback
│   ├── logger/       # Uber Zap zero-allocation structured logger
│   ├── module/       # Self-contained module lifecycle & boundary registry
│   ├── registry/     # HashiCorp Consul service discovery
│   └── tracer/       # OpenTelemetry distributed tracing core wrapper
├── deploy/           # Infrastructure manifests (docker-compose.yml, Nomad HCL jobs)
├── doc/              # Official specifications & operational runbooks (SSOT, PRODUCTION_SKELETONS.md)
├── notes/            # Engineering context, pitfalls, and handover plans (GROVE_MODULES_PLAN.ko.md, etc.)
├── reference/        # Archived legacy code (MS2) and initial design drafts
├── go.mod            # Single root Go module
├── GEMINI.md         # Compact English ground rules for AI context optimization (this document)
├── GEMINI.ko.md      # Full Korean engineering guidelines & design rationale
└── Makefile          # Build and test automation
```

---

## 6. Developer & AI Handover Context Index (`notes/`)

Consult these persistent handover documents before modifying code:
- [`notes/ENGINEERING_CONTEXT.md`](notes/ENGINEERING_CONTEXT.md): Core invariants, negative knowledge, and rejected alternatives.
- [`notes/PITFALLS_AND_TRICKS.md`](notes/PITFALLS_AND_TRICKS.md): Landmines, sandbox isolation, IDL rules.
- [`notes/GROVE_V1_TARGET_STATE.ko.md`](notes/GROVE_V1_TARGET_STATE.ko.md): v1.0 target architecture and metrics.
- [`notes/GROVE_MODULE_ARCHITECTURE_PLAN.ko.md`](notes/GROVE_MODULE_ARCHITECTURE_PLAN.ko.md): Self-contained module specification.
- [`notes/GROVE_MODULES_PLAN.ko.md`](notes/GROVE_MODULES_PLAN.ko.md): 5-phase clean-room ERP domain module implementation plan.
- [`notes/GROVE_ERP_CORPUS_TEST_EXPANSION_PLAN.ko.md`](notes/GROVE_ERP_CORPUS_TEST_EXPANSION_PLAN.ko.md): 20-step enterprise corpus test expansion (`v0.2.0`/`v0.3.0`) and performance-preserving guardrails.
- [`doc/DB_BENCHMARK_GUIDE.ko.md`](doc/DB_BENCHMARK_GUIDE.ko.md): Native PostgreSQL 16 vs LionSQL PGWire/TDS DB-layer benchmarks and regression guide.
- [`TODO.md`](TODO.md): Active operational engineering task backlog.
- [`ROADMAP.md`](ROADMAP.md): Strategic release roadmap and milestone gates.
