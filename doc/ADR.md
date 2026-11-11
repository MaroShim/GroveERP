# Grove Architecture Decision Records (ADR)

This document records the critical architectural decisions made throughout the design and development of Grove, explaining the context, problem statements, evaluated alternatives, decisions taken, and their engineering consequences.

---

## Index of Architecture Decisions

- [ADR-001: Hybrid Bridge Pattern (Monolith & Microservices Dual-Mode Runtime)](#adr-001-hybrid-bridge-pattern-monolith--microservices-dual-mode-runtime)
- [ADR-002: CloudWeGo Ecosystem (Hertz REST Gateway & Kitex RPC)](#adr-002-cloudwego-ecosystem-hertz-rest-gateway--kitex-rpc)
- [ADR-003: Dual Storage Backend & Repository Dependency Inversion (PostgreSQL & MariaDB)](#adr-003-dual-storage-backend--repository-dependency-inversion-postgresql--mariadb)
- [ADR-004: Protobuf Single Source of Truth (SSOT) Dual Stub Generation](#adr-004-protobuf-single-source-of-truth-ssot-dual-stub-generation)
- [ADR-005: PocketBase Isolated Identity Provider (IdP) & RBAC Token Decoupling](#adr-005-pocketbase-isolated-identity-provider-idp--rbac-token-decoupling)
- [ADR-006: Transactional Outbox Pattern & Single Atomic Transaction](#adr-006-transactional-outbox-pattern--single-atomic-transaction)
- [ADR-007: Event Streaming & Asynchronous Order Fulfillment via NATS JetStream](#adr-007-event-streaming--asynchronous-order-fulfillment-via-nats-jetstream)
- [ADR-008: Multi-Tier Caching (Rueidis Client-Side Caching L1/L2) & Active Invalidation](#adr-008-multi-tier-caching-rueidis-client-side-caching-l1l2--active-invalidation)
- [ADR-009: Valkey Distributed Concurrency Locks with Non-Blocking Context Polling](#adr-009-valkey-distributed-concurrency-locks-with-non-blocking-context-polling)
- [ADR-010: Zero-Copy Shared Memory IPC (shmipc-go) & Darwin UDS Graceful Fallback](#adr-010-zero-copy-shared-memory-ipc-shmipc-go--darwin-uds-graceful-fallback)
- [ADR-011: Buildless Server-Driven UI Architecture (Pure HTML5 & htmx)](#adr-011-buildless-server-driven-ui-architecture-pure-html5--htmx)
- [ADR-012: Monotonic ULID Primary Key Standard for B-Tree Index Preservation](#adr-012-monotonic-ulid-primary-key-standard-for-b-tree-index-preservation)
- [ADR-013: Distributed Tracing Architecture (OpenTelemetry OTLP & Jaeger All-In-One)](#adr-013-distributed-tracing-architecture-opentelemetry-otlp--jaeger-all-in-one)
- [ADR-014: Interactive OpenAPI 3.0 / Swagger Auto-Serving within Gateway](#adr-014-interactive-openapi-30--swagger-auto-serving-within-gateway)
- [ADR-015: Single go.mod Monorepo & Zero-Orphan Microservice Packaging](#adr-015-single-gomod-monorepo--zero-orphan-microservice-packaging)

---

## ADR-001: Hybrid Bridge Pattern (Monolith & Microservices Dual-Mode Runtime)

### Status
Accepted

### Context
Developing microservices from day one introduces severe friction: network latency, RPC interface versioning, complex local container orchestration, and difficult debugging. Conversely, starting with a traditional monolithic codebase often leads to tightly coupled spaghetti code where boundary violations prevent eventual microservice decomposition.

### Decision
Implement the **Hybrid Bridge Pattern** (`internal/bridge`):
1. Define all inter-service boundaries using pure Go interfaces (`ProductBridge`, `OrderBridge`, `InventoryBridge`, `BillingBridge`).
2. Provide two interchangeable bridge implementations:
   - **In-Memory Bridge (`NewInMemoryBridge`)**: Direct in-process Go method calls with 0ms overhead, zero network serialization, and instant local debugging.
   - **Kitex RPC Bridge (`NewKitexBridge`)**: Networked RPC calls utilizing Kitex Netpoll, Consul service discovery, and shmipc/TCP/UDS transports.
3. Switch runtimes transparently via a single environment variable or CLI flag:
   - `grove run --mode=monolith` (Runs Gateway and all services in a single 0ms in-memory process)
   - `grove run --mode=microservice --service=order` (Runs an isolated, scalable distributed RPC daemon)

### Consequences
- **Positive**: "Develop as a Monolith, Deploy as Microservices" achieved. Developers run and test the complete system locally with zero network latency, while DevOps can deploy isolated containerized microservices to HashiCorp Nomad or Kubernetes.
- **Negative**: Domain services must strictly honor RPC request/response structures even in in-memory mode (pointers or mutable state cannot be shared across domain boundaries).
- **Compliance**: Adheres to Golden Rule 22 (Modular Interface Abstraction) and Core Ground Rule 6.

---

## ADR-002: CloudWeGo Ecosystem (Hertz REST Gateway & Kitex RPC)

### Status
Accepted

### Context
High-throughput enterprise ERP platforms require extreme I/O efficiency, low memory footprint, and low-latency packet processing. Standard Go `net/http` and `grpc-go` allocate new goroutines per connection and incur buffer copying costs that degrade throughput under tens of thousands of concurrent transactions.

### Decision
Standardize on ByteDance's **CloudWeGo** stack:
1. **Hertz (`github.com/cloudwego/hertz`)**: API Gateway engine leveraging `netpoll` I/O multiplexing and Sonic SIMD JSON for high-performance REST and htmx handling.
2. **Kitex (`github.com/cloudwego/kitex`)**: High-performance, extensible Golang RPC framework featuring fastpb/Protobuf serialization, custom Netpoll transports, and Consul service discovery plugins.

### Consequences
- **Positive**: Sub-millisecond RPC roundtrips, connection multiplexing without thread explosion, zero-copy buffer operations, and native support for advanced IPC transports (shmipc).
- **Negative**: Kitex has specific code generation tooling (`kitex -type protobuf`) and non-standard goroutine pooling semantics that require explicit context propagation.

---

## ADR-003: Dual Storage Backend & Repository Dependency Inversion (PostgreSQL & MariaDB)

### Status
Accepted

### Context
Enterprise customers require deployment flexibility across different relational database engines without codebase modifications. Some enterprises mandate PostgreSQL for advanced JSON/analytic capabilities, while others require MariaDB/MySQL for legacy infrastructure compatibility.

### Decision
1. Apply the Dependency Inversion Principle (DIP): domain services depend strictly on domain repository interfaces (`OrderRepository`, `ProductRepository`, `InventoryRepository`, `BillingRepository`) defined in `internal/db/repository.go`.
2. Generate compile-time type-safe queries using `sqlc` for both dialects (`internal/db/postgres` with `pgx/v5`, `internal/db/mariadb` with `go-sql-driver/mysql`).
3. Embed migration DDL files using `//go:embed` with `pressly/goose/v3` for automated schema management across both engines.
4. Select storage at runtime via `DB_DRIVER=postgres` or `DB_DRIVER=mariadb`.

### Consequences
- **Positive**: Complete storage vendor independence. Zero raw string SQL in business logic. Type safety guaranteed at compile time by `sqlc`. Automatic embedded migrations.
- **Negative**: SQL queries must adhere to ANSI-SQL standards compatible with both pgx and MySQL drivers (avoiding engine-specific dialect lock-in).

---

## ADR-004: Protobuf Single Source of Truth (SSOT) Dual Stub Generation

### Status
Accepted

### Context
Maintaining dual IDL definitions (Thrift for Kitex and Protobuf for gRPC/external clients) leads to documentation drift, schema inconsistencies, and duplicate maintenance effort.

### Decision
Enforce a Protobuf Single Source of Truth (SSOT) policy:
1. All domain models and RPC services are defined exclusively in `idl/proto/*.proto`.
2. Thrift is strictly prohibited.
3. The `grove idl gen` CLI command compiles proto contracts simultaneously into:
   - Kitex Netpoll RPC stubs (`kitex -type protobuf`) located in `kitex_gen/`.
   - Standard `grpc-go` stubs for external client interoperability.

### Consequences
- **Positive**: Single contract for API, RPC, and external integrations. Automated code generation prevents interface drift.
- **Negative**: Developers must install `protoc`, `protoc-gen-go`, and `kitex` CLI tools for proto compilation.

---

## ADR-005: PocketBase Isolated Identity Provider (IdP) & RBAC Token Decoupling

### Status
Accepted

### Context
Building a custom user authentication and administration UI from scratch introduces significant engineering overhead. However, coupling core ERP business tables to an embedded framework database (like PocketBase's SQLite) violates enterprise RDBMS SSOT and scalability principles.

### Decision
Adopt **Option A: PocketBase as an Isolated Identity Provider (IdP)**:
1. PocketBase's embedded SQLite stores ONLY user accounts (email, password hashes, role metadata: `admin`, `operator`, `viewer`).
2. ZERO ERP business data (orders, items, ledger entries) is stored in PocketBase SQLite.
3. Hertz Gateway communicates with PocketBase exclusively via HTTP REST (`/api/collections/users/auth-with-password`) to authenticate users and obtain signed JWT tokens.
4. Gateway middleware validates JWT signatures and extracts roles without touching PocketBase databases directly.
5. In offline/testing mode, an in-process mock fallback provides predefined demo accounts (`admin@grove.io`, `operator@grove.io`, `viewer@grove.io`).

### Consequences
- **Positive**: Instant out-of-the-box admin UI (`/_/`) for user and credential management. Clean separation of concerns: IdP failure does not impact ERP transaction databases.
- **Negative**: Additional container in local Docker Compose stack (`pocketbase:8090`).

---

## ADR-006: Transactional Outbox Pattern & Single Atomic Transaction

### Status
Accepted

### Context
In distributed microservices, publishing events to a message broker (e.g. NATS) after writing to a database causes dual-write anomalies: if the broker is unreachable, the event is lost; if the broker write succeeds but the DB commit fails, ghost events occur.

### Decision
Enforce Rule 13 (High-Throughput Engineering Principle 1):
1. Combine business mutations (e.g. `orders`, `order_items`) and the outbox event record (`outbox_events`) into a **Single Atomic Transaction** (`BEGIN ... COMMIT`) via `CreateWithOutbox`.
2. A background `OutboxDispatcher` polls pending events from `outbox_events` and publishes them to NATS JetStream.
3. Upon successful acknowledgement, events are marked as published in bulk (`UPDATE outbox_events SET status = 'PUBLISHED' WHERE id = ANY(...)`).

### Consequences
- **Positive**: Guaranteed at-least-once event delivery with zero distributed dual-write inconsistency. Resilient against message broker downtime.
- **Negative**: Slight storage overhead for the outbox table and polling overhead (mitigated by batch queries and non-blocking timers).

---

## ADR-007: Event Streaming & Asynchronous Order Fulfillment via NATS JetStream

### Status
Superseded by ADR-016

### Context
Performing synchronous stock deductions, invoice creation, and accounting journal entries during the user's HTTP checkout request causes cascading timeouts, fragile failure coupling, and poor checkout responsiveness.

### Decision
Decouple order placement from fulfillment using **NATS JetStream**:
1. Order creation commits order state and outbox event, instantly returning HTTP 201 Created to the user.
2. `OutboxDispatcher` publishes `grove.events.order.created` to NATS JetStream stream `GROVE_EVENTS`.
3. `OrderFulfillmentConsumer` (durable worker group) consumes the event asynchronously:
   - Executes permanent stock deduction via `InventoryBridge`.
   - Generates billing invoices and double-entry accounting ledger entries via `BillingBridge`.
4. Idempotency guarantees prevent duplicate processing on message redelivery.

### Consequences
- **Positive**: High checkout throughput, bounded HTTP latency (<20ms), and isolated failure domains (billing system failure does not block order reception).
- **Negative**: Eventual consistency between order placement and ledger recording.

---

## ADR-008: Multi-Tier Caching (Rueidis Client-Side Caching L1/L2) & Active Invalidation

### Status
Accepted

### Context
High-frequency reads (product catalog lookups, stock checks, user sessions) exhaust RDBMS connection pools and add unnecessary network latency. Standard Redis lookups still incur 1~2ms network round-trip time (RTT).

### Decision
Implement **Rueidis Client-Side Caching (CSC)** (`internal/cache`):
1. **L1 Local Memory (RAM)**: Hot keys are cached directly in the application process memory (0ms access latency).
2. **L2 Valkey / Redis**: Shared distributed cache for cross-node consistency.
3. **Active Invalidation**: Valkey RESP3 tracking automatically pushes invalidation messages to application L1 caches when keys are updated or deleted.
4. **Serialization**: Standardized on Bytedance Sonic SIMD JSON for high-throughput encoding/decoding.

### Consequences
- **Positive**: 0ms local memory read speeds for 95%+ of catalog queries. Instant cache consistency across cluster nodes via RESP3 invalidation.
- **Negative**: Memory consumption in application processes (bounded by `L1MaxMemory` configuration, default 64MB).

---

## ADR-009: Valkey Distributed Concurrency Locks with Non-Blocking Context Polling

### Status
Accepted

### Context
Concurrent purchase requests for the same inventory item cause race conditions and overselling (negative stock) if guarded only by optimistic RDBMS checks under high load.

### Decision
Implement distributed mutex locks using Valkey/Redis (`lock:inventory:item:<sku>`):
1. Lock acquisition uses `SET NX PX` with automatic expiration (5 seconds) to prevent deadlocks.
2. Contention retries utilize non-blocking timers responding immediately to `ctx.Done()` rather than blocking `time.Sleep`.
3. Inventory stock is validated and reserved under the lock before transaction commit.

### Consequences
- **Positive**: Guaranteed zero-overselling under massive concurrency. Graceful timeout handling.
- **Negative**: Distributed lock contention under extreme hotspots on a single item (requires queueing or batch reservation for flash-sale tiers).

---

## ADR-010: Zero-Copy Shared Memory IPC (shmipc-go) & Darwin UDS Graceful Fallback

### Status
Accepted

### Context
When microservices are co-located on the same physical or virtual host (e.g. within a Nomad client node), transmitting RPC payloads over loopback TCP incurs kernel network stack overhead and multiple buffer copies.

### Decision
Implement an adaptive IPC transport layer (`internal/ipc`):
1. **Linux Production Environment**: Utilize ByteDance's `shmipc-go` to achieve zero-copy shared memory communication directly between Gateway and Kitex RPC daemons.
2. **macOS / Local Development**: `shmipc-go` relies on Linux-specific kernel primitives. The system automatically detects the OS runtime and gracefully falls back to Unix Domain Sockets (UDS) or loopback TCP without configuration changes or compilation errors.

### Consequences
- **Positive**: Up to 4x throughput increase and 70% latency reduction for inter-service communication on Linux production nodes. Seamless developer experience on macOS.
- **Negative**: Requires shared memory `/dev/shm` mounts in container/Nomad task configurations.

---

## ADR-011: Buildless Server-Driven UI Architecture (Pure HTML5 & htmx)

### Status
Accepted

### Context
Modern Single Page Application (SPA) frameworks (React, Vue, Angular) introduce massive dependency graphs, complex Webpack/Vite build pipelines, hydration bugs, and separate hosting infrastructure, contradicting the "Single Go Binary" zero-dependency deployment philosophy.

### Decision
Standardize the management dashboard on **Pure HTML5 + Go Templates (`html/template`) + htmx**:
1. All templates and CSS stylesheets are embedded directly into the Go binary via `//go:embed`.
2. Dynamic interactions (status polling, modal dialogs, tab switching, form submissions) are driven declaratively via `hx-get`, `hx-post`, `hx-target`, and `hx-swap`.
3. Zero Node.js, zero NPM, and zero frontend bundlers required.
4. Visual Studio Code retro dark/light theme aesthetics implemented in pure CSS variables with zero external CSS framework dependencies.

### Consequences
- **Positive**: Ultra-fast build times, zero frontend build step, instant deployment, zero JavaScript security vulnerabilities, and minimal RAM footprint in client browsers.
- **Negative**: Complex interactive client-side spreadsheet logic or offline-first canvas manipulation would require specialized vanilla JS or WebAssembly.

---

## ADR-012: Monotonic ULID Primary Key Standard for B-Tree Index Preservation

### Status
Accepted

### Context
Using random UUID v4 as primary keys in high-throughput transactional databases causes extreme B-Tree index page splitting, cache eviction, and random I/O write amplification as tables grow past RAM capacity.

### Decision
Standardize all entity primary keys and transaction identifiers on **Monotonic ULID** (`internal/id`):
1. Orders (`ord_`), Invoices (`inv_`), Outbox Events (`evt_`), Journal Entries (`je_`), Ledger Lines (`jl_`), Requests (`req_`).
2. Generated using a monotonic entropy source (`github.com/oklog/ulid/v2`) synchronized with a thread-safe mutex.
3. Guaranteed lexicographical and chronological sortability with millisecond precision.

### Consequences
- **Positive**: Append-only B-Tree index inserts with zero page splitting. Automatic chronological sorting without requiring separate timestamp indexes.
- **Negative**: 26-character Crockford Base32 string representation slightly larger than 16-byte raw UUIDs (negligible impact compared to B-Tree savings).

---

## ADR-013: Distributed Tracing Architecture (OpenTelemetry OTLP & Jaeger All-In-One)

### Status
Accepted

### Context
In a hybrid microservices platform where requests traverse Traefik ➔ Hertz Gateway ➔ Kitex RPC ➔ Valkey ➔ RDBMS ➔ NATS JetStream, pinpointing latency bottlenecks and tracking distributed errors without centralized tracing is impossible.

### Decision
Implement standard **OpenTelemetry distributed tracing** (`internal/tracer`):
1. Instrument Hertz Gateway with request tracing middleware, injecting standard W3C TraceContext headers into Kitex RPC metadata.
2. Provide non-blocking OTLP gRPC export (`otlptracegrpc`) to Jaeger collector on port `:4317`.
3. Package Jaeger All-in-One (`jaegertracing/all-in-one`) into the local Docker Compose stack (`deploy/docker/docker-compose.yml`) exposing UI on `:16686`.
4. Surface active TraceIDs directly in the Web Dashboard UI with one-click links to Jaeger trace waterfalls.

### Consequences
- **Positive**: Full end-to-end request visibility across synchronous RPC and asynchronous NATS event flows with zero vendor lock-in.
- **Negative**: Minor CPU and network overhead for span exporting (managed via bounded batch span processor).

---

## ADR-014: Interactive OpenAPI 3.0 / Swagger Auto-Serving within Gateway

### Status
Accepted

### Context
External API consumers, frontend developers, and partner integrations require interactive, standardized API documentation. Maintaining static Markdown docs or external Postman collections inevitably leads to documentation drift.

### Decision
Embed and serve an interactive **OpenAPI 3.0.3 / Swagger UI** directly from Hertz Gateway:
1. Complete OpenAPI specification embedded in `gateway/handler/swagger.go`.
2. Serves Swagger UI at `/swagger` and raw JSON spec at `/swagger/doc.json`.
3. Gateway AuthMiddleware treats `/swagger*` as public exempt routes.
4. Includes full Bearer JWT authentication testing capability directly in the browser UI.

### Consequences
- **Positive**: Self-documenting API gateway. Zero external documentation hosting needed. Interactive "Try it out" testing for developers.
- **Negative**: OpenAPI schema definitions must be updated when REST endpoints are modified.

---

## ADR-015: Single go.mod Monorepo & Zero-Orphan Microservice Packaging

### Status
Accepted

### Context
Splitting microservices into independent repositories or multiple `go.mod` files within a monorepo creates dependency hell, fragile `replace` directives, broken local compilation, and cumbersome refactoring.

### Decision
Maintain a **Single `go.mod` at the repository root**:
1. All domain services (`services/order`, `services/product`, `services/inventory`, `services/billing`, `services/auth`, `services/customer`) live within the root module `grove`.
2. The single CLI binary `bin/grove` contains all capabilities and selectively starts components based on runtime configuration (`--mode=monolith` or `--mode=microservice --service=<name>`).
3. Multi-stage Dockerfile (`Dockerfile`) compiles a pure static binary (`CGO_ENABLED=0`) deployed uniformly across all Nomad job tasks.

### Consequences
- **Positive**: Instant atomic refactoring across all services. Single dependency graph without version skew. Effortless switching between in-memory and RPC bridge modes.
- **Negative**: Root `go.mod` includes dependencies of all services (mitigated by Go compiler's tree shaking).

---

## ADR-016: Modular Monolith ACID Core Kernel with Satellite Event Streaming

### Status
Accepted (Supersedes ADR-007)

### Context
In ADR-007, order creation was decoupled from inventory deduction and ledger recording via NATS JetStream asynchronous consumers to maximize ingress acceptance rate. However, production-grade ERP operations revealed that splitting the core order lifecycle (Credit Limit Check, Stock Reservation, Order Placement, Double-Entry Balanced Journaling) across asynchronous event queues produces critical business liabilities:
1. **Phantom Stock & Overselling**: Background consumers process stock deductions with variable latency (seconds to tens of seconds during traffic bursts), allowing concurrent orders to over-reserve inventory.
2. **Backlog Settlement Delay**: High ingress throughput creates a settlement backlog (e.g. 19.7s drain delay), delaying invoice creation and revenue recognition.
3. **Split-Brain Compensation Fragility**: Distributed Saga compensations on consumer failure leave orphan reservations or necessitate complex distributed rollback choreography.

### Decision
Transition the core transactional business operations into a **Modular Monolith ACID Core Kernel** using a unified Unit of Work (`CreateOrderAtomic`), while scoping NATS JetStream strictly to satellite notifications and downstream integrations:
1. **Single ACID Transaction (Unit of Work)**:
   - Order placement, customer credit limit deduction, physical stock reservation (conditional `UPDATE ... WHERE available >= qty`), and GAAP-compliant double-entry accounting entries (`Dr. 1100 AR / Cr. 4001 Sales`) execute within a single atomic RDBMS transaction (`*sql.Tx` / `pgx.Tx`).
   - If any step fails (insufficient stock, credit exceeded, ledger debit/credit mismatch), the transaction immediately rolls back at the database level with zero orphaned state.
2. **Transactional Outbox for Satellites**:
   - An event record is atomically inserted into `outbox_events` within the same transaction.
   - The `OutboxDispatcher` reads committed events and publishes them to NATS JetStream for asynchronous distribution to **non-core satellite consumers**: Slack/Email notifications, mobile push alerts, real-time UI dashboard badge updates, and external courier webhooks.
3. **Architectural Separation**:
   - Core transactional invariant: Synchronous, single-database ACID guarantees.
   - Satellite event bus: Asynchronous, at-least-once message streaming with DLQ protection.

### Consequences
- **Positive**:
  - Zero inventory overselling and zero credit limit race conditions.
  - Zero settlement lag: Orders, invoices, and accounting journals are immediately queryable and balanced upon HTTP 201 response.
  - Radical simplification: Eliminates distributed Saga compensation orchestrators for core checkout.
  - Measured benchmark throughput increased from 3,018 "accept rate" TPS to 5,050.4 true "settled rate" TPS with 0s backlog.
- **Negative**:
  - Core transaction requires low-latency RDBMS connection and efficient atomic queries (enforced via single-roundtrip CTEs and conditional updates).
