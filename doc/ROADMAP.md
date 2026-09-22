# Grove Platform Evolution Roadmap

This document outlines the evolutionary milestones and technical roadmap for Grove, transitioning from the current foundational architecture to an enterprise-grade, multi-tenant distributed cloud platform.

---

## Milestone 1: Core Architecture & Backbone Foundation (Complete)

- [x] **Single go.mod Monorepo & CLI Entrypoint (`grove`)**
- [x] **Hybrid Bridge Routing Engine** (In-Memory 0ms vs Kitex Netpoll RPC)
- [x] **8-Container Local Infrastructure Stack** (PG, MariaDB, Valkey, NATS, Consul, Traefik, PocketBase, Jaeger)
- [x] **Dual Storage Persistence (DIP)** with `sqlc` PostgreSQL and MariaDB drivers
- [x] **Embedded Schema Migrations** (`pressly/goose/v3` with `//go:embed`)
- [x] **Protobuf Single Source of Truth (SSOT)** with simultaneous Kitex RPC and gRPC stub generation
- [x] **High-Throughput Order Checkout Backbone** with Valkey concurrency locks and Transactional Outbox
- [x] **NATS JetStream Asynchronous Order Fulfillment** (Stock deduction & Double-entry ledger booking)
- [x] **Rueidis Client-Side Caching (CSC L1/L2)** with Sonic SIMD JSON
- [x] **Linux Zero-Copy IPC (`shmipc-go`)** with Darwin UDS fallback
- [x] **Server-Driven Web Management Dashboard** (Pure HTML5 + Go templates + htmx + VS Code light/dark themes)
- [x] **PocketBase Isolated IdP Binding** & RBAC Middleware (`admin`, `operator`, `viewer`)
- [x] **Distributed Tracing** with OpenTelemetry OTLP gRPC and Jaeger integration
- [x] **Interactive OpenAPI 3.0 / Swagger UI** serving directly from Gateway
- [x] **Production Multi-Stage Dockerfile** (`CGO_ENABLED=0`) & GitHub Actions CI/CD Pipeline

---

## Milestone 2: Domain Enrichment & Enterprise ERP Modules (Current)

- [ ] **Customer & Vendor Master Management**: Scaffolding full CRM/Vendor modules via `grove new service customer`
- [ ] **Multi-Currency & Tax Calculation Engine**: Support for VAT, Sales Tax, and real-time exchange rates
- [ ] **Automated Inventory Restocking & Reorder Triggers**: Async replenishment events when stock falls below safety threshold
- [ ] **Billing Invoice PDF Generation & Email Dispatch**: Background worker generating branded invoices and emailing customers
- [ ] **Batch Import / Export Engine**: Bulk CSV/Excel ingestion for catalog items and ledger history
- [ ] **Dashboard Panel Expansion**: Direct live visualization of inventory levels and journal ledger tables on the web UI

---

## Milestone 3: Advanced Cloud-Native Scaling & Multi-Tenancy (Future)

- [ ] **Multi-Tenant Schema Isolation**: Tenant-specific database schemas or row-level security (RLS)
- [ ] **Kubernetes Helm Charts & Kustomize Manifests**: Enterprise cloud deployment alongside Nomad
- [ ] **GraphQL Gateway Federation**: Unified GraphQL endpoint alongside Hertz REST and Kitex RPC
- [ ] **Kafka / Redpanda Secondary Event Sink**: Real-time change data capture (CDC) streaming to analytical data lakes
- [ ] **eBPF-Powered Network Monitoring**: Kernel-level latency diagnostics for inter-microservice IPC
- [ ] **ClickHouse Analytical Store**: High-speed real-time financial reporting and business intelligence cubes
