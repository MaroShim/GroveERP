# 실시간 이벤트 알림 및 감사 피드 시스템 명세서 (`EVENT_NOTIFICATION_SYSTEM.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **모듈 경로**: `internal/notify/`, `gateway/handler/dashboard.go`
> - **상태**: 구현 완료 (Implemented & Hermetic Verified)
> - **참조 규칙**: Rule 23 (유계 리소스 제한), Rule 29 (비블로킹 채널 싱크 및 배압 제어), Invariant 7 (이벤트 스트리밍 & DLQ)

---

## 1. 개요 및 설계 철학

Grove의 이벤트 알림 시스템은 전사적 비즈니스 이벤트(주문 체결, 출고 완료, 재고 위험, 결제 입금, 승인 처리, DLQ 격리)를 실시간으로 집계하여 운영자 웹 대시보드와 외부 클라이언트에 전달하는 실시간 브로드캐스팅 파이프라인입니다.

1. **유계 링 버퍼 (Bounded Ring Buffer)**:
   - 메모리 누수(OOM)를 원천 차단하기 위해 최근 발생한 알림을 고정 크기(기본 100건)의 메모리 링 버퍼(`RingBuffer`)에만 보관합니다.
2. **비블로킹 채널 팬아웃 및 배압 제어 (Non-Blocking Fan-Out & Backpressure Immunity)**:
   - 특정 리스너 또는 느린 네트워크 클라이언트가 블로킹되더라도 핵심 트랜잭션 워커가 멈추지 않도록 `select { case ch <- event: default: }` 구문을 적용하여 채널 버퍼 초과 시 이벤트를 안전하게 드롭하거나 격리합니다.
3. **htmx 폴링 및 SSE 호환 웹 피드**:
   - 프론트엔드는 무거운 웹소켓 라이브러리 없이 htmx의 주기적 폴링(`hx-trigger="every 3s"`) 또는 이벤트 소스 스트리밍을 통해 0ms의 부드러운 알림 토스트를 렌더링합니다.
4. **중요도 기반 3단계 레벨 (Level Taxonomy)**:
   - `INFO`: 일상적인 비즈니스 정상 완료 (주문 생성, 입고 완료, 전표 기표).
   - `WARN`: 주의가 필요한 임계치 도달 (안전재고 미만 저재고 경보, 여신한도 90% 소진).
   - `ERROR`: 즉시 조치가 필요한 실패 (주문 결제 실패, 주문 취소/역분개 실패, DLQ 격리).

---

## 2. 알림 아키텍처 및 파이프라인

```mermaid
flowchart LR
    subgraph Producers ["Event Producers"]
        Order[Order Service]
        Inv[Inventory Service]
        Fin[Billing & Finance]
        DLQ[DLQ AutoReplayer]
    end

    subgraph Dispatcher ["Notification Dispatcher (internal/notify)"]
        RingBuf["Bounded Ring Buffer (Capacity: 100)"]
        Broadcaster["Fan-Out Broadcaster"]
    end

    subgraph Consumers ["Consumers & UI"]
        UI["htmx Dashboard Feed (/dashboard/notifications)"]
        API["REST Client (/api/notifications)"]
        Alert["External Webhook / Log"]
    end

    Producers -->|Publish(Notification)| Dispatcher
    Dispatcher --> RingBuf
    Dispatcher --> Broadcaster
    Broadcaster -->|Non-blocking Send| Consumers
```

---

## 3. 핵심 구조체 및 인터페이스 (`internal/notify/`)

### 3.1. 알림 데이터 모델
```go
type Level string

const (
    LevelInfo  Level = "INFO"
    LevelWarn  Level = "WARN"
    LevelError Level = "ERROR"
)

type Notification struct {
    ID        string    `json:"id"`
    Level     Level     `json:"level"`
    Title     string    `json:"title"`
    Message   string    `json:"message"`
    Source    string    `json:"source"`    // "order", "inventory", "finance", "dlq"
    Timestamp time.Time `json:"timestamp"`
}
```

### 3.2. 링 버퍼 구현 및 배압 제어 (Backpressure Safety)
```go
type NotificationManager struct {
    mu       sync.RWMutex
    capacity int
    buffer   []Notification
    head     int
    count    int
    subsMu   sync.Mutex
    subs     map[chan Notification]struct{}
}

func (m *NotificationManager) Publish(n Notification) {
    m.mu.Lock()
    if m.count < m.capacity {
        m.buffer = append(m.buffer, n)
        m.count++
    } else {
        m.buffer[m.head] = n
        m.head = (m.head + 1) % m.capacity
    }
    m.mu.Unlock()

    // 비블로킹 팬아웃 브로드캐스트 (Rule 29)
    m.subsMu.Lock()
    defer m.subsMu.Unlock()
    for ch := range m.subs {
        select {
        case ch <- n:
        default:
            // 채널 버퍼가 가득 찬 느린 소비자는 무시하여 프로듀서의 행(Hang) 방지
        }
    }
}
```

---

## 4. UI 연동 및 htmx 실시간 알림 피드

대시보드 상단 네비게이션 바 및 알림 센터에 다음과 같이 바인딩됩니다:

### 4.1. htmx 알림 피드 파셜 (`notification_feed.html`)
```html
<div id="notification-feed" 
     hx-get="/dashboard/notifications" 
     hx-trigger="every 3s" 
     hx-swap="outerHTML">
    <ul class="divide-y divide-gray-200">
        {{ range .Notifications }}
        <li class="py-2 flex items-center justify-between">
            <div class="flex items-center space-x-2">
                <span class="badge {{ if eq .Level "ERROR" }}badge-error{{ else if eq .Level "WARN" }}badge-warning{{ else }}badge-info{{ end }}">
                    {{ .Level }}
                </span>
                <span class="font-medium text-sm">{{ .Title }}</span>
                <span class="text-xs text-gray-500">{{ .Message }}</span>
            </div>
            <span class="text-xs text-gray-400">{{ .Timestamp.Format "15:04:05" }}</span>
        </li>
        {{ end }}
    </ul>
</div>
```

---

## 5. API 엔드포인트

| Method | Endpoint | 설명 |
|---|---|---|
| `GET` | `/api/notifications?limit=20` | 최근 발생한 시스템 알림 피드 JSON 조회 |
| `GET` | `/dashboard/notifications` | 웹 대시보드용 htmx 렌더링 HTML 파셜 조회 |
