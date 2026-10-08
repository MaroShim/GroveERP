# Distributed Idempotency & Atomic Transaction Specification (`doc/IDEMPOTENCY_AND_TRANSACTIONS.md`)

> **문서 버전**: v1.0 (2026-10-08)  
> **상태**: Standard Architecture Specification  
> **관련 모듈**: `internal/db`, `internal/event`, `services/order`, `services/inventory`, `services/billing`  
> **관련 규칙**: Rule 1 (IdP 격리), Rule 2 (RDBMS SSOT), Rule 7 (분산 락 & 트랜잭셔널 아웃박스), Rule 10 (프로덕션 뼈대 - 멱등성 수용), Rule 13.1 (단일 원자적 트랜잭션)

---

## 1. 개요 및 설계 철학 (Overview & Philosophy)

Grove는 분산 마이크로서비스 환경에서 **복잡하고 무거운 2PC(Two-Phase Commit)나 분산 트랜잭션 매니저 없이**, RDBMS 단일 원자적 커밋과 이벤트 기반 사가(Choreography Saga) 패턴을 결합하여 금융/회계 수준의 엄격한 데이터 정합성을 달성합니다.

네트워크 지연, 서비스 재시작, NATS 메시지 재전송(At-Least-Once Delivery) 환경에서 시스템이 겪을 수 있는 **중복 결제, 중복 출고, 초과 차감(Over-deduction), 재고 선점 탈취(Reservation Theft)**를 원천 방지하기 위해 다음 **4중 방어선(4-Layer Defense-in-Depth)**을 강제합니다:

```text
[클라이언트 요청] 
       │
       ▼
[Layer 1: HTTP API Gateway] ───────► Idempotency-Key 헤더 검증 & Valkey 분산 락
       │
       ▼
[Layer 2: Core Domain Write] ──────► 단일 BEGIN ... COMMIT 원자적 CreateWithOutbox 트랜잭션
       │
       ▼
[Layer 3: Async Event Consumer] ───► At-Least-Once 메시지 스트리밍 & MsgId 중복 제거
       │
       ▼
[Layer 4: Settlement Execution] ───► 품목 분산 락 하의 ExistsByReference 출고 이력 선검증
```

---

## 2. 4중 멱등성 및 원자성 방어선 (The 4 Layers of Defense)

### 2.1 Layer 1: HTTP 계층 멱등키 및 분산 락 (`gateway/middleware`, `gateway/handler`)

주문 생성(`POST /api/orders`) 및 결제 등 주요 변경 API는 클라이언트가 제공하는 고유한 `Idempotency-Key` 헤더를 수용합니다.

1. **키 규격**: 클라이언트는 재시도 시 동일한 ULID 또는 UUID를 `Idempotency-Key`로 전송.
2. **선점 락(Deduplication Lock)**:
   - Valkey(Redis)에 `idemp:<key>` 키를 `SETNX` (TTL 60초)로 획득.
   - 이미 동일한 키가 존재하면, 선행 요청이 처리 중이거나 완료되었음을 의미하므로 `409 Conflict` 또는 캐시된 이전 성공 응답을 즉시 반환.
3. **결과 캐싱**: 처리가 정상 완료되면 해당 키에 응답 바디와 상태 코드를 기록하여 재시도 요청에 대해 무비용(0ms) 동일 응답을 보장.

### 2.2 Layer 2: 단일 원자적 트랜잭션 (`CreateWithOutbox`, Rule 13.1)

비즈니스 엔터티(주문 등)의 생성과 비동기 전파용 Transactional Outbox 이벤트 저장은 절대로 분리된 커넥션이나 비동기 백그라운드 고루틴으로 실행하지 않습니다.

* **지뢰밭**: 주문을 먼저 COMMIT한 뒤 별도 고루틴에서 Outbox 이벤트를 INSERT하려 하면, 프로세스 크래시 시 "주문은 DB에 들어갔는데 이벤트는 영영 발행되지 않는" 분산 불일치가 발생.
* **해결 규격**: 단일 RDBMS 커넥션(`*sql.Tx` / `pgx.Tx`) 내에서 하나의 `BEGIN ... COMMIT` 블록으로 원자적 커밋:

```sql
BEGIN;
  -- 1. 주문 엔터티 영속화
  INSERT INTO orders (id, customer_id, total_amount, status, created_at, created_by, updated_at, updated_by)
  VALUES ('ord_01M4...', 'cust_01M4...', 2190000, 'PENDING', NOW(), 'system', NOW(), 'system');

  -- 2. Transactional Outbox 이벤트 동시 커밋 (동일 트랜잭션)
  INSERT INTO outbox_events (id, aggregate_type, aggregate_id, event_type, payload, status, retry_count, created_by, updated_by)
  VALUES ('evt_01M4...', 'order', 'ord_01M4...', 'order.created', '{"order_id":"ord_01M4..."}', 'PENDING', 0, 'system', 'system');
COMMIT;
```

### 2.3 Layer 3: NATS 메시지 중복 제거 (Broker Deduplication)

Outbox 디스패처가 NATS JetStream으로 이벤트를 발행할 때, NATS의 내장 중복 제거 윈도우를 활용합니다:

* **헤더 바인딩**: `msg.Header.Set(nats.MsgIdHdr, ev.ID)` (단조 증가 ULID).
* **NATS 스트림 중복 제거**:
  - `GROVE_EVENTS` 스트림은 `DuplicateWindow`(기본 2분)를 활성화.
  - 동일한 `MsgIdHdr`(예: `evt_01M4...`)가 네트워크 재시도로 다시 인입되어도 NATS 브로커가 이를 물리적으로 감지하여 중복 스트리밍을 원천 차단.

### 2.4 Layer 4: 컨슈머 비즈니스 멱등성 (`ExistsByReference`, Rule 10, Rule 13)

네트워크 단절이나 NATS `AckWait` 타임아웃 만료로 인해 동일한 메시지가 컨슈머에게 재전달(Redelivery)되는 상황에 완벽히 대비합니다.

* **재고 선점 탈취(Reservation Theft) 방지 메커니즘**:
  - 재고 수불부(`services/inventory`)에서 출고 차감(`DeductStock`) 실행 시:
    1. 품목별 분산 락(`lock:inventory:item:<item_id>`)을 먼저 획득하여 동시 접근 직렬화.
    2. `inventory_transactions` 테이블에서 `transaction_type = 'OUTBOUND'`이고 `reference_id = <order_id>`인 이력이 이미 존재하는지(`ExistsByReference`) 사전 검증.
    3. 이미 존재하는 경우: 이미 해당 주문의 예약 수량이 차감되어 출고 완료된 상태이므로, **추가 재고 차감 없이 즉시 성공(`Success: true`)을 반환**.
    4. 존재하지 않는 경우에만: 예약 수량(`reserved_quantity`)을 실차감하고 신규 출고 이력을 기록.
* **회계 송장 및 전표 멱등키**:
  - `services/billing` 호출 시 `IdempotencyKey: fmt.Sprintf("inv_auto_%s", payload.OrderID)`를 전달하여, 동일 주문에 대한 송장(`invoices`) 및 복식부기 전표(`journal_entries`)가 단 1회만 생성되도록 보장.

---

## 3. 트랜잭션 불변식 검증 (Transactional Invariants)

| 대상 도메인 | 불변식 (Invariant) | 방어 및 검증 메커니즘 |
| :--- | :--- | :--- |
| **주문 접수 (Order)** | 재고 미확보 주문 생성 불가 | `ReserveStock` 성공 확인 전에는 DB 트랜잭션 진입 금지 |
| **재고 수불 (Inventory)** | 가용 재고 음수(`Quantity < 0`) 방지 | Valkey 품목 분산 락 + SQL `WHERE quantity >= requested` |
| **재고 출고 (Fulfillment)** | 1 주문 당 1회만 출고 차감 | `ExistsByReference(order_id)` 멱등성 검사 |
| **회계 원장 (Billing)** | 대차평균 일치 (`DebitSum == CreditSum`) | `CreateJournalEntry` 진입 시 1원 단위 대차 불일치 즉시 거절 |
| **아웃박스 (Outbox)** | 주문 생성과 이벤트 발행의 완전 동기화 | `CreateWithOutbox` 단일 트랜잭션 커밋 |

---

## 4. 장애 및 재시도 정책 (Failure & Retry Invariants)

1. **일시적 오류(Transient Error)**:
   - DB 커넥션 순시 단절, 일시적 네트워크 타임아웃 등은 NATS `NakWithDelay(지수 백오프)`를 통해 재시도.
   - 최대 5회(`MaxDeliver=5`)까지 시도하며, 대기 시간은 200ms부터 시작하여 최대 5초까지 2배씩 증가.
2. **영구적 오류(Poison Pill)**:
   - 잘못된 JSON 페이로드, 필수 필드 누락 등은 재시도해도 성공할 수 없음.
   - 5회 초과 시 NATS `msg.Term()`을 호출하여 해당 메시지를 영구 축출하고 에러 로그를 남김.
3. **분산 락 타임아웃**:
   - Valkey 락 대기 루프는 `time.Sleep`을 쓰지 않고 `select { case <-ctx.Done(): ... }`의 Non-blocking 타이머 패턴을 준수하여 컨텍스트 만료 시 즉시 리소스를 해제.
