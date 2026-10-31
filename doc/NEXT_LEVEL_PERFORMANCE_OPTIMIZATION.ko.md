# 차세대 극한 성능 최적화 가이드 (`NEXT_LEVEL_PERFORMANCE_OPTIMIZATION.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **문서 유형**: 고성능 엔지니어링 및 스케일아웃 가이드 (Extreme Performance Engineering Guide)
> - **참조 아키텍처**: [`doc/HIGH_VELOCITY_ARCHITECTURE.ko.md`](HIGH_VELOCITY_ARCHITECTURE.ko.md), [`doc/BENCHMARK.md`](BENCHMARK.md)
> - **참조 규정**: Invariant 7 (멀티 티어 캐싱 & 이벤트 스트리밍), Invariant 13 (초고속 엔지니어링 7대 원칙), Rule 18 (스타일 무결성 및 이모지 엄금), Rule 42 (플랜 및 문서 영속화)

---

## 1. 개요 및 현재 베이스라인

Grove는 현재 기반 아키텍처만으로도 일반적인 엔터프라이즈 및 이커머스 트래픽의 99%를 수용할 수 있는 고성능 파이프라인을 갖추고 있습니다:
- Bytedance Netpoll 논블로킹 I/O 및 Sonic SIMD JSON 가속
- Rueidis L1 Client-Side Caching (CSC, 인프로세스 RAM ~100ns 룩업)
- `CreateWithOutbox` 단일 원자 트랜잭션 및 `FOR UPDATE SKIP LOCKED` 경쟁 배제
- 하이브리드 브릿지 기반 0ms 인메모리 프로세스 간 호출

그러나 **초당 10,000 ~ 50,000+ TPS 이상의 극단적인 동시성 트래픽(대규모 플래시 세일, 티켓팅, 핫딜)이나 수억 건의 회계 원장이 누적되는 환경**에서는 OS 커널 시스템 콜, 디스크 fsync, B-Tree 인덱스 비대화, 분산 락 직렬화라는 물리적 벽에 부딪히게 됩니다.

이 문서는 이러한 극한의 스케일 환경에서 성능을 수십 배 이상 퀀텀 점프시키기 위한 **5대 차세대 최적화 기법**과 구현 청사진을 정의합니다.

---

## 2. 5대 차세대 성능 최적화 영역

```mermaid
flowchart TD
    subgraph Bottlenecks ["물리적 한계점"]
        B1["단일 품목 분산 락 직렬화 대기"]
        B2["Outbox DB 주기적 폴링 지연 (10~50ms)"]
        B3["트랜잭션별 디스크 fsync / WAL 오버헤드"]
        B4["JSON 문자열 파싱 & 힙 메모리 할당"]
        B5["수억 건 원장 누적 시 B-Tree 인덱스 비대화"]
    end

    subgraph Solutions ["차세대 엔지니어링 솔루션"]
        S1["1. Valkey Lua 원자적 선점 (DECRBY) & 슬롯 샤딩"]
        S2["2. PostgreSQL LISTEN / NOTIFY 푸시 파이프라인"]
        S3["3. pgx Pipeline & 마이크로 배치 (Micro-Batching)"]
        S4["4. Protobuf Wire Format & sync.Pool 제로 알로케이션"]
        S5["5. Declarative Range Partitioning (월별 파티셔닝)"]
    end

    B1 --> S1
    B2 --> S2
    B3 --> S3
    B4 --> S4
    B5 --> S5
```

---

### 영역 1. 인기 상품 핫스팟 경합 해소 (Valkey Lua 원자적 선점 & 재고 슬롯 분할)

- **문제점 (Lock Contention)**:
  - 현재는 주문 시 `lock:inventory:item:<id>` 분산 락을 획득하고 DB 트랜잭션에서 재고를 확인/예약합니다.
  - 평상시에는 매우 빠르지만, 한정판 특가 1,000개에 5만 명이 동시 진입하는 상황에서는 수만 개의 요청이 단 1개의 락을 두고 대기하면서 큐가 직렬화(Serialization)되어 타임아웃이 발생합니다.
- **최적화 기법**:
  1. **Valkey Lua 원자적 인메모리 선점 (`DECRBY`)**:
     - RDBMS에 도달하기 전, 인메모리(Valkey)에서 0.1ms 만에 실행되는 단일 Lua 스크립트로 잔여 재고를 원자적으로 검사하고 차감합니다.
     ```lua
     -- inventory_atomic_decr.lua
     local stock = tonumber(redis.call('get', KEYS[1]) or 0)
     local req = tonumber(ARGV[1])
     if stock >= req then
         redis.call('decrby', KEYS[1], req)
         return 1 -- 선점 성공 (주문 진행)
     else
         return 0 -- 품절 즉시 실패 반환
     end
     ```
     - 선점에 성공한 요청만 비동기 큐를 통해 RDBMS 실원장에 반영하므로, RDBMS 레벨의 트랜잭션 락 경합이 100% 제거됩니다.
  2. **재고 슬롯 분할 (Stock Slot Sharding)**:
     - 단일 행(`item_100`)을 10개 슬롯(`item_100:slot_0` ~ `slot_9`, 각 100개씩)으로 분할하여 락 경합을 물리적으로 1/10로 분산합니다.
- **예상 처리량**: 단일 핫스팟 품목 처리량 **1,500 TPS $\to$ 50,000+ TPS (33배 향상)**.

---

### 영역 2. Outbox 폴링 지연 제로화 (PostgreSQL `LISTEN / NOTIFY` 푸시 전환)

- **문제점 (Polling Overhead & Delay)**:
  - 현재 Outbox Dispatcher는 적응형 폴링(`SELECT ... FOR UPDATE SKIP LOCKED`, 10ms~500ms)을 사용합니다.
  - 아무리 최적화되어도 이벤트가 DB에 쓰인 후 워커가 집어 들기까지 수 밀리초~수십 밀리초의 폴링 대기 지연(Polling Lag)과 주기적 빈 쿼리 부하가 발생합니다.
- **최적화 기법**:
  - PostgreSQL의 내장 통신 채널인 **`LISTEN / NOTIFY` 비동기 푸시 파이프라인**을 결합합니다.
  - `outbox_events` 테이블에 레코드가 `INSERT`되는 순간 DB 트리거가 커넥션 채널로 알림을 즉시 쏩니다:
    ```sql
    CREATE OR REPLACE FUNCTION notify_outbox_event() RETURNS trigger AS $$
    BEGIN
        PERFORM pg_notify('outbox_events_channel', NEW.id);
        RETURN NEW;
    END;
    $$ LANGUAGE plpgsql;

    CREATE TRIGGER trg_outbox_notify
        AFTER INSERT ON outbox_events
        FOR EACH ROW EXECUTE FUNCTION notify_outbox_event();
    ```
  - Go 워커는 루프 폴링 대신 대기 소켓에서 푸시 신호를 수신하는 즉시 이벤트를 읽어 NATS JetStream으로 발행합니다.
- **예상 효과**: 이벤트 발행 지연시간 **10~50ms $\to$ 0.5ms 미만(마이크로초급)** 단축 및 빈 폴링 DB 부하 완전 제거.

---

### 영역 3. 데이터베이스 쓰기 마이크로 배치 (Micro-Batching & pgx Pipeline)

- **문제점 (Per-Transaction fsync Overhead)**:
  - 매 주문 및 회계 분개마다 개별 DB 트랜잭션이 커밋됩니다. 디스크 쓰기(WAL flush 및 fsync)는 OS 커널 레벨에서 초당 수천 번 이상 실행하기 어렵습니다.
- **최적화 기법**:
  - 비즈니스 감사 로그(`inventory_transactions`)와 이벤트 적재(`outbox_events`)를 개별 INSERT 대신 **5ms 또는 100건 단위의 마이크로 배치(Micro-Batch)**로 묶어 `pgx.Batch` 파이프라이닝 또는 `COPY` 프로토콜로 디스크에 한 번에 플러시합니다.
  ```go
  batch := &pgx.Batch{}
  for _, evt := range events {
      batch.Queue("INSERT INTO outbox_events (...) VALUES (...)", evt.ID, evt.Payload)
  }
  br := pool.SendBatch(ctx, batch)
  defer br.Close()
  ```
- **예상 효과**: DB 디스크 I/O IOPS 및 커널 syscall 오버헤드 **60~70% 절감**.

---

### 영역 4. 이벤트 직렬화 완전 바이너리화 (Protobuf Binary Wire Format & sync.Pool)

- **문제점**:
  - NATS JetStream 및 Outbox 페이로드가 JSON 문자열(`payload JSONB`)로 직렬화되어 전송됩니다.
  - Sonic SIMD JSON이 아무리 빠르더라도 텍스트 문자열 파싱과 힙 메모리 할당(GC 압력)이 발생합니다.
- **최적화 기법**:
  - 시스템 내부 비동기 메시지 페이로드를 JSON 대신 **순수 Protobuf 바이너리 와이어 포맷**으로 완전 통일합니다.
  - 고빈도 바이트 버퍼는 `sync.Pool`을 통해 재사용하여 핫패스 힙 할당을 `0 allocs/op`로 만듭니다.
- **예상 효과**: 메시지 직렬화/역직렬화 CPU 사용량 **70% 절감**, 네트워크 대역폭 소모 **50% 절감**.

---

### 영역 5. 대규모 시계열 원장 선언적 파티셔닝 (Declarative Partitioning)

- **문제점 (B-Tree Index Bloat)**:
  - 1년, 2년 운영하여 `orders`, `outbox_events`, `inventory_transactions`, `journal_entries` 테이블이 수천만~수억 건으로 불어나면, B-Tree 인덱스 크기가 RAM 용량을 초과하여 디스크 스왑이 발생하고 쿼리 레이턴시가 급격히 늘어납니다.
- **최적화 기법**:
  - PostgreSQL의 **Declarative Range Partitioning**을 적용하여 월별/분기별로 테이블을 물리적으로 쪼갭니다:
    ```sql
    CREATE TABLE journal_entries (
        id VARCHAR(32) NOT NULL,
        created_at TIMESTAMPTZ NOT NULL,
        ...
        PRIMARY KEY (id, created_at)
    ) PARTITION BY RANGE (created_at);

    CREATE TABLE journal_entries_2026_11 PARTITION OF journal_entries
        FOR VALUES FROM ('2026-11-01') TO ('2026-12-01');
    ```
  - 당월 데이터의 인덱스만 고속 RAM에 상주하므로, 원장 데이터가 수억 건 쌓여도 조회/기표 성능이 첫날과 동일하게 유지됩니다.
  - 1년 이상 지난 과거 원장은 읽기 전용 압축 스토리지로 무중단 이관(Tiering)할 수 있습니다.

---

## 3. 성능 개선 지표 요약 (Current vs Next-Level)

| 최적화 영역 | 현재 지표 (Baseline) | 차세대 최적화 적용 후 (Target) | 핵심 기술 |
|---|---|---|---|
| **핫딜 품목 주문 처리량** | ~1,500 TPS | **50,000+ TPS (33배)** | Valkey Lua 원자적 DECRBY |
| **Outbox 디스패치 지연** | 10~50 ms | **< 0.5 ms (100배 단축)** | PostgreSQL `LISTEN/NOTIFY` 푸시 |
| **내부 메시지 직렬화 비용** | JSON 파싱 오버헤드 | **Zero-Alloc 바이너리** | Protobuf Binary + sync.Pool |
| **DB 디스크 I/O 부담** | 개별 트랜잭션 fsync | **마이크로 배치 결합 (fsync 최소화)** | pgx.Batch Pipeline |
| **수억 건 원장 인덱스 속도** | 인덱스 비대화 위험 | **상시 O(log N) RAM 캐시 유지** | Declarative Range Partitioning |

---

## 4. 엔지니어링 실행 권고 및 점진적 도입 로드맵

> **"Premature optimization is the root of all evil (성급한 최적화는 모든 악의 근원이다)"**

현재의 Grove 아키텍처는 대부분의 비즈니스 환경에서 완벽한 성능을 제공합니다.
따라서 위 5대 최적화는 지금 당장 코드를 복잡하게 만들기보다는, **실제 서비스 오픈 후 트래픽 지표(Prometheus/Grafana)와 슬로우 쿼리 로그를 모니터링하면서 병목이 관측되는 지점부터 하나씩 점진적으로 투입하는 것**이 가장 이상적인 엔지니어링 로드맵입니다.

1. **Phase 1 (특가 이벤트 대비)**: 핫스팟 품목에 대해 `Valkey Lua DECRBY` 스크립트 선별 적용.
2. **Phase 2 (실시간성 강화)**: Outbox 폴러에 `LISTEN / NOTIFY` 트리거 부착.
3. **Phase 3 (1년 차 운영)**: 누적 데이터 1,000만 건 초과 시점에 `Range Partitioning` DDL 마이그레이션 적용.
