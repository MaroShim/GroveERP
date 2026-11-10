# GroveERP 핵심 도메인 통합 토폴로지: 코어 커널과 위성 서비스 분리

> **문서 목적**: "트랜잭션으로 묶여야 하고 한 서버(단일 RDBMS ACID)에서 동작해야 하는 것들"을 묶었을 때의 구체적인 아키텍처 토폴로지, 통합 코어 커널 구성, 삭제/단순화되는 영역을 실질적으로 정의합니다.

---

## 1. 결론: 2대 영역으로 재편성 (Core Kernel vs Satellite Services)

현재 GroveERP에 존재하는 8대 도메인(`order`, `inventory`, `billing`, `procurement`, `payroll`, `customer`, `hrm`, `auth`)을 "원자적 트랜잭션 결합 여부"로 분류하면, 시스템은 **단 1개의 강력한 'ERP 코어 커널'**과 **2개의 '독립 위성 서비스'**로 깔끔하게 정리됩니다.

```mermaid
flowchart TB
    subgraph CoreKernel ["GroveERP 코어 커널 (단일 RDBMS ACID 트랜잭션 경계)"]
        direction TB
        subgraph LedgerDomain ["1. 재무·원장 코어 (Financial Ledger)"]
            Billing["billing (복식부기, WORM 원장, COA)"]
            Payroll["payroll (급여 산출, 원천징수, 급여 전표)"]
        end

        subgraph SupplyDomain ["2. 물류·거래 코어 (Supply & Commerce)"]
            Order["order (주문, 취소, 고객 매출)"]
            Inventory["inventory (실물 수불, 안전재고, 창고)"]
            Procurement["procurement (발주, 입고 검수, 매입)"]
        end

        subgraph MasterDomain ["3. 기준정보 코어 (Shared Master Data)"]
            Customer["customer (거래처, 여신 한도, 미수금)"]
            Product["product (품목 마스터, SKU, 단가)"]
        end

        Order <-->|원자적 Unit of Work TX| Inventory
        Inventory <-->|원자적 Unit of Work TX| Billing
        Procurement <-->|원자적 Unit of Work TX| Inventory
        Procurement <-->|원자적 Unit of Work TX| Billing
        Payroll <-->|원자적 Unit of Work TX| Billing
        Customer <-->|원자적 Unit of Work TX| Order
    end

    subgraph SatelliteServices ["위성 서비스 (트랜잭션 분리 가능 / 비동기 연동)"]
        HRM["hrm (인사 조직도, 사원 프로필, 출퇴근 근태)"]
        Auth["auth / PocketBase (사용자 인증, JWT, 권한 RBAC)"]
    end

    subgraph AsyncEcosystem ["순수 비동기 통보 (NATS JetStream)"]
        Push["htmx 대시보드 실시간 UI 갱신"]
        Webhook["외부 웹훅 / 국세청 전송 / 슬랙 알림"]
    end

    CoreKernel -->|DB 커밋 후 순수 알림 발행| AsyncEcosystem
    SatelliteServices -.->|조회 및 참조 연동| CoreKernel
```

---

## 2. 한 서버(코어 커널)로 묶이는 6대 도메인

다음 6개 도메인은 **"돈과 물건의 상태가 원자적으로 맞물리는 단일 비즈니스 엔진"**이므로 하나의 프로세스, 단일 DB 커넥션 풀(`pgxpool`) 아래에서 동작합니다.

### 1) 거래-수불-원장 삼각편대 (The Core Triad)
- **`Order` (주문)** + **`Inventory` (재고)** + **`Billing` (회계 원장)**
  - 판매 확정: `Order(확정) ➔ Inventory(출고) ➔ Billing(매출 전표)`가 단 1개의 `BEGIN ... COMMIT`으로 완결.
  - 판매 취소: `Order(취소) ➔ Inventory(입고복원) ➔ Billing(역분개 전표)`가 단 1개의 트랜잭션으로 완결.
  - **스플릿브레인 0% 달성**: 주문은 취소됐는데 재고가 안 채워지거나 매출이 남는 버그 영구 소멸.

### 2) 조달-입고-매입 (Procurement 3-Way Matching)
- **`Procurement` (발주/입고)** + **`Inventory`** + **`Billing`**
  - 입고 검수: `PO(완료) ➔ GoodsReceipt(입고증) ➔ Inventory(재고 증가) ➔ Billing(외상매입금 전표)`가 단일 트랜잭션.
  - 앞서 적발된 [공격 1: 3-Way Matching 중간 실패 시 분산 스플릿브레인] 자동 완치.

### 3) 급여-회계 직결 (Payroll Disbursement)
- **`Payroll` (급여)** + **`Billing`**
  - 급여 승인: `Payroll(상태 APPROVED) + Billing(급여/예수금/보통예금 복식부기 전표)`가 단일 트랜잭션.
  - 앞서 적발된 [공격 1: ApprovePayrollRun 비원자적 전표 기표 위험] 자동 완치.

### 4) 거래처 여신 한도 직결 (Customer Credit Control)
- **`Customer` (여신/미수금)** + **`Order`** + **`Billing`**
  - 주문 접수 시 여신 한도 차감(`outstanding_balance += amount`), 수금(`RecordPaymentReceipt`) 시 여신 한도 복원이 단일 트랜잭션으로 직결.

---

## 3. 바깥으로 빠질 수 있는 위성 서비스 (독립 운영 가능)

반면, 아래 2개 도메인은 **회계 장부나 재고 수불의 실시간 원자성과 무관**하므로 한 서버에 있어도 되고 완전히 다른 서버로 떼어내도 무방합니다.

1. **`HRM` (인사 조직/근태 관리)**:
   - 부서 등록, 사원 프로필 수정, 출퇴근 체크(`attendances`)는 1원 단위의 회계 장부를 건드리지 않습니다.
   - 단지 `Payroll`이 월말에 "이 사원의 이번 달 근무일수/시급"을 조회(Read-only)할 뿐입니다.
2. **`Auth` (인증/권한)**:
   - 로그인, JWT 발급, 세션 체크. 이미 Invariant 1(`[INVARIANT:PocketBaseIsolatedIdP]`)에서 SQLite 경계로 분리되어 있습니다.

---

## 4. 이렇게 묶었을 때 시스템에 일어나는 구체적 변화

### 1) 사라지는 것들 (코드 수천 라인 삭제 & Radical KISS)
- **Outbox 이벤트 발행 및 폴링 워커 삭제**: `order.created`, `order.cancelled`, `inventory.low_stock` 등을 큐로 주고받으며 재시도하던 로직 불필요.
- **DLQ(Dead Letter Queue) 및 AutoReplayer 삭제**: 비동기 트랜잭션 실패가 없으므로 격리 큐 자체가 필요 없음.
- **Valkey 분산 락 레이어 삭제**: 네트워크를 타는 분산 락 대신, PostgreSQL/MariaDB의 `SELECT ... FOR UPDATE` 또는 단일 CTE `UPDATE ... WHERE ... RETURNING`으로 0ms 수준에서 완벽한 동시성 방어.
- **Saga 보상 오케스트레이터 삭제**: 실패하면 에러를 리턴하고 DB가 `ROLLBACK`하면 끝. 억지 역방향 보상 코드 불필요.

### 2) 얻게 되는 것들
- **원격 호출 오버헤드 0ms**: 프로세스 내부 메모리 포인터 호출 + 단일 RDBMS 왕복 1회로 비즈니스 처리 완료.
- **100% 버그 없는 복식부기**: 전표와 실물 데이터의 정합성이 DB 엔진 수준에서 수학적으로 보장됨.
- **테스트의 극단적 단순화**: 복잡한 이벤트 브로커 모킹 없이, 표준 `*sql.Tx` 롤백 테스트만으로 모든 비즈니스 흐름 100% 검증 가능.

---

## 5. 결론: GroveERP의 새로운 정의

> **"GroveERP는 단일 RDBMS ACID 커널 위에 구축된 복식부기 기반 모놀리식 ERP이며, NATS는 순수한 실시간 UI 알림용으로만 사용한다."**

이렇게 재정의하면, 앞서 1차/2차 감사에서 도출되었던 **P1급 치명적 결함 10여 개가 코드를 덧붙일 필요도 없이 아키텍처 수준에서 자연 소멸(Delete-First)**됩니다.
