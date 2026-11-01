# 차세대 기술 혁신 및 엔지니어링 로드맵 계획서 (`GROVE_TECHNICAL_INNOVATION_PLAN.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **위치**: `notes/GROVE_TECHNICAL_INNOVATION_PLAN.ko.md`
> - **상태**: 아이디어 인큐베이션 및 지속적 확장 (Living Document / Continuous Expansion)
> - **설계 철학**: Radical KISS, CloudWeGo 하이브리드 백본, 0ms 인메모리 브릿지, 단일 프로세스 전용 인스턴스 격리

---

## 1. 아키텍처 비전

GroveERP는 단순한 비즈니스 ERP 애플리케이션에 머무르지 않고, **초고성능 분산 시스템 기술과 클라우드 네이티브 엔지니어링의 정수를 담은 오픈소스 플랫폼**을 지향합니다.  
본 문서는 ERP 도메인(주문, 재고, 회계 등)을 제외한, **순수 시스템 아키텍처·인프라·런타임 관점의 10대 핵심 기술 혁신안**과 지속적으로 추가되는 기술적 아이디어를 집대성하고 관리합니다.

---

## 2. 10대 핵심 기술 혁신안 (Top 10 Technical Innovations)

### 1. WASM (WebAssembly) 임베디드 샌드박스 플러그인 엔진 (`wazero`) — [TODO 반영]
- **기술 내용**:
  - CGO 없는 순수 Go WASM 런타임인 `tetratelabs/wazero`를 코어에 내장.
  - Rust, TinyGo, TypeScript로 작성된 WASM 바이트코드를 메모리 상에 동적 로드.
- **기대 효과**:
  - 바이너리 재컴파일 및 프로세스 재시작 없이 커스텀 데이터 유효성 검사, 필드 변환, 동적 라우팅 룰을 마이크로초 단위 격리 샌드박스에서 실행.
  - 오픈소스 사용자 및 플러그인 개발자 생태계 구축의 핵심 열쇠.

### 2. PostgreSQL / LionSQL WAL 직접 복제(CDC) 네이티브 스트리밍 — [TODO 반영]
- **기술 내용**:
  - `pglogrepl` 라이브러리를 활용하여 PostgreSQL 및 LionSQL의 WAL(Write-Ahead Log) 논리적 복제 스트림을 Go 바이너리가 직접 구독.
- **기대 효과**:
  - Outbox 테이블 주기적 RDBMS 폴링 쿼리(Polling Delay ~수 밀리초)를 완전히 삭제.
  - 트랜잭션 DB 커밋과 동시에 0ms로 NATS JetStream 이벤트 발행을 완료하는 무지연 CDC(Change Data Capture) 스트리밍 백본 완성.

### 3. 초경량 테넌트 프로비저닝 & 플릿 관리 (`grove fleet`) — [TODO 반영]
- **아키텍처 불변식**:
  - `1 고객사 = 1 전용 Grove 인스턴스 (Dedicated Instance per Tenant)`.
  - LionSQL이 단일 DB 단일 프로세스로 동작하듯, Grove 역시 단일 프로세스 내 멀티테넌시(복잡한 `tenant_id` 조인 및 RLS 오염)를 배제하고 물리적/프로세스 격리 채택.
- **기술 내용**:
  - `grove fleet new --tenant=<name>` 명령어 한 줄로 새 고객사를 위한 전용 LionSQL DB 생성, goose 마이그레이션 실행, 전용 포트/소켓 할당, Nomad 잡 디스패치까지 1초 만에 완전 자동화.
  - 전용 인스턴스별 리소스(CPU/메모리) 실시간 사용량 및 `/livez` 헬스 상태를 한눈에 관제하는 경량 플릿 매니저 CLI.

### 4. eBPF 기반 커널 레벨 제로 오버헤드 IPC/소켓 성능 관제
- **기술 내용**:
  - `cilium/ebpf`를 이용해 Grove 데몬이 주고받는 Netpoll 소켓 I/O, POSIX UDS, Linux `shmipc` 무복사 공유메모리의 커널 레벨 시스템 콜 지연 추적.
- **기대 효과**:
  - 애플리케이션 계측 코드의 CPU 오버헤드 없이, `grove doctor --kernel` 또는 대시보드에서 커널 버퍼링 지연 및 컨텍스트 스위칭 지연 히스토그램을 실시간 시각화.

### 5. 밀폐형 인메모리 카오스 엔지니어링 하네스 (`grove test --chaos`)
- **기술 내용**:
  - Hermetic 테스트 환경에서 무작위 네트워크 지연(Jitter), DB 커넥션 풀 고갈, 캐시 Invalidation 폭풍, NATS 브로커 단절을 인위적으로 주입하는 카오스 주입기.
- **기대 효과**:
  - 분산 Saga 보상 트랜잭션, 3-Tier DLQ 자동 재시도, 서킷 브레이커의 자가 치유 능력이 극한의 장애 상황에서도 데이터 무결성(대차평형 100%)을 유지하는지 수 초 안에 자동 검증.

### 6. Apache Arrow & Parquet 임베디드 OLAP 쿼리 가속기 — [TODO 반영]
- **기술 내용**:
  - OLTP 운영 DB에 부하를 주지 않도록, 원장/이벤트 데이터를 컬럼형 스토리지 포맷(Parquet)으로 로컬/오브젝트 스토리지에 압축 스트리밍한 후 DuckDB 또는 Go-Arrow 엔진으로 즉각 쿼리.
- **아키텍처 설계 고민 (Grove vs LionSQL 연동 트레이드오프)**:
  - **방안 A (Grove 측 임베디드)**: Grove 데몬이 직접 DuckDB Go 바인딩이나 Parquet 스트리머를 보유.
    - *장점*: LionSQL뿐만 아니라 MariaDB/PostgreSQL 등 다른 DB 드라이버를 쓸 때도 동일한 OLAP 가속 경험 제공.
    - *단점*: CGO 의존성 발생 가능성 및 단일 바이너리 크기 증가.
  - **방안 B (LionSQL 스토리지 레벨 임베디드)**: LionSQL 내부에서 Parquet 스토리지 엔진 및 DuckDB/Arrow 쿼리 레이어를 직접 통합.
    - *장점*: Grove는 표준 SQL/Postgres 프로토콜로 LionSQL에 분석 쿼리를 날리기만 하면 됨. Grove 코어의 Radical KISS 극대화.
    - *단점*: MariaDB나 순수 Postgres 환경에서는 별도의 OLAP 파이프라인이 필요함.
  - **결론**: 추후 LionSQL의 OLAP 확장 전략과 연계하여, 1차적으로는 Grove의 비동기 Parquet 익스포터 구축 후 LionSQL 연동 방식을 최종 결정.

### 7. SPIFFE/SPIRE 기반 제로 트러스트 mTLS 워크로드 상호 인증
- **기술 내용**:
  - 마이크로서비스 모드 배포 시 노드 간 Kitex Netpoll RPC 통신 구간에 하드코딩된 토큰 대신 SPIFFE ID 기반 단기 X.509 인증서를 동적 발급 및 무중단 자동 갱신.
- **기대 효과**:
  - 금융권 및 엔터프라이즈 환경의 제로 트러스트(Zero-Trust) 내부 서비스 메시 보안 달성.

### 8. 로컬 크래시 안전 WAL 및 오프라인-퍼스트(Offline-First) 섀도우 엔진 — [TODO 반영]
- **기술 내용**:
  - 공장, 매장, 물류창고 등 엣지 디바이스나 네트워크가 불안정한 환경에서 단절이 발생해도 로컬 디스크의 단일 파일 WAL(Write-Ahead Log)에 트랜잭션을 먼저 커밋.
- **기대 효과**:
  - 중앙 클라우드 네트워크가 복구되면 충돌 방지 타임스탬프를 기반으로 Master DB로 양방향 무손실 원자적 동기화를 수행.

### 9. 런타임 제로 다운타임 핫 리로드(Hot-Reload) & 동적 피처 플래그 — [TODO 반영]
- **기술 내용**:
  - 파일 변경 감시(`fsnotify`) 및 Consul KV Watch를 결합하여 `sync/atomic.Pointer[Config]`로 관리되는 불변 설정 교체 메커니즘.
- **기대 효과**:
  - 서버 재시작 없이 런타임에 로그 레벨, DB 커넥션 풀 크기, 서킷 브레이커 임계치, 특정 모듈의 기능 활성화 여부를 0ms 지연으로 즉각 반영.

### 10. PGO (Profile-Guided Optimization) 자동화 및 자율 메모리/GC 튜너
- **기술 내용**:
  - 실제 운영 환경의 CPU/메모리 프로파일(`default.pgo`)을 수집하여 컴파일 단계에서 핫 패스 인라인화 및 분기 예측을 극한으로 최적화하는 빌드 파이프라인 구축.
  - 트랜잭션 부하 급증 시 `debug.SetMemoryLimit` 및 `debug.SetGCPercent`를 동적으로 조절하여 STW(Stop-The-World) GC 지연을 1ms 미만으로 방어하는 자율 튜너.

---

## 3. 지속적 아이디어 인큐베이션 백로그 (Continuous Ideas Backlog)

> 향후 검토 및 브레인스토밍을 통해 새로운 아이디어를 이 섹션에 지속적으로 누적합니다.

- [ ] **아이디어 11. io_uring 기반 Linux 초고속 스토리지 I/O 가속 (LionSQL 연계)**: Linux 커널 5.1+의 `io_uring`을 활용하여 파일 시스템 WAL 기록 및 로그 덤프 비동기 I/O 오버헤드 극소화.
- [ ] **아이디어 12. gRPC-Web / Connect-Go 네이티브 브라우저 스트리밍**: htmx 서버 푸시(SSE) 외에 브라우저와 Kitex 백엔드 간 제로 프록시 초고속 바이너리 스트리밍 지원.
- [ ] **아이디어 13. 분산 트랜잭션 추적 시각화 CLI (`grove trace <ulid>`)**: 터미널 환경에서 주문 ULID 하나로 Outbox, NATS, RPC, DB 쿼리까지 이어지는 전체 폭포수 타임라인을 ASCII 아트 폭포수 차트로 렌더링.
