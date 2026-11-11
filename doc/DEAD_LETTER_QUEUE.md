# Dead Letter Queue (DLQ) & Delayed Auto-Replay User & Operations Guide (`doc/DEAD_LETTER_QUEUE.md`)

> **문서 버전**: v1.0 (2026-10-24)  
> **상태**: Standard Operational & Architectural Specification  
> **관련 모듈**: `internal/event`, `gateway/handler`, `cmd/grove`, `gateway/web`  
> **관련 규칙**: Rule 7 (다단계 캐싱 및 이벤트 스트리밍), Rule 8 (수직 슬라이스 검증 우선), Rule 10 (라이브 유지보수 규격), Rule 11 (프론트엔드 표준), Rule 12 (테스트 피라미드), Rule 18 (엔지니어링 톤 및 이모지 배제)

---

## 1. 개요 및 설계 철학 (Overview & Philosophy)

Grove는 분산 위성 서비스, 외부 연동(Webhook), 비동기 이벤트 스트리밍 환경에서 **메시지 무손실(Zero Message Loss)**과 **독약 메시지(Poison Pill) 격리**를 보장하기 위해 NATS JetStream 기반의 **Dead Letter Queue (DLQ) 및 지연 자동 재처리(Delayed Auto-Replay) 안전망**을 제공합니다.

> [!IMPORTANT]
> **코어 비즈니스 트랜잭션과 DLQ의 역할 경계**:
> - 주문 생성, 여신 통제, 실재고 선점, 회계 원장 기표와 같은 **핵심 비즈니스 로직은 RDBMS 단일 ACID 트랜잭션(`CreateOrderAtomic`) 내에서 동기식으로 완결**됩니다. 이 과정에서 발생하는 오류(잔고 부족, 재고 부족, 여신 초과 등)는 즉각적인 RDBMS 원자적 롤백(Rollback)과 명확한 HTTP 에러로 클라이언트에 반환되며, DLQ로 유입되지 않습니다.
> - **DLQ의 실제 적용 대상**: 핵심 트랜잭션이 성공적으로 COMMIT된 이후 비동기 이벤트(`grove.events.>`)로 발행되는 **'외부 택배/PG사 웹훅 연동, 슬랙/알림톡 발송, 이메일 통보, 독립 위성 서비스 동기화' 과정에서 발생하는 네트워크 단절, 상대방 서버 장애, 일시적 서비스 거부 오류를 안전하게 격리하고 재처리하는 엔터프라이즈 안전망**으로 동작합니다.

### 핵심 설계 원칙
1. **무중단 비차단 격리 (Non-Blocking Isolation)**: 비정상 메시지가 정상 알림/웹훅 이벤트의 처리를 막지 않도록 NATS 컨슈머 큐에서 안전하게 축출(`msg.Term()`) 후 전용 스트림(`GROVE_EVENTS_DLQ`)과 KeyValue 버킷(`grove_dlq_records`)에 격리합니다.
2. **지능형 장애 분류 (Intelligent Error Classification)**: 에러의 원인을 분석하여 일시적(Transient) 장애와 영구적(Permanent) 장애를 자동 분류합니다.
3. **스마트 지연 자동 재시도 (Delayed Auto-Replay)**: 일시적 오류는 기하급수적 지연 시간(1분, 2분, 4분...)을 두고 백그라운드 데몬이 자동 재전송합니다.
4. **다중 관측 및 제어 인터페이스 (Multi-Interface Control)**: CLI(`grove events dlq`), REST API(`/api/events/dlq`), Swagger UI(`/swagger`), 웹 대시보드(`/dashboard`)를 통해 기계와 운영자 모두가 실시간으로 DLQ를 감시하고 수동 조치(Replay / Purge)를 수행할 수 있습니다.

---

## 2. 3단계 복원력 파이프라인 아키텍처 (3-Tiered Resilient Pipeline)

```text
[NATS Event Consumer] 
         │
         ├── (실패 1~4회) ──► Tier 1: Sub-Second Immediate Exponential Backoff (NakWithDelay: 200ms * 2^attempt)
         │
         └── (실패 5회 초과 / 영구 오류 판정)
                  │
                  ▼
         [DLQManager.Isolate()] ──► [Stream: GROVE_EVENTS_DLQ] & [KV: grove_dlq_records]
                  │
                  ├── (ErrorType: transient) ──► Tier 2: Delayed Auto-Replay Daemon (30s Polling)
                  │                                  │
                  │                                  ├── 시도 1: 1분 뒤 자동 재전송
                  │                                  ├── 시도 2: 2분 뒤 자동 재전송
                  │                                  ├── 시도 3: 4분 뒤 자동 재전송
                  │                                  └── 3회 연속 실패 시 ──► Tier 3 전이
                  │
                  └── (ErrorType: permanent) ──► Tier 3: Frozen Manual Isolation (FROZEN_MANUAL)
                                                     │
                                                     └── 운영자 수동 조사 (CLI / REST API / Web Dashboard)
```

### 2.1. 계층별 복원력 정책 (Tiers Specification)

| 계층 (Tier) | 발동 조건 | 동작 방식 및 재시도 주기 | 최대 허용 횟수 | 최종 도달 상태 |
| :--- | :--- | :--- | :--- | :--- |
| **Tier 1: 컨슈머 즉시 재시도** | 메시지 처리 실패 1~4회 | NATS `NakWithDelay(200ms * 2^attempt)`로 컨슈머 수준 즉시 재처리 | 4회 시도 | 성공 시 `Ack()`, 소진 시 Tier 2/3으로 격리 |
| **Tier 2: 스마트 지연 재처리** | 5회 도달 + `transient` 에러 | 컨슈머에서 축출(`msg.Term()`) 후 DLQ 격리, `AutoReplayer` 데몬이 지연 백오프(1m, 2m, 4m...) 후 원본 서브젝트로 재발행 | 최대 3회 자동 재처리 | 성공 시 `REPLAYED`, 3회 소진 시 Tier 3 전이 |
| **Tier 3: 최종 안전 영구 격리** | 영구 오류(`permanent`) 또는 Tier 2 소진 | 메시지 자동 재처리를 영구 동결하고 안전 격리 상태 유지 | 무제한 보존 | `FROZEN_MANUAL` (운영자 수동 개입 필수) |

### 2.2. 지능형 오류 분류기 (`IsPermanentError`)

코드 레벨의 [`internal/event.IsPermanentError`](file:///Users/maro/Projects/grove/internal/event/dlq.go) 함수가 에러 메시지와 타입을 검사하여 복구 불가능한 장애를 즉시 `FROZEN_MANUAL`로 고정합니다:

- **영구적 장애 (`ErrorTypePermanent`, 즉시 `FROZEN_MANUAL`)**:
  - JSON 구문 에러, 언마샬 실패 (`unmarshal`, `decode`, `syntax`, `malformed`)
  - 잘못된 입력값 또는 스키마 불일치 (`invalid payload`, `invalid input`)
  - DB 외래키 위반 또는 체크 제약조건 위반 (`foreign key`, `violates check constraint`)
  - 엔터티 미존재 (`not found`)
- **일시적 장애 (`ErrorTypeTransient`, `PENDING_RETRY`)**:
  - 네트워크 연결 거부 (`connection refused`)
  - 입출력 타임아웃 (`i/o timeout`, `context deadline exceeded`)
  - 분산 락 경합 또는 트랜잭션 락 대기 (`lock timeout`, `deadlock detected`)
  - 일시적 서비스 불가 (`service unavailable`, `connection reset`)

---

## 3. NATS JetStream 토폴로지 및 스토리지 모델

DLQ 시스템은 NATS JetStream의 **Stream**과 **KeyValue Bucket**을 조합하여 감사 불변성과 상태 변경 가능성을 동시에 충족합니다:

```text
[NATS JetStream]
  ├── [Stream: GROVE_EVENTS]     (Subject: grove.events.>)   <-- 일반 비즈니스 이벤트 스트림
  ├── [Stream: GROVE_EVENTS_DLQ] (Subject: grove.dlq.>)      <-- 격리 이벤트 감사 스트림 (FileStorage)
  └── [KV: grove_dlq_records]                                <-- 상태 추적 및 레코드 관리 (5버전 히스토리)
```

> [!NOTE]
> `GROVE_EVENTS` 스트림이 `grove.events.>` 서브젝트를 소유하고 있으므로, 서브젝트 중복 충돌을 방지하기 위해 DLQ 스트림은 분리된 접두사 `grove.dlq.>`를 사용합니다.

### 3.1. 레코드 데이터 모델 (`DeadLetterRecord`)

```go
type DeadLetterRecord struct {
    ID              string    `json:"id"`               // 단조 증가 ULID 식별자 (dlq_...)
    OriginalSubject string    `json:"original_subject"` // 원본 NATS 서브젝트 (예: grove.events.order.created)
    Payload         []byte    `json:"payload"`          // 원본 이벤트 직렬화 페이로드
    ErrorMessage    string    `json:"error_message"`    // 실패 원인 에러 메시지
    ErrorType       string    `json:"error_type"`       // "transient" 또는 "permanent"
    DeliverAttempts uint64    `json:"deliver_attempts"` // 컨슈머 배달 시도 횟수
    AutoReplayCount int       `json:"auto_replay_count"`// 지연 자동 재시도 수행 횟수
    MaxAutoReplays  int       `json:"max_auto_replays"` // 최대 허용 자동 재시도 수 (기본: 3)
    NextRetryAt     time.Time `json:"next_retry_at"`    // 다음 지연 재시도 예약 시각
    Status          string    `json:"status"`           // PENDING_RETRY, FROZEN_MANUAL, REPLAYED
    FailedAt        time.Time `json:"failed_at"`        // 최초 격리 일시 (UTC)
    UpdatedAt       time.Time `json:"updated_at"`       // 최종 갱신 일시 (UTC)
    TraceID         string    `json:"trace_id,omitempty"// 분산 추적 식별자 (ULID)
}
```

---

## 4. 사용자 인터페이스 1: CLI 도구 (`grove events dlq`)

Grove 통합 CLI(`cmd/grove`)를 통해 터미널 환경에서 DLQ 상태를 즉시 진단하고 제어할 수 있습니다.

### 4.1. 격리 메시지 목록 조회 (`list`)

```bash
grove events dlq list
```

**실행 출력 예시**:
```text
=== Grove Dead Letter Queue (DLQ) Records ===
Total Isolated Records: 2

ID                               STATUS          ATTEMPTS  ORIGINAL SUBJECT             ERROR SUMMARY
---------------------------------------------------------------------------------------------------------
dlq_01M5CJN5M6M42F2EE1MRS7AJJS   PENDING_RETRY   5 (auto: 1/3)  grove.events.order.created   connection refused
dlq_01M5CK09AB12CD34EF56GH78JK   FROZEN_MANUAL   1 (auto: 0/3)  grove.events.order.created   unmarshal error: invalid JSON
```

### 4.2. 메시지 상세 및 원본 페이로드 검사 (`show`)

```bash
grove events dlq show dlq_01M5CJN5M6M42F2EE1MRS7AJJS
```

**실행 출력 예시**:
```text
=== Dead Letter Record: dlq_01M5CJN5M6M42F2EE1MRS7AJJS ===
Original Subject:  grove.events.order.created
Status:            PENDING_RETRY
Error Type:        transient
Deliver Attempts:  5
Auto Replays:      1 / 3
Next Retry At:     2026-10-24 10:45:00 UTC
Failed At:         2026-10-24 10:44:00 UTC
Updated At:        2026-10-24 10:44:05 UTC
Trace ID:          req_01M5CJN58034KJN8034

Error Message:
  dial tcp 127.0.0.1:5432: connect: connection refused

Original Payload (JSON):
{
  "order_id": "ord_01M5CJN5M6M42F2EE1M6GJ6BE3",
  "customer_id": "cust_corp_42",
  "total_amount": 50000,
  "status": "ORDER_STATUS_CREATED"
}
```

### 4.3. 수동 재주입 (`replay`)

원인을 분석 및 조치한 후 메시지를 원본 NATS 서브젝트로 재주입합니다:

```bash
grove events dlq replay dlq_01M5CJN5M6M42F2EE1MRS7AJJS
```

- 메시지 헤더에 `X-Grove-DLQ-ID: <id>` 및 `X-Grove-Replay: true`가 추가되어 재발행됩니다.
- 상태가 `REPLAYED`로 전이되어 중복 재처리를 방지합니다.

### 4.4. 전체 정리 (`purge`)

테스트 완료 후 또는 불필요한 격리 레코드를 일괄 삭제합니다:

```bash
grove events dlq purge
```

---

## 5. 사용자 인터페이스 2: REST API & Swagger UI

마이크로서비스나 외부 모니터링 시스템(Prometheus Alertmanager, 자동화 봇)과의 연계를 위해 완벽한 REST API 규격을 제공합니다.

### 5.1. 엔드포인트 명세 및 RBAC 권한

| HTTP Method | API Path | 최소 요구 역할 | 설명 |
| :--- | :--- | :--- | :--- |
| **GET** | `/api/events/dlq` | `viewer` | 격리된 전체 DLQ 레코드 목록 반환 |
| **GET** | `/api/events/dlq/:id` | `viewer` | 특정 DLQ 레코드 단건 상세 정보 반환 |
| **POST** | `/api/events/dlq/:id/replay` | `operator` | 해당 메시지를 원본 서브젝트로 즉시 재발행 |
| **DELETE** | `/api/events/dlq` | `admin` | DLQ KeyValue 저장소의 모든 레코드 영구 삭제 |

### 5.2. 인증 토큰 획득 및 API 호출 예제

#### 1) JWT 토큰 발급
```bash
TOKEN=$(curl -s -X POST http://localhost:8080/api/auth/token \
  -H "Content-Type: application/json" \
  -d '{"email":"operator@grove.io","password":"grovepassword","role":"operator"}' \
  | jq -r .token)
```

#### 2) DLQ 목록 조회
```bash
curl -s -X GET http://localhost:8080/api/events/dlq \
  -H "Authorization: Bearer $TOKEN" | jq .
```

#### 3) 단건 Replay 실행
```bash
curl -s -X POST http://localhost:8080/api/events/dlq/dlq_01M5CJN5M6M42F2EE1MRS7AJJS/replay \
  -H "Authorization: Bearer $TOKEN" | jq .
```

**응답 예시 (HTTP 200 OK)**:
```json
{
  "id": "dlq_01M5CJN5M6M42F2EE1MRS7AJJS",
  "original_subject": "grove.events.order.created",
  "status": "REPLAYED",
  "auto_replay_count": 1,
  "max_auto_replays": 3,
  "updated_at": "2026-10-24T10:46:12Z"
}
```

### 5.3. Swagger UI 대화형 테스트

브라우저에서 [http://localhost:8080/swagger](http://localhost:8080/swagger)에 접속하여 `Events` 섹션에서 브라우저 기반으로 즉시 대화형 테스트를 수행할 수 있습니다.

---

## 6. 사용자 인터페이스 3: 웹 미션 컨트롤 대시보드 (`/dashboard`)

운영자가 브라우저를 통해 실시간으로 시스템 안전망 상태를 모니터링할 수 있도록 Pure HTML + htmx 기반의 반응형 UI를 제공합니다.

```text
+---------------------------------------------------------------------------------------+
| GROVE MISSION CONTROL  [SYS.01]  [PRD.02]  [ORD.03]  [INV.04]  [ACC.05]  [DLQ: 0 CLEAN] |
+---------------------------------------------------------------------------------------+
|                                                                                       |
| [DLQ.06] Dead Letter Queue & Smart Auto-Replay Safety Net            [Purge All]     |
| Stream: GROVE_EVENTS_DLQ | KV: grove_dlq_records | Auto-Replay: 30s                  |
+---------------------------------------------------------------------------------------+
| DLQ ID      | Status        | Type      | Retries | Subject      | Error       | Action   |
|-------------+---------------+-----------+---------+--------------+-------------+----------|
| dlq_01M5... | PENDING_RETRY | transient | 1/3     | order.create | conn refuse | [Replay] |
| dlq_01M7... | FROZEN_MANUAL | permanent | 0/3     | order.create | unmarshal.. | [Replay] |
+---------------------------------------------------------------------------------------+
```

### 6.1. 상단 글로벌 헤더 상태 배지
- **정상 상태 (`Count == 0`)**: 초록색 배지 `[DLQ: 0 CLEAN]`
- **장애 격리 상태 (`Count > 0`)**: 빨간색 고대비 배지 `[DLQ: N ALERT]`
- **실시간 자동 폴링**: 5초마다 `/dashboard/events/dlq/badge`를 비동기 호출(`hx-trigger="every 5s"`)하여 화면 전환 없이 즉시 반영됩니다.

### 6.2. 전역 관리 패널 (`[DLQ.06]`)
- 대시보드 메인 화면 하단에 위치하며 5초 주기로 자동 갱신됩니다 (`/dashboard/events/dlq`).
- **상태별 뱃지 스타일링**:
  - `PENDING_RETRY`: 지연 자동 재시도 대기 중 (노란색)
  - `FROZEN_MANUAL`: 최대 재시도 초과 또는 영구 오류로 안전 동결 (빨간색 경고)
  - `REPLAYED`: 재처리 완료 (초록색)
- **에러 툴팁**: 긴 스택 트레이스나 SQL/네트워크 에러 메시지에 마우스를 올리면 전체 에러 전문이 툴팁으로 표시됩니다.
- **원클릭 수동 재처리**: `[Replay]` 버튼 클릭 시 htmx 비동기 POST 요청을 전송하고, 전체 페이지 새로고침 없이 해당 행의 상태가 즉시 갱신됩니다.
- **원클릭 전체 퍼지**: `[Purge All]` 버튼 클릭 시 브라우저 네이티브 확인 팝업(`hx-confirm`)을 거친 후 모든 레코드를 정리합니다.

---

## 7. 운영 런북 및 장애 대응 가이드 (Runbook)

### 7.1. 시나리오 A: 일시적 외부 RDBMS 또는 네트워크 단절 (`transient`)

1. **상황 발생**:
   - DB 유지보수 또는 커넥션 고갈로 컨슈머 처리가 일시적으로 실패함.
   - 컨슈머 5회 시도 소진 후 DLQ에 격리되며 `Status: PENDING_RETRY`, `ErrorType: transient`로 등록됨.
   - 대시보드 헤더에 `[DLQ: 1 ALERT]`가 표시됨.
2. **시스템 자율 동작**:
   - 백그라운드 `AutoReplayer` 데몬이 30초마다 지연 대기열을 검사.
   - DB 복구 시 다음 주기(1m, 2m, 4m...)에 자동으로 원본 메시지를 재전송함.
   - 정상 재소비 완료 후 상태가 `REPLAYED`로 갱신되며 배지가 `[DLQ: 0 CLEAN]`으로 자동 복귀.
3. **운영자 조치**:
   - 별도의 수동 개입 불필요. 대시보드를 통해 자동 회복 추이만 모니터링.

### 7.2. 시나리오 B: 데이터 포맷 오류 및 독약 메시지 유입 (`permanent`)

1. **상황 발생**:
   - 외부 클라이언트가 필수 필드가 누락되거나 잘못된 JSON 포맷을 전송함.
   - `IsPermanentError`가 이를 즉시 감지하여 추가 재시도 없이 `Status: FROZEN_MANUAL`로 고정.
   - 헤더에 `[DLQ: 1 ALERT]` 배지 고정.
2. **운영자 조치 절차**:
   ```bash
   # 1. 격리 레코드 확인
   grove events dlq list

   # 2. 페이로드 및 실패 상세 사유 확인
   grove events dlq show <id>

   # 3. 비즈니스 로직 또는 데이터 패치 완료 후 수동 Replay 실행
   grove events dlq replay <id>
   ```
   - 또는 웹 대시보드(`http://localhost:8080/dashboard`)에서 마우스로 원인을 확인한 후 `[Replay]` 버튼 클릭.

### 7.3. 시나리오 C: 격리 메시지 영구 폐기

- 테스트 데이터이거나 복구할 필요가 없는 메시지는 개별 검토 후 대시보드의 `[Purge All]` 버튼 또는 CLI 명령어로 정리합니다:
  ```bash
  grove events dlq purge
  ```

---

## 8. 초고속 밀폐 단위/E2E 테스트 검증 (Hermetic Verification)

Rule 12에 따라 Docker나 NATS 컨테이너 없이 순수 Go 메모리 상에서 DLQ 격리 및 자동 재처리 라이프사이클을 1ms 미만에 검증할 수 있습니다:

```bash
# 밀폐 테스트 실행
grove test --hermetic

# 또는 Makefile 타깃
make test-hermetic
```

**검증 항목**:
- Step 8: 인위적인 일시적 실패 유도 ➔ `DLQManager.Isolate()` 격리 ➔ `AutoReplayer.ProcessPending()` 실행 ➔ 1차 지연 백오프 및 원본 재발행 ➔ `REPLAYED` 상태 전이 검증 (소요시간: ~390µs)
