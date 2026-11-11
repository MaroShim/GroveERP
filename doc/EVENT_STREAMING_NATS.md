# Event Streaming & NATS JetStream Operations Guide (`doc/EVENT_STREAMING_NATS.md`)

> **문서 버전**: v1.0 (2026-10-08)  
> **상태**: Standard Operational & Architectural Specification  
> **관련 모듈**: `internal/event`, `cmd/grove`, `deploy/docker`  
> **관련 규칙**: Rule 4 (Protobuf IDL SSOT), Rule 7 (다단계 캐싱 및 이벤트 스트리밍), Rule 10 (라이브 유지보수 규격), Rule 13 (고성능 엔지니어링)

---

## 1. 이벤트 스트리밍 아키텍처 개요 (Overview)

Grove는 분산 위성 서비스 및 외부 시스템과의 비동기 결합도 해소, 실시간 웹 대시보드(htmx/SSE/WebSocket) 푸시 알림, 그리고 감사 추적을 위해 **NATS JetStream**을 기본 메시징 백본으로 사용합니다.

> [!NOTE]
> **모듈러 모놀리스 코어 트랜잭션 경계 원칙**:
> - 주문 생성, 여신 검증, 재고 선점, 회계 원장 기표와 같은 **핵심 비즈니스 데이터는 RDBMS 단일 ACID 트랜잭션(`CreateOrderAtomic`) 안에서 동기식으로 즉시 완결**됩니다.
> - 따라서 NATS 이벤트 스트리밍은 "내부 비즈니스 정산을 비동기로 미루는 용도"가 아니며, **트랜잭션 커밋 완료 후 발생하는 '외부 통보, 실시간 UI 갱신, 감사 로그, 위성 서비스 연동' 전용으로 명확히 역할이 한정**됩니다.

- **브로커**: NATS Server v2.10 (포트 `:4222`, 모니터링 UI `:8222`)
- **스토리지 엔진**: JetStream File-backed Storage (영속적 디스크 보존)
- **메시징 모델**: At-Least-Once Delivery + Durable Push/Pull Consumer
- **직렬화 표준**: Bytedance Sonic SIMD JSON (`github.com/bytedance/sonic`) 및 Protobuf IDL 단일 규격

---

## 2. 스트림 및 서브젝트 토폴로지 (Stream & Subject Topology)

```text
[Stream: GROVE_EVENTS] (Subject Filter: grove.events.>)
  ├── grove.events.order.created       --> Real-Time UI Dashboard Push & Notification
  ├── grove.events.order.cancelled     --> Order Cancellation Notice & Audit Trail
  ├── grove.events.inventory.low_stock --> Restock Alert Manager & Slack/Email Webhook
  ├── grove.events.inventory.deducted  --> External Logistics & Warehouse Inbound Sync
  └── grove.events.payroll.approved    --> HR Notification & Bank Transfer Dispatcher
```

### 2.1 스트림 표준 명세 (`GROVE_EVENTS`)

| 속성 (Attribute) | 표준 설정값 | 설계 근거 및 의미 |
| :--- | :--- | :--- |
| **Stream Name** | `GROVE_EVENTS` | 전사 비즈니스 이벤트를 단일 시퀀스로 추적 관리 |
| **Subjects** | `grove.events.>` | 도메인별 와일드카드 계층 구조 지원 |
| **Storage** | `FileStorage` | 컨테이너 재시작 시에도 메시지 무손실 보장 |
| **Retention** | `LimitsPolicy` | 메시지 크기 및 보존 기간 기준 롤오버 |
| **MaxAge** | `7 Days` (7일) | 감사 및 장애 복구를 위한 최소 보존 기간 |
| **Duplicates Window** | `2 Minutes` (120초) | `Nats-Msg-Id` (ULID) 기반 중복 발행 차단 |

---

## 3. 컨슈머 표준 정책 (Consumer Standards & Policy)

주문 정산과 같은 핵심 워커는 영속적 상태를 유지하는 **Durable Push Consumer**로 구성됩니다:

```go
sub, err := c.js.Subscribe(
    OrderCreatedSubject,
    pushCallback,
    nats.Durable(DurableConsumerName), // "grove-order-fulfillment-worker"
    nats.ManualAck(),                  // 비즈니스 처리 완료 후 명시적 Ack()
    nats.AckWait(30 * time.Second),    // 고부하 시 조기 타임아웃 방지 (30s)
    nats.MaxDeliver(5),                // 최대 5회 시도 후 자동 Term() 축출
    nats.MaxAckPending(256),           // 메모리 과점 방지 슬라이딩 윈도우
)
```

### 3.1 3대 핵심 안전 장치 (Safety Invariants)

1. **AckWait (30초)**:
   - 기본값(5초)은 트래픽 폭주 시 DB 커넥션 풀 대기 시간으로 인해 조기 만료되어 불필요한 재배달(Redelivery Storm)을 유발함.
   - 이를 30초로 넉넉히 설정하여 정상 처리 중인 메시지가 중복 전달되지 않도록 보호.
2. **MaxDeliver (5회) & 지수 백오프**:
   - 일시적 장애는 `NakWithDelay(200ms * 2^attempt)`로 재시도하되, 최대 5회까지만 허용.
   - 5회를 초과한 영구 실패 메시지는 `msg.Term()`을 호출하여 큐에서 완전히 축출 (Poison Pill 원천 차단).
3. **런타임 정책 자동 화해 (`ensureConsumerPolicy`)**:
   - 서버 시작 시 기존 NATS에 등록된 Consumer 설정이 이전 구버전 정책(예: `max_deliver=-1`)으로 남아있을 경우, 이를 코드 레벨에서 즉시 `UpdateConsumer`로 최신화하여 설정 불일치 에러를 방지.

### 3.2 Dead Letter Queue (DLQ) & 지연 자동 재처리 연계

5회를 초과하거나 영구적 장애로 판정된 메시지는 유실되지 않고 전용 DLQ 스트림(`GROVE_EVENTS_DLQ`)과 KeyValue 버킷(`grove_dlq_records`)으로 격리되어 백그라운드 지연 자동 재처리 및 운영자 수동 복구를 지원합니다.
상세한 3단계 복원력 파이프라인, CLI/API/웹 대시보드 사용법 및 런북은 [`doc/DEAD_LETTER_QUEUE.md`](file:///Users/maro/Projects/grove/doc/DEAD_LETTER_QUEUE.md) 문서를 참조하십시오.

---

## 4. 고성능 병렬 컨슈머 워커 풀 (Worker Pool Architecture)

NATS Push 구독의 단일 스레드 직렬 콜백 병목을 극복하기 위해 **Bounded Buffer Channel + Concurrent Worker Pool**을 표준으로 채택합니다:

```text
[NATS Push Callback] ──(비차단 채널 수신)──► [msgCh (Buffer 256)]
                                                   │
                  ┌─────────────────┬──────────────┴──────────────────┐
                  ▼                 ▼                                 ▼
             [Worker 1]        [Worker 2]        ...             [Worker 16]
                  │                 │                                 │
                  ▼                 ▼                                 ▼
           (Push UI Event)   (Push UI Event)                   (Push UI Event)
           (Send Webhook)    (Send Webhook)                    (Send Webhook)
           (Manual Ack)      (Manual Ack)                      (Manual Ack)
```

- **동시성 용량**: 16개 워커 병렬 구동 시 초당 ~2,000건 이상의 정산 소화 가능.
- **Graceful Shutdown**: `stopOnce`와 `sync.WaitGroup`을 통해 프로세스 종료 시 잔여 메시지를 안전하게 처리 후 채널 종료 (Rule 12, Rule 35 준수).

---

## 5. NATS 운영 및 진단 명령어 (CLI Operations Cheatsheet)

로컬 및 클러스터 환경에서 NATS CLI를 통해 상태를 점검하는 명령어 목록입니다:

```bash
# 1. JetStream 활성화 상태 및 스트림 목록 확인
docker exec grove-nats nats stream ls

# 2. GROVE_EVENTS 스트림 상세 정보 및 메시지 카운트 확인
docker exec grove-nats nats stream info GROVE_EVENTS

# 3. 등록된 컨슈머 목록 및 상태 확인
docker exec grove-nats nats consumer ls GROVE_EVENTS

# 4. 주문 정산 컨슈머 상세 정보 (미처리 수, 대기 수, Ack 지연 확인)
docker exec grove-nats nats consumer info GROVE_EVENTS grove-order-fulfillment-worker

# 5. 스트림 내 실시간 메시지 모니터링 (Tail)
docker exec grove-nats nats stream view GROVE_EVENTS

# 6. 미처리 독약 메시지 수동 Ack 처리 (비상 조치)
docker exec grove-nats nats consumer sub GROVE_EVENTS grove-order-fulfillment-worker --ack
```
