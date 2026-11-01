# Contributing to GroveERP

Thank you for your interest in contributing to **GroveERP**! GroveERP is a high-performance, cloud-native hybrid microservice ERP platform written in Go.

We maintain high standards for data safety, crash prevention, determinism, and performance. Please read this guide thoroughly before submitting pull requests.

---

## 1. Guiding Principles & Core Invariants

1. **Develop as a Monolith, Deploy as Microservices (Hybrid Bridge Pattern)**:
   - Business logic must never assume a specific deployment topology. All inter-module communication goes through `internal/bridge/` interfaces.
2. **Dual RDBMS SSOT & Zero ORM**:
   - Dual-dialect code generation via `sqlc` for PostgreSQL 16 / LionSQL (`pgx/v5`) and MariaDB 11 / MySQL (`mysql`).
   - Embedded DDL migrations via `goose` (`//go:embed`) with strictly balanced `+goose Up` and `+goose Down`.
   - Never introduce heavy ORMs (GORM, Ent).
3. **Protobuf IDL SSOT**:
   - All cross-service contracts and models are defined in `idl/proto/*.proto`. Run `grove idl gen` to regenerate stubs.
4. **Hermetic Fast-Path Testing First**:
   - Every domain entity and ledger invariant must be verified in the in-memory test harness (`internal/hermetic`) before hitting physical databases.
5. **Radical KISS & No Decorative Emojis**:
   - Strictly avoid decorative emojis in code, comments, commit messages, and documentation to maintain a professional engineering tone.

---

## 2. 3-Stage Pre-Commit Pipeline (Rule 16)

All feature additions, refactoring, and code modifications must pass the following 3 stages in order before submitting a pull request:

```
[1. Build]              [2. Test]                         [3. Commit]
go build ...       ──>  ./bin/grove test --hermetic ──>   git commit -m "feat(...): ..."
(Compile & Types)       go test -v -race ./...            (Conventional Commits)
                        (100% PASS, 0 Data Races)
```

### Stage 1: Build & Type Integrity
```bash
go build -buildvcs=false -o bin/grove ./cmd/grove
```

### Stage 2: Deterministic Testing
```bash
# 1. Fast hermetic E2E test suite (< 2ms)
./bin/grove test --hermetic

# 2. Race detector across all packages
go test -v -race ./...
```

### Stage 3: Conventional Commit Formatting
All commit messages must strictly follow the [Conventional Commits](https://www.conventionalcommits.org/) standard with zero emojis:
```
feat(procurement): add PO receiving and 3-way matching AP journal
fix(inventory): guard against duplicate outbox deduction under lock
docs(license): update NOTICE third-party copyright declarations
test(hrm): add attendance status boundary unit tests
```

---

## 3. Local Development Setup

### Prerequisites
- Go 1.22 or higher
- Docker & Docker Compose
- `protoc` (optional, for Protobuf IDL generation)

### Setup Steps
```bash
# 1. Clone the repository
git clone https://github.com/MaroShim/GroveERP.git
cd GroveERP

# 2. Start local infrastructure stack (Postgres, MariaDB, Valkey, NATS, PocketBase, Jaeger)
make dev-up

# 3. Apply embedded database migrations
make migrate-pg
make migrate-mariadb

# 4. Verify system health
go build -o bin/grove ./cmd/grove
./bin/grove doctor

# 5. Run local monolith runtime
./bin/grove run --mode=monolith
```

Visit the Web Dashboard at `http://localhost:8080/dashboard` and OpenAPI Swagger UI at `http://localhost:8080/swagger`.

---

## 4. Documentation Standards

1. **Language Suffix Invariance**:
   - English documentation must use standard `*.md` filenames (e.g. `doc/ARCHITECTURE.md`, `README.md`).
   - Korean documentation must strictly use `*.ko.md` filenames (e.g. `doc/MODULE_HRM_AND_ORGANIZATION.ko.md`, `GEMINI.ko.md`).
2. **Cumulative Changelog Maintenance (`CHANGELOG.md`)**:
   - All user-facing features, fixes, and architectural adjustments must be recorded under `## [Unreleased]` in `CHANGELOG.md` following [Keep a Changelog](https://keepachangelog.com/).
3. **Plan Persistence (`notes/*_PLAN.ko.md`)**:
   - Major structural designs must be persisted as markdown plans under `notes/` before implementation.

---

## 5. Submitting Pull Requests

1. Fork the repository and create your branch from `main`:
   ```bash
   git checkout -b feat/your-feature-name
   ```
2. Implement your changes following the rules above.
3. Verify that `./bin/grove test --hermetic` and `go test -v -race ./...` pass with 100% success and 0 data races.
4. Push your branch and open a Pull Request against `main`. Describe your motivation, architectural considerations, and verification results in the PR description.
