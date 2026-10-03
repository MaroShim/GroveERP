# MS2: High-Performance Hybrid Microservices Platform

**MS2** is a reference architecture for building scalable, high-performance Go applications that bridge the gap between **Modular Monoliths** and **Distributed Microservices**.

> **Design Philosophy**: "Develop as a Monolith, Deploy as Microservices."

## 🚀 Key Features

### 1. Hybrid Architecture (Code-Toggle)
Switch between monolith and microservices with zero code changes in business logic.
-   **Integrated Mode**: All services run inside `ms2.exe` (Memory calls). perfect for dev/debug.
-   **Remote Mode**: Services run as standalone binaries communicating via **Connect/gRPC**.

### 2. High-Performance Stack
-   **Core**: Go (Golang) 1.25+.
-   **Web Framework**: [Fiber](https://gofiber.io) (Express-style, Fasthttp-based) with Rate Limiting.
-   **RPC**: [Connect-Go](https://connectrpc.com) (gRPC compatible, HTTP/2).
-   **Database**: PostgreSQL with **pgx** driver (Connection Pool tuned).
-   **Caching**:
    -   **L1/L2 Caching**: Using [Rueidis](https://github.com/redis/rueidis) for Client-Side Caching (CSC).
    -   Automatic invalidation and local memory caching for hot keys.
-   **Observability**:
    -   **Logging**: Zero-allocation [Zerolog](https://github.com/rs/zerolog).
    -   **Analytics**: Log aggregation via **Grafana Loki**.

### 3. Resilience & Reliability
-   **Circuit Breaker**: Integrated `gobreaker` interceptors for all remote service calls to prevent cascading failures.
-   **Graceful Shutdown**: Unified lifecycle management ensures zero-downtime deployments.
-   **Idempotency**: Redis-based idempotency keys for critical financial transactions (Billing).

### 4. Modern Infrastructure
-   **Orchestration**: **HashiCorp Nomad** (Simpler alternative to K8s).
-   **Discovery**: **Traefik** (Service catalog & ingress).
-   **Deployment**: Docker Compose for local infra setup.

## 🛠 Directory Structure

```
├── cmd/            # Entry points (f1 CLI)
├── internal/       # Encapsulated Business & Infrastructure Logic
│   ├── auth/       # Auth Service (Domain)
│   ├── payment/    # Payment Service (Domain)
│   ├── store/      # Store Service (Domain)
│   ├── ...         # Other domain services
│   ├── lib/        # Internal libraries (bootstrap, bridge)
│   └── gen/        # Generated code (proto, sqlc)
├── pkg/            # Public reusable libraries (lifestyle, transport, etc.)
├── infrastructure/ # Centralized config & orchestration (Loki, Nomad, etc.)
├── api/            # API definitions (Protobuf)
└── scripts/        # Utility & test scripts
```

## ⚡ Quick Start

### Prerequisites
- Go 1.25+
- Docker & Docker Compose

### 1. Build Binaries
The project includes a unified build script:
```powershell
./build.ps1
# Outputs binaries to bin/ directory
```

### 2. Start Infrastructure
```bash
cd deploy
docker-compose up -d
# Starts Postgres, Redis, Loki, Nomad, Traefik
```

### 3. Run
**Option A: Monolith (Easiest)**
```bash
./bin/f1.exe
```

**Option B: Microservices (via Nomad)**
```bash
nomad job run deploy/ms2.nomad
```

## 📊 Status
| Feature | Status | Tech |
|---------|--------|------|
| Gateway | ✅ | Fiber |
| DB Access | ✅ | pgx/v5 |
| Caching | ✅ | Rueidis (CSC) |
| Resilience | ✅ | Gobreaker |
| Logs | ✅ | Loki |

## 📚 Documentation

-   [Architecture Guide](ARCHITECTURE.md) - Deep dive into Hybrid Architecture and decisions.
-   [Contributing](CONTRIBUTING.md) - Guidelines for developers.
-   [Changelog](CHANGELOG.md) - Check recent updates.
-   [License](LICENSE) - MIT License.
