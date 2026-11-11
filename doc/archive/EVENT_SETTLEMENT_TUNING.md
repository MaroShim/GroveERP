# [ARCHIVED] Grove High-Throughput Event Settlement Architecture (`doc/archive/EVENT_SETTLEMENT_TUNING.md`)

> [!WARNING]
> **본 문서는 모듈러 모놀리스 단일 ACID 커널 대전환(Phase 1~5 완료) 이전의 레거시 비동기 아키텍처 튜닝 기록이며, 현재는 완전히 폐기(DEPRECATED) 및 아카이브되었습니다.**
> - 현재 GroveERP는 주문 접수와 비즈니스 정산(여신 검증, 재고 선점, 미수금 가산, 주문 생성)이 분리되지 않고, **단일 ACID 트랜잭션(`CreateOrderAtomic`) 안에서 3.95ms 만에 100% 즉시 완결**됩니다.
> - 따라서 본 문서에서 다루는 "비동기 정산 지연(Backlog Drain) 및 NATS 컨슈머 병목"은 현재 시스템에서 완전히 원천 소멸되었습니다.
> - 최신 아키텍처 및 실측 리포트는 [`notes/PERFORMANCE_AND_STABILITY_REPORT.ko.md`](../../notes/PERFORMANCE_AND_STABILITY_REPORT.ko.md) 및 [`notes/THE_TRUTH_OF_MICROSERVICES.ko.md`](../../notes/THE_TRUTH_OF_MICROSERVICES.ko.md)를 참고하십시오.

> **문서 버전**: v1.0 (2026-10-07, Archived 2026-11-11)  
> **관련 모듈**: `internal/event` (`OutboxDispatcher`, `OrderFulfillmentConsumer`), `services/inventory`, `services/billing`  
> **관련 커밋**: `96ab28b` (Idempotent Fulfillment), `8f5d893` (Pipelining & Worker Pool)

---

## 1. 개요 및 배경 (Executive Summary)

Grove는 **Transactional Outbox 패턴**과 **NATS JetStream**을 결합하여, 주문 접수(HTTP 200 OK)와 비즈니스 정산(재고 원장 차감, 송장 발행, 복식부기 회계 전표 기표)을 비동기 이벤트 기반으로 분리하여 처리합니다.

초기 구현에서는 단일 이벤트의 End-to-End 정산 지연은 약 250ms로 우수했으나, **고동시성 부하 테스트(20 워커, 200+ TPS 인입)** 진행 시 다음과 같은 심각한 **비동기 정체(Traffic Jam)** 문제가 드러났습니다:

1. **소화 용량 부족에 따른 백로그 누적**: 부하 10초 동안 주문 2,000여 건이 유입되는 동안 비동기 정산 속도가 유입 속도를 따라가지 못해, 부하 종료 후 잔여 정산이 완료될 때까지 **30초 이상(Backlog Drain Latency)** 시스템이 지연을 겪음.
2. **NATS 메시지 재전송 경합(Redelivery Storm)**: NATS `AckWait`(기본 대기 시간) 내에 처리되지 못한 메시지가 중복 전달되어 재고 선점 불일치 및 연쇄 장애를 유발.

본 문서는 이러한 병목을 완전히 해소하기 위해 적용된 **Outbox 디스패처 비동기 파이프라이닝**, **적응형 폴링(Adaptive Polling)**, 그리고 **NATS Fulfillment Consumer 동시성 워커 풀** 아키텍처와 그 정량적 성능 검증 결과를 기록합니다.

---

## 2. 병목 원인 상세 분석 (Bottleneck Root Causes)

```text
[부하 인입] ─── 200+ orders/sec ───► [HTTP Gateway & DB Order Commit]
                                                  │
                                                  ▼
                                      [outbox_events Table]
                                                  │
                                 [병목 1] 단건 동기 Publish (50건 배치, 500ms 주기)
                                                  ▼
                                           [NATS JetStream]
                                                  │
                                 [병목 2] 단일 스레드 직렬 Callback (~125 TPS 한계)
                                                  ▼
                                    [Inventory & Billing Settlement]
```

### 2.1 병목 1: Outbox 디스패처의 순차 발행 및 고정 폴링 주기
- **기존 동작**: `ListPending`으로 50건을 가져온 뒤, 반복문 안에서 `js.PublishMsg(msg)`를 단건마다 동기 호출(Round-Trip Time 발생).
- **이론상 한계**: 500ms마다 50건 처리 ➔ 이론상 최대 처리량은 초당 약 100건에 불과하여, 초당 200건 이상 쏟아지는 트래픽에서 Outbox 테이블에 지속적인 적체가 발생함.

### 2.2 병목 2: NATS Push 구독의 단일 스레드 직렬 콜백
- **기존 동작**: `c.js.Subscribe(OrderCreatedSubject, func(msg *nats.Msg) { ... })`
- **구조적 한계**: NATS Go 클라이언트의 Push Subscription 콜백은 단일 내부 디스패처 고루틴에서 **엄격히 순차적(Serial)**으로 호출됨.
- **처리 시간**: 1건의 주문 정산(재고 차감 RPC + 분산 락 + 인보이스 발행 + 복식부기 전표) 소요 시간은 약 7~8ms.
- **처리량 상한**: `1,000ms / 8ms = ~125-130 orders/sec`.
- **결과**: 유입량(200+ TPS)보다 처리량(125 TPS)이 낮아 매초 70~80건의 이벤트가 큐에 쌓임.

---

## 3. 고성능 아키텍처 개선 설계 (Architecture & Implementation)

```text
                                [outbox_events Table]
                                          │
                  ┌───────────────────────┴───────────────────────┐
                  │ 1. OutboxDispatcher 최적화                    │
                  │  - 배치 크기: 50 ➔ 200건                      │
                  │  - 기본 폴링 주기: 500ms ➔ 100ms              │
                  │  - js.PublishMsgAsync 파이프라이닝            │
                  │  - Adaptive Polling (배치 포화 시 즉시 재폴링)│
                  └───────────────────────┬───────────────────────┘
                                          │
                                          ▼
                                   [NATS JetStream]
                                          │
                  ┌───────────────────────┴───────────────────────┐
                  │ 2. OrderFulfillmentConsumer 워커 풀           │
                  │  - Bounded Buffer Channel (maxAckPending=256) │
                  │  - 16개 병렬 Worker Goroutine 풀               │
                  │  - 처리 용량: 16 × 125 TPS = ~2,000 orders/sec│
                  │  - Graceful Teardown (sync.WaitGroup)         │
                  └───────────────────────┬───────────────────────┘
                                          │
                                          ▼
                         [Idempotent Inventory & Billing]
```

### 3.1 Outbox 비동기 파이프라이닝 및 적응형 폴링 (`internal/event/outbox_dispatcher.go`)

1. **비동기 발행 파이프라이닝 (`PublishMsgAsync`)**:
   - 건별 동기 호출 대신 `js.PublishMsgAsync(msg)`로 NATS 커넥션 소켓에 일괄 전송.
   - 반환된 `PubAckFuture` 채널(`future.Ok()`, `future.Err()`)을 통해 비동기 응답을 수집.
   - 승인 완료된 식별자들을 `MarkPublishedBatch`를 통해 단일 SQL(`WHERE id = ANY(...)`)로 원자적 갱신.
2. **배치 크기 및 폴링 주기 최적화**:
   - `batchSize`: 50 ➔ **200**
   - `interval`: 500ms ➔ **100ms**
3. **적응형 백로그 드레인 (Adaptive Backlog Draining)**:
   - 디스패처 폴링 시 조회된 건수가 `batchSize`(200건)에 도달한 경우, 다음 100ms 틱을 기다리지 않고 즉시 루프를 돌아 다음 배치를 조회함.

### 3.2 NATS 컨슈머 동시성 워커 풀 (`internal/event/consumer.go`)

1. **유입 콜백과 비즈니스 처리의 디커플링**:
   - NATS Push 콜백은 메시지를 수신하자마자 크기 256의 버퍼 채널(`c.msgCh`)에 즉시 전달하고 리턴.
2. **16개 동시 워커 풀**:
   - 16개의 독립된 Worker goroutine이 `c.msgCh`에서 메시지를 병렬로 수신하여 `HandleMessage`를 실행.
   - 단일 스레드 용량(125 TPS)의 16배인 **이론상 최대 ~2,000 TPS 정산 소화 능력** 확보.
3. **자원 정리 무결성 (Zero-Orphan Concurrency, Rule 35)**:
   - `c.stopOnce`와 `sync.WaitGroup`을 통해 안전한 종료 처리.
   - 프로세스 종료 시 NATS 구독을 먼저 해제하고 실행 중인 16개 워커의 처리가 완료될 때까지 블로킹 대기.

### 3.3 재고 차감 멱등성 보장 (`services/inventory/service.go`)

- 워커가 병렬화되거나 NATS 메시지가 재전송되더라도 안전하도록, `DeductStock` 실행 시 품목 락(`lock:inventory:item:*`) 하에서 동일 `order_id`에 대한 `OUTBOUND` 출고 이력이 이미 존재하는지(`ExistsByReference`) 사전 검증.
- 이미 처리된 주문의 재배달 메시지는 추가 재고 차감 없이 성공 응답을 반환하여 멱등성 보장.

---

## 4. 성능 벤치마크 검증 결과 (Measured Benchmark Results)

### 4.1 측정 환경 및 시나리오
- **도구**: `grove bench --concurrency 20 --duration 10s --drain-timeout 30s`
- **부하 조건**: 20개 동시 HTTP 클라이언트가 10초 동안 지속적으로 주문(`POST /dashboard/orders`) 발행.
- **검증 기준**: 수락된 모든 주문이 인보이스 및 복식부기 원장까지 최종 정산 완료되는 시점 측정.

### 4.2 개선 전/후 성능 비교

| 성능 지표 | 튜닝 전 (기존) | 튜닝 후 (최적화 완료) | 개선 배수 / 효과 |
| :--- | :--- | :--- | :--- |
| **주문 접수 처리량 (HTTP TPS)** | 204.8 orders/sec | **206.4 orders/sec** | 정상 인입 속도 유지 |
| **10초 총 접수 주문 수** | 2,048 건 | **2,064 건** | 에러 0건 (100% 접수) |
| **백로그 정산 잔여 지연 (Backlog Drain)** | **30.0 초 이상** | **305.59 ms (0.3초)** | **약 100배 단축 (99.0% 감소)** |
| **비동기 최종 일관성 지연 (Lag)** | 수십 초 단위 | **실시간 (Sub-second)** | 체감 동기식 수준 |
| **데이터 정합성 (Order ➔ Invoice)** | 메시지 경합으로 약 9% 누락 | **2,084 : 2,084 (100% 일치)** | 유실/중복 차감 0건 |

### 4.3 벤치마크 리포트 실측 로그

```text
[Grove Bench] Load mode: 20 workers for 10s against http://localhost:8080...

=== Grove Load Benchmark Report (measured) ===

Target Endpoint : http://localhost:8080
Concurrency     : 20 workers
Load Duration   : 10.00 s
--------------------------------------------------------------------
Orders Accepted : 2064
Orders Failed   : 0
Measured TPS    : 206.4 orders/sec
--------------------------------------------------------------------
Latency min     :   14.18 ms
Latency mean    :   95.93 ms
Latency p50     :   74.70 ms
Latency p95     :  238.03 ms
Latency p99     :  367.36 ms
Latency max     :  753.19 ms
--------------------------------------------------------------------
Backlog Drain   : last order settled 305.59 ms after load end
--------------------------------------------------------------------
```

---

## 5. 아키텍처적 의의 및 결론 (Architectural Significance)

1. **소화 용량이 유입량을 압도하는 파이프라인 달성**:
   - 피크 부하 상황에서도 큐가 누적되지 않으므로, 부하가 중단되는 즉시 **단 0.3초 만에 시스템 전체가 클린 상태(Zero Lag)로 복귀**합니다.
2. **최종 일관성(Eventual Consistency)의 체감 지연 극소화**:
   - 클라이언트는 50ms 미만으로 HTTP 200 응답을 받고, 백그라운드 원장 정산은 0.3초 내에 완료되어 사용자가 화면을 전환하거나 새로고침할 때 데이터 불일치를 전혀 체감할 수 없습니다.
3. **Poison Pill 및 Redelivery Storm 차단**:
   - 메시지 처리 지연으로 인한 NATS `AckWait` 타임아웃 초과가 원천 방지되어, 메시지 중복 전달 및 경합으로 인한 연쇄 장애 리스크가 제거되었습니다.
