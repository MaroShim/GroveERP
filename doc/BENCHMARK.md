# Grove Platform Performance & Latency Benchmark (`doc/BENCHMARK.md`)

> **Environment**: macOS Darwin arm64 (Apple Silicon)  
> **Infrastructure**: 7 Containers via OrbStack (PostgreSQL 16, MariaDB 11, Valkey 7, NATS 2.10, Consul 1.18, PocketBase, Jaeger 1.57)  
> **Toolchain**: Go 1.27.1, Netpoll HTTP (Hertz), Kitex RPC, Sonic SIMD JSON, ULID  
> **Command**: `grove bench` or `grove dev bench`

---

## 1. Executive Summary

Grove의 아키텍처 원칙(Rule 13: 단조 증가 ULID, 단일 원자적 `CreateWithOutbox` 트랜잭션, Rueidis L1 CSC 캐싱, Sonic SIMD 직렬화, NATS JetStream 비동기 정산)을 바탕으로 한 실제 트랜잭션 종단간(E2E) 처리 성능 실측 기록입니다.

분산 마이크로서비스 환경에서 비즈니스 쓰기(주문)와 비동기 정산(재고 차감 및 복식부기 원장 기표) 전체 사이클이 **0.25초 (250ms 내외)**에 완결됩니다.

---

## 2. Phase-by-Phase Execution Latency (실기동 단계별 소요 시간)

| 단계 (Phase) | CLI 명령어 / 요청 경로 | 소요 시간 (Latency) | 세부 동작 및 비고 |
| :--- | :--- | :--- | :--- |
| **인프라 부트스트랩** | `grove dev up` | **10.0초** | PostgreSQL, MariaDB, Valkey, NATS, Consul, PocketBase, Jaeger 7대 컨테이너 헬스체크 및 포트 바인딩 |
| **환경 자가진단** | `grove doctor` | **5.1초** | 5대 개발 툴체인(Go, Docker, protoc, kitex, buf) + 9대 네트워크 포트 실시간 소켓 프로브 |
| **DB 스키마 마이그레이션**| `grove db migrate --driver=postgres` | **9.1초** | goose DDL 버전 추적 및 `//go:embed` 스키마 무결성 검증 |
| **데모 데이터 주입** | `grove dev seed` (1차 주입) | **21.0초** | 하드웨어 5종 카탈로그, 5종 기준 재고, 제네시스 주문 및 복식부기 분개 전표 원자적 기표 |
| **데모 데이터 멱등 확인** | `grove dev seed` (2차 재실행) | **2.1초** | 기존 데이터 감지 후 즉시 스킵 (100% Idempotent, 10배 고속화) |
| **게이트웨이 헬스체크** | `GET /livez`, `GET /readyz` | **2.0 ~ 3.1 ms** | CloudWeGo Netpoll 이벤트 폴링 기반 초고속 응답 |
| **상품 카탈로그 조회** | `GET /api/products` (20건) | **3.7 ~ 5.0 ms** | Bytedance Sonic SIMD JSON 하드웨어 가속 직렬화 |
| **주문 원자적 커밋** | `POST /dashboard/orders` | **32 ~ 50 ms** | 재고 선점 락 + `orders` 삽입 + `outbox_events` 삽입 (`BEGIN...COMMIT`) |
| **비동기 이벤트 정산** | Outbox ➔ NATS ➔ 분개장 기표 | **140 ~ 200 ms** | Outbox Dispatcher 배치 폴링 ➔ NATS JetStream ➔ 복식부기 대차 분개 기표 |
| **E2E 트랜잭션 완결** | **주문 접수부터 회계 원장 최종 기표까지** | **~250 ms** | **최종 정합성(Eventual Consistency) Sub-second 완결** |

---

## 3. ULID 48-bit Monotonic Timestamp Micro-Analysis

주문 접수부터 전표 기표까지 발급된 단조 증가 식별자(Monotonic ULID)의 48비트 밀리초 타임스탬프를 실측 디코딩한 상세 내역입니다:

```text
[T0: 14:25:38.461]  Order Created  (ord_01M403K7GXMWKXT1FWM1AM8BN4) ──+ 단일 원자적 트랜잭션
                    Outbox Staged  (evt_01M403K7GXMWKXT1FWM76BYJPE) ──+ (+0 ms, 동일 커넥션)
                           │
                           │  Outbox Dispatcher Polling & Sonic JSON Encoding
                           │  NATS JetStream Message Ingestion
                           ▼
[T1: 14:25:38.605]  Invoice Issued (inv_01M403K7NDG9J6ZCP41J5KGV0G) ─── (+144 ms)
                           │
                           │  Double-Entry Balancing (1100 Dr / 4100 Cr)
                           ▼
[T2: 14:25:38.608]  Journal Booked (je_01M403K7NGD259GQRECCX8TMAJ)  ─── (+147 ms, T1 대비 3ms)
```

- **T0 (Order & Outbox 원자적 동시 커밋)**: `+0 ms` (DB 커넥션 1개 안에서 원자적 처리되므로 지연 0ms)
- **T1 (NATS JetStream ➔ 송장 발행)**: `+144 ms` (Outbox 배치 폴러 수집 및 NATS 브로커 비동기 딜리버리)
- **T2 (복식부기 원장 기표)**: `+147 ms` (차변 ₩4,380,000 / 대변 ₩4,380,000 1원 오차 없는 대차일치 검증 완료)

---

## 4. How to Reproduce Benchmark (`grove bench`)

언제든지 동일한 벤치마크를 재현하고 성능을 측정할 수 있습니다:

```bash
# 1. 로컬 인프라 구동 (백그라운드)
grove dev up

# 2. Grove 플랫폼 실행
grove run --mode=monolith

# 3. 다른 터미널에서 E2E 벤치마크 실행
grove bench
# 또는
grove dev bench
```

### 터미널 출력 예시
```text
=== Grove Platform Performance & Latency Benchmark Report ===

Target Endpoint: http://localhost:8080
Benchmark Order: ord_01M404MKMJB5ZGW2BZAGNZV4Y1 (Amount: ₩2,190,000)
Settled Invoice: inv_01M404MKTX40N2V94Z9DYZAF63
--------------------------------------------------------------------
[HTTP] Gateway /livez Probe            :    3.12 ms
[HTTP] Catalog List (/api/products)    :    3.71 ms
[DB]   Atomic Order+Outbox Commit      :   50.20 ms
[NATS] Outbox ➔ JetStream ➔ Invoice    :  203.00 ms
--------------------------------------------------------------------
[E2E]  Total Transaction Settlement    :  253.21 ms
--------------------------------------------------------------------
Evaluation: [EXCELLENT] Sub-500ms transactional settlement achieved.
```
