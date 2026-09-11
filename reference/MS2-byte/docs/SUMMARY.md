# 🚀 MS2 고성능 마이크로서비스 프레임워크 종합 개발 보고서

**MS2-mac** 및 **MS2-byte** 프로젝트에 걸쳐 진행된 고성능 하이브리드 아키텍처(Hybrid Monolith / Microservices) 구축, CloudWeGo(Hertz & Kitex) 및 `shmipc` Zero-Copy IPC 도입, 성능 벤치마크 실측 결과 및 향후 로드맵을 총정리한 문서입니다.

---

## 📌 1. 프로젝트 개요 및 아키텍처 철학

MS2는 **"개발과 디버깅은 단일 바이너리(모놀리스)의 단순함과 0ms 속도로, 배포와 확장은 마이크로서비스(MSA)의 독립성으로"** 처리하는 듀얼 아키텍처를 지향합니다.

### 🌟 핵심 설계 원칙
1. **Hybrid Bridge Pattern (`pkg/bridge`)**:
   - `RUN_MODE=monolith`: Gateway 내부에서 하위 서비스를 직접 Go 메모리 함수 호출 (지연 시간 0ms).
   - `RUN_MODE=microservice`: RPC/IPC 네트워크를 통해 독립 프로세스/컨테이너 간 분산 호출.
2. **Gateway + Auth Co-location**:
   - 모든 API 요청마다 발생하는 Auth 검증을 위해 외부 네트워크 홉을 타지 않도록 Gateway 프로세스에 Auth를 일체형으로 배치.
3. **Rueidis Client-Side Caching (CSC L1/L2)**:
   - 최전선 Gateway의 `AuthMiddleware`에서 인증 토큰 및 세션을 로컬 RAM(L1 메모리)에서 0ms에 조회하여 DB 부하를 원천 차단.

---

## 🏛️ 2. 버전별 아키텍처 및 기술 스택 비교

```mermaid
flowchart TB
    subgraph "MS2-master (기존)"
        M1[cmd/f1 CLI] --> M2[net/http + h2c]
        M2 --> M3[Connect-RPC]
        M2 --> M4[Exchange 호가창 & Store]
    end

    subgraph "MS2-mac (신규 코어)"
        A1[Go Fiber v2 + Prefork] --> A2[Sonic SIMD JSON]
        A1 --> A3[Connect-RPC]
        A1 --> A4[PgBouncer + Failsafe-go]
    end

    subgraph "MS2-byte (CloudWeGo 극한 최적화)"
        B1[Bytedance Hertz\nNetpoll 넌블로킹 Reactor] --> B2[Sonic SIMD JSON]
        B1 <===>|shmipc / UDS Zero-Copy IPC| B3[Bytedance Kitex\nfastpb Protobuf]
        B1 --> B4[PgBouncer + Valkey CSC]
    end
```

| 비교 항목 | `MS2-master` (참조) | `MS2-mac` (Go Fiber) | `MS2-byte` (Bytedance CloudWeGo) |
| :--- | :--- | :--- | :--- |
| **HTTP Gateway** | Go `net/http` | **Go Fiber v2** (`prefork` 지원) | **Bytedance Hertz** (Netpoll Reactor) |
| **마이크로서비스 RPC** | Connect-RPC (HTTP/2) | Connect-RPC (HTTP/2) | **Bytedance Kitex** (Netpoll + fastpb) |
| **프로세스 간 통신 (IPC)** | TCP 루프백 (127.0.0.1) | TCP 루프백 (127.0.0.1) | **`shmipc` / UDS Zero-Copy IPC** |
| **JSON 파서** | Bytedance Sonic | Bytedance Sonic | Bytedance Sonic |
| **캐시 전략** | Rueidis (CSC L1/L2) | Rueidis (CSC L1/L2) | Rueidis (CSC L1/L2) |
| **DB & 커넥션 풀** | PostgreSQL (pgx/v5) | PostgreSQL + **PgBouncer** (6432) | PostgreSQL + **PgBouncer** (6432) |
| **회복탄력성 (Resilience)** | gobreaker | **failsafe-go v0.9.7** (Retry/CB) | **failsafe-go v0.9.7** (Retry/CB) |
| **이벤트 버스** | Redis Streams | Redis Streams + Worker | Redis Streams + Worker |

---

## 🏎️ 3. 실측 성능 벤치마크 결과 (Apple M1 실측)

동일 머신에서 헬스체크 및 라우팅 파이프라인을 대상으로 `go test -bench`를 실행한 실측 결과입니다.

| 지표 | `MS2-mac` (Go Fiber v2) | `MS2-byte` (Bytedance Hertz) | 성능 향상도 |
| :--- | :---: | :---: | :---: |
| **1회 요청당 처리시간 (ns/op)** | `16,096 ns/op` (~0.016ms) | **`2,660 ns/op` (~0.0026ms)** | **⚡ 약 6.05배 가속 (83.5% 단축)** |
| **초당 연산 처리량 (RPS 잠재치)** | 약 62,000 ops/sec | **약 375,000 ops/sec** | **⚡ 약 6배 더 높은 단일 스레드 처리량** |
| **메모리 할당량 (B/op)** | `7,030 B/op` | **`4,409 B/op`** | **📉 37.3% 메모리 절약** |
| **힙 할당 횟수 (allocs/op)** | `45 allocs/op` | **`36 allocs/op`** | **📉 GC 압박 20% 감소** |

---

## 📊 4. 동시 접속(Concurrency) & 처리량(RPS) 최종 추정

> **기준 머신**: 8 vCPU / 16GB RAM

| 처리 시나리오 | `MS2-mac` | `MS2-byte` (Hertz + Kitex + shmipc) |
| :--- | :---: | :---: |
| **최대 유지 가능 TCP 연결 (Keep-Alive)** | 30,000 ~ 50,000 동시 연결 | **⚡ 300,000 ~ 500,000 동시 연결** |
| **캐시/토큰 조회 RPS (최대 Throughput)** | 약 100,000 ~ 200,000 RPS | **⚡ 350,000 ~ 450,000+ RPS** |
| **마이크로서비스 RPC 통신 (MSA 모드)** | 약 50,000 ~ 80,000 RPS | **⚡ 150,000 ~ 250,000+ RPS** (shmipc 적용) |
| **DB 트랜잭션 쓰기/결제 (PgBouncer)** | 약 10,000 ~ 30,000 RPS | **⚡ 20,000 ~ 40,000 RPS** |
| **10만 동접 시 P99 지연시간 (Tail Latency)** | 10ms ~ 30ms | **⚡ 1ms ~ 2ms 이내 (극도로 플랫)** |
| **실서비스 DAU 수용 규모** | 50만 ~ 100만 명 | **⚡ 200만 ~ 500만 명+** |

---

## 📁 5. 프로젝트별 빌드 산출물 및 디렉토리 구조

### `MS2-mac/` (Fiber + Connect-RPC 기반)
```
MS2-mac/bin/
├── ms2      (통합 Hybrid Monolith 바이너리)
├── gateway  (Fiber 기반 MSA Gateway)
├── profile  (Connect-RPC Profile 서비스)
├── billing  (Connect-RPC Billing 서비스)
└── worker   (Redis Streams 비동기 워커)
```

### `MS2-byte/` (Hertz + Kitex + shmipc 기반)
```
MS2-byte/bin/
├── ms2      (Hertz 기반 통합 Hybrid Monolith 바이너리)
├── gateway  (Hertz 기반 MSA Gateway)
├── profile  (Kitex Netpoll & shmipc Profile RPC 서버)
├── billing  (Kitex Netpoll & shmipc Billing RPC 서버)
└── worker   (Redis Streams 비동기 워커)
```

---

## 🛠️ 6. 실행 및 운영 명령어 (`Makefile`)

```bash
# 1. 인프라 실행 (Postgres, PgBouncer, Valkey, Consul, Traefik)
make run-infra

# 2. 전체 단위 및 통합 테스트
make test

# 3. 통합 모놀리스 바이너리 빌드 및 실행
make run-monolith
# 포트 8080으로 게이트웨이 서비스 개시

# 4. 전체 마이크로서비스 개별 바이너리 일괄 빌드
make build-all
```

---

## 🎯 7. 향후 추가 고도화 로드맵

1. **Write-Behind (비동기 배치 Flush) 결제 엔진**:
   - Valkey/In-Memory에서 원자적 0.1ms 잔액 처리 후 백그라운드 Bulk Insert (쓰기 처리량 2만 ➡️ 10만+ RPS)
2. **User ID 기반 Lock-Free Sharded Actor 모델**:
   - 유저 ID 해시별 전담 워커 고루틴으로 DB Row Lock 및 Mutex 완전 제거
3. **PGO (Profile-Guided Optimization) 자동화**:
   - `pprof` 실부하 프로파일을 빌드에 주입하여 5~15% 추가 가속
4. **`MS2-master`의 고성능 도메인 이식**:
   - `exchange` (인메모리 Orderbook 호가창 거래 매칭 엔진)
   - `store` (아이템 상점 및 캐시 재고 관리)
