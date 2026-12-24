# Grove Platform Performance & Latency Benchmark (`doc/BENCHMARK.md`)

> **Environment**: macOS Darwin arm64 (Apple Silicon)  
> **Toolchain**: `go.mod` `go 1.26.6` (measured on Go `1.27.1` toolchain), Netpoll HTTP (Hertz), Kitex RPC, Sonic SIMD JSON, Monotonic ULID  
> **Reproducibility Conditions**: Identical hardware/OS, 10s steady load window, PostgreSQL `READ COMMITTED` / LionSQL WiredTiger snapshot isolation (`MaxConnections=512`), identical schema (`00001`~`00021`)
> **Track A (DB-Layer SSOT)**: Native Homebrew PostgreSQL 16 (`-N 512`) vs LionSQL PGWire (`5433`) vs LionSQL TDS (`1433`) — 상세: [`doc/DB_BENCHMARK_GUIDE.ko.md`](DB_BENCHMARK_GUIDE.ko.md)  
> **Track B (HTTP API Stack)**: `grove bench` via 7 Containers on OrbStack (PostgreSQL 16, MariaDB 11, Valkey 7, NATS 2.10, Consul 1.18, PocketBase, Jaeger 1.57)

---

## 1. Executive Summary

GroveERP의 성능 지표는 측정 계층에 따라 **Track A (순수 DB 계층 3자 비교)** 와 **Track B (HTTP API 게이트웨이 포함 모놀리스 E2E)** 두 트랙으로 구분합니다.

### Track A — DB 계층 (Native PG 16 vs LionSQL, 50 Concurrent Workers)

| 시나리오 | Native PG 16 | LionSQL PGWire (5433) | LionSQL TDS (1433) |
| :--- | ---: | ---: | ---: |
| **현실적 ERP 혼합 (5,000 SKUs, 80% Read : 20% Write)** | | | |
| - `Reserve` 혼합 (`Get` + `ReserveWithTxReturning`) | **54,955.3 TPS** (P50 540µs, 0 err) | **15,104.0 TPS** (P50 2.2ms, 0 err) | **11,741.5 TPS** (P50 3.12ms, 0 err) |
| - `E2E 주문` 혼합 (`Get` + 주문/재고/송장/분개) | **17,003.9 TPS** (P50 960µs, 0 err) | **5,031.5 TPS** (P50 4.01ms, 0 err, 4-Step) | **6,780.2 TPS** (P50 4.14ms, 0 err, Single-SP) |
| **고경합 스트레스 (100 SKUs, 100% Write)** | | | |
| - `Reserve` | **43,634.1 TPS** (P50 680µs, 0 err) | **4,657.8 TPS** (P50 6.53ms, 3 err) | **4,072.8 TPS** (P50 7.41ms, 5 err) |
| - `Order+Outbox` | **26,012.9 TPS** (P50 810µs, 0 err) | **4,960.3 TPS** (P50 6.32ms, 0 err) | **8,353.8 TPS** (P50 4.16ms, 0 err) |
| - `E2E 주문` | **4,966.1 TPS** (P50 5.94ms, 0 err, 4-Step) | **1,296.5 TPS** (P50 29.03ms, 165 err, 4-Step) | **1,647.8 TPS** (P50 29.05ms, 62 err, Single-SP) |

### Track B — HTTP API 모놀리스 E2E (`grove bench`, OrbStack Docker PG 16)

- **20 동시 워커 (`--endpoint=api --sku-count=100`)**: **`5,050.4 TPS`** (50,508건 성공, 0 실패, P50 `3.68 ms`, P99 `8.47 ms`)
- **50 동시 워커 (`--endpoint=api --sku-count=100`)**: **`4,546.6 TPS`** (45,489건 성공, 0 실패, P50 `9.11 ms`, P99 `40.22 ms`)

---

## 2. Track A: DB 계층 벤치마크 및 튜닝 요약 (Native PG 16 vs LionSQL)

DB 드라이버 및 프로토콜별(PGWire CTE vs TDS Stored Procedure) 상세 실행 방법, 환경변수 플래그, 회귀 테스트(`TestLiveAtomicOrderAndUnnestRegression`), 그리고 스냅샷 격리(WiredTiger) 튜닝 인사이트는 [**`doc/DB_BENCHMARK_GUIDE.ko.md`**](DB_BENCHMARK_GUIDE.ko.md)를 단일 진실 공급원(SSOT)으로 관리합니다.

```bash
# 현실적 ERP 혼합 (5,000 SKUs, 80:20, 50 workers)
PG16_DSN="postgres://postgres@localhost:5434/grove_db?sslmode=disable" \
GROVE_LIVE_REALISTIC=1 \
go test -v -count=1 ./internal/db -run TestLiveRealisticERP3WayCompare

# 고경합 핫스팟 스트레스 (100 SKUs, 100% Write, 50 workers)
PG16_DSN="postgres://postgres@localhost:5434/grove_db?sslmode=disable" \
GROVE_LIVE_3WAY=1 \
go test -v -count=1 ./internal/db -run TestLive3WayCompare
```

---

## 3. Track B: HTTP API 모놀리스 벤치마크 (`grove bench`, OrbStack)

### 3.1 재현 절차

```bash
# 1. 로컬 인프라 컨테이너 구동 (OrbStack: PostgreSQL 16, Valkey 7 등)
grove dev up

# 2. 인프라 자가진단 (5대 툴체인 + 9대 포트 확인)
grove doctor

# 3. DB 스키마 마이그레이션 & 시딩
grove db migrate
grove db seed

# 4. Grove 모놀리스 서버 기동 및 부하 측정
grove start --mode=monolith
grove bench --concurrency=20 --duration=10s --endpoint=api --sku-count=100
grove bench --concurrency=50 --duration=10s --endpoint=api --sku-count=100
grove stop
```

### 3.2 `grove bench` 실측 결과

#### Run 1: 20 동시 워커 (`5,050.4 TPS`, 0 Failures)

```text
=== Grove Load Benchmark Report (measured) ===

Target Endpoint : http://localhost:8080/api/orders [JSON REST]
SKU Distribution: 100 products (multi-SKU concurrency)
Concurrency     : 20 workers
Load Duration   : 10.00 s
--------------------------------------------------------------------
Orders Accepted : 50508
Orders Failed   : 0
Measured TPS    : 5050.4 orders/sec
--------------------------------------------------------------------
Latency min     :    1.34 ms
Latency mean    :    3.95 ms
Latency p50     :    3.68 ms
Latency p95     :    6.35 ms
Latency p99     :    8.47 ms
Latency max     :   53.94 ms
--------------------------------------------------------------------
```

#### Run 2: 50 동시 워커 (`4,546.6 TPS`, 0 Failures)

```text
=== Grove Load Benchmark Report (measured) ===

Target Endpoint : http://localhost:8080/api/orders [JSON REST]
SKU Distribution: 100 products (multi-SKU concurrency)
Concurrency     : 50 workers
Load Duration   : 10.00 s
--------------------------------------------------------------------
Orders Accepted : 45489
Orders Failed   : 0
Measured TPS    : 4546.6 orders/sec
--------------------------------------------------------------------
Latency min     :    2.71 ms
Latency mean    :   10.98 ms
Latency p50     :    9.11 ms
Latency p95     :   17.82 ms
Latency p99     :   40.22 ms
Latency max     :  272.17 ms
--------------------------------------------------------------------
```

### 3.3 HTTP 동적 Gzip 압축 실측 ([`gateway/middleware/compress.go`](../gateway/middleware/compress.go))

| 엔드포인트 / 자산 | 압축 전 (Plain) | Gzip 압축 후 | 감량률 | 헤더 및 정책 |
| :--- | :--- | :--- | :--- | :--- |
| **대시보드 메인 HTML (`/dashboard`)** | 26,157 B (26.1 KB) | 5,327 B (5.3 KB) | **79.6% 절감** | `Content-Encoding: gzip`, `Vary: Accept-Encoding` |
| **헬스체크 (`/livez`)** | 46 B | 46 B | 0% (비압축 통과) | `MinLength: 1024` 임계치 적용 |
| **배경 이미지 (`/static/grove_bg.jpg`)** | 677,429 B | 677,429 B | 0% (패스스루) | `.jpg` 사전 압축 포맷 배제 (`ExcludedExtensions`) |

---

## 4. Historical Archive (과거 비동기 Outbox / NATS 파이프라인 기록)

> 아래 기록은 모듈러 모놀리스 단일 ACID UOW 전환 이전의 **비동기 Outbox + NATS JetStream 파이프라인** 시절 실측 데이터입니다. 현재 구조의 기준 지표는 섹션 1~3을 참고하십시오.

### 4.1 6단계 파이프라인 튜닝 경과 (`concurrency=80`, `sku-count=100`, 10s)

| 최적화 단계 | 실측 TPS | 성공 주문 수 | P50 지연시간 | 향상 폭 |
| :--- | :--- | :--- | :--- | :--- |
| **초기 기준선 (50 Conns)** | 547.7 TPS | 5,478건 | 65.40 ms | 기준선 |
| **50 Conns Multi-SKU 기본 측정** | 1,072.9 TPS | 10,729건 | 38.21 ms | - |
| **Step 1: DB 풀 확장 (50 -> 256 Conns)** | 1,399.2 TPS | 13,998건 | 36.28 ms | +155.5% |
| **Step 2~3: `RETURNING` + 여신 Write-Through** | 1,566.0 TPS | 15,661건 | 31.57 ms | +185.9% |
| **Step 4~6: 낙관적 멱등성 + 단일 CTE 통합** | **3,018.0 TPS** | **30,183건 (실패 0)** | **18.08 ms** | **+451.0% (5.5배)** |

- 당시 비동기 정산 파이프라인(`Order+Outbox` -> Outbox 폴러 -> NATS JetStream -> 복식부기 기표)의 종단간 비동기 정산 지연은 약 **147~250 ms**였으며, 사후 무결성 검증(72,264건 분개 라인, 가용 재고 음수 0건, `[DLQ: 0 CLEAN]`)을 통과했습니다.
