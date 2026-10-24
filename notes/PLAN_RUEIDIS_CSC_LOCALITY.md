# Engineering Plan: Rueidis Client-Side Caching (CSC) & Data Locality Architecture (`notes/PLAN_RUEIDIS_CSC_LOCALITY.md`)

> **문서 버전**: v1.0 (2026-10-24)  
> **상태**: Engineering Architectural Plan (Active)  
> **관련 모듈**: `internal/cache`, `services/product`, `services/inventory`, `gateway`, `doc/DUAL_DATABASE_PARITY.md`  
> **관련 규칙**: Rule 7 (다단계 캐싱 및 이벤트 스트리밍), Rule 13 (고성능 엔지니어링 7대 원칙), Rule 18 (엔지니어링 톤 및 이모지 배제), Rule 23 (Bounded Buffers), Rule 25 (반응형 지연 예산 16ms)

---

## 1. 배경 및 설계 철학: 데이터 지역성(Data Locality)의 절대적 우위

현대 분산 시스템 및 고성능 마이크로서비스에서 대규모 읽기 트래픽을 처리하는 가장 보편적인 접근법은 RDBMS의 Read Replica(읽기 전용 복제본)를 수평 증설하는 것입니다. 그러나 Read Replica는 다음과 같은 근본적인 한계를 지닙니다:

1. **물리적 네트워크 지연(Network Hop)**: 아무리 빠른 VPC 내부 통신이라도 TCP 핸드셰이크, 패킷 직렬화, OS 컨텍스트 스위칭으로 인해 최소 `1ms ~ 5ms`의 물리적 RTT가 필연적으로 발생합니다.
2. **복제 지연(Replication Lag)**: Master DB에서 Write가 발생한 후 Replica로 복제되는 수십~수백 밀리초의 시차 동안 읽기 정합성(Read-your-writes consistency)이 깨집니다.
3. **인프라 비용 및 연결 풀 고갈**: Replica 노드를 증설할수록 DB 라이선스, 메모리 비용이 증가하고 각 서비스 프로세스마다 수십 개의 커넥션을 유지해야 하므로 DB 인스턴스 전체 커넥션 풀이 고갈됩니다.

### "가장 빠른 쿼리는 네트워크를 타지 않는 쿼리다 (Zero-Network Architecture)"

데이터 지역성(Data Locality) 관점에서 데이터가 연산이 수행되는 CPU 코어와 프로세스 메모리(RAM)에 얼마나 가까이 위치하는가가 시스템의 지연 시간과 처리량을 결정합니다.

```text
[계층형 데이터 지역성 피라미드 (Data Locality Pyramid)]

  ┌─────────────────────────────────────────────────────────┐
  │ Level 1: In-Process Heap (Rueidis CSC L1)               │ <--- 지연 시간: 100ns ~ 300ns (Zero-Network)
  │          - Go Heap RAM / CPU L1-L3 Cache                │      처리량: 1,000,000+ QPS
  ├─────────────────────────────────────────────────────────┤
  │ Level 2: In-Host / Local Distributed Cache (Valkey L2)  │ <--- 지연 시간: 0.5ms ~ 1.5ms (Loopback/VPC TCP)
  │          - Shared Memory / Local Valkey                 │      처리량: 50,000 ~ 100,000 QPS
  ├─────────────────────────────────────────────────────────┤
  │ Level 3: RDBMS Read Replica (Postgres/MariaDB Replica)  │ <--- 지연 시간: 3ms ~ 10ms (SQL Engine / Disk I/O)
  │          - Secondary Read-Only Storage                  │      처리량: 5,000 ~ 15,000 QPS
  ├─────────────────────────────────────────────────────────┤
  │ Level 4: RDBMS Master (Postgres/MariaDB Master SSOT)    │ <--- 쓰기 트랜잭션 전용 (Strict ACID WORM)
  └─────────────────────────────────────────────────────────┘
```

따라서 Read Replica 라우팅에 앞서 **"프로세스 내부 L1 메모리 캐시를 극한으로 활용하고, 데이터 변경 시에만 Valkey의 RESP3 Tracking 프로토콜을 통해 실시간 무효화하는 CSC(Client-Side Caching) 아키텍처"**를 완성하는 것이 시스템의 근본적인 처리 성능과 비용 효율성을 비약적으로 높이는 핵심 전략입니다.

---

## 2. 현재 상태 분석 (Current State Analysis)

현재 Grove 코드베이스(`internal/cache/cache.go`)는 이미 Rueidis의 `DoCache` 기반 Client-Side Caching 기초를 포함하고 있습니다:

```go
// internal/cache/cache.go
cmd := c.client.B().Get().Key(key).Cache()
resp := c.client.DoCache(ctx, cmd, ttl)
```

### 식별된 한계 및 개선 필요점
1. **무효화(Invalidation) 검증 하네스 부재**:
   - 복수의 분산 인스턴스(Pod A, Pod B) 환경에서 A가 L1에 캐싱한 상태에서 B가 쓰기(`Set` / `Delete`)를 수행했을 때, A의 L1 메모리 캐시 슬롯이 정상적으로 비워지는지 검증하는 자동화 테스트가 없습니다.
2. **단일 키 vs 프리픽스 무효화 전략 미정립**:
   - 단순 단건 키(`grove:product:prod_01...`) 조회 외에 카탈로그 목록(`ListProducts`)이나 조건부 조회의 경우, 단일 품목 변경 시 관련 리스트 캐시를 일괄 무효화할 수 있는 프리픽스/태그 기반 무효화 메커니즘이 정의되지 않았습니다.
3. **L1 캐시 관측성(Observability) 부재**:
   - 현재 대시보드나 Zap 로그에 L1 Hit Ratio(L1 메모리 히트율), L2 Hit, Cache Miss, Invalidation Event 수신 카운터가 계측되지 않아 실제 운영 중 L1 메모리가 얼마나 트래픽을 흡수하는지 정량적 측정이 불가능합니다.
4. **Cache Stampede 방지(Singleflight) 미결합**:
   - L1 캐시가 무효화된 순간 다수의 고동시성 고루틴이 동시에 Valkey/DB로 몰리는 현상을 차단하는 로컬 단일 비행(Singleflight) 레이어가 명시적으로 결합되어 있지 않습니다.

---

## 3. 핵심 아키텍처 설계 (Detailed Technical Architecture)

### 3.1. RESP3 Client Tracking 메커니즘

Valkey/Redis 7+는 RESP3 프로토콜을 통해 클라이언트 커넥션이 조회한 키 목록을 서버 메모리에 추적(Tracking)하고, 해당 키에 대한 쓰기 연산(`SET`, `DEL`, `HSET` 등)이 발생하면 해당 클라이언트에 `>invalidate` 푸시 메시지를 전송합니다.

```text
[Gateway Instance A]           [Valkey (Cache SSOT)]          [Gateway Instance B]
        │                                │                              │
        │── 1. GET item:101 (Cache) ────►│                              │
        │◄── 2. Response + Tracking ─────│                              │
   (L1 RAM 캐싱)                         │                              │
        │                                │                              │
   [0ms 나노초 서빙]                      │                              │
   [100,000+ QPS]                        │                              │
        │                                │                              │
        │                                │◄── 3. UPDATE item:101 ───────│ (Admin/Order)
        │                                │                              │
        │◄── 4. PUSH [>invalidate 101] ──│                              │
        │    (비동기 푸시 즉시 수신)       │                              │
   (L1 슬롯 원자적 삭제)                 │                              │
        │                                │                              │
        │── 5. 다음 요청: L2/DB 재조회 ─►│                              │
```

### 3.2. 캐시 키 네임스페이스 및 무효화 스키마

키는 도메인과 단조 증가 식별자 기반으로 체계화합니다:

| 도메인 | 키 패턴 | L1 TTL | 무효화 트리거 |
| :--- | :--- | :--- | :--- |
| **Product Item** | `grove:product:id:{id}` | 1시간 | 상품 정보 수정, 가격 변경 |
| **Product SKU** | `grove:product:sku:{sku}` | 1시간 | 상품 정보 수정 |
| **Product List Version** | `grove:product:version` | 1시간 | 신규 상품 등록 시 카운터 증가 (`INCR`) |
| **Inventory Stock Level** | `grove:inv:stock:{item_id}` | 10초 | 재고 차감(`DeductStock`), 입고(`RestoreStock`) |
| **Customer Master** | `grove:customer:id:{id}` | 30분 | 거래처 정보 및 여신 한도 변경 |

#### 리스트 캐시 버전 태깅 패턴 (Version-Tagged List Caching)
목록 조회(`ListProducts`)는 전체 키 무효화가 어렵기 때문에 버전 키(`grove:product:version`)를 L1에 캐싱하고, 목록 키에 버전을 포함합니다:
- 키: `grove:product:list:v{version}:page:{page}`
- 신규 상품 추가 시 `INCR grove:product:version`을 실행하면, 이전 버전의 목록 캐시는 자연스럽게 유효성을 상실하고 새로운 L1 목록이 생성됩니다.

### 3.3. Bounded Memory & Singleflight 결합 레이어

```go
type LocalityCache struct {
    client    rueidis.Client
    group     singleflight.Group
    metrics   CacheMetrics
}
```

1. **메모리 바운딩 (`CacheSizeEachConn`)**:
   - 인스턴스당 L1 캐시 최대 메모리를 64MB~128MB로 엄격히 제한하여 Go 런타임 OOM을 방지합니다 (Rule 23 준수).
   - Rueidis 내부 LRU 알고리즘이 메모리 초과 시 오래된 L1 슬롯을 자동 축출합니다.
2. **Singleflight 결합**:
   - 무효화 직후 수천 개의 동시 요청이 유입될 때, 단 하나의 고루틴만 Valkey/DB로 쿼리를 실행하고 나머지 고루틴은 그 결과를 공유하여 백엔드 스탬피드를 100% 방지합니다.

---

## 4. 단계별 구현 로드맵 (Actionable Implementation Steps)

```mermaid
flowchart TD
    Step1["Step 1: Invalidation 분산 검증 테스트"] --> Step2["Step 2: Service 계층 Active Invalidation 표준화"]
    Step2 --> Step3["Step 3: Singleflight & 메모리 바운딩 결합"]
    Step3 --> Step4["Step 4: L1 Locality 관측성 계측 (Prometheus/대시보드)"]
    Step4 --> Step5["Step 5: RDBMS Read Replica 분기 라우팅 연계"]
```

### Step 1: Invalidation 분산 검증 테스트 (`internal/cache/cache_test.go`)
- **목표**: 2개의 독립된 Rueidis 클라이언트 인스턴스(Client A, Client B)를 생성하여 단일 프로세스 내에서 다중 노드 시나리오를 밀폐 검증.
- **검증 시나리오**:
  1. Client A가 `Get()` 호출 ➔ Valkey로부터 데이터를 받아 L1에 적재.
  2. Client A에서 반복 호출 시 네트워크 소켓 없이 L1에서 즉시 반환됨을 확인.
  3. Client B가 `Set()` 또는 `Delete()`를 호출하여 값을 변경.
  4. Client A가 10ms 이내에 푸시 메시지를 받아 L1 슬롯이 무효화되었음을 확인.
  5. Client A의 다음 `Get()` 호출이 변경된 최신 값을 정확히 반환하는지 검증 (Zero Stale Data).

### Step 2: Service 계층 Active Invalidation 표준화
- **대상 서비스**: `services/product`, `services/inventory`
- **구현 내용**:
  - `CreateProduct`: 신규 등록 시 `grove:product:version` 증가.
  - `RestoreStock` / `DeductStock`: 재고 변경 트랜잭션 커밋 직후 `cache.Delete(ctx, stockKey)` 명시적 호출.
  - 데이터 변경과 캐시 무효화를 하나의 트랜잭션 후처리 훅으로 표준화.

### Step 3: Singleflight 결합 및 Bounded Memory 보호
- `internal/cache` 패키지에 `golang.org/x/sync/singleflight`를 내장.
- `GetOrCompute(ctx, key, ttl, computeFn)` 헬퍼 구현:
  - L1 캐시 히트 시 즉시 반환.
  - L1 캐시 미스 시 `singleflight.Do(key, ...)`를 통해 단 1건의 DB 쿼리만 실행하고 결과를 L1/L2에 동시 적재.

### Step 4: L1 Locality 관측성 계측 (Observability)
- **메트릭 수집 항목**:
  - `cache_l1_hits_total`: L1 메모리 즉시 반환 횟수
  - `cache_l2_hits_total`: L2 Valkey 네트워크 반환 횟수
  - `cache_misses_total`: DB까지 도달한 횟수
  - `cache_invalidations_total`: 수신된 무효화 이벤트 수
- **대시보드 반영**:
  - 웹 미션 컨트롤 대시보드 `[SYS.01]` 패널에 `L1 Cache Hit Ratio: 99.4% (Zero-Network)` 지표를 실시간 표시.

### Step 5: RDBMS Read Replica 라우팅과의 유기적 결합 (TODO 5.1 완성)
- L1/L2 캐시를 모두 미스한 트래픽에 한해서만 RDBMS Read Replica 커넥션 풀(`ReadReplicaURLs`)로 분기 라우팅.
- Master DB는 오직 `CreateWithOutbox`, Saga 보상, 원장 기표 등 순수 쓰기 트랜잭션에만 전념하도록 격리.

---

## 5. 예상 효과 및 벤치마크 검증 계획 (Expected Impact & Verification)

### 5.1. 예상 성능 지표

| 시나리오 | 기존 (Valkey L2 매번 조회) | 계획 적용 후 (Rueidis L1 CSC Locality) |
| :--- | :--- | :--- |
| **단일 노드 카탈로그 조회 P99** | `1.2ms` | **`0.02ms (20µs)` (60배 개선)** |
| **단일 노드 최대 처리량** | `~45,000 QPS` | **`500,000+ QPS` (11배 개선)** |
| **Valkey 서버 CPU 점유율** | 고부하 시 85% 이상 | **5% 미만 (유휴 상태 유지)** |
| **DB Master 커넥션 풀 경합** | 가끔 락 대기 발생 | **쓰기 트랜잭션 전용 커넥션 100% 확보** |

### 5.2. 벤치마크 검증 계획 (`grove bench`)
- `grove bench --concurrency=50 --duration=30s --target=catalog` 명령어로 벤치마크 수행.
- 1차: L1 비활성화 (`EnableCSC=false`) 상태의 레이턴시 및 처리량 측정.
- 2차: L1 활성화 (`EnableCSC=true`) 상태의 레이턴시 및 처리량 측정.
- 결과 비교 보고서를 `doc/BENCHMARK.md`에 등재.

---

## 6. 잠재적 암초 및 사전 방어책 (Pitfalls & Defenses)

1. **네트워크 단절 시 L1 캐시 신뢰성 문제**:
   - **문제**: Valkey와 앱 간 네트워크가 일시적으로 끊어지면 무효화 푸시 메시지를 받지 못해 구버전 데이터가 L1에 고류될 수 있음.
   - **방어책**: Rueidis는 연결이 단절되거나 재연결(`reconnect`)될 때 로컬 L1 캐시 전체를 자동으로 무효화(Flush)하는 안전 장치가 내장되어 있음. 이 동작을 통합 테스트에서 반드시 단언(Assert)함.
2. **Invalidation Storm (무효화 폭풍)**:
   - **문제**: 대규모 배치 작업으로 수만 개의 상품 가격이 일괄 수정될 경우, 수만 개의 무효화 메시지가 쏟아져 순간적으로 L1 캐시가 비워지고 DB 부하가 급증할 수 있음.
   - **방어책**: Step 3의 `Singleflight` 계층이 DB 직접 유입을 1쿼리로 압축 차단하며, 대량 배치는 Prefix/Version 키 단위로 단 1회의 무효화만 발생하도록 설계함.
3. **Go 가비지 컬렉션(GC) 압력**:
   - **문제**: 수십만 건의 L1 캐시 객체 생성 및 역직렬화로 인한 GC Pause 증가.
   - **방어책**: `Bytedance Sonic`의 무할당 바이트 디코딩 활용 및 L1 메모리 버퍼 크기를 64MB로 제한하여 GC 스캔 오버헤드를 제어함.
