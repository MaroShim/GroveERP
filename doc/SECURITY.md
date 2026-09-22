# Grove Security Architecture & Hardening Guide

This document details the security principles, authentication mechanics, threat models, and operational hardening guidelines implemented across the Grove hybrid microservice platform.

---

## 1. Core Security Tenets

1. **Defense-in-Depth**: Security controls are enforced across the entire request path: Ingress TLS termination ➔ Gateway JWT validation & RBAC ➔ Inter-service RPC token propagation ➔ Database role isolation.
2. **Identity Decoupling (Rule 1)**: User identity and credential verification are completely isolated in PocketBase IdP. ERP business databases contain zero passwords, salt hashes, or OAuth tokens.
3. **Shell Injection Immunity (Rule 3)**: Process spawning strictly passes parsed argument vectors directly to `exec.Command`. Shell invocation strings (`sh -c`) are prohibited across the platform.
4. **Defensive Path Traversal Protection (Rule 5)**: All filesystem lookups normalize paths via `filepath.Clean` and reject symlinks pointing outside bounded project roots.

---

## 2. Authentication & Authorization Architecture

```
[Web Browser / API Client]
         |
         | 1. POST /api/auth/token (email, password)
         v
[Hertz API Gateway]
         |
         | 2. Proxies credentials to PocketBase REST API
         v
[PocketBase IdP (:8090)]
         | (Verifies hash, creates signed HS256 JWT containing user_id and role)
         |
         v
[Hertz API Gateway]
         | 3. Returns JWT & Sets HttpOnly 'grove_token' cookie
         v
[Client Session Active]
         |
         | 4. Inbound Request with Bearer Token or Cookie
         v
[AuthMiddleware] ---> [RequireRole(operator, admin)] ---> [Protected Domain Handler]
```

### 2.1. Role Hierarchy & Privilege Matrix

Grove implements a three-tier Role-Based Access Control (RBAC) model:

| Role | Hierarchy Level | Catalog Read | Catalog Write | Order Dispatch | System Topology | User Management |
|---|---|---|---|---|---|---|
| `admin` | **Level 3** | Yes | Yes | Yes | Yes | Yes |
| `operator` | **Level 2** | Yes | Yes | Yes | No | No |
| `viewer` | **Level 1** | Yes | No (Forbidden) | No (Forbidden) | No | No |
| `anonymous`| **Level 0** | Yes (Swagger/Livez)| No | No | No | No |

---

## 3. Container & Runtime Hardening

### 3.1. Non-Root Execution in Production Container (Dockerfile)
The production container is packaged as a pure static binary (`CGO_ENABLED=0`) running on Alpine Linux under an unprivileged user:

```dockerfile
# Non-root user declaration
RUN addgroup -g 10001 -S appgroup && \
    adduser -u 10001 -S appuser -G appgroup
USER appuser:appgroup
```

- UID `10001` cannot modify system binaries, install packages, or access host filesystems outside its bound mount.

### 3.2. Secrets Management & 12-Factor Configuration (Rule 10)
Sensitive parameters (DB passwords, JWT signing secret keys, Consul tokens) are NEVER committed to source repositories:
1. Environment variables take highest precedence (`GROVE_DB_PASSWORD`, `GROVE_JWT_SECRET`).
2. Configuration files (`config.yaml`) provide fallback structure.
3. Hardcoded defaults are restricted to offline local testing mock environments.

---

## 4. Threat Model & Mitigations

| Threat Vector | Attack Scenario | Grove Mitigation |
|---|---|---|
| **Inventory Overselling** | Concurrent checkout requests race to claim the last stock unit | Valkey distributed concurrency lock (`lock:inventory:item:<sku>`) with atomic reservation |
| **Duplicate Checkout** | Network retry causes duplicate order and billing charges | Bounded `Idempotency-Key` header verified against unique RDBMS index |
| **Dual-Write Inconsistency**| Database commit succeeds but message broker publish fails | Transactional Outbox pattern commits state and event in single atomic SQL transaction |
| **Denial of Service (DoS)** | Unbounded request queuing exhausts server memory | Layered timeouts: Gateway (5s) > RPC (2s) > DB (1.5s) > Cache (0.2s) |
| **SQL Injection** | Malicious payloads injected into search and filter fields | 100% parameter-bound queries auto-generated via compile-time `sqlc` |
| **Privilege Escalation** | `viewer` user attempts to trigger order dispatch | Hertz `RequireRole` middleware strictly blocks non-operator roles with HTTP 403 Forbidden |
