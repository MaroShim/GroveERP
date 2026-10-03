# Grove Architecture & Product Roadmap (`ROADMAP.md`)

> **Project Motto**: Grow services together  
> **Core Architecture**: Cloud-Native Hybrid Microservice Platform in Go  
> **Guiding Principle**: Radical KISS, Deletion-First & High-Throughput Engineering (Inherited from SQLion & MS2)

---

## 1. Executive Summary & Vision

Grove는 단일 코드베이스와 단일 바이너리(`bin/grove`)를 바탕으로 모놀리스의 개발 생산성과 마이크로서비스의 확장성을 동시에 달성하는 하이브리드 클라우드 네이티브 ERP 플랫폼입니다.

과거 레거시 시스템(`MS2`)의 다중 바이너리 분리 오버헤드와 복잡도를 반경험 삼아, Grove는 **멀티콜 바이너리 패턴(Multi-Call Binary Pattern)**과 **하이브리드 브릿지 패턴(Hybrid Bridge Pattern)**을 통해 "개발은 단일 프로세스 모놀리스(0ms 인메모리)로, 배포는 설정 하나로 분산 RPC"로 전환하는 유연성을 제공합니다.

---

## 2. Strategic Architecture Evolution: Subtractions & Additions

SQLion 프로젝트의 성공 방정식(KISS, 불필요한 레이어 제거, 인메모리 테스트 자립성)을 바탕으로 정의된 아키텍처 진화 전략입니다.

### 2.1 Subtractions (복잡도 제거 및 자립성 강화)
*"아키텍처의 완성은 더 이상 더할 것이 없을 때가 아니라, 더 이상 뺄 것이 없을 때 이루어진다."*

1. **POSIX Unix Domain Socket(UDS) 단일화 (`shmipc-go` 복잡도 제거)**
   - 공유 메모리(`/dev/shm`) 무복사 IPC의 플랫폼 종속성, 커널 권한, 고아 메모리 누수 위험을 제거.
   - 50~100µs 이하의 초저지연을 보장하는 표준 POSIX UDS로 통신망을 단일화하여 macOS와 Linux 전 환경에서 100% 동일한 실행 경로 유지.
2. **Gateway 내장 Auth 엔진 확립 (`PocketBase` 외부 의존 제거)**
   - 별도 SQLite 프로세스로 분리되어 있던 계정/인증 데이터를 메인 RDBMS(PostgreSQL/MariaDB)의 `users` 테이블로 단일화.
   - Argon2id 해싱 및 자체 JWT 발급/검증을 Gateway 내부에 내장하여 외부 프로세스 단일 실패점(SPOF) 및 컨테이너 오버헤드 1개 완전 삭제.
3. **로컬 및 소규모 배포 Ingress 단순화 (`Traefik` 전진 배치 축소)**
   - CloudWeGo Hertz 자체의 Netpoll 기반 고성능 HTTP I/O 역량을 활용하여 단일 노드/로컬에서는 80/443 직접 바인딩.
   - Traefik은 Nomad 대규모 멀티노드 클러스터 배포 시에만 사용하는 선택적 인프라 애드온으로 격하.

### 2.2 Additions (엔터프라이즈 트랜잭션 및 원장 불변성 강화)
*"분산 ERP에서 정상 흐름(Happy Path)은 20%에 불과하며, 실패 시 롤백과 원장 불변성이 80%를 지배한다."*

1. **분산 보상 트랜잭션 오케스트레이터 (Saga Compensation Orchestrator)**
   - 거래 취소 및 실패에 대비한 체계적인 보상 흐름 구현 (`POST /api/orders/:id/cancel`).
   - 재고 원상 복구(`ReleaseStock`) 및 매출 상쇄 역분개 전표(`4100 상품매출 Dr` / `1100 매출채권 Cr`) 원자적 발행.
2. **회계 원장의 절대적 불변성(WORM: Write Once, Read Many) 및 대차평균 엄격 강제**
   - 분개장(`journal_entries`, `journal_lines`)에 대한 임의 수정(`UPDATE`) 및 삭제(`DELETE`) 원천 차단.
   - `DebitSum == CreditSum` 대차평균 1원 단위 어설션 검증을 통과해야만 전표 등록이 가능한 업무 불변식 강제.
   - 장부 수정은 오직 '역분개 전표(Reversal Entry)' 신규 발행을 통해서만 가능하도록 통제.
3. **완전 무결 인메모리 테스트 하네스 (`grove test --hermetic`)**
   - Docker 데몬 및 외부 인프라 없이도 단 1초 만에 주문 ➔ 재고 ➔ 결제 ➔ 분개장 전체 트랜잭션을 검증하는 초고속 테스트 스위트 제공.

---

## 3. Product & Engineering Milestones

```text
+--------------------------------------------------------------------------+
| Milestone 1: The Backbone Core (COMPLETED)                               |
| - Hybrid Bridge (In-Memory vs Kitex RPC)                                 |
| - Rule 13 High-Throughput Engineering (ULID, Sonic, Outbox)               |
| - Multi-call Binary Architecture (bin/grove)                             |
| - Live Dashboard Panels ([INV.04], [ACC.05])                             |
| - Idempotent Seeder & Doctor CLI                                         |
+--------------------------------------------------------------------------+
                                    |
                                    v
+--------------------------------------------------------------------------+
| Milestone 2: Simplicity & Enterprise Resilience (CURRENT FOCUS)          |
| - Phase 2A: Subtractions (POSIX UDS, Internal Auth, Direct Ingress)       |
| - Phase 2B: Additions (Saga Compensation, WORM Ledger, Balancing Check)   |
| - Phase 2C: Hermetic Test Harness (grove test --hermetic)                |
+--------------------------------------------------------------------------+
                                    |
                                    v
+--------------------------------------------------------------------------+
| Milestone 3: Advanced Domain Expansion (NEXT STAGE)                      |
| - Safety Stock Threshold & Automated Restock Trigger                     |
| - Asynchronous Notification Worker (Email/Webhook with DLQ)              |
| - B2B Customer Management & Credit Limit Control                         |
| - Dual Storage (MariaDB) Parity Automated Test Suite                     |
+--------------------------------------------------------------------------+
                                    |
                                    v
+--------------------------------------------------------------------------+
| Milestone 4: Production Scale & Cloud-Native Mesh (FUTURE)               |
| - HashiCorp Nomad Multi-Node Cluster Orchestration                       |
| - Dynamic Traffic Routing with Traefik & Consul Service Mesh             |
| - Production OpenTelemetry / Jaeger / Prometheus Observability           |
+--------------------------------------------------------------------------+
```

---

## 4. Milestone Breakdown Details

### Milestone 1: The Backbone Core (완료)
- **달성 목표**: 단일 트랜잭션 슬라이스(주문 ➔ 재고 선점 ➔ 아웃박스 ➔ NATS ➔ 분개장 생성) 완성 및 실시간 대시보드 시각화.
- **주요 결과물**:
  - `gateway/web`: htmx 기반 실시간 재고 수불부 및 복식부기 원장 패널.
  - `internal/db/seeder.go`: 1초 만에 멱등하게 초기 데이터를 주입하는 `grove dev seed`.
  - `internal/doctor/doctor.go`: 9대 포트 및 툴체인을 점검하는 `grove doctor`.
  - `doc/MULTI_CALL_BINARY_PATTERN.md`: 단일 바이너리 통합 아키텍처 백서.

### Milestone 2: Simplicity & Enterprise Resilience (현재 진행 단계)
- **목표**: 불필요한 외부 의존성을 걷어내어 시스템을 가볍게 만들고, 주문 취소 및 회계 역분개 등 실패 복구 체계를 완비.
- **핵심 과제**:
  - `internal/ipc`: Linux/macOS POSIX UDS 일원화.
  - `gateway/middleware`: 메인 DB 기반 Argon2id + JWT 내장 인증 구축 (PocketBase 퇴역).
  - `services/order`: `POST /api/orders/:id/cancel` 보상 트랜잭션 오케스트레이션.
  - `services/billing`: WORM 불변 회계 원장 및 대차평균 엄격 검증.
  - `cmd/grove`: 외부 컨테이너 없이 1초 검증 가능한 `grove test --hermetic`.

### Milestone 3: Advanced Domain Expansion (차기 도메인 확장)
- **목표**: 실제 B2B 비즈니스 운영에 필요한 심화 도메인 규칙 추가.
- **핵심 과제**:
  - 재고 안전재고 임계치(`safety_stock_threshold`) 경보 및 자동 발주 트리거.
  - 비동기 알림 워커(이메일/슬랙/웹훅 발송, 지수 백오프, DLQ).
  - B2B 거래처(Customer) 관리 및 외상 매출 한도(Credit Limit) 초과 시 주문 거절 로직.
  - MariaDB(`DB_DRIVER=mariadb`) 100% 기능 패리티 자동화 테스트.

### Milestone 4: Production Scale & Cloud-Native Mesh (장기 운영 및 배포)
- **목표**: 무중단 대규모 트래픽 분산 처리 및 클라우드 인프라 오케스트레이션.
- **핵심 과제**:
  - Nomad HCL 잡 스펙 최적화 및 롤링 배포/카나리 배포 파이프라인.
  - Traefik + Consul Service Mesh 기반 고가용성 동적 라우팅.
  - 분산 추적(Jaeger) 및 메트릭(Prometheus) 모니터링 대시보드 연동.

---

## 5. Document Relations & Governance

- **전략적 로드맵 (Why & What)**: [`ROADMAP.md`](file:///Users/maro/Projects/grove/ROADMAP.md) (본 문서)
- **실행형 태스크 체크리스트 (Action Items)**: [`TODO.md`](file:///Users/maro/Projects/grove/TODO.md)
- **기술적 맥락 및 문제해결 핸드북**: [`notes/ENGINEERING_CONTEXT.md`](file:///Users/maro/Projects/grove/notes/ENGINEERING_CONTEXT.md), [`notes/PITFALLS_AND_TRICKS.md`](file:///Users/maro/Projects/grove/notes/PITFALLS_AND_TRICKS.md)
- **변경 이력 관리**: [`CHANGELOG.md`](file:///Users/maro/Projects/grove/CHANGELOG.md)
