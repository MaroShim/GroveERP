# Grove System Architecture & Technical Specification

## 1. Executive Summary & Architectural Vision

Grove is a cloud-native, high-throughput hybrid microservice ERP platform built in Go. Designed around the core philosophy **"Develop as a Monolith, Deploy as Microservices"**, Grove enables engineering teams to eliminate local development friction through 0ms in-memory domain invocation while retaining the capability to scale horizontally as independent distributed microservices with zero business code modification.

The platform integrates ByteDance's **CloudWeGo** high-performance stack (Hertz Gateway, Kitex RPC, Netpoll, Sonic JSON) with HashiCorp's battle-tested infrastructure ecosystem (Nomad, Consul, Traefik), dual-engine ACID persistence (PostgreSQL & MariaDB), multi-tier caching (Rueidis CSC L1/L2), distributed concurrency locks (Valkey), event streaming (NATS JetStream), and a zero-build server-driven UI (htmx).

```
+---------------------------------------------------------------------------------------------------------+
|                                           External Ingress & Traffic                                     |
|                                     Traefik Reverse Proxy (Consul Dynamic Catalog)                      |
|                                           Port: 80 / 443 (HTTP/HTTPS)                                   |
+---------------------------------------------------------------------------------------------------------+
                                                       |
                                                       v
+---------------------------------------------------------------------------------------------------------+
|                                       Hertz API Gateway Layer (gateway/)                                |
|   - Netpoll I/O Multiplexing & Sonic SIMD JSON Engine                                                   |
|   - Middleware Chain: RequestID (ULID) > Tracer (OTel) > JWT Auth & RBAC > ErrorHandler                 |
|   - REST API Endpoints (/api/orders, /api/products, /api/auth)                                          |
|   - Interactive Swagger / OpenAPI 3.0 Documentation UI (/swagger)                                       |
|   - Server-Driven Web Management Dashboard (/dashboard via embedded html/template + htmx)              |
+---------------------------------------------------------------------------------------------------------+
                                                       |
                             +-------------------------+-------------------------+
                             |                                                   |
                   [APP_MODE=monolith]                                 [APP_MODE=microservice]
                             |                                                   |
                             v                                                   v
         +---------------------------------------+           +---------------------------------------+
         | In-Memory Hybrid Bridge (0ms latency) |           | Kitex Netpoll RPC Bridge              |
         | Direct Go Interface Dispatch          |           | Inter-Service Distributed RPC         |
         | Zero Network & Serialization Overhead |           | Linux: shmipc-go (Zero-Copy SHM)      |
         +---------------------------------------+           | Darwin: UDS / Loopback TCP            |
                             |                               +---------------------------------------+
                             |                                                   |
                             +-------------------------+-------------------------+
                                                       |
                                                       v
+---------------------------------------------------------------------------------------------------------+
|                                      Domain Microservices Layer (services/)                             |
|   +-------------------+  +-------------------+  +-------------------+  +-------------------+            |
|   |  Product Service  |  | Inventory Service |  |   Order Service   |  |  Billing Service  |            |
|   |  (Catalog & SKU)  |  | (Ledger & Stocks) |  | (Checkout/Outbox) |  | (Double-Entry AR) |            |
|   +-------------------+  +-------------------+  +-------------------+  +-------------------+            |
|             |                      |                      |                      |                      |
|             +------------+---------+-----------+----------+-----------+----------+                      |
+--------------------------|---------------------|----------------------|---------------------------------+
                           v                     v                      v
+------------------------------------+  +--------------------+  +-----------------------------------------+
|   Multi-Tier Caching & Locks       |  |  Event Streaming   |  |   Dual-Engine RDBMS Persistence         |
|   (internal/cache)                 |  |  (internal/event)  |  |   (internal/db - DIP & sqlc)            |
|                                    |  |                    |  |                                         |
|   - L1: Process RAM (Rueidis CSC)  |  |  - NATS JetStream  |  |   - PostgreSQL (pgx/v5)                 |
|   - L2: Valkey Distributed Cluster |  |  - Stream:         |  |   - MariaDB (mysql driver)              |
|   - Concurrency Locks:             |  |    GROVE_EVENTS    |  |   - goose Embedded Migrations           |
|     lock:inventory:item:<sku>      |  |  - Outbox Worker   |  |   - Monotonic ULID Primary Keys         |
+------------------------------------+  +--------------------+  +-----------------------------------------+
```

---

## 2. Core Architectural Subsystems

### 2.1. Hybrid Bridge Routing Engine (`internal/bridge`)

The Hybrid Bridge pattern decouples the invocation mechanism from domain logic. Every microservice implements a standard Go interface defined by Protobuf IDL.

```go
type BridgeRegistry interface {
    Product() ProductBridge
    Inventory() InventoryBridge
    Order() OrderBridge
    Billing() BillingBridge
    Mode() string
    Close() error
}
```

- **In-Memory Mode (`APP_MODE=monolith`)**:
  Instantiates service structs directly in process memory. Calls between Gateway and services execute as standard Go function calls. Latency is essentially zero (nanoseconds), passing pointers safely under immutability conventions.
- **Microservice Mode (`APP_MODE=microservice`)**:
  Instantiates Kitex RPC client stubs. Calls serialize payloads into Protobuf binaries and transmit over high-speed Kitex Netpoll transports with automatic Consul service discovery and circuit breaking.

### 2.2. High-Throughput E2E Transactional Backbone (Rule 8)

The platform demonstrates its transactional integrity through the core 5-step order backbone:

```
[Client] ---> POST /api/orders ---> [Hertz Gateway]
                                           |
    1. Resolve Product & Pricing           v
    [Product Bridge] <---------------------+
    (L1 Rueidis CSC Lookup - 0ms)
                                           |
    2. Acquire Distributed Concurrency Lock v
    [Valkey Lock Manager] <----------------+
    (lock:inventory:item:<sku> - Context Timeout)
                                           |
    3. Validate & Reserve Stock            v
    [Inventory Bridge] <-------------------+
    (Immutable reservation transaction)
                                           |
    4. Commit Order & Outbox Record        v
    [Order Bridge / RDBMS] <---------------+
    (Single Atomic BEGIN ... COMMIT Transaction)
                                           |
    5. Return HTTP 201 Created to Client   v
    [Hertz Gateway] ----------------------> [Client]
                                           |
    6. Asynchronous Background Dispatch    |
    [Outbox Dispatcher] -------------------+ (Polls outbox_events)
            |
            v
    [NATS JetStream: grove.events.order.created]
            |
            v
    [OrderFulfillmentConsumer Worker]
      |---> Inventory: Permanent stock ledger deduction
      |---> Billing: Generate invoice & balanced double-entry journal (AR / Sales)
```

### 2.3. Identity Provider (IdP) & RBAC Security Layer

Following **Rule 1 (PocketBase Isolated IdP)**:
- **PocketBase SQLite**: Stores authentication credentials, password hashes, and roles (`admin`, `operator`, `viewer`). It contains ZERO ERP transactional tables.
- **Hertz Gateway Middleware**:
  - `AuthMiddleware`: Extracts JWT from `Authorization: Bearer <token>` or `grove_token` cookie.
  - `RequireRole(roles...)`: Enforces role hierarchy (`admin` > `operator` > `viewer`).
  - Read operations (viewing catalog, order history) are permitted for `viewer`.
  - Mutating operations (placing orders, modifying catalog) mandate `operator` or `admin`.
- **In-Process Fallback**: Provides offline deterministic accounts (`admin@grove.io`, `operator@grove.io`, `viewer@grove.io`) for hermetic testing.

### 2.4. Dual Storage Persistence & sqlc Multi-Engine

Following **Rule 2 (RDBMS SSOT)** and **Rule 3 (goose Embed)**:
- All ERP business data is stored exclusively in standard RDBMS engines.
- Domain repositories are decoupled via Dependency Inversion:
  ```go
  type OrderRepository interface {
      CreateWithOutbox(ctx context.Context, order *Order, items []*OrderItem, outbox *OutboxEvent) error
      GetByID(ctx context.Context, id string) (*Order, []*OrderItem, error)
      List(ctx context.Context, limit, offset int32) ([]*Order, error)
  }
  ```
- **PostgreSQL**: Handled by `internal/db/postgres` using `jackc/pgx/v5`.
- **MariaDB / MySQL**: Handled by `internal/db/mariadb` using `go-sql-driver/mysql`.
- **goose Migrations**: Embedded DDL migrations in `internal/db/migrations/{postgres,mariadb}/*.sql` executed automatically at binary startup.

### 2.5. Multi-Tier Caching & Distributed Concurrency Control

Following **Rule 7 (Multi-Tier Caching)** and **Rule 13 (High-Throughput Engineering)**:
- **Rueidis Client-Side Caching (CSC)**:
  Uses Redis RESP3 protocol server-assisted client-side caching. Hot catalog items are maintained in process RAM. Invalidation messages are pushed asynchronously by Valkey when data updates occur.
- **Valkey Concurrency Locks**:
  High-frequency inventory reservations acquire distributed locks with bounded TTL (5s) and non-blocking context-aware retries, preventing overselling without deadlocking worker threads.
- **Bytedance Sonic SIMD JSON**:
  Standardized JSON encoding/decoding engine across REST Gateway responses and NATS message bodies, minimizing CPU serialization cycles.

### 2.6. Observability & Distributed Tracing

Following **Rule 9 (Code Hook First)** and **Rule 10 (Production Skeletons)**:
- **OpenTelemetry SDK Integration**:
  Every inbound HTTP request receives a monotonic ULID `X-Request-ID`. Context propagation injects W3C `traceparent` headers across Kitex RPC calls.
- **Jaeger All-in-One**:
  Exported via non-blocking OTLP gRPC (`:4317`). Web dashboard provides direct links to the Jaeger UI (`:16686`) with active TraceID highlights.
- **Structured Zero-Allocation Logging**:
  Standardized on Uber Zap (`internal/logger`). All log entries automatically include `trace_id`, `span_id`, and `service_name`.

---

## 3. Technology Stack & Topology Summary

| Layer | Technology | Role & Justification |
|---|---|---|
| **API Gateway** | CloudWeGo Hertz | Netpoll multiplexing, ultra-low latency REST engine |
| **RPC Framework** | CloudWeGo Kitex | High-concurrency Netpoll RPC with Protobuf fastpb |
| **Ingress Proxy** | Traefik v3 | Dynamic catalog discovery via Consul tags |
| **Service Registry**| HashiCorp Consul | Distributed service registration and health checks |
| **Container Deploy**| HashiCorp Nomad | Lightweight orchestration for monolith and microservices |
| **Identity Provider**| PocketBase | Isolated user credential and RBAC management |
| **Distributed Cache**| Valkey 7 / Rueidis | Client-Side Caching (L1 RAM + L2 Valkey) and locks |
| **Event Broker** | NATS JetStream | At-least-once durable event streaming and outbox dispatch |
| **Primary RDBMS** | PostgreSQL 16 / MariaDB 10 | ACID transactional persistence, sqlc type-safety |
| **Schema Migration**| pressly/goose v3 | Embedded SQL DDL migration executed at startup |
| **Tracing System** | OpenTelemetry + Jaeger | OTLP gRPC distributed trace collection and visualization |
| **Frontend UI** | HTML5 + htmx | Zero-JS buildless server-driven management dashboard |
| **ID Generator** | Monotonic ULID | Append-friendly B-Tree primary keys |
| **Serialization** | Sonic JSON & Protobuf | SIMD-accelerated JSON and binary RPC contracts |
