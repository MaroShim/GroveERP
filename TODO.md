# GroveERP Task Backlog & Execution Roadmap (`TODO.md`)

> **핵심 아키텍처 문서**:
> - [`notes/GROVE_V1_TARGET_STATE.ko.md`](notes/GROVE_V1_TARGET_STATE.ko.md) (Grove v1.0 완성 시점의 기대 결과 및 플랫폼 위상)
> - [`notes/GROVE_MODULE_ARCHITECTURE_PLAN.ko.md`](notes/GROVE_MODULE_ARCHITECTURE_PLAN.ko.md) (자급자족 모듈 & 한 기계/다른 기계 무수정 전환)
> - [`notes/GROVE_MODULES_PLAN.ko.md`](notes/GROVE_MODULES_PLAN.ko.md) (ERP 도메인 모듈 클린룸 확장 계획)
> - [`notes/GROVE_TECHNICAL_INNOVATION_PLAN.ko.md`](notes/GROVE_TECHNICAL_INNOVATION_PLAN.ko.md) (차세대 기술 혁신 및 엔지니어링 10대 로드맵)
> - [`notes/GROVE_DOMAIN_AND_UI_EXPANSION_PLAN.ko.md`](notes/GROVE_DOMAIN_AND_UI_EXPANSION_PLAN.ko.md) (실무 도메인 확장 및 UI/UX·모바일 PWA 전략)
> - [`notes/GROVE_PRE_CORPUS_ARCHITECTURE_HARDENING_PLAN.ko.md`](notes/GROVE_PRE_CORPUS_ARCHITECTURE_HARDENING_PLAN.ko.md) (`v0.1.0` 아키텍처 바닥 정비 계획)
> - [`notes/GROVE_ERP_CORPUS_TEST_EXPANSION_PLAN.ko.md`](notes/GROVE_ERP_CORPUS_TEST_EXPANSION_PLAN.ko.md) (20단계 엔터프라이즈 코퍼스 확충 계획: `v0.2.0` / `v0.3.0`)
> - [`notes/GROVE_STRATEGIC_IMPROVEMENT_PLAN.ko.md`](notes/GROVE_STRATEGIC_IMPROVEMENT_PLAN.ko.md) (원점 재평가 및 전략적 개선 계획: Phase A~D)
> - [`notes/GROVE_KR_LABOR_HR_AUTOMATION_PLAN.ko.md`](notes/GROVE_KR_LABOR_HR_AUTOMATION_PLAN.ko.md) (한국 근로기준법 기반 연차·시간외수당·퇴직금 자동화 계획)
> - [`notes/GROVE_EXTERNAL_REVIEW_REMEDIATION_PLAN.ko.md`](notes/GROVE_EXTERNAL_REVIEW_REMEDIATION_PLAN.ko.md) (외부 리뷰 기반 무결성·동등성·운영 신뢰성 보강 계획)
> - [`ROADMAP.md`](ROADMAP.md) (상위 전략 로드맵)
>
> **엔지니어링 원칙**: Radical KISS, Deletion-First, 100% Hermetic Test Pass (`grove test --hermetic` & `go test -race ./...`)

---

## Phase 1. Grove Module Architecture 기반 완성 (Foundation First)

> 설계 문서: [`notes/GROVE_MODULE_ARCHITECTURE_PLAN.ko.md`](notes/GROVE_MODULE_ARCHITECTURE_PLAN.ko.md)  
> 목표: 도메인 모듈을 본격적으로 찍어내기 전에 모듈 생명주기, 라우트 위임, 경계 검사 자동화를 먼저 완성합니다.

### [x] 1.1 자급자족 모듈 생명주기 및 무수정 분산 배포 경계 (완료)
- [x] `internal/module`: `Module` 인터페이스(`InitLocal`, `StartWorkers`, `RunRPCServer`, `RegisterRoutes`) 및 `Registry` 구현 (`product`, `inventory`, `order`, `billing`, `customer`)
- [x] `cmd/grove/main.go`: `--modules` 선택적 모듈 로딩 플래그 추가 및 `runMicroservice`에서 NATS Outbox/Fulfillment 워커 자동 구동 복원
- [x] `internal/db/migrations`: 교차 도메인 물리적 외래키(Cross-Domain FK) 분리 마이그레이션 추가 (`00005_decouple_cross_domain_fks.sql` for Postgres & MariaDB)
- [x] `THIRD_PARTY_NOTICES.md`: 외부 도메인 레퍼런스(`iota-sdk`, Apache-2.0) 클린룸 참고에 대한 오픈소스 예우 명시
- [x] **라우트 위임**: `gateway/router`에 집중된 도메인별 REST/UI 핸들러 등록을 각 모듈의 `Module.RegisterRoutes()`로 이관 완료
- [x] **경계 검사 자동화**: `services/*` 패키지 간 직접 `import` 금지 및 Cross-Domain FK 재유입을 차단하는 아키텍처 단위 테스트(`internal/module/boundary_test.go`) 추가
- [x] **모듈 스캐폴더 고도화**: `grove new service <name>` 실행 시 `internal/module` 호환 `module.go` 코드까지 함께 생성하도록 개선 (`internal/scaffold/service.go`)
- [x] **LionSQL 드라이버 지원 (`internal/db`, `cmd/grove`)**: `mysql`/`mariadb`와 대칭으로 `postgres`/`lionsql`이 코드를 100% 공유하도록 구현 (`IsPostgresCompatible`, pgxpool 제로 알로케이션 라우터, DDL 마이그레이션 및 Seeder 호환)
- [x] **LionSQL TDS 1433 & T-SQL Stored Procedure 벤치마크 및 SP 튜닝**: 3대 복합 워크로드 실측(주문 5,913 TPS, 재고 선점 `OUTPUT inserted.*` 단일 원자 프로젝션 튜닝 7,100 TPS, 분개 기표 5,376 TPS) 및 문서화 완료 ([`notes/WRITABLE_CTE_BYTECODE_LOWERING_PLAN.ko.md`](notes/WRITABLE_CTE_BYTECODE_LOWERING_PLAN.ko.md), [`doc/BENCHMARK.md`](doc/BENCHMARK.md))

---

## Phase 2. Grove ERP 도메인 모듈 단계적 확장 (Clean-Room Modules)

> 설계 문서: [`notes/GROVE_MODULES_PLAN.ko.md`](notes/GROVE_MODULES_PLAN.ko.md)  
> 방식: 외부 코드는 복사하지 않고 도메인 개념·필드 구성·검증 규칙만 참고하여 Grove 표준 파이프라인(`.proto` ➔ `hermetic` 0.5ms 검증 ➔ `sqlc` 듀얼 DB ➔ `Module` & `Bridge` ➔ `htmx` UI)으로 100% 새로 작성합니다.

### [x] 2.1 Phase 1: `crm` & `b2b` 모듈 (거래처·파트너·여신 한도 관리) — **[1순위]**
- [x] `idl/proto/customer/v1/customer.proto` 확장: 사업자번호(`tax_id`), 등급(`tier`), 여신 한도(`credit_limit`), 미수금 잔액(`outstanding_balance`), 결제 조건, 리드/딜(Lead/Deal) 정의 및 `grove idl gen`
- [x] `internal/db` & `internal/hermetic`: `CustomerRepository` 인터페이스, 인메모리 구현체, goose 듀얼 마이그레이션(Postgres/MariaDB 00006, Cross-FK 없음) 및 `sqlc` 쿼리 작성
- [x] `services/customer` & `internal/bridge`: `CustomerBridge` 연결, 여신 한도 검사(`CheckCreditLimit`) 및 청구/취소 연동 미수금 증감 로직 구현
- [x] `gateway/handler/order.go`: 주문 승인 단계에서 `outstanding_balance + order_amount <= credit_limit` 검증 및 초과 시 `400 Credit Limit Exceeded` 거절
- [x] 웹 대시보드 CRM/거래처 관리 패널(`htmx`) 및 Hermetic E2E 여신 통제 시나리오 추가 (`753µs` 100% PASS)

### [x] 2.2 Phase 2: `warehouse` 모듈 (다중 창고·로케이션·안전재고 및 자동 보충 발주) — **[2순위]**
- [x] 창고(`warehouses`), 품목별 안전재고 임계치(`safety_stock_threshold`) DDL (PostgreSQL/LionSQL & MariaDB 00007), sqlc 파이프라인 및 Protobuf 계약 확장
- [x] 입고(`INBOUND`), 출고(`OUTBOUND`), 창고 간 이동(`TRANSFER`), 실사 조정(`ADJUSTMENT`) 수불 원장 구현
- [x] 재고 차감 시 가용 재고가 `safety_stock_threshold` 이하일 경우 Outbox ➔ NATS `inventory.low_stock` 이벤트 자동 발행
- [x] 웹 대시보드 `[INV.04]` 패널에 `[WARNING: REORDER NEEDED]` 배지 점등 및 원클릭 입고/발주 버튼(`POST /api/inventory/:id/restock` & `/dashboard/inventory/:id/restock`) 구현
- [x] Hermetic E2E 테스트에 안전재고 경보 감지 및 원클릭 보충 입고 10단계 시나리오 추가 (`318µs` 100% PASS)

### [x] 2.3 Phase 3: `finance` 모듈 (계정과목표·수금/지급·비용 정산) — **[완료]**
- [x] 표준 계정과목표(`chart_of_accounts`: 자산/부채/자본/수익/비용) DDL (PostgreSQL/LionSQL & MariaDB 00008), 7대 표준 계정 기본 시드 데이터 및 Protobuf 계약 확장
- [x] 매출채권 수금(`Payment Receipt` / AR) 및 매입채무 지급(`Vendor Payment` / AP) 처리 서비스 구현 (고객 미수금 자동 차감 연동)
- [x] 비용 전표(`Expense Claim`) 신청·승인 워크플로 및 승인 시 WORM 복식부기 분개장(`journal_entries`) 자동 기표 연동 (`db.ValidateJournalEntry` 대차평형 검증)
- [x] Hermetic E2E 테스트에 수금·지급·비용 정산 대차평형 검증 11단계 시나리오 추가 (`438µs` 100% PASS)

### [x] 2.3.1 Milestone: Enterprise UI Framework & Navigation Overhaul (모듈별 전용 뷰 및 LNB/GNB 개편) — **[Phase 3 완료 직후 착수]**
- [x] 글로벌 네비게이션(상단 GNB 및 좌측 LNB 사이드바) 프레임워크 구축: Overview(관제 대시보드), CRM, 물류/창고, 재무/회계 전용 뷰 탭 분리
- [x] htmx 기반 Buildless SPA 구조 적용 (`hx-target="#workspace"`, `hx-push-url="true"`)으로 전체 페이지 리로드 없는 고속 업무 화면 전환
- [x] CSS 변수(시맨틱 디자인 토큰) 기반 다크/라이트 테마 시스템 및 실시간 토글 인라인 스크립트 영속화
- [x] Phase 3 재무/회계 전표(COA 계정과목 등록, AR 수금/AP 지급, 비용 전표 신청·승인) 모듈 전용 뷰 연동

### [x] 2.4 Phase 4: `hrm` 모듈 (조직·부서·사원 마스터 및 근태 기초) — **[완료]**
- [x] `idl/proto/hrm/v1/hrm.proto`: 부서(`Department`), 직책(`Position`), 사원(`Employee`), 근태/휴가(`Attendance`) 계약 정의
- [x] 듀얼 RDBMS(`departments`, `employees`, `attendances`) 마이그레이션 (`00009_hrm_master.sql`) 및 `sqlc` Repository 구현
- [x] `services/hrm` 서비스, Rueidis L1 CSC 사원 프로필 0ms 캐싱, `internal/bridge/hrm_bridge.go` 구현
- [x] `internal/module` 등록 및 LNB `[05] HRM & Org` 전용 워크스페이스 뷰(`view_hrm.html`) 추가
- [x] Hermetic E2E 테스트 12단계 시나리오 추가 (< 1ms 유지) 및 3단계 파이프라인 검증 (561µs, 100% PASS)

### [x] 2.5 Phase 5: `core` 공통 모듈 기능 (선언형 RBAC, 다국어 `locales`, 알림 워커) — **[완료]**
- [x] `module.Module` 인터페이스에 `Permissions() []string` 및 `Locales() fs.FS` (`//go:embed`) 확장
- [x] 모듈별 다국어 JSON 사전(`locales/ko.json`, `locales/en.json`) 로더 및 템플릿 번역 헬퍼 구현 (`internal/i18n`)
- [x] 모듈 선언형 세분화 권한 키(예: `order.create`, `finance.journal.reverse`)와 Gateway JWT 미들웨어 연동 (`RequirePermission`)
- [x] 비동기 백그라운드 알림 워커(Ring Buffer & Event Dispatcher): `order.created`, `order.cancelled`, `inventory.low_stock` 알림 발행 및 대시보드 피드 연동 (`internal/notify`)
- [x] Hermetic E2E 테스트 13단계 시나리오 추가 (< 1ms 유지) 및 3단계 파이프라인 검증 (779µs, 100% PASS)

### [x] 2.6 Milestone: v1.0 엔터프라이즈 도큐멘테이션 스위트 전면 완성 (Documentation Pack) — **[완료]**
- [x] `doc/DATA_DICTIONARY.md`: Phase 1~5 신규 테이블(2.5~2.16 `inventories`, `customers`, `warehouses`, `chart_of_accounts`, `payment_receipts`, `vendor_payments`, `expense_claims`, `departments`, `employees`, `attendances`) 스키마 및 인덱스 반영
- [x] `doc/API_REFERENCE.md`: 전사 신규 REST 엔드포인트(섹션 7~11) 및 선언형 RBAC 세부 권한 매트릭스 반영
- [x] `doc/MODULE_FINANCE_AND_ACCOUNTING.ko.md`: 복식부기 WORM 대차평형, COA, 수금(AR)/지급(AP)/경비승인 SSOT
- [x] `doc/MODULE_LOGISTICS_AND_WAREHOUSE.ko.md`: 다중 창고 토폴로지, 안전재고 임계치 및 저재고 경보, 입고 파이프라인
- [x] `doc/MODULE_CRM_AND_B2B.ko.md`: B2B 고객사 신용 등급, 사전 여신 한도(Credit Limit) 검증 및 미수금 동기화
- [x] `doc/MODULE_HRM_AND_ORGANIZATION.ko.md`: 계층형 부서 트리, PocketBase 격리 IdP 경계 [INVARIANT:PocketBaseIsolatedIdP], 사원 및 근태 마스터
- [x] `doc/DECLARATIVE_RBAC_AND_PERMISSIONS.ko.md`: 2단계 인가(역할 vs 선언형 권한), `RequirePermission` 가이드
- [x] `doc/INTERNATIONALIZATION_I18N.ko.md`: `//go:embed` 순수 바이너리 내장 i18n 엔진, 0ms 사전 룩업, 쿠키 기반 세션 연동
- [x] `doc/EVENT_NOTIFICATION_SYSTEM.ko.md`: 유계 링 버퍼(100), 비블로킹 팬아웃 [RULE:NonBlockingSink], htmx 3초 폴링 피드
- [x] `doc/NEW_MODULE_DEVELOPER_GUIDE.ko.md`: 7단계 신규 도메인 모듈 스캐폴딩 및 하이브리드 브릿지 연동 튜토리얼
- [x] `doc/HERMETIC_TESTING_GUIDE.ko.md`: Docker 없는 0.2ms(~180µs) 13단계 E2E 밀폐형 테스트 하네스 아키텍처 가이드

### [x] 2.7 Phase 6: `procurement` 모듈 (공급사·발주서·입고 검수 및 3-Way Matching) — **[완료]**
- [x] `idl/proto/procurement/v1/procurement.proto`: 공급사(`Vendor`), 발주서(`PurchaseOrder`), 입고(`GoodsReceipt`) 정의 및 `grove idl gen`
- [x] 듀얼 RDBMS goose 마이그레이션 (`00010_procurement_master.sql`) 및 Repository 인터페이스 구현
- [x] `services/procurement`: 공급사 관리, 발주서 작성/승인, 입고 시 `Inventory` 재고 가산 및 `Finance` 매입 전표 연계 (3-Way Matching)
- [x] `internal/bridge` 및 `internal/module`: `ProcurementBridge` 및 `procurementModule` 등록
- [x] LNB `[07] Procurement` 전용 뷰(`view_procurement.html`) 및 REST API 핸들러 연동
- [x] Hermetic E2E 테스트 14단계 시나리오 추가 (< 1ms 유지: 611µs) 및 3단계 파이프라인 검증 통과 (100% PASS, 0 data races)

### [x] 2.8 Phase 7: `payroll` 모듈 (급여·수당·4대보험 공제 및 회계 분개 연동) — **[완료: 8대 도메인 100% 완결]**
- [x] `idl/proto/payroll/v1/payroll.proto`: 급여체계(`SalaryStructure`), 정산(`PayrollRun`), 명세서(`Payslip`), 공제항목 계약 정의 및 `grove idl gen`
- [x] 듀얼 RDBMS(`salary_structures`, `payroll_runs`, `payslips`) goose 마이그레이션 (`00011_payroll_master.sql`) 및 `sqlc` Repository 구현
- [x] `services/payroll`: 사원별 급여체계 등록, 4대보험/소득세 공제 산출, `finance` 급여비용 복식부기(Dr. 급여 / Cr. 예수금, 보통예금) 자동 기표 연계
- [x] `internal/bridge` 및 `internal/module`: `PayrollBridge` 및 `payrollModule` 등록 (포트 8888)
- [x] LNB `[08] Payroll` 전용 뷰(`view_payroll.html`) 및 REST API 핸들러 연동
- [x] Hermetic E2E 테스트 15단계 시나리오 추가 (< 1ms 유지: 615µs) 및 3단계 파이프라인 검증 통과 (100% PASS, 0 data races)

### [x] 2.9 Phase 8: `l10n` 국가별 세법·회계 로컬라이제이션 엔진 및 한국(`kr`) 패키지 — **[완료]**
- [x] `internal/l10n/l10n.go`: 세무 계산(`TaxEngine`), 사업자등록번호 검증(`BusinessNumberValidator`), 법정 계정과목 템플릿(`ChartOfAccountsProvider`), 급여 공제 규칙(`PayrollRules`) 공통 인터페이스 정의
- [x] `internal/l10n/kr/bno.go`: 대한민국 국세청 표준 10자리 사업자등록번호 가중치(Modulus 10) 제로 알로케이션 유효성 검증기
- [x] `internal/l10n/kr/tax.go`: 대한민국 부가가치세법 10% 과세, 영세율, 면세, 매입세액 불공제 엔진 및 부가세예수금(`2550`)/부가세대급금(`2560`) 자동 분개 룰
- [x] `internal/l10n/kr/coa.go`: 대한민국 기업회계기준(K-GAAP/K-IFRS) 4자리 표준 계정과목 마스터 템플릿 (1001 현금 ~ 8xxx 판관비)
- [x] `internal/l10n/kr/payroll.go`: 4대 보험(국민연금 4.5%, 건강보험 3.545%, 장기요양 12.95%, 고용보험 0.9%) 및 식대 비과세(20만원), 근로소득 간이세액 산출기
- [x] 단위 테스트 작성 및 3단계 파이프라인(빌드 ➔ Hermetic/Race 테스트 ➔ 커밋) 검증 통과 (100% PASS, 0 data races)
- [x] 도큐멘테이션: `doc/FISCAL_LOCALIZATION_AND_KOREA_TAX.ko.md` 상세 명세 작성 (국가별 모듈별 아키텍처, K-GAAP 계정과목 매핑, 부가세 엔진 및 4대보험 급여 공제 산식)

### [x] 2.10 Phase 8.1: `l10n/us` 미국(US) 연방 기준 세무·회계 로컬라이제이션 패키지 — **[완료]**
- [x] `internal/l10n/us/ein.go`: IRS 공식 9자리 EIN(Employer Identification Number) 캠퍼스 프리픽스 유효성 검증기
- [x] `internal/l10n/us/tax.go`: 미국 Sales & Use Tax 엔진 (표준 6.25%, 리셀러 면세, 매입 사용세) 및 분개 라우팅 (`2200 Sales Tax Payable`, `1350 Prepaid Tax`)
- [x] `internal/l10n/us/coa.go`: US-GAAP 4자리 표준 계정과목 마스터 템플릿 (1000 Cash ~ 6300 Office Supplies)
- [x] `internal/l10n/us/payroll.go`: FICA (Social Security 6.2% + Medicare 1.45% = 7.65%) 및 연방/주 소득세 산출기, 대차평형 보증
- [x] `internal/l10n/us/provider.go`: `USProvider` 자동 등록 및 글로벌 레지스트리 룩업 연동
- [x] 단위 테스트 (`ein_test.go`, `tax_test.go`, `coa_test.go`, `payroll_test.go`, `l10n_test.go`) 작성 및 3단계 파이프라인 검증 통과 (100% PASS, 0 data races)
- [x] 도큐멘테이션: `doc/FISCAL_LOCALIZATION_US_TAX.ko.md` 상세 명세 작성

### [x] 2.11 Milestone: 로컬 데몬 라이프사이클 CLI 관리 (`grove start/stop/restart/status`) — **[완료]**
- [x] `cmd/grove/lifecycle.go`: 로컬 개발/데모 편의를 위한 백그라운드 데몬 제어 (`start`, `stop`, `restart`, `status`) 구현
- [x] `cmd/grove/lifecycle_unix.go` & `lifecycle_windows.go`: 크로스 플랫폼 세션 분리(`Setsid`) 및 안전한 프로세스 종료(`SIGTERM` ➔ 10초 Graceful ➔ `SIGKILL`)
- [x] `$XDG_CACHE_HOME/grove/` 아토믹 상태 저장(`grove.pid`) 및 Stale PID 프로세스 교차 검증 자동 치유
- [x] 단위 테스트 (`cmd/grove/lifecycle_test.go`) 작성 및 100% PASS 검증
- [x] 설계 및 운영 문서화: `notes/GROVE_LIFECYCLE_CLI_PLAN.ko.md`, `doc/LOCAL_LIFECYCLE_CLI.ko.md` (로컬 개발 편의 전용 및 프로덕션 Nomad 오케스트레이션 경계 명시)

---

## Phase 3. 벤치마크 편의성 및 런타임 / IPC 튜닝 (Performance & Ops)

### [ ] 3.1 벤치마크 사전 재고 자동 주입 및 진단 보강
- [ ] `grove bench --concurrency` 실행 시 대상 품목(`HERMAN-AERON-B`)의 재고를 사전 검사하고 부족 시 자동 충전하는 옵션 추가
- [ ] 벤치마크 리포트에 Outbox `PENDING` 잔여 건수 직접 진단 로직 보강

### [x] 3.2 DB 커넥션 풀 튜닝 및 고처리량 단일 CTE 핫패스 최적화 (완료: 3,018.0 TPS 달성)
- [x] DB 커넥션 풀 기본값 256으로 확장 (`internal/db/factory.go`, `deploy/docker/docker-compose.yml` `max_connections=512`)
- [x] `InventoryReturningRepository`(`ReserveReturning`, `ReserveWithTxReturning`, `DeductReturning`) 도입으로 중복 `SELECT` 제거 및 재고 선점+수불 기록 단일 CTE 통합
- [x] 고객 여신 캐시(`services/customer`) Write-Through 전환 및 `AdjustBalance` 사전 `Get` 쿼리 제거
- [x] `Order` 및 `Billing` 낙관적 멱등성 체크(`ErrDuplicateKey` 시에만 조회) 및 단일 왕복 CTE(`CreateWithOutbox`, `CreateJournal`) 적용
- [x] 80 워커·100 SKU 부하 벤치마크 실측: **547.7 TPS ➔ 3,018.0 TPS (5.5배 향상)**, 10초간 30,183건 전량 성공(에러 0건), P50 18.08ms, Min 1.65ms, 원장 대차차액 0원 검증 완료

### [ ] 3.3 `shmipc-go` 무복사 공유메모리 및 로컬 IPC 고도화
- [ ] Linux 환경에서 `shmipc-go` 제로카피 공유 메모리 IPC 지속 지원 및 연결 풀링 튜닝 (`--enable-shmipc`, `--transport=shmipc`)
- [ ] Hertz HTTP 서버 UDS/커스텀 리스너(`server.WithListener`) 바인딩 옵션 검토
- [ ] macOS/개발 환경 무중단 자동 UDS 폴백(`transport_fallback.go`) 유지 및 크로스 컴파일 레이스 검증

### [ ] 3.4 대규모 동시성(Concurrency 100~500) 부하 실측 및 극한 TPS 튜닝
- [ ] 초당 10,000 ~ 50,000+ TPS 목표 동시성 부하 스트레스 테스트 실행
- [ ] Outbox 디스패처 병목 진단 및 워커 풀 최적화

### [x] 3.5 LionSQL TDS(1433) 및 T-SQL Stored Procedure 본체 통합 (구현 및 단위/레이스 검증 완료)
> 설계 문서: [`notes/LIONSQL_TDS_INTEGRATION_PLAN.ko.md`](notes/LIONSQL_TDS_INTEGRATION_PLAN.ko.md)
- [x] **Phase 1**: `go-mssqldb` 드라이버 추가(`CGO_ENABLED=0` 유지), `DriverLionSQLTDS` 및 `--driver=lionsql-tds` / `LIONSQL_TDS_DSN` 설정 계층 구현
- [x] **Phase 2**: `internal/db/migrations/lionsql_sp/` 임베디드 T-SQL SP(`sp_ReserveInventory`, `sp_DeductInventory`, `sp_AdjustCustomerBalance`, `sp_CreateOrderWithOutbox`) 멱등 배포기(`internal/db/sp_bootstrap.go`) 구현
- [x] **Phase 3**: `internal/db/repo_lionsql_tds.go` (`tdsRegistry`, `tdsUOW`, `InventoryReturningRepository`) 및 `mssql.Error` 코드 매핑 구현
- [x] **Phase 4 (단위/레이스)**: `internal/db/repo_lionsql_tds_test.go` 작성 및 `CGO_ENABLED=0` 빌드, Hermetic(807.5µs), `go test -v -race ./...` 통과
- [ ] **Phase 4 (실서버 E2E 벤치마크)**: 기동된 LionSQL 1433 인스턴스 대상 `grove migrate`/`seed`/`bench` 실측 비교

---

## Phase 4. v1.0.0 공식 릴리즈 & 프로덕션 패키징 (Production Packaging & Release)

### [ ] 4.1 초경량 프로덕션 Dockerfile 최적화
- [ ] 멀티스테이지 정적 컴파일(`CGO_ENABLED=0`) 기반의 30MB 이하 순수 스크래치 컨테이너 이미지 패키징
- [ ] `/livez`, `/readyz` 헬스체크 프로브 연동

### [ ] 4.2 원클릭 프로덕션 인프라 매니페스트 (`docker-compose.prod.yml`)
- [ ] PostgreSQL 16 + Valkey + NATS JetStream + Grove 통합 단일 명령어 원클릭 배포 스크립트 작성
- [ ] 환경변수 프로덕션 프리셋 템플릿(`.env.prod.example`) 구성

### [ ] 4.3 Nomad HCL 프로덕션 잡 스펙 및 Consul 연동 검증
- [ ] 멀티 데이터센터 Nomad Job HCL 파일 및 트래픽 로드밸런싱 검증
- [ ] 마이크로서비스 모드 무중단 롤링 배포(Rolling Update) 시나리오 점검

### [ ] 4.4 초경량 테넌트 프로비저닝 & 플릿 관리 (`grove fleet`)
- [ ] `1 고객사 = 1 전용 Grove 인스턴스 (Dedicated Instance per Tenant)` 아키텍처: 단일 프로세스 내 멀티테넌시 배제(KISS 및 데이터 누출 원천 차단)
- [ ] `grove fleet new --tenant=<name>`: 고객사별 전용 LionSQL/PostgreSQL DB 자동 프로비저닝, goose DDL 마이그레이션 실행, 전용 포트/소켓 할당, Nomad 잡 디스패치 원클릭 자동화
- [ ] 전용 인스턴스별 리소스(CPU/메모리) 실시간 사용량 및 `/livez` 헬스 상태를 한눈에 관제하는 경량 플릿 매니저 CLI (`grove fleet status`, `grove fleet list`)
- [ ] 전용 인스턴스별 원클릭 원자적 백업 및 롤백 스냅샷 파이프라인 연계 (`grove fleet snapshot --tenant=<name>`)

### [ ] 4.5 v1.0.0 공식 릴리즈 태깅 및 CHANGELOG 마감
- [ ] `CHANGELOG.md` 전면 업데이트 및 SemVer v1.0.0 태그 릴리즈


---

## Phase 5. 대규모 트래픽 확장 백로그 (Future Scale-Out)

### [x] 5.0 품목 분산(100+ SKU) 경량 JSON REST API 고부하 벤치마크 및 1,000+ TPS 검증 (완료)
- [x] `internal/benchmark/load.go`: `LoadConfig` 구조체 도입, `--endpoint=api` (JSON REST `POST /api/orders`) 및 다중 SKU 분산 워커 파이프라인 구현
- [x] `cmd/grove/main.go`: `grove bench` CLI에 `--endpoint`, `--sku-count`, `--customer` 플래그 추가 (기본 100 SKUs 분산)
- [x] 단일 SKU Valkey 분산 락 직렬화 병목 해소: 100개 벤치마크 품목(`bench_prod_000`~`bench_prod_099`) 및 재고 시딩
- [x] 실측 성능 달성: 50 동시 워커, 10초 지속 부하 기준 **1,072.9 TPS** (10,729건 주문 전량 성공, Mean 레이턴시 46.37ms, P50 38.21ms)
- [x] 무결성 100% 검증: 총 분개 라인 72,264건 대차 차액 `diff = 0`, 음수 재고 `0`, DLQ 에러 `0 CLEAN`

### [x] 5.0.1 Hertz Gateway HTTP 응답 동적 Gzip 압축 미들웨어 구현 (완료)
- [x] `gateway/middleware/compress.go`: Hertz 내장 `common/compress` 기반 무의존성 Gzip 미들웨어 구현
- [x] 1KB 임계치 필터링(`MinLength: 1024`): htmx 부분 스왑 및 초소형 API 응답 압축 오버헤드 방지
- [x] 사전 압축 포맷 배제(`ExcludedExtensions`): `.jpg`, `.png`, `.webp`, `.zip` 등 이중 압축 방지
- [x] 실측 검증: 대시보드 HTML 페이로드 26.1KB ➔ 5.3KB (79.6% 대역폭 절감), 초소형 응답(`/livez`, 46B) 비압축 통과 확인

### [ ] 5.1 초고속 핫딜 재고 선점 엔진 (Valkey Lua Atomic `DECRBY`)
- [ ] 단일 품목 극한 경합 시 분산 락 대기 해소를 위한 Valkey Lua 원자적 검사·차감 스크립트 구현 (~10,000 TPS)
- [ ] 선점 성공 분을 비동기 Outbox 큐로 이관하여 RDBMS `inventory` 실원장에 일괄 반영

### [ ] 5.2 초저지연 Outbox 푸시 파이프라인 (PostgreSQL `LISTEN / NOTIFY`)
- [ ] `outbox_events` 삽입 시 `pg_notify('outbox_channel', id)` 트리거 및 `LISTEN` 커넥션 결합으로 폴링 대기 제거

### [ ] 5.3 대규모 원장/주문 파티셔닝 검토
- [ ] `orders` 및 `outbox_events` 테이블의 월별/연도별 Range 파티셔닝 DDL 검토

### [-] 5.4 PocketBase 외부 의존 제거 및 내장 Auth 통합 (Postponed)
- **보류 사유**: GEMINI.md [INVARIANT:PocketBaseIsolatedIdP] 원칙에 따라 인증 DB와 ERP 비즈니스 DB의 물리적 격리를 유지하기 위해 현행 구조 유지.

---

## Phase 6. 차세대 기술 혁신 및 플랫폼 고도화 (Technical Innovations & Advanced Platform)

> 상세 설계 및 전체 10대 혁신안: [`notes/GROVE_TECHNICAL_INNOVATION_PLAN.ko.md`](notes/GROVE_TECHNICAL_INNOVATION_PLAN.ko.md)

### [ ] 6.1 WASM (WebAssembly) 임베디드 샌드박스 플러그인 엔진 (`wazero`)
- [ ] CGO 없는 순수 Go WASM 런타임(`tetratelabs/wazero`) 내장 및 메모리 안전 샌드박스 환경 구축
- [ ] Rust/TinyGo로 컴파일된 `.wasm` 바이너리를 런타임에 동적 로드하여 커스텀 비즈니스 규칙 및 데이터 변환 파이프라인 마이크로초 단위 실행

### [ ] 6.2 PostgreSQL / LionSQL WAL 직접 복제(CDC) 네이티브 스트리밍 엔진 (`pglogrepl`)
- [ ] PostgreSQL 및 LionSQL의 WAL(Write-Ahead Log) 논리적 복제 스트림을 Go 바이너리가 직접 구독
- [ ] Outbox 테이블 주기적 RDBMS 폴링 지연을 완전히 제거하고, 트랜잭션 DB 커밋과 동시에 0ms NATS JetStream 발행 달성

### [ ] 6.3 Apache Arrow & Parquet 임베디드 OLAP 쿼리 가속기 (DuckDB 연동 아키텍처)
- [ ] OLTP 운영 DB 부하 방지를 위해 원장/이벤트 데이터를 로컬/오브젝트 스토리지에 컬럼형 Parquet 포맷으로 비동기 스트리밍 압축 저장
- [ ] 아키텍처 트레이드오프 검토: Grove 측 직접 DuckDB/Parquet 임베디드 vs LionSQL 엔진 레벨 DuckDB/Arrow 직접 연동
- [ ] SIMD 벡터 가속을 통한 대규모 분석/집계 쿼리 수십 밀리초 처리

### [ ] 6.4 로컬 크래시 안전 WAL 및 오프라인-퍼스트(Offline-First) 섀도우 엔진
- [ ] 네트워크 단절 상황에서도 엣지/로컬 노드에서 트랜잭션을 디스크 단일 파일 WAL에 선 커밋하는 오프라인 영속화
- [ ] 중앙 클라우드 네트워크 복구 시 타임스탬프 기반 양방향 무손실 원자적 동기화 및 충돌 해소

### [ ] 6.5 런타임 제로 다운타임 핫 리로드(Hot-Reload) & 동적 피처 플래그 엔진
- [ ] `fsnotify` 및 Consul KV Watch를 결합한 `sync/atomic.Pointer[Config]` 불변 설정 원자적 교체 메커니즘
- [ ] 프로세스 재시작 없이 런타임에 로그 레벨, DB 풀 크기, 서킷 브레이커 임계치, 특정 모듈 활성화 즉시 반영 (0ms 지연)

### [x] 6.6 레거시 숫자 중심 규칙 인용(`Rule N`, `Invariant N`)의 슬러그 마이그레이션 (Code Review / Refactoring 시 점진 적용)
- [ ] 코드 리뷰 및 리팩토링으로 해당 파일을 수정할 때, 주변의 `Rule N` / `Invariant N` 인용을 `[INVARIANT:Slug]` 또는 `[RULE:Slug]`로 함께 교체 (대상: `cmd/grove`, `internal/*`, `gateway/*` Go 주석, `CHANGELOG.md`, `doc/*`, `notes/*`)
- [ ] 과거 번호 체계와 현재 번호가 불일치하는 인용이 많으므로 기계적 치환 금지, 항목별 의미 확인 후 매핑
- [x] 신규 주석 및 문서는 처음부터 슬러그/명칭으로만 인용 (`GEMINI.md`, `GEMINI.ko.md` Rule Reference Policy 반영 완료)

### [x] 6.7 Antigravity & Claude 2중 감사 표준 절차 명문화 (Dual-Agent Cross-Audit Protocol)
- [x] `GEMINI.md` 및 `GEMINI.ko.md`: 2중 감사 프로토콜(비대칭 역할 분담, 이전 전수조사 기준 증분 감사, ERP 5대 감사 체크리스트) 정식 규정 반영
- [x] `notes/DUAL_AGENT_CROSS_AUDIT_PROTOCOL.ko.md`: 표준 운영 매뉴얼 및 diff 추출 명령어/체크리스트 상세 가이드 작성 완료

### [x] 6.8 아키텍처 대전환 ADR-0004 확정: 단일 RDBMS ACID 코어 커널 (Monolith First)
- [x] `notes/ADR_0004_MONOLITH_ACID_CORE_KERNEL.ko.md`: 분산 마이크로서비스/Outbox 환상 탈피 및 단일 RDBMS ACID 코어 커널 전환 확정 문서 작성 완료
- [x] `notes/CORE_KERNEL_TOPOLOGY.ko.md`: 코어 커널(6대 도메인)과 위성 서비스(HRM, Auth) 토폴로지 정의 완료
- [x] `notes/TRANSACTION_AND_DOMAIN_BOUNDARIES.ko.md`: 트랜잭션 경계와 도메인 모듈 경계 분리 가이드 정립 완료

### [x] 6.9 ADR-0004 기반 모듈러 모놀리스 코어 커널 리팩토링
> 계획 상세: [`notes/MODULAR_MONOLITH_REFACTORING_PLAN.ko.md`](notes/MODULAR_MONOLITH_REFACTORING_PLAN.ko.md)
- [x] **Phase 1: 트랜잭션 인프라 구축 (`internal/db`)**: `UnitOfWork` 및 `WithTransaction` 표준 헬퍼 구현 (Postgres/LionSQL/MariaDB/Hermetic 100% 완료)
- [x] **Phase 2: 코어 3대 트랜잭션 파이프라인 전환**:
  - `Order`: `CancelOrderTx` (주문취소 + 재고복원 + 역분개) 단일 트랜잭션화
  - `Procurement`: `ReceiveGoodsTx` (입고증 + 재고증가 + 매입전표) 단일 트랜잭션화
  - `Payroll`: `ApprovePayrollTx` (대장승인 + 급여전표) 단일 트랜잭션화
- [x] **Phase 3: 기준정보 및 수불 완치**:
  - `TransferStockTx` 창고 간 실제 물리 재고 원자적 이동 구현 (결함 `FIX-E-1` 완치)
  - `Customer` 여신 실시간 원자적 통제 결합 (`CreateOrderAtomic`)
- [x] **Phase 4: 분산 인프라 부채 삭제 및 방어 (Radical KISS)**: 내부 도메인 동기화용 중복 컨슈머 바이패스 및 DLQ 에러 루프 원천 차단
- [x] **Phase 5: Hermetic E2E 테스트 및 벤치마크 검증**: `grove test --hermetic` (< 2ms) 100% 패스, `go test -race` 통과, 실측 5,050.4 TPS 달성 및 리포트 확정

### [x] 6.10 전 코드베이스 적대적 제네시스 감사 (Full Codebase Adversarial Genesis Audit)
> 진행 기록: [`notes/FULL_CODEBASE_ADVERSARIAL_AUDIT.ko.md`](notes/FULL_CODEBASE_ADVERSARIAL_AUDIT.ko.md)
- [x] **[Scope A] `services/billing/`** (복식부기 전표, WORM 분개장, 대차평형, AR/AP/경비) - 완료 ([FIX-A-1~4] 도출)
- [x] **[Scope B] `services/payroll/`** (급여 대장 산출, 4대보험 공제, 전표 기표, 급여 승인) - 완료 ([FIX-B-1~5] 도출)
- [x] **[Scope C] `internal/db/migrations/`** (DDL 스키마, WORM 트리거, 감사 컬럼, Postgres/MariaDB 패리티) - 완료 ([FIX-C-1~4] 도출)
- [x] **[Scope D] `services/order/`** (주문 생성, 원자적 Outbox, 취소 Saga) - 완료 ([FIX-D-1~4] 도출)
- [x] **[Scope E] `services/inventory/`** (재고 선점, 실시간 차감, 동시성 락, 복원) - 완료 ([FIX-E-1~5] 도출)
- [x] **[Scope F] `services/procurement/`** (공급사, 발주, 입고 검수, 3-Way Matching) - 완료 ([FIX-F-1~5] 도출)
- [x] **Batch 3 ~ Batch 4 잔여 스코프 순차 감사 (Scope G ~ Scope L)** - 완료 ([FIX-J-1], [FIX-K-1] 완치 포함)

---

## Phase 7. 원점 재평가 기반 전략적 개선 로드맵 (Stage A ~ D)

> 설계 문서: [`notes/GROVE_STRATEGIC_IMPROVEMENT_PLAN.ko.md`](notes/GROVE_STRATEGIC_IMPROVEMENT_PLAN.ko.md)

### [x] 7.1 Phase A: 품질 및 신뢰성 마감 (`v0.5.x` Baseline Hardening) — **[완료]**
- [x] `NewBridge` UOW 미설정 Orchestrator 우회 결함(`[FIX-J-1]`) 및 DLQ 재처리/삭제 캐시 미무효화 결함(`[FIX-K-1]`) 수정
- [x] 라이브 NATS 테스트 가드 적용 및 `go test -race ./...` 전 패키지 100% PASS 달성
- [x] 전 코드베이스 적대적 감사(`Scope G ~ Scope L`) 마무리 및 LionSQL Shadow 패리티 (`total mismatches = 0`) 확인
- [x] 최종 사용자 매뉴얼([`doc/USER_MANUAL.ko.md`](doc/USER_MANUAL.ko.md)) 작성 완료

### [ ] 7.2 Phase B: 실사용 검증(Dogfooding) 및 현업형 UI/UX 다듬기 — **[단기 1순위]**
- [x] 웹 UI 8개 LNB 탭 실사용 전수 점검 및 `docgen`/UX 기능 연결 (`SearchAndKPI`, `GridRecalculate`, 주문/급여명세서/재무제표 PDF 출력, 주문 CSV 내보내기, 품목 CSV Dry-Run 일괄 업로드)
- [ ] 고밀도 입력 화면(다중 행 전표 입력, 재고 실사 등)용 경량 JS(`Alpine.js` 등 `//go:embed`) 부분 도입으로 키보드 내비게이션·즉시 합계 검증 지원
- [ ] 기초 세팅부터 월말 마감까지 브라우저 E2E 시뮬레이션 완주 및 `v0.5.0` 공개 릴리스(`README.md` 매뉴얼/데모 링크) 정비

### [ ] 7.3 Phase C: `JSONB` 기반 동적 확장 계층 (`custom_fields`) 도입 — **[중기 2순위]**
- [ ] `products`, `customers`, `orders`, `journal_entries`, `employees` 등에 `custom_fields JSONB` 확장 컬럼 추가 (MariaDB `JSON` 듀얼 방언 매핑)
- [ ] 엔티티별 커스텀 필드 메타데이터 레지스트리(키, 라벨, 타입, 필수 검증) 구현
- [ ] 재컴파일 없는 `htmx` 동적 폼/테이블 및 Sonic API JSON 자동 바인딩 구현

### [ ] 7.4 Phase D: 타겟 시장 집중 및 차세대 아키텍처 연동 — **[중장기 3순위]**
- [ ] 고경합 커머스/물류/핀테크 백오피스 및 K-ERP 경량 고성능 ERP 특화 규정·자동화 심화
- [x] **7.4.1 한국 근로기준법 기반 HR/노무 3대 자동화** ([`notes/GROVE_KR_LABOR_HR_AUTOMATION_PLAN.ko.md`](notes/GROVE_KR_LABOR_HR_AUTOMATION_PLAN.ko.md))
  - [x] Step 1: `internal/l10n/kr/labor.go` 연차·통상임금/가산수당(주 52h)·퇴직금/퇴직소득세 순수 계산 엔진 및 경계값 단위 테스트
  - [x] Step 2: `00021_kr_labor_hr_automation.sql` 듀얼 마이그레이션(PG/LionSQL/MariaDB) 및 Repository/Hermetic 구현
  - [x] Step 3: `services/hrm` 연차/초과근무 및 `services/payroll` 급여 합산·퇴직금 WORM 원장 기표 연동
  - [x] Step 4: 대시보드 `view_hrm.html` / `view_payroll.html` UI 및 핸들러 연결
  - [x] Step 5: Hermetic E2E, `go test -race ./...`, LionSQL 마이그레이션 및 매뉴얼 동기화
- [x] **7.5 외부 리뷰 기반 무결성·동등성·운영 신뢰성 보강** ([`notes/GROVE_EXTERNAL_REVIEW_REMEDIATION_PLAN.ko.md`](notes/GROVE_EXTERNAL_REVIEW_REMEDIATION_PLAN.ko.md))
  - [x] 사전 완료: `Orchestrator` 에러 삼킴/롤백(`3cce4bd`), `GetInvoiceByOrderID` 직접 조회(`3cce4bd`), `Inventory` `nilerr` 수정 및 `.golangci.yml`/AST 가드(`05d41ed`, `5dafb39`)
  - [x] Phase 1: Read Replica 런타임 장애 감지·Master 자동 폴백 및 쓰기 직후 읽기 일관성 보강
  - [x] Phase 2: Monolith(UOW) vs Microservice(Saga) 실행 모드 최종 결과 동등성 및 부분 장애 보상 테스트
  - [x] Phase 3: `README`/`BENCHMARK` 문서-구현 정합성(`go 1.26.6` 등) 및 3-DB 핵심 불변식 회귀 검증
- [ ] `6.1`~`6.5` 차세대 R&D 연동 (`pglogrepl` WAL CDC, DuckDB/Arrow OLAP, Wasm 플러그인, 무중단 핫 리로드)

---

## Completed Milestones Archive (완료된 작업 이력)

### [x] M1. 코어 아키텍처 & 고성능 엔지니어링 베이스라인 [INVARIANT:HighThroughputBaseline]
- [x] 멀티콜 단일 바이너리(`bin/grove`), 로컬 Direct Ingress(`:8080`), Traefik 선택적 프로필(`--ingress`) 분리
- [x] 단조 증가 ULID(`internal/id`), `CreateWithOutbox` 단일 원자 트랜잭션, Bytedance Sonic SIMD JSON, Uber Zap 구조화 로깅
- [x] `grove doctor` 환경 자가진단 엔진 및 `grove dev seed` / `grove db seed` 멱등 데모 데이터 시더
- [x] 0.5ms 초고속 무인프라 밀폐 E2E 테스트 하네스(`grove test --hermetic`, `make test-hermetic`)

### [x] M2. 엔터프라이즈 트랜잭션 정합성 & 자가 치유 파이프라인
- [x] 분산 Saga 보상 트랜잭션 오케스트레이터: 주문 취소(`POST /api/orders/:id/cancel`), 재고 복원(`RestoreStock`), 회계 역분개(`CreateReversal`)
- [x] 복식부기 회계 원장 절대적 불변성(WORM): `00004_immutable_ledger.sql` DB 트리거 및 `ValidateJournalEntry` 대차평형 강제
- [x] Outbox 다중 인스턴스 동시성 안전성(`FOR UPDATE SKIP LOCKED`), 부분 인덱스(`00003_outbox_partial_index.sql`), 적응형 폴링 및 16-워커 풀(Backlog Drain 30s ➔ 305ms 단축)
- [x] 컨슈머 멱등성(`DeductStock` 주문 ID 기준 중복 차감 방지) 및 3단계 DLQ(`GROVE_EVENTS_DLQ`) 격리·지연 자동 재처리(`AutoReplayer`)·대시보드/CLI/Swagger 통합

### [x] M3. 듀얼 스토리지 패리티, Read Replica & Rueidis L1 CSC 로컬리티
- [x] PostgreSQL 16 & MariaDB 11 듀얼 스토리지 100% 패리티 검증 (`DB_DRIVER=postgres | mariadb`)
- [x] RDBMS CQRS Read Replica 라운드로빈 라우팅 및 Master 자동 Failover (`internal/db`)
- [x] Rueidis Client-Side Caching(CSC) L1 인메모리 로컬리티(~100ns) + `singleflight` 스탬피드 방지 + 대시보드 히트율 메트릭 연동
- [x] OpenTelemetry + Jaeger(`:16686`) 전 계층 분산 추적 연동

---

## Release Baseline & Enterprise Corpus Roadmap (`v0.1.0` -> `v0.3.0`)

### [x] `v0.1.0` Core Architecture Baseline (2026-12-04 완료)
- [x] Native PostgreSQL 16 vs LionSQL PGWire/TDS 3자 벤치마크 및 5,000-SKU 80:20 현실적 혼합 벤치마크 구축 ([`doc/DB_BENCHMARK_GUIDE.ko.md`](doc/DB_BENCHMARK_GUIDE.ko.md))
- [x] PGWire/TDS 통합 충돌 재시도(`pgRouter.retryOnConflict`), 다건 품목 `VALUES` CTE(`buildMultiItemOutboxCTE`), `AtomicOrderExecutor` 구현
- [x] `repo_postgres.go` 도메인별 4파일 분리 및 `ExecutionScope`, `PostingEngine`, `Governance/Audit` 바닥 정비
- [x] `bytedance/sonic v1.15.5` 업그레이드 (Go 1.27 SIMD 폴백 해소), `00012` 대용량 인덱스, ULID 키셋 페이징(`List*ByCursor`) 및 회귀 테스트 보강

### [x] `v0.2.0` Stage 1: SME 유통·물류·재무 완결 코어 (Scenario 01 ~ 10)
- [x] Phase 1 (Scenario 01 ~ 05): 분할 출고/백오더, 여신 차단/부분수금, 반품(RMA)+Credit Note, 3-Way Tolerance 차단, 매입 반품
- [x] Phase 2 (Scenario 06 ~ 10): 창고 이동/실사, 이동평균/FIFO COGS 기표, 월마감 잠금(`Period Close`), 시산표/재무제표 항등식, KR/US 세무 정합성

### [x] `v0.3.0` Stage 2: 엔터프라이즈 풀 스위트 확장 (Scenario 11 ~ 20)
- [x] Phase 3 (Scenario 11 ~ 13, 18): 다단계 BOM/MRP, 작업지시/WIP 원가 대체, 고정자산 감가상각, Lot/FEFO 추적
- [x] Phase 4 (Scenario 14 ~ 16): 다중 통화 환평가, 다법인 내부거래 상계 제거, 부서/계정별 예산 통제
- [x] Phase 5 (Scenario 17, 19, 20): 다단계 전자결재, 직무분리(SoD)/전수 감사 로그, htmx 업무 화면/API 패리티

### [x] `v0.4.0` Stage 3: 엔터프라이즈 운영·대외 연동·고가용성 확장 (Scenario 21 ~ 30)
- [x] Phase 6 (Scenario 21 ~ 25): 표준원가/PPV, 공정 라우팅(CRP), 프로젝트(WBS/POC), 품질검사(QMS), 구독 이연수익
- [x] Phase 7 (Scenario 26 ~ 27): 은행 자동 대사, 전자세금계산서(ASP)/부가세 전자신고
- [x] Phase 8 (Scenario 28 ~ 30): 개인정보 암호화/마스킹, 100만 행 파티셔닝(PG/LionSQL 방언 분리), HA/Chaos 무손실 검증

### [x] `v0.5.0` Stage 4: 실사용자 UX · 문서 출력 · 일괄 입출력 (Scenario 31 ~ 36)
- [x] Phase 9 (Scenario 31 ~ 34): 거래증빙/급여/재무제표 PDF 출력 엔진(`internal/docgen`), CSV Dry-Run 일괄 업로드, Keyset 스트리밍 내보내기(UTF-8 BOM)
- [x] Phase 10 (Scenario 35 ~ 36): htmx 다중 품목 입력 그리드 실시간 계산/검증, 통합 검색·필터 및 경영진 KPI 대시보드
