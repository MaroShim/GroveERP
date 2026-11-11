# Grove High Availability & Fault Tolerance Architecture

This document details the resilience patterns, consensus mechanisms, timeout cascades, and disaster recovery strategies that enable Grove to operate continuously under network partitions, process failures, and transient load spikes.

---

## 1. High Availability Philosophy: Defensive Isolation

In distributed architectures, failures are inevitable. Grove adopts the philosophy that **any subsystem (cache, message broker, database replica, or worker process) can fail at any time without causing total platform failure**.

```
[Inbound Request]
       |
       v
+-----------------------------------------------------------------------------+
| Layer 1: Ingress & Gateway (Active-Active / Dynamic Health Probes)         |
|  - Traefik automatically removes unhealthy Hertz instances via Consul check |
+-----------------------------------------------------------------------------+
       |
       v
+-----------------------------------------------------------------------------+
| Layer 2: Hybrid Bridge (0ms Memory or Resilient RPC with Circuit Breakers)  |
|  - Kitex client-side connection pooling & fast-fail timeouts                |
+-----------------------------------------------------------------------------+
       |
       v
+-----------------------------------------------------------------------------+
| Layer 3: Storage & Cache (Graceful Degradation & Partition Tolerance)      |
|  - Cache Miss / Downtime Fallback: Valkey failure degrades cleanly to DB    |
|  - Dual-Engine RDBMS: Multi-AZ PostgreSQL Streaming Replication or MariaDB  |
|  - Transactional Outbox: NATS downtime buffers events safely in DB outbox   |
+-----------------------------------------------------------------------------+
```

---

## 2. Layered Timeout Hierarchy (Rule 10 - Principle 5)

To prevent cascading failure and thread starvation during upstream slowdowns, timeouts are strictly hierarchical. Downstream calls must fail significantly faster than upstream callers:

$$\text{Timeout}_{\text{Gateway}} (5.0\text{s}) > \text{Timeout}_{\text{RPC}} (2.0\text{s}) > \text{Timeout}_{\text{DB}} (1.5\text{s}) > \text{Timeout}_{\text{Cache}} (0.2\text{s})$$

- **Gateway Timeout (5.0s)**: Maximum lifespan of an inbound HTTP connection.
- **RPC Client Timeout (2.0s)**: Guarantees Kitex RPC calls abort before the Gateway client cancels.
- **RDBMS Context Timeout (1.5s)**: Aborts slow SQL queries and releases database pool connections.
- **Cache Timeout (0.2s)**: If Valkey or Redis fails to respond within 200ms, the operation falls back immediately to primary storage without holding HTTP request threads.

---

## 3. Subsystem Fault Tolerance Strategies

### 3.1. Message Broker Partition Tolerance (NATS JetStream)
If NATS JetStream is temporarily unreachable or undergoing maintenance:
1. The **Order Service continues taking orders normally**.
2. Order mutations and outbox records commit atomically to the primary RDBMS.
3. The `OutboxDispatcher` detects NATS disconnection, enters an exponential backoff loop, and safely preserves pending events in `outbox_events`.
4. As soon as NATS recovers, the dispatcher resumes batch streaming with zero lost transactions.

### 3.2. Cache Outage Fallback (Rueidis L1/L2)
If Valkey goes offline:
1. Rueidis L1 Client-Side Cache serves existing in-memory entries until TTL expiration.
2. Uncached lookups gracefully bypass Valkey and query primary PostgreSQL/MariaDB directly.
3. Circuit breakers in `internal/cache` log warning diagnostics and prevent connection pool storms.

### 3.3. Graceful Shutdown & Zero-Downtime Rolling Deploys (Rule 10 - Principle 3)
Upon receiving `SIGTERM` or `SIGINT`:
1. Traefik / Consul marks the instance as `Draining` and ceases routing new inbound requests.
2. Hertz Gateway waits up to 10 seconds for in-flight requests to complete cleanly (`server.Shutdown(ctx)`).
3. Background workers (`OutboxDispatcher`, event/notification consumers) finish their active batch before closing channels.
4. Database connection pools and Valkey clients close idempotently via `sync.Once`.

---

## 4. Disaster Recovery & RPO / RTO Targets

| Disaster Scenario | Recovery Objective | Mitigation Mechanism |
|---|---|---|
| **Process Crash (Nomad / Docker)** | RTO < 5s, RPO = 0 | Nomad automatically restarts failed allocations; Consul routes traffic to healthy peers |
| **PostgreSQL Primary Node Loss** | RTO < 30s, RPO < 1s | Automated Patroni / pg_auto_failover promotes synchronous hot standby replica |
| **Data Center Network Partition** | RTO < 10s, RPO = 0 | Raft consensus in HashiCorp Consul and NATS JetStream clusters maintains quorum |
| **Accidental Data Corruption** | RTO < 1hr, RPO < 5m | Point-in-time recovery (PITR) via PostgreSQL WAL archiving and daily snapshot backups |
