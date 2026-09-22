# Grove Operational Diagnostics & Troubleshooting Runbook

This runbook provides actionable procedures for diagnosing anomalies, resolving infrastructure disconnections, and debugging inter-service communication issues in Grove.

---

## 1. Quick Diagnostic Triage

When observing unexpected behavior, run the automated health check:

```bash
# Run Grove self-diagnostic health check
./bin/grove doctor

# Inspect Docker infrastructure status
make dev-status

# Check real-time infrastructure logs
make dev-logs
```

---

## 2. Common Issues & Resolution Playbooks

### 2.1. Port Conflict on Startup (`address already in use`)
* **Symptom**: `grove run` fails with `listen tcp :8080: bind: address already in use` or Docker containers fail to bind ports 5432 / 6379 / 4222.
* **Diagnosis**: An existing instance of Grove or a system PostgreSQL/Redis service is occupying the port.
  ```bash
  # Check which process is holding port 8080 or 5432
  lsof -i :8080
  lsof -i :5432
  ```
* **Resolution**:
  - Terminate the conflicting process: `kill -9 <PID>`
  - Or override the port via environment variables: `PORT=8081 grove run --mode=monolith`

### 2.2. Database Connection Refused or Migration Failure
* **Symptom**: Logs display `postgres ping failed: connect: connection refused` or `failed to run migrations`.
* **Diagnosis**: PostgreSQL container is either not running or still initializing.
  ```bash
  docker compose -f deploy/docker/docker-compose.yml ps postgres
  ```
* **Resolution**:
  1. Restart the database container: `docker compose -f deploy/docker/docker-compose.yml restart postgres`
  2. Verify credentials in environment: `GROVE_DB_HOST=127.0.0.1 GROVE_DB_PORT=5432 GROVE_DB_USER=postgres GROVE_DB_PASSWORD=grove_dev_pass`
  3. Re-run embedded migrations: `grove db migrate --driver=postgres`

### 2.3. Valkey / Redis Cache Connection Failure
* **Symptom**: Logs show `failed to ping valkey/redis: dial tcp 127.0.0.1:6379: connect: connection refused`.
* **Diagnosis**: Valkey container stopped or network unreachable.
* **Resolution**:
  - Check container state: `docker compose -f deploy/docker/docker-compose.yml ps valkey`
  - In local development, Grove's `cache` module falls back gracefully, but inventory concurrency locks require Valkey. Restart via `grove dev up`.

### 2.4. NATS JetStream Consumer Inactivity / Stalled Outbox
* **Symptom**: Orders are committed to `orders` table, but inventory remains un-deducted and journal entries are not created in billing.
* **Diagnosis**:
  1. Query pending outbox entries in database:
     ```sql
     SELECT id, event_type, status, retry_count FROM outbox_events WHERE status = 'PENDING';
     ```
  2. Check if NATS stream exists:
     ```bash
     docker exec -it grove-nats nats stream ls
     ```
* **Resolution**:
  - Verify `OutboxDispatcher` is running in `grove run` output logs.
  - Restart the fulfillment worker or purge poison messages if an invalid payload format was recorded.

### 2.5. PocketBase IdP Authentication Rejection
* **Symptom**: Login modal displays `Authentication failed: invalid email or password`.
* **Diagnosis**: In offline development mode, use standard deterministic credentials:
  - `admin@grove.io` / `grove1234!` (Admin role)
  - `operator@grove.io` / `grove1234!` (Operator role)
  - `viewer@grove.io` / `grove1234!` (Viewer role)
* **Resolution**: If using live PocketBase container, navigate to [http://localhost:8090/_/](http://localhost:8090/_/) and verify the `users` collection contains the target account with appropriate `role` column value.
