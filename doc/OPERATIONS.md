# Grove Production Deployment & Operations Runbook

This guide details deployment models, operational runbooks, infrastructure supervision, disaster recovery, and production health verification for Grove.

---

## 1. System Requirements & Port Architecture

### 1.1. Network Port Map

The following ports must be accessible internally or externally depending on service role:

| Service | Port | Protocol | Scope | Description |
|---|---|---|---|---|
| **Traefik Ingress** | `80` / `443` | HTTP/HTTPS | Public | Ingress reverse proxy with dynamic routing |
| **Traefik Dashboard** | `8088` | HTTP | Internal | Ingress routing status dashboard |
| **Hertz API Gateway** | `8080` | HTTP | Internal / Ingress | REST API, Swagger UI, Web Management Dashboard |
| **Consul Registry** | `8500` | HTTP | Internal | Service discovery and health monitoring |
| **PocketBase IdP** | `8090` | HTTP | Internal | Isolated authentication and admin UI (`/_/`) |
| **PostgreSQL** | `5432` | TCP | Internal | Primary transactional RDBMS (Default SSOT) |
| **MariaDB** | `3306` | TCP | Internal | Alternative transactional RDBMS |
| **Valkey** | `6379` | TCP / RESP3 | Internal | L2 cache and distributed concurrency lock manager |
| **NATS JetStream** | `4222` | TCP | Internal | Message broker and event stream exchange |
| **Jaeger UI** | `16686` | HTTP | Internal | Distributed tracing search and waterfall UI |
| **Jaeger OTLP** | `4317` | gRPC | Internal | OpenTelemetry OTLP trace span ingest |
| **Product Kitex RPC** | `8881` | TCP / UDS | Internal | Product catalog microservice RPC endpoint |
| **Inventory Kitex RPC**| `8882` | TCP / UDS | Internal | Inventory ledger microservice RPC endpoint |
| **Order Kitex RPC** | `8883` | TCP / UDS | Internal | Order checkout microservice RPC endpoint |
| **Billing Kitex RPC** | `8884` | TCP / UDS | Internal | Billing & accounting microservice RPC endpoint |

---

## 2. Local Infrastructure Management (`grove dev`)

The local development environment uses Docker Compose to orchestrate the 8 core infrastructure components:

```bash
# 1. Start all 8 infrastructure containers (Valkey, NATS, PG, MariaDB, Consul, Traefik, PocketBase, Jaeger)
grove dev up
# Or using Makefile
make dev-up

# 2. Check health status of all infrastructure services
grove dev status
# Or using Makefile
make dev-status

# 3. View live logs from infrastructure containers
make dev-logs

# 4. Stop infrastructure cleanly
grove dev down
# Or using Makefile
make dev-down

# 5. Clean teardown and reset persistent volume data
make dev-clean
```

---

## 3. Database Schema Migrations (`grove db`)

Grove embeds SQL migrations into the single binary using `pressly/goose/v3`:

```bash
# Execute PostgreSQL migrations
grove db migrate --driver=postgres

# Execute MariaDB migrations
grove db migrate --driver=mariadb
```

---

## 4. Platform Execution Modes (`grove run`)

### 4.1. Monolith Mode (Recommended for Local Dev & Small Deployments)
In monolith mode, Hertz Gateway, domain services, cache, and outbox dispatchers run in a single process. Inter-service calls execute in-memory with 0ms latency.

```bash
# Run monolith on port 8080 (PostgreSQL backend)
grove run --mode=monolith

# Run monolith with MariaDB backend
DB_DRIVER=mariadb grove run --mode=monolith

# Run monolith with OpenTelemetry tracing enabled
grove run --mode=monolith --enable-tracer
```

### 4.2. Microservice Mode (Distributed RPC Architecture)
In microservice mode, each component runs as an independent daemon communicating over Kitex Netpoll RPC and registered with Consul.

```bash
# Terminal 1: Run Product Service daemon
grove run --mode=microservice --service=product

# Terminal 2: Run Inventory Service daemon
grove run --mode=microservice --service=inventory

# Terminal 3: Run Order Service daemon
grove run --mode=microservice --service=order

# Terminal 4: Run Billing Service daemon
grove run --mode=microservice --service=billing

# Terminal 5: Run Hertz API Gateway
grove run --mode=microservice --service=gateway
```

---

## 5. HashiCorp Nomad Cluster Deployment (`grove deploy`)

Grove includes production-ready Nomad job specifications in `deploy/nomad/`:

```bash
# Dry-run validation of Nomad HCL specifications
grove deploy --env=prod --mode=monolith --dry-run
grove deploy --env=prod --mode=microservice --dry-run

# Deploy single-binary Monolith job to Nomad cluster
grove deploy --env=prod --mode=monolith

# Deploy distributed Microservices job topology to Nomad cluster
grove deploy --env=prod --mode=microservice
```

---

## 6. Self-Diagnostic Health Verification (`grove doctor`)

To verify system prerequisites and detect configuration anomalies before launching services, run:

```bash
./bin/grove doctor
```

Checks performed:
- Go toolchain version (>= 1.22)
- Docker daemon connectivity
- Local port availability (8080, 5432, 3306, 6379, 4222, 8500, 16686)
- Database connectivity and schema migration status
