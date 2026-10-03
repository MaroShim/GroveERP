# MS2 Architecture Guide

This document provides a deep dive into the technical design and architectural decisions of the MS2 platform.

## 1. Hybrid Architecture (The "Monolith-Microservice" Dualism)

### Concept
MS2 is designed to be **deployment-agnostic**. The same codebase can be compiled into:
1.  **Single Monolithic Binary (`mono.exe`)**: All services run in the same process, communicating via Go interfaces.
2.  **Distributed Microservices**: Each service runs in its own process, communicating via gRPC/Connect over network.

### Implementation Details
*   **Service Interfaces**: All domains (Billing, Profile, etc.) are defined by a Go `interface`.
*   **Provider Pattern**: Each service package (`services/xxx`) has a `provider.go`.
    *   It checks a compile-time constant or runtime config.
    *   Returns either a `LocalService` struct (Direct DB access) or a `RemoteService` struct (gRPC Client).
*   **Zero-Overhead Local Ops**: When running locally, network layers are bypassed entirely.

## 2. Communication Layer

*   **Protocol**: [Connect](https://connectrpc.com) (gRPC compatible).
*   **Transport**: HTTP/2 (Cleartext `h2c` for internal mesh).
*   **Serialization**: Protobuf (Google Protocol Buffers).
*   **Resilience**:
    *   **Circuit Breakers**: Implemented via `gobreaker` interceptors on clients.
    *   **Retries**: Managed by `failsafe-go` (planned/optional) or standard retry policies.

## 3. Data & Persistence

*   **Database**: PostgreSQL 16+.
*   **Driver**: `pgx/v5` (High performance, binary protocol).
*   **Connection Pooling**: Tuned in `internal/lib/bootstrap` to handle high-concurrency.
*   **Migrations**: Managed via external tools (e.g., `golang-migrate` - *to be implemented*).
*   **Querying**: Raw SQL or minimal helpers (avoiding heavy ORMs for performance).

## 4. Caching Strategy

*   **Technology**: Redis (Valkey).
*   **Client**: `rueidis` (Auto-pipelining, Server-Assisted Client Side Caching).
*   **Pattern**:
    *   **L1 (Local Memory)**: In-process memory cache, invalidation pushed by Redis.
    *   **L2 (Redis)**: Shared distributed cache.
    *   **Impact**: Profile reads are near-instant (~microseconds) using L1.

## 5. Observability

*   **Structured Logging**: `zerolog`.
    *   Zero allocation path.
    *   JSON output for aggregators.
*   **Log Aggregation**: Grafana Loki.
    *   Logs are streamed to Loki for efficient storage and querying.

## 6. Infrastructure

*   **Nomad**: Orchestrator for scheduling jobs.
*   **Traefik**: Ingress Controller & Reverse Proxy.
## 7. Architectural Invariants (Mandatory Rules)

To maintain performance and reliability, the following rules are enforced in the codebase:

*   **Auth-Gateway Co-location**: The Auth service **must always** run in `local` mode when the Gateway is active. This minimizes latency for every request's authentication check. Enforced in `internal/lib/bridge/bridge.go`.
*   **No Standalone Auth**: The Auth service is not designed to run as a standalone process in production. It must be paired with a Gateway or run in Monolith mode.
*   **Internal Encapsulation**: All business logic and domain services reside in `internal/` (e.g., `internal/auth`) to prevent unintended external dependencies.
