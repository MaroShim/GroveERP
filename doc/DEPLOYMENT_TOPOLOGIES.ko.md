# 성능 및 규모별 서버 배치 토폴로지 전략 (`DEPLOYMENT_TOPOLOGIES.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **문서 유형**: 인프라 아키텍처 및 배포 토폴로지 가이드 (Infrastructure Architecture & Deployment Topologies)
> - **참조 아키텍처**: [`doc/HIGH_VELOCITY_ARCHITECTURE.ko.md`](HIGH_VELOCITY_ARCHITECTURE.ko.md), [`doc/OPERATIONS.md`](OPERATIONS.md)
> - **참조 규정**: Invariant 5 (네트워크 디커플링 및 IPC 폴백), Invariant 6 (단일 go.mod 모노레포), Rule 18 (스타일 무결성 및 이모지 엄금), Rule 42 (플랜 및 문서 영속화)

---

## 1. 개요 및 하이브리드 브릿지의 핵심 강점

Grove는 **"Develop as a Monolith, Deploy as Microservices" (하이브리드 브릿지 패턴)**을 지향합니다.
대부분의 분산 시스템이 모놀리스에서 마이크로서비스로 전환할 때 수개월간의 코드 리팩토링, 통신 계층 재작성, 배포 파이프라인 전면 개편을 요구하는 것과 달리, Grove는 **비즈니스 로직 코드를 단 한 줄도 수정하지 않고** 명령행 플래그(`--mode`, `--modules`, `--transport`)만으로 인프라 배치를 자유롭게 진화시킬 수 있습니다.

이 문서는 트래픽 규모(RPS), 일일 주문량, 인프라 예산 및 가용성 요구수준에 따라 선택할 수 있는 **4단계 서버 배치 토폴로지(Deployment Topologies)**를 정의합니다.

---

## 2. 계층별 서버 배치 매트릭스 (Overview Matrix)

| 단계 | 목표 부하 (RPS / 일일 주문) | 권장 인프라 구성 | 배포 모드 | 모듈 간 레이턴시 | 예상 월 인프라 비용 |
|---|---|---|---|---|---|
| **Tier 1 (초소형)** | 10~50 RPS / 1,000건 | 단일 소형 VPS 1대 (1 vCPU, 2GB RAM) | `--mode=monolith` | **0ms (Go 함수 호출)** | 월 ~10,000원 |
| **Tier 2 (성장기)** | 200~1,000 RPS / 50,000건 | App 서버 2대 + DB/캐시 1대 | `--mode=monolith` (이중화) | **0ms (L1 캐시 ~100ns)** | 월 ~100,000원 |
| **Tier 3 (엔터프라이즈)** | 2,000~10,000 RPS / 500,000건+ | 분산 노드 클러스터 (Nomad/Consul, 6~10대) | `--mode=microservice` | **Kitex RPC (~0.5ms)** | 클라우드 표준 규모 |
| **Tier 4 (초저지연 극한)** | 10,000+ RPS / 고성능 베어메탈 | 단일 고스펙 머신 (64 Core, 256GB RAM) | `--enable-shmipc` | **공유메모리 (~10µs)** | 온프레미스/전용 서버 |

---

## 3. Tier 1. 초경량 모놀리스 배치 (스타트업 / 사내 ERP)

### 3.1. 대상 환경 및 특징
- **적합 대상**: 사내 직원 10~200명, 일일 주문 1,000건 미만, 인프라 전담 엔지니어가 없는 초기 단계.
- **아키텍처 구조**:
  - 단일 VPS 또는 온프레미스 소형 PC 1대 위에서 단일 프로세스(`bin/grove`)가 모든 역할을 수행합니다.
  - Gateway(Hertz HTTP) + 6개 도메인 모듈 + 인메모리 DLQ + 데이터베이스가 단일 머신에서 실행됩니다.
  - 모듈 간 호출 오버헤드: **0ms (순수 Go 인메모리 포인터 디스패치)**.

```mermaid
flowchart TD
    Client["브라우저 / 모바일 클라이언트"] --> Ingress["포트 :8080 (Direct Ingress)"]
    
    subgraph SingleHost ["단일 소형 VPS (1 vCPU, 2GB RAM)"]
        Ingress --> Gateway["Hertz API Gateway"]
        subgraph Process ["단일 바이너리 (bin/grove)"]
            Gateway --> Bridge["0ms In-Memory Bridge"]
            Bridge --> Modules["Product / Order / Inventory / CRM / Finance / HRM"]
            Modules --> Outbox["NATS / In-Memory DLQ"]
        end
        Modules --> DB[("PostgreSQL 16 또는 SQLite")]
    end
```

### 3.2. 구동 명령어
```bash
# 외부 인프라 종속성 없이 즉시 통합 모놀리스 구동
./bin/grove run --mode=monolith --db=postgres --port=8080
```

---

## 4. Tier 2. 고가용성 스케일아웃 이중화 배치 (성장기 이커머스 / 중견 유통사)

### 4.1. 대상 환경 및 특징
- **적합 대상**: 동시 접속자 수천 명, 초당 수백 건의 트래픽, 서비스 무중단 가용성(HA)이 요구되는 단계.
- **아키텍처 구조**:
  - **Stateless App 노드 2대**: Traefik/Nginx L7 로드밸런서 뒤에 모놀리스 모드로 2대 구동 (Active-Active).
  - **CQRS Read Replica 라우팅**: 상품/고객/재고 조회 쿼리는 복제본(Read Replica)으로 분산되고, 주문/결제 쓰기는 Master로만 라우팅됩니다.
  - **Rueidis L1 Client-Side Caching (CSC)**: 인프로세스 메모리(~100ns) 캐시가 DB 읽기 트래픽의 90% 이상을 흡수하여 DB 부하를 원천 차단합니다.

```mermaid
flowchart TD
    Client["외부 트래픽"] --> LB["L4 / L7 로드밸런서 (Traefik / Nginx)"]
    
    subgraph AppCluster ["App 노드 레이어 (Stateless)"]
        LB --> App1["App 서버 1 (bin/grove --mode=monolith)"]
        LB --> App2["App 서버 2 (bin/grove --mode=monolith)"]
    end
    
    subgraph DataCluster ["Data & Messaging 인프라 레이어"]
        App1 & App2 --> Redis["Valkey (L2 캐시 & 분산 락)"]
        App1 & App2 --> NATS["NATS JetStream (비동기 이벤트 스트리밍)"]
        App1 & App2 --> PGMaster[("PostgreSQL Master (쓰기/Outbox)")]
        App1 & App2 -.-> PGReplica[("PostgreSQL Read Replica (조회 전용)")]
    end
```

### 4.2. 구동 명령어
```bash
# App 서버 1 구동
GROVE_READ_REPLICA_DSNS="postgres://replica:5432/grove" \
./bin/grove run --mode=monolith --db=postgres --cache=valkey:6379 --nats=nats://nats:4222 --port=8080

# App 서버 2 구동
GROVE_READ_REPLICA_DSNS="postgres://replica:5432/grove" \
./bin/grove run --mode=monolith --db=postgres --cache=valkey:6379 --nats=nats://nats:4222 --port=8081
```

---

## 5. Tier 3. 코어 커널 클러스터 및 위성 마이크로서비스 분산 배치 (대규모 엔터프라이즈)

### 5.1. 대상 환경 및 특징
- **적합 대상**: 일일 수십만~수백만 건의 대규모 트랜잭션, 트랜잭션 무결성과 위성 시스템의 독립 확장/배포가 동시에 요구되는 환경.
- **아키텍처 구조**:
  - **Core Kernel 노드 (Order + Inventory + Billing + Customer 통합)**:
    - 데이터 무결성과 초고속 체결(5,000+ TPS)을 위해 4대 핵심 비즈니스 도메인을 단일 프로세스/단일 DB 트랜잭션 경계로 통합 유지합니다 (ACID Unit of Work).
    - Stateless 형태로 수평 스케일아웃(3~5 Pods)하며, RDBMS Master/Replica 클러스터에 직결됩니다.
  - **Satellite Microservices 노드 (Kitex Netpoll RPC & NATS)**:
    - 코어 트랜잭션 외곽의 위성 서비스들은 독립된 노드로 분리 배포되어 장애 격리 및 개별 스케일링을 수행합니다:
      - **인증/IdP 노드 (PocketBase / Auth)**: 사용자 세션 및 RBAC 관리.
      - **알림/메시징 노드 (Notification Worker)**: NATS JetStream 이벤트 기반 이메일, 슬랙, 카카오 알림톡 발송.
      - **인사/조직 노드 (HRM Service)**: 임직원 인사정보, 출퇴근 근태 관리.
      - **외부 물류 연동 노드 (Logistics Webhook)**: 택배사/외부 WMS API 연동.
      - **BI/분석 노드 (Analytics Worker)**: Read Replica 기반의 대용량 집계 및 리포팅.

```mermaid
flowchart TD
    Client["외부 트래픽"] --> Ingress["Traefik Ingress Gateway (:80/:443)"]
    
    subgraph GatewayCluster ["Gateway 레이어 (Stateless)"]
        Ingress --> GW1["Hertz Gateway (인증/라우팅 :8080)"]
        Ingress --> GW2["Hertz Gateway (인증/라우팅 :8080)"]
    end
    
    subgraph CoreCluster ["Core Transactional Kernel 클러스터 (ACID Unit of Work)"]
        GW1 & GW2 -->|Direct / In-Memory UOW| CoreKernel1["Core Kernel Pod 1 (Order+Inv+Billing+CRM)"]
        GW1 & GW2 -->|Direct / In-Memory UOW| CoreKernel2["Core Kernel Pod 2 (Order+Inv+Billing+CRM)"]
        GW1 & GW2 -->|Direct / In-Memory UOW| CoreKernel3["Core Kernel Pod 3 (Order+Inv+Billing+CRM)"]
    end
    
    subgraph SatelliteCluster ["위성 마이크로서비스 레이어 (Kitex RPC / NATS Consumer)"]
        GW1 & GW2 -->|RPC :8886| HRMSvc["HRM Service (인사/근태)"]
        GW1 & GW2 -->|RPC :8881| AuthSvc["Auth IdP Service (PocketBase)"]
        CoreCluster -->|Outbox Events| JetStream["NATS JetStream (비동기 브로커)"]
        JetStream --> NotifyWorker["Notification Worker (이메일/Slack)"]
        JetStream --> LogisticsWorker["Logistics Worker (택배사 API)"]
        JetStream --> BIWorker["BI / Analytics Worker (데이터웨어하우스)"]
    end
    
    CoreCluster --> DBMaster[("PostgreSQL 16 Master (ACID 체결)")]
    CoreCluster -.-> DBReplica[("PostgreSQL Read Replica (조회 분산)")]
```

### 5.2. 구동 명령어 (노드별 독립 실행)
```bash
# 1. API Gateway 전용 노드
./bin/grove run --mode=microservice --modules=none --port=8080

# 2. Core Kernel 트랜잭션 노드 (Order + Inventory + Billing + Customer 통합 체결)
./bin/grove run --mode=monolith --modules=order,inventory,billing,customer --port=8880

# 3. 위성 HRM 마이크로서비스 노드
./bin/grove run --mode=microservice --modules=hrm --port=8886

# 4. 위성 알림/외부연동 워커 노드
./bin/grove run --mode=worker --modules=notification,logistics
```

---

## 6. Tier 4. 단일 고스펙 머신 내 초저지연 공유메모리 배치 (HPC / Bare-Metal)

### 6.1. 대상 환경 및 특징
- **적합 대상**: 초당 수만 TPS, 마이크로초(µs) 단위 극초저지연 요구, 금융/증권/초고속 물류 풀필먼트.
- **아키텍처 구조**:
  - 네트워크 카드(NIC)와 TCP/IP 루프백 스택을 통과하는 오버헤드조차 허용하지 않는 환경입니다.
  - 고성능 베어메탈 서버(64 코어, 256GB RAM) 1대 안에서 마이크로서비스 프로세스들을 분리 실행하되, 통신은 OS 커널 메모리를 직접 매핑하는 **Linux `shmipc-go` 제로카피 공유 메모리 IPC**를 사용합니다.

```mermaid
flowchart LR
    GW["Hertz Gateway Process"] <===>|shmipc Zero-Copy Shared Memory (~10µs)| Order["Order Service Process"]
    GW <===>|shmipc Zero-Copy (~10µs)| Inv["Inventory Service Process"]
    
    subgraph KernelMemory ["OS POSIX Shared Memory Pages (/dev/shm)"]
        ShmRing["Zero-Copy Lock-Free Ring Buffer"]
    end
    
    GW -.-> ShmRing
    Order -.-> ShmRing
    Inv -.-> ShmRing
```

### 6.2. 구동 명령어 (Linux 환경)
```bash
# Linux shmipc-go 공유메모리 가속 모드로 구동
./bin/grove run --mode=microservice --enable-shmipc --transport=shmipc
```

### 6.3. 레이턴시 벤치마크 비교
- **표준 TCP 루프백 RPC**: 100~300µs (소켓 버퍼 복사 2회, 컨텍스트 스위칭)
- **`shmipc-go` 공유 메모리 RPC**: **10~20µs** (메모리 제로카피, 락프리 링버퍼)
  $$\Delta \text{Latency} \approx -90\%$$

---

## 7. 인프라 진화 로드맵 및 단계별 전환 가이드

```mermaid
flowchart LR
    Phase1["1단계: Tier 1 (단일 VPS)
    - 월 1만 원
    - 인프라 복잡도 0"] --> Phase2["2단계: Tier 2 (스케일아웃)
    - 월 10만 원
    - App 이중화 + CQRS 분리"]
    Phase2 --> Phase3["3단계: Tier 3 (클라우드 MSA)
    - 엔터프라이즈 규모
    - Nomad/Consul 오케스트레이션"]
    Phase3 --> Phase4["4단계: Tier 4 (HPC 베어메탈)
    - 초저지연 풀필먼트
    - shmipc 공유메모리 가속"]
```

1. **초기 런칭**:
   - 무조건 **Tier 1 (단일 서버 모놀리스)**로 시작합니다. 불필요한 인프라 관리 비용을 0으로 묶어두고 비즈니스 검증에 집중합니다.
2. **트래픽 급증 시**:
   - 코드를 고치지 않고 **Tier 2 (앱 이중화 + DB/캐시 분리)**로 인스턴스를 늘립니다.
3. **조직 확장 및 특정 도메인 병목 시**:
   - 배포 파이프라인에서 실행 플래그만 `--mode=microservice`로 변경하여 **Tier 3 (마이크로서비스 클러스터)**로 전환합니다.
