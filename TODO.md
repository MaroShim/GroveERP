# Grove Architecture Refinement & Evolution Backlog (`TODO.md`)

> **프로젝트 모토**: Grow services together  
> **핵심 아키텍처 철학**: Develop as a Monolith, Deploy as Microservices  
> **엔지니어링 원칙**: Radical KISS, Zero External Dependencies, Deletion-First (SQLion 성공 방정식 계승)

---

## 1. Subtractions: 복잡도 제거 및 자립성 강화 (과감히 뺄 것)

> *"아키텍처의 완성은 더 이상 더할 것이 없을 때가 아니라, 더 이상 뺄 것이 없을 때 이루어진다."*

- [ ] **1.1 `shmipc-go` 복잡도 제거 ➔ POSIX 표준 Unix Domain Socket(UDS) 일원화**
  - **배경**: Linux 공유 메모리(`/dev/shm`) 무복사 IPC는 커널 권한, 고아 메모리 누수, macOS 이원화(UDS 폴백) 등 취약 지점이 많음. 현대 OS의 UDS는 이미 50~100µs 이하의 초저지연을 제공함.
  - **작업 내용**:
    - [ ] `internal/ipc`: 복잡한 `shmipc-go` Cgo 레이어 제거 또는 비활성화.
    - [ ] Linux와 macOS 모두 동일하게 POSIX 표준 Unix Domain Socket(UDS) 경로로 일원화.
    - [ ] 크로스 플랫폼 단일 코드베이스 유지 및 빌드 안정성 100% 확보.

- [ ] **1.2 `PocketBase` 외부 프로세스 의존 ➔ Gateway 내부 JWT/Argon2id 내장 Auth 통합**
  - **배경**: 계정/인증 데이터가 외부 PocketBase(SQLite 파일)에 분리되어 있어 이중 스토리지 백업 및 프로세스 단일 실패점(SPOF) 유발. 메인 RDBMS(Postgres/MariaDB) 중심의 단일 SSOT 확립 필요.
  - **작업 내용**:
    - [ ] 메인 RDBMS에 `users` 및 `user_roles` 테이블 DDL 마이그레이션 추가.
    - [ ] `gateway/middleware`: PocketBase HTTP 통신 대신 메인 DB 연동 Argon2id 비밀번호 해싱 및 자체 JWT 토큰 서명/검증 모듈 내장.
    - [ ] 외부 PocketBase 컨테이너 의존성 및 docker-compose 서비스 제거 (외부 컨테이너 1개 완전 삭제).

- [ ] **1.3 이중 프록시(Traefik) 상시 전진 배치 단순화 ➔ Hertz Ingress 직접 수용**
  - **배경**: Netpoll 기반 CloudWeGo Hertz 자체가 수십만 동시 접속을 수용하는 고성능 HTTP 리버스 프록시/게이트웨이임. 로컬 및 단일 클러스터에서 Traefik 상시 전진 배치는 불필요한 홉(Hop) 유발.
  - **작업 내용**:
    - [ ] 로컬 및 소규모 배포 환경에서는 Hertz Gateway가 80/443 포트를 직접 수용하도록 구성.
    - [ ] Traefik은 Nomad 대규모 멀티노드 클러스터 배포 시의 '선택적 인프라 애드온'으로 재정의.

---

## 2. Additions: 엔터프라이즈 ERP 코어 기둥 강화 (단단하게 더할 것)

> *"분산 ERP에서 정상 흐름(Happy Path)은 20%에 불과하며, 실패 시 롤백과 원장 불변성이 80%를 지배한다."*

- [ ] **2.1 분산 보상 트랜잭션 엔진 (Saga Compensation Orchestrator)**
  - **배경**: 현재 주문 생성 성공 흐름만 존재. 결제 실패, 재고 부족, 고객 변심 취소 시 시스템 전체 상태를 원복하는 보상 트랜잭션 뼈대 필수.
  - **작업 내용**:
    - [ ] `POST /api/orders/:id/cancel` 및 대시보드 주문 취소 API 추가.
    - [ ] 재고 보상: `InventoryBridge.ReleaseStock` 호출로 선점/차감 재고 원상 복구.
    - [ ] 회계 역분개: 기존 매출 전표를 상쇄하는 역분개 전표(`4100 상품매출 Dr` / `1100 매출채권 Cr`) 원자적 자동 생성.
    - [ ] NATS JetStream `order.cancelled` 이벤트 발행 및 컨슈머 상태 갱신.

- [ ] **2.2 회계 원장 절대적 불변성(WORM: Write Once, Read Many) & 대차평균 제약 강제**
  - **배경**: ERP의 심장인 회계 분개장(`journal_entries`, `journal_lines`)은 한 번 기록되면 물리적으로 절대 수정/삭제될 수 없는 불변 장부여야 함.
  - **작업 내용**:
    - [ ] DDL 및 Repository 계층에서 `journal_*` 테이블에 대한 `UPDATE`/`DELETE` 시도 원천 차단 (오직 `INSERT`만 허용).
    - [ ] 전표 생성 함수(`CreateJournal`) 진입 시 `DebitSum == CreditSum` 대차평균 1원 단위 어설션 검증 엄격화.
    - [ ] 장부 수정 요구 시 오직 '역분개 전표(Reversal Entry)' 신규 발행을 통해서만 잔액을 조정하는 업무 불변식 강제.

- [ ] **2.3 완전 무결 인메모리 E2E 하네스 (`grove test --hermetic`)**
  - **배경**: SQLion이 강력했던 이유는 외부 데몬 없이 메모리 위에서 1초 만에 전체 파이프라인을 검증할 수 있었기 때문임. Docker 컨테이너 없이도 전체 트랜잭션을 초고속 검증하는 하네스 필요.
  - **작업 내용**:
    - [ ] 모놀리스 인메모리 브릿지 + 모의 NATS 이벤트 버스를 결합한 단일 프로세스 초고속 E2E 테스트 스위트 구축.
    - [ ] `make test-hermetic` 또는 `grove test --hermetic`으로 단 1초 만에 주문 ➔ 재고 ➔ 결제 ➔ 분개장 전체 체인 검증.

---

## 3. Operations & Domain Enrichment (Milestone 2 연계 백로그)

- [ ] **3.1 실제 로컬 인프라(`grove dev up`) 8대 컨테이너 기반 실기 E2E 스모크 테스트**
  - [ ] `grove dev up` ➔ `grove db migrate` ➔ `grove dev seed` ➔ `grove run --mode=monolith` 실기동.
  - [ ] 웹 대시보드(`:8080`)에서 주문 1건 실행 후 NATS JetStream ➔ 재고 차감 ➔ 분개장 반영 실측.
- [ ] **3.2 듀얼 스토리지 MariaDB 패리티 점검 (`DB_DRIVER=mariadb`)**
  - [ ] MariaDB 컨테이너 기반 마이그레이션, 시딩, `CreateWithOutbox` 원자적 쓰기 동작 일치 검증.
- [ ] **3.3 분산 추적(OpenTelemetry & Jaeger) 실시간 시각화 확인**
  - [ ] `http://localhost:16686` (Jaeger UI)에서 Gateway ➔ RPC ➔ DB Span Waterfall 폭포수 렌더링 확인.
- [ ] **3.4 안전재고 알림 및 자동 보충 발주 (Low-Stock Alert & Restock)**
  - [ ] 품목별 안전재고 하한선 도달 시 NATS `inventory.low_stock` 이벤트 발행 및 대시보드 경보 배지 점등.
- [ ] **3.5 비동기 백그라운드 알림 워커 (Email/Webhook Dispatcher)**
  - [ ] 레거시 MS2의 결손 과제였던 `email-worker` 공식 구현 및 지수 백오프/DLQ 재시도 연동.
- [ ] **3.6 Customer(거래처) 마스터 연동 및 여신 한도(Credit Limit) 통제**
  - [ ] 거래처 미수금 잔액 실시간 대조 및 여신 한도 초과 시 주문 승인 거절(`400 Credit Limit Exceeded`).
