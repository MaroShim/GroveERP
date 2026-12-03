# Grove LionSQL TDS(1433) 및 T-SQL Stored Procedure 본체 통합 계획 (`LIONSQL_TDS_INTEGRATION_PLAN.ko.md`)

> - **최초 작성일**: 2026-12-03
> - **상태**: Planned (설계 및 구현 계획 수립)
> - **관련 문서**: [`notes/PERFORMANCE_AND_STABILITY_REPORT.ko.md`](PERFORMANCE_AND_STABILITY_REPORT.ko.md), [`notes/GROVE_BENCHMARK_CONCURRENCY_OPTIMIZATION_PLAN.ko.md`](GROVE_BENCHMARK_CONCURRENCY_OPTIMIZATION_PLAN.ko.md), [`notes/WRITABLE_CTE_BYTECODE_LOWERING_PLAN.ko.md`](WRITABLE_CTE_BYTECODE_LOWERING_PLAN.ko.md)
> - **관련 규정**: `[INVARIANT:RdbmsSsotCqrs]`, `[INVARIANT:HighThroughputBaseline]`, `[RULE:ModularInterface]`, `[RULE:StaticBinary]`, `[RULE:PipelineVerification]`

---

## 1. 배경 및 목적

현재 Grove 본체는 `--driver=lionsql` 실행 시 `IsPostgresCompatible` 분기를 통해 **PGWire 프로토콜(`pgx/v5`, 5433 포트)**로 연결되며, PostgreSQL 16과 동일한 SQL 쿼리(`sqlc`) 및 `goose` 마이그레이션 경로를 공유한다.

그러나 기존 성능 실측 보고서([`notes/PERFORMANCE_AND_STABILITY_REPORT.ko.md`](PERFORMANCE_AND_STABILITY_REPORT.ko.md))에서 확인된 바와 같이, LionSQL의 최대 성능은 **TDS 프로토콜(1433 포트) + 사전 컴파일된 T-SQL Stored Procedure(VDBE 바이트코드 직결) + `OUTPUT inserted.*` 단일 B-Tree 프로젝션** 경로에서 발휘된다.

- **PostgreSQL 16 (5432, Writable CTE)**: 4,546.6 TPS (50 워커 E2E) / 2,890.4 TPS (핫스팟 재고 선점)
- **LionSQL TDS (1433, T-SQL SP)**: **7,100.9 TPS** (핫스팟 재고 선점, PG 16 대비 +145.7%), **5,913 TPS** (주문 생성), **5,376 TPS** (복식부기 분개)

본 계획의 목표는 별도 벤치마크 스크립트에만 머물러 있던 LionSQL TDS(1433) 및 T-SQL Stored Procedure 가속 경로를 Grove 애플리케이션 본체(`internal/db`, `cmd/grove`)에 정식 아키텍처로 통합하여, 비즈니스 로직 수정 없이 설정 전환만으로 극한 처리량을 활용할 수 있게 만드는 것이다.

---

## 2. 핵심 아키텍처 설계 원칙

### 2.1. 도메인 서비스 무수정 (`[INVARIANT:RdbmsSsotCqrs]`, `[RULE:ModularInterface]`)
- `services/*` 도메인 서비스 및 `internal/bridge/orchestrator.go`는 오직 `internal/db`의 인터페이스(`RepositoryRegistry`, `UnitOfWork`, `InventoryReturningRepository` 등)에만 의존한다.
- 신규 TDS 구현체는 `internal/db` 내부에 캡슐화하여 기존 `postgres`, `mariadb`, `hermetic` 엔진과 동일한 계약과 에러 타입(`ErrDuplicateKey`, `ErrInsufficientStock`, `ErrCreditLimitExceeded`, `ErrUnbalancedJournal`)을 반환한다.

### 2.2. Control Plane(PGWire) vs Data Plane(TDS) 듀얼 포트 하이브리드 전략
LionSQL은 단일 데이터 저장소 위에서 **PGWire(5433)**와 **TDS(1433)**를 동시에 서빙할 수 있다. 모든 저빈도 DDL과 관리 쿼리를 T-SQL 방언으로 중복 포팅하는 대신(Radical KISS), 역할을 다음과 같이 분리하는 방안을 기본 전략으로 채택한다.

| 계층 | 담당 프로토콜 / 드라이버 | 역할 및 대상 | 비고 |
|---|---|---|---|
| **Control Plane** | PGWire (`pgx/v5`, 기본 5433) | `goose` DDL 마이그레이션, `grove seed`, 저빈도 마스터 조회/관리 CRUD | 기존 `internal/db/migrations/postgres/*.sql` 및 `sqlc` 100% 재사용 |
| **Data Plane (Hot-Path)** | TDS (`go-mssqldb`, 기본 1433) | 주문 체결, 재고 선점/차감, 여신 한도 차감, 복식부기 전표 기표, 아웃박스 삽입 | 사전 컴파일된 `EXEC sp_...` 및 `OUTPUT inserted.*` 단일 RPC 실행 |

> **단일 TDS 포트(`--driver=lionsql-tds`) 지원 검토**:
> 만약 운영 환경에서 PGWire 포트를 닫고 TDS 1433 포트만 노출해야 하는 경우를 대비해, `tdsRegistry`가 `UnitOfWork` 및 핵심 핫패스/일반 레포지토리 전체를 `go-mssqldb`로 직접 처리할 수 있도록 인터페이스를 완전 구현하되, DDL 마이그레이션은 PGWire 또는 TDS 호환 DDL 부트스트랩으로 단계적 지원한다.

### 2.3. 순수 Go 정적 바이너리 유지 (`[RULE:StaticBinary]`)
- TDS 드라이버로 순수 Go 구현체인 `github.com/microsoft/go-mssqldb`를 채택하여 `CGO_ENABLED=0` 단일 정적 바이너리 빌드 제약을 100% 유지한다.

---

## 3. 단계별 구현 계획 (Phase 1 ~ Phase 4)

### Phase 1: 드라이버 의존성 및 CLI/설정 계층 확장
1. **패키지 의존성 추가 (`go.mod`)**
   - `github.com/microsoft/go-mssqldb` 추가 및 `go mod tidy` 검증.
2. **드라이버 상수 및 헬퍼 확장 (`internal/db/migrator.go`, `internal/db/factory.go`)**
   - `DriverLionSQLTDS = "lionsql-tds"` 상수 및 `IsTDSCompatible(driver string) bool` 헬퍼 추가.
   - `RepositoryConfig`에 `TDSDSN string` (선택적 Data Plane 가속 DSN) 또는 `Driver: "lionsql-tds"` 분기 추가.
   - `sql.Open("sqlserver", dsn)` 커넥션 풀 구성 (`SetMaxOpenConns(256)`, `SetMaxIdleConns`, `SetConnMaxLifetime`, 10초 Ping 타임아웃).
3. **CLI 플래그 및 12-Factor 환경변수 연결 (`cmd/grove/main.go`)**
   - `--driver` 옵션에 `lionsql-tds` 추가 (`postgres | mariadb | mysql | lionsql | lionsql-tds`).
   - 환경변수 `LIONSQL_TDS_DSN` 지원 (`CLI Flag > DB_DSN > LIONSQL_TDS_DSN > Default`).

### Phase 2: LionSQL T-SQL Stored Procedure 부트스트랩 체계화
1. **임베디드 SP SQL 정의 (`internal/db/migrations/lionsql_sp/*.sql`)**
   - `//go:embed`를 통해 Grove 바이너리 내부에 LionSQL 전용 T-SQL Stored Procedure 스크립트 내장.
   - 핵심 프로시저 목록:
     - `sp_ReserveInventory`: `UPDATE inventories ... OUTPUT inserted.*` 기반 단일 B-Tree 탐색 재고 선점 + 수불 이력(`inventory_transactions`) 원자적 기록.
     - `sp_DeductInventory`: 실물 출고 차감 + `OUTPUT inserted.*` 반환.
     - `sp_AdjustCustomerBalance`: 여신 한도 검사(`outstanding_balance + amount <= credit_limit`) 및 조건부 원자적 잔액 갱신.
     - `sp_CreateOrderWithOutbox`: `orders`, `order_items`, `outbox_events` 단일 SP 원자적 커밋 및 멱등키(`UNIQUE`) 충돌 처리.
     - `sp_CreateOrderAtomic`: 여신 검증 + 재고 선점 + 주문 생성 + 복식부기 매출 분개(`Dr. 1100 / Cr. 4001`) + 아웃박스 기록을 단일 TDS RPC로 일괄 체결하는 코어 커널 SP.
     - `sp_CreateJournalEntry`: 대차평형 검증 포함 `journal_entries` + `journal_lines` 기표 SP.
     - `sp_CancelOrderAtomic`: 주문 취소 + 재고 환출 + 역분개 + 여신 복원 일괄 SP.
2. **멱등 프로시저 배포기 (`internal/db/sp_bootstrap.go`)**
   - `grove migrate --driver=lionsql-tds` 실행 시 또는 `tdsRegistry` 초기화 시 `CREATE OR ALTER PROCEDURE` 스크립트를 멱등적으로 적용하는 부트스트랩 로직 구현.

### Phase 3: `tdsRegistry` 및 `UnitOfWork` 구현 (`internal/db/repo_lionsql_tds.go`)
1. **`tdsRegistry` 구조체 및 커넥션 관리**
   - `RepositoryRegistry` 및 `UnitOfWorkProvider` 인터페이스 구현.
   - 선택적 Dual-Plane 구성 지원: `tdsPool` (Data Plane 핫패스 SP 전용) + `pgPool` (Control Plane 마스터/조회 Fallback, 설정된 경우).
2. **핫패스 레포지토리 및 `InventoryReturningRepository` 구현**
   - `ReserveReturning`, `ReserveWithTxReturning`, `DeductReturning`이 `EXEC sp_ReserveInventory` / `EXEC sp_DeductInventory`를 호출해 `OUTPUT inserted.*` 결과를 `*db.Inventory` 구조체로 즉시 스캔.
   - `CreateWithOutbox`, `CreateJournal`, `AdjustBalance` 등 고빈도 쓰기 경로를 SP `EXEC` 호출로 연결.
3. **`tdsUOW` 트랜잭션 경계 구현 (`UnitOfWork`)**
   - `*sql.DB.BeginTx(ctx, nil)` 기반 `tdsTx` 구현 및 panic/error 시 자동 `Rollback()`, 정상 종료 시 `Commit()` 보장.
   - 단, `CreateOrderAtomic`처럼 전체가 단일 SP로 묶이는 경로는 내부 `tx` 시작/커밋 오버헤드마저 생략하는 Fast-Path 호출 검토.
4. **에러 매핑 정규화**
   - `go-mssqldb`의 `mssql.Error` 코드(고유 키 위반 `2627`/`2601`, 사용자 정의 `RAISERROR`/`THROW` 기반 재고 부족/여신 초과/대차 불일치 코드)를 `db.ErrDuplicateKey`, `db.ErrInsufficientStock`, `db.ErrCreditLimitExceeded`, `db.ErrUnbalancedJournal`로 정확히 변환.

### Phase 4: 검증, 테스트 및 E2E 벤치마크 통합
1. **단위 테스트 작성 (`internal/db/repo_lionsql_tds_test.go`)**
   - `IsTDSCompatible`, DSN 해석 계층, `mssql.Error` -> `db.Err*` 매핑, SP 파라미터 바인딩 검증.
   - 외부 DB 서버 없이도 `go test -v -race ./...` 100% 통과 보장.
2. **Hermetic 및 빌드 파이프라인 검증 (`[RULE:PipelineVerification]`)**
   - `CGO_ENABLED=0 go build -buildvcs=false -o bin/grove ./cmd/grove`
   - `./bin/grove test --hermetic`
   - `go test -v -race ./...`
3. **실측 벤치마크 비교 (`grove bench`)**
   - 동일 하드웨어 환경에서 `PostgreSQL 16 (5432)` vs `LionSQL PGWire (5433)` vs `LionSQL TDS (1433)` 대상 E2E 주문 체결 벤치마크 수행 및 결과 기록.

---

## 4. 리스크 및 사전 확인 사항

1. **LionSQL 엔진 측 T-SQL SP 호환성 확인**:
   - 과거 벤치마크에서는 단일 워크로드용 SP(`sp_ReserveInventory`, `sp_cancel_order` 등)가 검증되었으나, 전체 코어 커널(`CreateOrderAtomic`, 다중 `order_items` 테이블 반환 매개변수 또는 JSON/구분자 파싱)을 단일 SP로 묶을 때 LionSQL 파서/VDBE가 지원하는 문법 범위(예: TVP vs JSON string/batch `EXEC`)를 Phase 2 착수 시점에 확인해야 한다.
2. **트랜잭션 내 `pgPool` / `tdsPool` 혼용 금지**:
   - 단일 `UnitOfWork` 트랜잭션 블록 내부에 진입한 이후에는 반드시 동일한 TDS `*sql.Tx` 커넥션만 사용해야 ACID 원자성이 깨지지 않는다.
3. **에러 상태 코드 규약 통일**:
   - SP 내부에서 재고 부족(`50001`), 여신 초과(`50002`), 대차 불일치(`50003`) 등 명시적 `THROW` 번호 규약을 정의하여 Go 드라이버 측에서 문자열 파싱이 아닌 정수 에러 코드로 결정론적 분기를 수행한다.
