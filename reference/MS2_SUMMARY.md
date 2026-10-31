# MS2 프로젝트 군 (MS2-master · MS2-mac · MS2-byte) 통합 분석 및 요약 보고서

> **개요**: 본 문서는 워크스페이스 내 `MS2-master`, `MS2-mac`, `MS2-byte` 디렉터리에 포함된 전체 Markdown 문서들을 면밀히 검토하고, 핵심 설계 철학, 아키텍처 진화 과정, 기술 스택 차이점 및 성과를 종합 요약한 레퍼런스 문서입니다.

---

## 1. 프로젝트 계보 및 진화 로드맵 (Evolution Lineage)

MS2 프로젝트는 **"Develop as a Monolith, Deploy as Microservices (개발은 모놀리스처럼 단순하게, 배포는 마이크로서비스로 유연하게)"**라는 핵심 철학을 바탕으로 세 단계에 걸쳐 진화했습니다.

```mermaid
flowchart LR
    A["MS2-master<br/><b>아키텍처 원형 & 철학</b><br/>• 하이브리드 패러다임 백서<br/>• 규율 있는 마이크로서비스 에세이"] 
    --> B["MS2-mac<br/><b>실전 구현체 (Mac 환경)</b><br/>• Go Fiber + Connect-RPC<br/>• PostgreSQL + sqlc + PgBouncer<br/>• Rueidis CSC (L1/L2) + Redis Streams"]
    --> C["MS2-byte<br/><b>초고성능 CloudWeGo 진화</b><br/>• Bytedance Hertz (Netpoll HTTP)<br/>• Bytedance Kitex (Netpoll RPC)<br/>• Sonic JSON (SIMD 가속)"]
    --> D["Grove (차기 플랫폼)<br/><b>Cloud-Native Platform</b><br/>• Traefik + shmipc-go + NATS<br/>• Nomad + Consul + PocketBase"]
```

---

## 2. 폴더별 상세 요약

### 🏛️ [1] MS2-master : 아키텍처 원형, 기술 백서 및 철학 에세이

`MS2-master`는 마이크로서비스 도입 시 발생하는 오버헤드와 복잡도("마이크로서비스 세금, Microservices Tax")를 극복하기 위한 이론적 토대와 아키텍처 가이드라인을 제공합니다.

#### 주요 문서
- [`README.md`](file:///Users/maro/Projects/grove/reference/MS2-master/README.md)
- [`ARCHITECTURE.md`](file:///Users/maro/Projects/grove/reference/MS2-master/ARCHITECTURE.md)
- [`ARCHITECTURE_DIAGRAM.md`](file:///Users/maro/Projects/grove/reference/MS2-master/ARCHITECTURE_DIAGRAM.md)
- [`WHITE_PAPER.md`](file:///Users/maro/Projects/grove/reference/MS2-master/WHITE_PAPER.md)
- [`essay/disciplined_microservices.md`](file:///Users/maro/Projects/grove/reference/MS2-master/essay/disciplined_microservices.md)

#### 핵심 내용 및 통찰

1. **하이브리드 패러다임 (The Hybrid Paradigm & Zero-Cost Abstraction)**
   - 비즈니스 로직 수정 없이 설정 하나(`APP_MODE=monolith` vs `microservice`)로 단일 바이너리(`mono.exe`)와 분산 마이크로서비스를 자유롭게 오가는 브릿지(Bridge) 패턴 설계.
   - **Integrated Mode (Monolith)**: 인메모리 함수 직접 호출로 지연시간이 나노초(ns) 단위. 로컬 개발, 디버깅, CI 테스트에 최적.
   - **Remote Mode (Microservices)**: 네트워크 RPC를 통해 독립 컨테이너/프로세스로 격리 배포. 고부하 도메인만 선택적 스케일 아웃 가능.

2. **에세이: "규율 있는 마이크로서비스 구축: 'Micro'의 함정을 넘어서"**
   - **섣부른 분리 경계**: 마이크로서비스의 목적은 스케일 아웃이지만, 초기 시스템에서는 스케일 업만으로 충분하며 섣부른 분리는 "분산된 거대 진흙 덩어리(Distributed Big Ball of Mud)"를 초래함.
   - **인터페이스 우선 (Interface-First)**: 물리적 서버를 쪼개기 전 Protobuf/Go Interface로 논리적 경계(Bounded Context)를 먼저 엄격히 정의.
   - **전략적 동거 (Strategic Co-location)**: 모든 요청의 병목이 되는 인증(Auth)은 게이트웨이 내부에 공존시켜 네트워크 홉(Hop)을 제거하는 것이 유리.
   - **다단계 캐싱 (Multi-level Caching)**: L1(로컬 메모리, 0.5ns) ➔ L2(분산 Redis, 1ms) ➔ Source(DB I/O) 구조를 확립하여 DB 부하 최소화.

---

### 💻 [2] MS2-mac : 실전 프로덕션 레벨 하이브리드 구현체

`MS2-mac`은 `MS2-master`의 이론적 설계를 실제 동작하는 완전한 코드로 구현한 결과물입니다. macOS 환경에서 인프라 구동 및 빌드가 완벽히 검증되었습니다.

#### 주요 문서
- [`IMPLEMENTATION_PLAN.md`](file:///Users/maro/Projects/grove/reference/MS2-mac/IMPLEMENTATION_PLAN.md)
- [`SUMMARY.md`](file:///Users/maro/Projects/grove/reference/MS2-mac/SUMMARY.md)
- [`WALKTHROUGH.md`](file:///Users/maro/Projects/grove/reference/MS2-mac/WALKTHROUGH.md)

#### 핵심 구현 특징

1. **웹 게이트웨이 & L1/L2 캐시 최적화**
   - **Go Fiber (Fasthttp)**: 경량 초고속 HTTP 엔진 및 Prefork 기능 지원.
   - **Rueidis CSC (Client-Side Caching)**: 서버 보조 클라이언트 캐시를 적용하여 인증 토큰 검증 시 L1 로컬 메모리에서 즉시 반환(DB/Redis 네트워크 I/O 0화).
2. **RPC 통신 계층 (Connect-RPC)**
   - gRPC 및 HTTP/2 표준과 100% 호환되며 브라우저 및 HTTP/1.1 Cleartext(h2c)를 완벽 지원하는 `Connect-RPC` 채택.
3. **데이터 지속성 & 커넥션 풀링**
   - **PostgreSQL 16 + pgxpool + sqlc**: 타입 안전한 SQL 코드 자동 생성. ORM 리플렉션 부하 원천 제거.
   - **PgBouncer**: 트랜잭션 풀링 모드로 수천 개의 동시 커넥션 수용.
4. **비동기 이벤트 스트리밍**
   - **Redis Streams (Valkey)**: `billing.deposit`, `billing.payment` 등 도메인 이벤트를 스트리밍하고 Worker 컨슈머 그룹이 안전하게 소비.
5. **빌드 유연성**
   - 통합 모놀리스 바이너리(`bin/ms2`)와 4개의 독립 마이크로서비스 바이너리(`bin/gateway`, `bin/profile`, `bin/billing`, `bin/worker`)를 단일 코드베이스에서 빌드.

---

### ⚡ [3] MS2-byte : Bytedance CloudWeGo 기반 초고성능 전환체

`MS2-byte`는 게이트웨이와 내부 RPC 계층을 **Bytedance의 차세대 클라우드 네이티브 프레임워크인 CloudWeGo (Hertz & Kitex)**로 전면 교체하여 네트워크 Zero-Copy 및 고동시성 성능을 극대화한 프로젝트입니다.

#### 주요 문서
- [`IMPLEMENTATION_PLAN.md`](file:///Users/maro/Projects/grove/reference/MS2-byte/IMPLEMENTATION_PLAN.md)
- [`WALKTHROUGH.md`](file:///Users/maro/Projects/grove/reference/MS2-byte/WALKTHROUGH.md)
- [`SUMMARY.md`](file:///Users/maro/Projects/grove/reference/MS2-byte/SUMMARY.md)

#### 핵심 구현 특징

1. **HTTP Gateway ➔ Bytedance Hertz**
   - **Netpoll 엔진**: Go 표준 `net` 패키지(Goroutine-per-connection) 대신 epoll/kqueue 기반의 이벤트 루프 I/O 멀티플렉싱을 사용하여 메모리 풋프린트 절감 및 극단적 고동시성 처리.
   - **Sonic JSON 연동**: x86 AVX2 / ARM NEON 하드웨어 SIMD 어셈블리 가속을 통한 초고속 JSON 직렬화.
2. **내부 RPC ➔ Bytedance Kitex**
   - **Netpoll RPC**: 고성능 바이너리 Frugal/Protobuf 인코딩 및 버퍼 무복사(Zero-Copy) 네트워크 통신.
   - `ProfileService`, `BillingService`를 Kitex RPC Server 및 Netpoll Client로 재구현.
3. **Bridge 패턴 완성도 유지**
   - Hertz 게이트웨이 내에서 `APP_MODE`에 따라 인메모리 로컬 브릿지(0ms 지연)와 Kitex RPC 클라이언트(Netpoll 통신)를 투명하게 자동 전환.
4. **빌드 산출물**
   - `bin/ms2` (Hertz 통합 모놀리스), `bin/gateway` (Hertz 게이트웨이), `bin/profile` (Kitex RPC 서버), `bin/billing` (Kitex RPC 서버), `bin/worker` (비동기 워커).

---

## 3. 세 프로젝트 기술 스택 및 아키텍처 비교표

| 영역 | MS2-master (설계 원형) | MS2-mac (실전 구현) | MS2-byte (CloudWeGo 진화) |
| :--- | :--- | :--- | :--- |
| **핵심 목적** | 아키텍처 철학 정립 및 이론적 설계 | 실전 구동 구현 및 인프라 통합 검증 | Bytedance 스택 도입을 통한 극한 성능 달성 |
| **웹 프레임워크** | Go Fiber | Go Fiber + Sonic JSON | **Bytedance Hertz (Netpoll)** |
| **RPC 계층** | Connect-RPC (HTTP/2) | Connect-RPC (Connect-Go) | **Bytedance Kitex (Netpoll RPC)** |
| **JSON 가속** | 표준 / sonic 제안 | Sonic JSON | **Sonic JSON (Hertz 네이티브)** |
| **브릿지 패턴** | Provider 패턴 인터페이스 | `pkg/bridge` (Local vs Connect-RPC) | **`pkg/bridge` (Local vs Kitex Client)** |
| **데이터베이스** | PostgreSQL (pgx) | PostgreSQL 16 + **sqlc** + **PgBouncer** | PostgreSQL 16 + **sqlc** + **PgBouncer** |
| **캐시 (L1/L2)** | Rueidis CSC | **Rueidis CSC (L1 메모리 + L2 Valkey)** | **Rueidis CSC (L1 메모리 + L2 Valkey)** |
| **이벤트 버스** | 미정 (Redis/NATS) | **Redis Streams (Worker 컨슈머 그룹)** | **Redis Streams (Worker 컨슈머 그룹)** |
| **탄력성/회복력** | gobreaker | **Failsafe-go (Circuit Breaker & Retry)** | **Failsafe-go (Circuit Breaker & Retry)** |
| **오케스트레이션** | Nomad / Traefik 구상 | Docker Compose (Local Dev) | Docker Compose (Local Dev) |

---

## 4. 차기 플랫폼 `Grove`와의 연결점 및 시사점

`MS2-byte`까지의 성공적인 구현 경험은 현재 구상 중인 **`Grove` 플랫폼의 기반 기술**로 직결됩니다:

1. **Hertz + Kitex 검증 완료**:
   - `MS2-byte`를 통해 Bytedance Netpoll 기반의 Hertz(외부 REST)와 Kitex(내부 RPC)가 실제 Go 환경에서 안정적이고 초고속으로 동작함을 완벽히 입증했습니다.
2. **`Grove`에서 확장되는 부분**:
   - **Local IPC 추가**: Kitex에 더해 동일 노드 무복사 통신용 `shmipc-go` 도입.
   - **이벤트 버스 고도화**: Redis Streams에서 엔터프라이즈급 `NATS JetStream`으로 격상.
   - **인프라 자동화**: Traefik + Nomad + Consul 클라우드 네이티브 서비스 메시 완성.
   - **인증 분리**: PocketBase를 통한 인증 및 관리자 UI 생산성 확보.
   - **ERP 도메인 접목**: ERPNext의 방대한 비즈니스 로직 중 핵심 시나리오(주문➔재고➔청구)를 선별하여 Go 마이크로서비스 프레임워크의 레퍼런스 모델로 구축.
