# Dual Database Parity & SQL Engine Guide (`doc/DUAL_DATABASE_PARITY.md`)

> **문서 버전**: v1.0 (2026-10-08)  
> **상태**: Standard Database Architecture Specification  
> **관련 모듈**: `internal/db`, `cmd/grove`, `sqlc.yaml`, `deploy/docker`  
> **관련 규칙**: Rule 2 (RDBMS SSOT 및 듀얼 스토리지), Rule 3 (goose 마이그레이션 및 //go:embed), Rule 10 (감사 추적 및 타임아웃)

---

## 1. 개요 및 설계 철학 (Overview & DIP Architecture)

Grove는 특정 데이터베이스 벤더에 대한 종속성을 배제하고 배포 환경의 인프라 요건에 유연하게 대응하기 위해, **PostgreSQL**과 **MariaDB(MySQL 방언)**를 모두 일급 시민(First-Class Citizen)으로 지원합니다.

* **DIP(의존성 역전 원칙) 준수**: 도메인 서비스(Order, Inventory, Billing 등)는 RDBMS 드라이버를 직접 참조하지 않고 `db.Repository` 인터페이스에만 의존합니다.
* **런타임 교체**: 바이너리 재컴파일 없이 환경변수 `DB_DRIVER=postgres` 또는 `DB_DRIVER=mariadb` 하나로 완전히 동일한 비즈니스 로직을 수행합니다.

```text
                  [Domain Services: Order / Inventory / Billing]
                                        │
                                        ▼ (DIP)
                           [db.Repository Interface]
                                        │
                 ┌──────────────────────┴──────────────────────┐
                 ▼                                             ▼
     [PostgresRepository]                             [MariaDBRepository]
  (internal/db/repo_postgres.go)                  (internal/db/repo_mariadb.go)
                 │                                             │
                 ▼                                             ▼
         [pgx/v5 Driver]                                [go-sql-driver/mysql]
                 │                                             │
                 ▼                                             ▼
          PostgreSQL 16                                    MariaDB 11
```

---

## 2. sqlc 멀티 엔진 코드 생성 (`sqlc.yaml`)

단일 SQL 쿼리 정의 파일(`internal/db/queries/*.sql`)로부터 각각의 방언에 최적화된 Go 코드를 독립적으로 자동 생성합니다:

```yaml
version: "2"
sql:
  - schema: "internal/db/migrations/postgres"
    queries: "internal/db/queries/postgres"
    gen:
      go:
        package: "postgres"
        out: "internal/db/postgres"
        sql_package: "pgx/v5"
  - schema: "internal/db/migrations/mariadb"
    queries: "internal/db/queries/mariadb"
    gen:
      go:
        package: "mariadb"
        out: "internal/db/mariadb"
        sql_package: "database/sql"
```

- **PostgreSQL**: `pgx/v5` 네이티브 드라이버를 사용하여 제로카피 바이너리 프로토콜 및 최고 성능 달성.
- **MariaDB**: 표준 `database/sql` 및 `go-sql-driver/mysql` 호환성 보장.

---

## 3. 방언 차이점 및 대응 전략 (Dialect Nuances & Solutions)

| 영역 (Domain) | PostgreSQL (pgx/v5) | MariaDB / MySQL (database/sql) | Grove 표준 대응 전략 |
| :--- | :--- | :--- | :--- |
| **파라미터 플레이스홀더** | `$1, $2, $3` | `?, ?, ?` | `sqlc`가 방언에 맞게 각각 생성 |
| **신규 삽입 ID 반환** | `INSERT ... RETURNING id` | `LastInsertId()` 또는 사전 생성 | **ULID 표준(Rule 13.4)**을 적용하여 앱 레벨에서 ID를 사전 채번 후 INSERT |
| **동시성 잠금 (Locking)** | `FOR UPDATE SKIP LOCKED` | `FOR UPDATE SKIP LOCKED` (10.6+) | 아웃박스 인출 시 두 엔진 모두 `SKIP LOCKED` 지원 |
| **배열/슬라이스 쿼리** | `id = ANY($1::text[])` | `id IN (?, ?, ...)` 동적 생성 | 배치 갱신 시 슬라이스 인자 변환 레이어 제공 |
| **타임스탬프 저장** | `TIMESTAMPTZ` (UTC 고정) | `DATETIME(6)` / `TIMESTAMP` | 마이그레이션 DDL에서 UTC 기준 마이크로초 정밀도 일원화 |
| **감사 추적 4대 컬럼** | `created_at`, `created_by` 등 | 동일 규격 강제 (Rule 10.4) | 모든 비즈니스 DDL에 동일한 NOT NULL 메타데이터 컬럼 강제 |

---

## 4. goose 임베디드 마이그레이션 (`//go:embed`)

모든 DDL 스키마는 단일 바이너리에 내장되어 앱 구동 시 자동 마이그레이션을 지원합니다:

```text
internal/db/migrations/
├── postgres/
│   ├── 00001_init_schema.sql
│   └── 00002_add_audit_trail.sql
└── mariadb/
    ├── 00001_init_schema.sql
    └── 00002_add_audit_trail.sql
```

### CLI 마이그레이션 명령

```bash
# PostgreSQL 마이그레이션 적용
grove db migrate --driver=postgres

# MariaDB 마이그레이션 적용
grove db migrate --driver=mariadb

# 데모 데이터 주입
grove db seed --driver=postgres
grove db seed --driver=mariadb
```

---

## 5. 듀얼 DB 패리티 검증 가이드 (Parity Testing Procedure)

개발 및 배포 전 다음 명령어로 양대 데이터베이스의 동일 동작성을 100% 검증합니다:

```bash
# 1. PostgreSQL 기반 E2E 벤치마크
DB_DRIVER=postgres grove run --mode=monolith &
grove bench --concurrency 20 --duration 5s

# 2. MariaDB 기반 E2E 벤치마크 (재컴파일 없이 드라이버 스위칭)
DB_DRIVER=mariadb grove run --mode=monolith &
grove bench --concurrency 20 --duration 5s
```
