# GroveERP 아키텍처 재정립: 단일 RDBMS ACID vs 분산 Outbox/Saga 비교 분석

> **문서 목적**: ERP 본연의 데이터 무결성(복식부기 대차평형, 재고 수불 일치)을 극대화하기 위해, 현행 분산 Outbox/Saga 구조를 **단일 RDBMS ACID 트랜잭션 중심의 모놀리스**로 전환했을 때의 타당성, 복잡도 절감치, 아키텍처 변화를 정밀 비교 분석합니다.

---

## 1. 문제의 본질: ERP에서 왜 '마이크로서비스 분산 트랜잭션'이 독이 되는가?

### 현행 구조에서 발생하는 4대 구조적 모순
1. **스플릿브레인(Split-Brain)의 필연성**:
   - `주문 취소`가 발생하면 `주문 상태 변경(Order)`, `재고 복원(Inventory)`, `역분개 전표 발행(Billing)`이 동시에 일어나야 합니다.
   - 현행 구조는 이를 `Outbox ➔ NATS JetStream ➔ 개별 컨슈머`로 쪼개 놓았기 때문에, 중간 네트워크 순단, 컨슈머 크래시, DB 지연 시 **"주문은 취소됐는데 장부상 매출은 그대로 남아있거나, 재고 복원이 누락되는"** 회계적 재앙이 발생합니다.
2. **이중 장애 지점(Two-Phase Failure)**:
   - `ApprovePayrollRun` (급여 승인): 급여 대장 상태 변경과 회계 분개 전표 저장이 2개의 독립 DB 호출로 분리되어 있음.
   - `ReceiveGoods` (3-Way Matching): 재고 증가, 매입채무 전표 발행, 입고증 생성이 3개의 독립 호출로 쪼개져 있어 롤백 불가능.
3. **가짜 비동기의 대가 (Over-Engineering Tax)**:
   - 실제 배포는 99% **단일 PostgreSQL 또는 MariaDB 인스턴스**에 붙는데, 코드 레벨에서는 마치 수천 대의 독립 DB가 존재하는 것처럼 가정하여 `Outbox`, `DLQ`, `AutoReplayer`, `Saga 보상`, `분산 락`을 유지하느라 전체 코드의 40% 이상을 방어 로직에 낭비하고 있습니다.

---

## 2. 두 구조의 정밀 비교 (Before vs After)

| 비교 항목 | 현행 (Microservice/Outbox/Saga 지향) | 제안 (단일 RDBMS ACID 모놀리스 퍼스트) |
| :--- | :--- | :--- |
| **트랜잭션 보장** | 결과적 일관성 (Eventual Consistency) | **즉각적 강한 일관성 (Strict ACID)** |
| **장부 정합성 확정 시점** | NATS 비동기 소비 완료 시점 (수십~수백 ms) | **API 호출 즉시 1~2ms (동기적 완결)** |
| **스플릿브레인 위험** | 상존 (Outbox 미발행, DLQ 누락 시 발생) | **물리적 원천 소멸 (`ROLLBACK` 보장)** |
| **핵심 인프라 의존성** | RDBMS + Valkey(분산락) + NATS JetStream | **RDBMS 하나로 완전 자립 가능** |
| **복잡도 요소** | Outbox 폴러, DLQ 3단계, AutoReplayer, 분산 Saga | **표준 `*sql.Tx` / `pgx.Tx` 단일 트랜잭션** |
| **동시성 제어** | Valkey 분산 락 + At-least-once 멱등 테이블 | **RDBMS 행 잠금 (`FOR UPDATE` / 조건부 UPDATE)** |
| **복식부기 WORM** | 서비스 간 전표 ID 사후 바인딩 (누락 위험) | **비즈니스 레코드와 전표가 동일 TX에서 동시 확정** |

---

## 3. 대표적인 3대 워크플로우 변화 시나리오

### 시나리오 1: 주문 취소 및 Saga 보상 (CancelOrder)
- **현행 (Outbox/Saga)**:
  1. `orders.status = 'CANCELLED'` 갱신
  2. `outbox_events`에 `order.cancelled` 삽입 (이게 실패하면 영구 미아)
  3. Outbox 워커가 폴링하여 NATS로 발행
  4. Inventory 워커가 수신 후 `RestoreStock` 호출 (멱등성 없으면 재고 무한 증가)
  5. Billing 워커가 수신 후 `CreateReversal` 호출 (실패 시 DLQ 격리)
- **단일 RDBMS ACID 전환 후**:
  ```go
  err := db.WithTransaction(ctx, func(tx *db.Tx) error {
      // 1. 주문 취소 (CAS)
      if err := tx.Orders.Cancel(ctx, orderID); err != nil { return err }
      // 2. 재고 즉시 복원
      if err := tx.Inventory.Restore(ctx, orderID); err != nil { return err }
      // 3. 회계 역분개 전표 즉시 기표 (WORM)
      if err := tx.Billing.CreateReversal(ctx, orderID); err != nil { return err }
      return nil // 하나라도 실패하면 전체 자동 ROLLBACK
  })
  ```
  > **효과**: 네트워크 지연 0ms, 비동기 큐 누락 0%, 스플릿브레인 원천 방지.

---

### 시나리오 2: 조달 입고 검수 및 3-Way Matching (ReceiveGoods)
- **현행**:
  - `inventory.Restock` 호출 ➔ `billing.RecordVendorPayment` 호출 ➔ `procurement.CreateGoodsReceipt` 호출 ➔ `PO.status = 'RECEIVED'`
  - 3번째 단계에서 DB 끊기면 앞의 1, 2단계는 이미 커밋되어 되돌릴 수 없음!
- **단일 RDBMS ACID 전환 후**:
  ```go
  err := db.WithTransaction(ctx, func(tx *db.Tx) error {
      // 1. 발주서 상태 확인 및 선점
      // 2. 입고증(GoodsReceipt) 생성
      // 3. 창고 물리 재고 증가
      // 4. 외상매입금 차변/대변 복식부기 분개 기표
      // 5. 발주서 완료 처리
      return nil
  })
  ```
  > **효과**: 회계와 실물 재고가 1마이크로초의 오차도 없이 완벽히 일치.

---

### 시나리오 3: 급여 대장 승인 (ApprovePayrollRun)
- **현행**:
  - Step 1: 회계 전표(`journal_entries`) 발행 (커밋)
  - Step 2: 급여 대장(`payroll_runs`) 상태 `APPROVED` 갱신
  - Step 2 실패 시 회계 장부만 올라가고 급여 대장은 DRAFT로 남아 재승인 시 중복 분개 기표.
- **단일 RDBMS ACID 전환 후**:
  - 급여 대장 상태 갱신 + 회계 분개 전표 생성을 단일 TX에서 처리. 둘 중 하나만 성공하는 현상 불가능.

---

## 4. 제거할 수 있는 코드 및 컴포넌트 (Radical KISS)

단일 DB ACID 중심 구조로 전환할 경우 삭제/경량화할 수 있는 영역:

1. **Transactional Outbox 엔진 대폭 축소**:
   - `internal/event/outbox_dispatcher.go`: 내부 도메인 동기화용 Outbox 로직 완전 제거.
   - Outbox는 슬랙 알림, 이메일 발송 등 **외부 3rd party 통보용**으로만 최소 유지.
2. **복잡한 3단계 DLQ & AutoReplayer 제거**:
   - 도메인 간 비동기 재시도가 사라지므로, 큐 장애에 따른 DLQ 재처리 파이프라인 불필요.
3. **분산 락(`Valkey Locker`) 제거 또는 선택적 축소**:
   - Redis/Valkey 분산 락 대신 RDBMS의 네이티브 `SELECT ... FOR UPDATE` 또는 `UPDATE ... WHERE ... RETURNING` 활용.
4. **수많은 보상 트랜잭션용 Saga 핸들러 제거**:
   - 에러 시 RDBMS가 알아서 롤백하므로, 억지로 역방향 복원 로직을 작성할 필요가 없음.

---

## 5. 남겨둘 가치가 있는 하이브리드 요소 (점진적 확장성)

그렇다면 마이크로서비스 전환 가능성은 완전히 포기해야 하는가? 아닙니다:

1. **도메인 모듈 인터페이스 경계는 그대로 유지**:
   - `services/order`, `services/inventory`, `services/billing` 패키지는 그대로 유지하되, 각 서비스의 메서드가 **공통 트랜잭션 컨텍스트(`context.Context` 또는 `*db.Tx`)를 주입받을 수 있도록 설계**.
2. **NATS JetStream의 올바른 쓰임새**:
   - 비즈니스 정합성을 맞추는 용도가 아니라, **"실시간 대시보드 htmx 푸시", "웹소켓 알림", "외부 시스템 웹훅"** 같은 순수 이벤트 브로드캐스팅 용도로만 사용.

---

## 6. 결론 및 종합 판단

- **ERP의 본질**: ERP는 틱톡이나 트위터 같은 SNS(결과적 일관성, 수천만 QPS)가 아닙니다. **"단 1원의 오차도 없어야 하는 복식부기 회계와 실물 재고의 일치"**가 최우선입니다.
- **아키텍처 선회 판단**:
  - 현행 Outbox/Saga 구조는 "마이크로서비스 유행"에 따른 오버엔지니어링 비용을 과도하게 치르고 있습니다.
  - **단일 RDBMS ACID 트랜잭션 중심의 모놀리스 퍼스트**로 방향을 잡으면, 시스템 신뢰도는 100%에 수렴하고 개발 생산성과 유지보수성은 비약적으로 상승합니다.
