# GroveERP 모듈러 모놀리스 ACID 코어 커널 전환 리팩토링 계획서

> - **최초 작성일**: 2026-11-10
> - **연계 아키텍처 결정**: [`notes/ADR_0004_MONOLITH_ACID_CORE_KERNEL.ko.md`](ADR_0004_MONOLITH_ACID_CORE_KERNEL.ko.md)
> - **엔지니어링 원칙**: Radical KISS, Deletion-First, 100% Hermetic Test Pass (`grove test --hermetic` & `go test -race ./...`)
> - **목표**: 비동기 Outbox/Saga 분산 부채를 걷어내고, 6대 코어 도메인을 **단일 RDBMS ACID 트랜잭션(Unit of Work)**으로 통합하여 스플릿브레인을 원천 박멸하고 지연 시간을 0ms로 단축한다.

---

## 1. 리팩토링 목표 및 범위 (Scope & Objectives)

### 1.1 핵심 목표
1. **스플릿브레인 원천 소멸**: 주문 취소, 조달 3-Way 입고, 급여 승인 등 수불/기표 행위를 단일 `BEGIN ... COMMIT` 트랜잭션으로 원자적 완결.
2. **도메인 모듈 경계 유지**: 스파게티 결합을 차단하고, 각 도메인 패키지(`services/order`, `services/inventory`, `services/billing` 등)는 독립성을 유지하며 `Tx-Aware Interface`로 결합.
3. **LionSQL 5433 PGWire & SQL Server SP 완벽 지원**:
   - LionSQL 연결 시 **포트 5433 PGWire 프로토콜**을 표준으로 사용하며 `pgx/v5` 풀과 100% 호환.
   - 단일 원자 복합 트랜잭션(주문 생성, 주문 취소, 3-Way 입고)은 **SQL Server 형태의 Stored Procedure(T-SQL VDBE 바이트코드)**를 호출하여 네트워크 RTT 0회 및 극초저지연(~200µs) 처리.
   - 표준 PostgreSQL / MariaDB는 기존 sqlc / 단일 CTE / UnitOfWork 파이프라인으로 동등 동작 보장.
4. **불필요한 분산 인프라 코드 대규모 삭제 (Radical KISS)**:
   - 내부 도메인 동기화용 Transactional Outbox 디스패처 및 폴러 삭제.
   - 3단계 DLQ(`GROVE_EVENTS_DLQ`) 및 지연 AutoReplayer 삭제.
   - 복잡한 분산 Saga 보상 컨슈머 삭제.
5. **NATS JetStream 재배치**: 트랜잭션 정합성 용도를 전면 배제하고, 실시간 대시보드 htmx 푸시 및 외부 웹훅 전송용으로만 경량 유지.

---

## 2. 5단계 리팩토링 실행 계획 (Step-by-Step Execution Plan)

### [Phase 1] 트랜잭션 인프라 및 Unit of Work 표준 구축 (`internal/db`, `internal/hermetic`)
- **작업 내용**:
  1. `internal/db/uow.go`: PostgreSQL/LionSQL(`*pgxpool.Pool`, `pgx.Tx`, 포트 5433 지원) 및 MariaDB(`*sql.DB`, `*sql.Tx`)를 추상화하는 공통 `UnitOfWork` 및 `WithTransaction(ctx, func(tx Tx) error)` 인터페이스 정의.
  2. `internal/db/tx_repositories.go`: `tx`를 전달받아 실행 가능한 도메인 리포지토리 인터페이스 정의 (`OrderTxRepo`, `InventoryTxRepo`, `BillingTxRepo`, `ProcurementTxRepo`, `PayrollTxRepo`).
  3. `internal/db/sp_lionsql.go`: LionSQL 전용 T-SQL Stored Procedure 실행기 (`CALL sp_cancel_order`, `CALL sp_receive_goods`)를 PGWire 5433 포트를 통해 pgx로 직접 호출할 수 있도록 라우팅 인터페이스 마련.
  4. `internal/hermetic`: 인메모리 테스트 하네스(`hermetic`)에도 단일 트랜잭션 롤백/커밋 인터페이스 확장.
- **검증 기준**:
  - `go test -v -race ./internal/db/...` 통과.

---

### [Phase 2] 코어 3대 트랜잭션 파이프라인 전환 (Atomic Core Pipelines)
- **작업 내용**:
  1. **주문 취소 및 재고/회계 원자적 복원 (`CancelOrderTx`)**:
     - `services/order/service.go`: 기존의 `UpdateStatus` + `outbox.Create` 2단계 비원자적 호출 제거.
     - `UnitOfWork`를 통해 단일 트랜잭션 안에서:
       1) `Order.CancelTx`: 주문 상태 `CANCELLED` CAS 갱신.
       2) `Inventory.RestoreTx`: 재고 수불 로그 기록 및 실재고 가산.
       3) `Billing.CreateReversalTx`: 복식부기 역분개 전표 자동 기표 (WORM).
     - 하나라도 실패 시 즉시 자동 롤백.
  2. **조달 입고 3-Way Matching 원자화 (`ReceiveGoodsTx`)**:
     - `services/procurement/service.go`: 기존 4단계 원격 호출 제거.
     - 단일 트랜잭션 안에서:
       1) `Procurement.ReceiveGoodsTx`: 발주서 상태 `RECEIVED` CAS 및 입고증(`goods_receipts`) 생성.
       2) `Inventory.RestockTx`: 창고 실물 재고 증감 및 수불 로그 기록.
       3) `Billing.RecordVendorPaymentTx`: 외상매입금 차변/보통예금 대변 복식부기 전표 자동 기표.
  3. **급여 대장 승인 및 회계 기표 원자화 (`ApprovePayrollTx`)**:
     - `services/payroll/service.go`: 분리되어 있던 `CreateJournal`과 `UpdatePayrollRunStatus`를 단일 트랜잭션으로 통합.
     - `Payroll.ApproveTx`: 급여 대장 상태 `APPROVED` CAS 갱신 + 회계 전표 발행 동시 커밋.
- **검증 기준**:
  - 3개 파이프라인의 에러 주입 테스트 시 100% 롤백되어 중간 상태가 남지 않음을 검증.

---

### [Phase 3] 기준정보 및 여신 실시간 직결 (`Customer`, `Inventory Transfer`)
- **작업 내용**:
  1. **거래처 여신 한도 원자적 통제 (`Customer + Order`)**:
     - 주문 생성 시 여신 검사와 미수금 증가를 단일 트랜잭션으로 결합.
     - 매출채권 수금(`RecordPaymentReceipt`) 시 미수금 차감과 보통예금 입금을 단일 트랜잭션 결합.
  2. **창고 간 재고 이동 물리 원자화 (`TransferStockTx`)**:
     - `services/inventory/service.go`: 앞서 적발된 수불 로그만 남기고 실제 수량을 안 바꾸던 결함(FIX-E-1)을 완치.
     - 단일 트랜잭션 내에서 출발 창고 출고 + 도착 창고 입고 + 수불 로그 2건을 원자적으로 처리.
- **검증 기준**:
  - 여신 한도 초과 시 동시 주문 거절 및 재고 이동 실사 수량 100% 일치 확인.

---

### [Phase 4] 분산 레이어 청소 및 삭제 (Radical KISS: Deletion-First)
- **작업 내용**:
  1. **내부 Outbox 디스패처 및 이벤트 핸들러 제거**:
     - `internal/event/outbox_dispatcher.go`: 내부 도메인 동기화 루프 제거.
     - `services/order/service.go`: `CreateOrder`의 outbox 적재를 외부 알림용으로만 축소.
     - `services/inventory`: NATS 이벤트 리스너에서 `RestoreStock`, `DeductStock` 비동기 호출하던 분산 사가 핸들러 삭제.
  2. **3단계 DLQ 및 AutoReplayer 정리**:
     - 비동기 사가 트랜잭션이 사라졌으므로, 불필요한 DLQ 테이블 폴링 및 재처리 복잡도 제거.
  3. **불필요한 분산 락 제거**:
     - `services/inventory`의 Valkey 분산 락을 RDBMS 단일 원자 조건부 UPDATE(`UPDATE ... WHERE available >= qty RETURNING *`)로 완전 대체.
- **검증 기준**:
  - 코드베이스 수백~수천 라인 삭제 및 불필요한 고루틴/백그라운드 워커 소멸 확인.

---

### [Phase 5] E2E 회귀 검증, 벤치마크 및 문서화 (Pipeline Verification)
- **작업 내용**:
  1. **Hermetic E2E 테스트 갱신 (`grove test --hermetic`)**:
     - 단일 트랜잭션 기반으로 전환된 전체 15단계 비즈니스 시나리오가 1ms 이내(목표: < 500µs)에 100% 통과하도록 테스트 하네스 정비.
  2. **동시성 및 경쟁 상태 검증 (`go test -v -race ./...`)**:
     - 전 패키지 100% PASS 및 0 data races 확인.
  3. **고처리량 TPS 벤치마크 검증 (`bin/grove bench`)**:
     - 불필요한 큐/락 오버헤드 제거로 인한 TPS 향상 실측 (기존 3,018 TPS 대비 단축 지연 시간 확인).
  4. **도큐멘테이션 최신화**:
     - `TODO.md` 완료 체크, `CHANGELOG.md` 기록, `doc/` 내 아키텍처 다이어그램 갱신.

---

## 3. 리팩토링 체크리스트 요약

- [x] **Phase 1: 트랜잭션 인프라 (`internal/db/uow.go`)**
  - [x] `UnitOfWork` 및 `WithTransaction` 인터페이스 구현
  - [x] `sqlc` 및 `pgx` / `mysql` 트랜잭션 리포지토리 매핑
- [x] **Phase 2: 코어 3대 파이프라인 원자화**
  - [x] `CancelOrderTx` (주문취소 + 재고복원 + 역분개) 단일 트랜잭션 통합
  - [x] `ReceiveGoodsTx` (입고증 + 재고증가 + 매입전표) 단일 트랜잭션 통합
  - [x] `ApprovePayrollTx` (대장승인 + 급여전표) 단일 트랜잭션 통합
- [x] **Phase 3: 기준정보 및 수불 완치**
  - [x] `TransferStockTx` 창고 간 실제 물리 재고 원자적 이동 구현
  - [x] `Customer` 여신 실시간 원자적 통제 결합 (`CreateOrderAtomic`)
- [x] **Phase 4: 분산 인프라 부채 삭제 및 방어 (Radical KISS)**
  - [x] 내부 도메인 트랜잭션 완결용 Outbox 의존 제거 및 중복 컨슈머 바이패스
  - [x] 불필요한 DLQ 격리/에러 루프 원천 차단
  - [x] RDBMS 조건부 UPDATE 단일화 및 모듈러 모놀리스 트랜잭션 무결성 확보
- [x] **Phase 5: 검증 및 커밋**
  - [x] `grove test --hermetic` (< 2ms) 통과
  - [x] `go test -v -race ./...` (100% PASS, 0 data races)
  - [x] 실측 벤치마크 5,050.4 TPS 달성 및 리포트 확정
  - [x] Conventional Commit 실행
