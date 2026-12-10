# GroveERP 원점 재평가 및 전략적 개선 계획 (`GROVE_STRATEGIC_IMPROVEMENT_PLAN.ko.md`)

> - **최초 작성일**: 2026-12-10
> - **문서 성격**: 아키텍처·제품 원점 재평가 및 중장기 개선 실행 계획
> - **기준 상태**: `v0.5.0` 완료 및 `Scope G~L` 품질·신뢰성 마감 반영 (`6c3b8fb`)
> - **관련 문서**: [`TODO.md`](../TODO.md), [`ROADMAP.md`](../ROADMAP.md), [`doc/USER_MANUAL.ko.md`](../doc/USER_MANUAL.ko.md)

---

## 1. 원점 재평가: 현재 GroveERP의 강점과 한계

### 1.1. 장점 (Strengths)
1. **압도적인 코어 성능과 서버 밀도**
   - Go 단일 바이너리(`bin/grove`) + `sqlc`(Zero ORM) + 1-Roundtrip Writable CTE + Rueidis L1 CSC(`~100ns`) + Sonic SIMD JSON + Netpoll(Hertz/Kitex) 조합으로 Python/Java 기반 기존 오픈소스 ERP(Odoo, ERPNext, iDempiere) 대비 동시성·지연시간·메모리 효율이 월등함.
   - Scale-up 서버 1대로 감당 가능한 트랜잭션 및 동시 사용자 밀도가 높아 인프라·운영 비용 절감 효과가 큼.
2. **모놀리스 단순성과 마이크로서비스 확장성의 양립 (`Hybrid Bridge`)**
   - 단일 `go.mod` 모노레포에서 `--mode=monolith`(0ms 인메모리)와 `--mode=microservice`(Kitex Netpoll RPC)를 비즈니스 로직 변경 없이 전환 가능.
3. **엄격한 회계·데이터 정합성 설계**
   - WORM 복식부기 원장(`PostingEngine` / `Governance`), Period Lock, SoD, Transactional Outbox + Saga 보상 + 3단계 DLQ/AutoReplayer, PostgreSQL/LionSQL/MariaDB 멀티 방언 지원 등 코어 트랜잭션 무결성 장치가 바닥부터 내장됨.
4. **배포 및 검증 파이프라인의 민첩성**
   - `//go:embed` 기반 DB 마이그레이션(goose)과 Buildless 웹 UI(`html/template` + `htmx`)를 단일 바이너리에 내장해 Node.js/Webpack 빌드 의존성이 없음.
   - `grove test --hermetic`으로 외부 Docker/DB 없이 15단계 E2E·Saga·DLQ를 약 1ms 내외로 검증 가능.

### 1.2. 단점 및 리스크 (Weaknesses & Risks)
1. **정적 컴파일 + `sqlc` 구조의 커스터마이징 유연성 한계**
   - 고객사마다 다른 커스텀 필드, 승인선, 예외 규칙을 런타임에 재컴파일 없이 추가·변경하기가 Odoo/ERPNext 같은 동적 메타데이터 기반 ERP 대비 구조적으로 어려움.
2. **고밀도 실무 UI에서의 순수 `htmx` 한계**
   - 상태 조회와 단순 CRUD는 빠르지만, 경리/물류 실무자가 매일 다루는 **엑셀형 다중 행 전표 입력 그리드, 키보드 단축키 내비게이션, 실시간 차/대변 합계 검증, 복잡한 검색·필터·일괄 처리** 화면에서는 순수 서버 렌더링만으로는 조작감이 떨어질 위험이 있음.
3. **현업 밀착형 로컬라이제이션 및 실무 디테일 보강 필요**
   - 코어 백본과 도메인 모듈은 갖추어졌으나, 실제 기업 도입을 결정짓는 **한국형 세무/노무 실무 디테일**(전자세금계산서 실제 연동, 연말정산/퇴직금/연차 정산 자동화, 은행/홈택스 스크래핑, 업종별 특화 기능)은 지속적인 실무 검증과 보강이 필요함.
4. **멀티 DB 방언 유지 비용**
   - PostgreSQL, LionSQL(PGWire/TDS), MariaDB를 동시에 지원하면서 1-Roundtrip CTE와 Shadow 패리티를 유지해야 하므로 SQL 확장 시 검증 비용이 수반됨.
5. **개발자 콘솔 중심의 현재 대시보드 UX**
   - 현재 웹 UI는 시스템 관제·DLQ·기본 CRUD 중심의 운영 콘솔 성격이 강해, 비개발자 현업 담당자를 위한 검색·페이지네이션·에러 안내·빈 상태(Empty State) UX를 다듬을 여지가 큼.

---

## 2. 단계별 개선 실행 계획 (Actionable Plan)

### Phase A. 품질 및 신뢰성 마감 (완료: 2026-12-10)
- [x] **테스트 결정성 확보**: `NewBridge`의 `UOW == nil` Orchestrator 우회 결함(`[FIX-J-1]`) 및 DLQ 재처리/삭제 캐시 미무효화 결함(`[FIX-K-1]`) 수정, 라이브 NATS 테스트 가드 적용으로 `go test -race ./...` 100% PASS 달성.
- [x] **전 코드베이스 적대적 감사 마무리 (`TODO 6.10`)**: `Scope G ~ Scope L` 감사 완료 및 기록.
- [x] **LionSQL 패리티 검증**: `TestLivePhase1~8LionSQLCompat` 전체 통과 및 `TestLiveShadowParityPG16VsLionSQL` `total mismatches = 0` 확인.
- [x] **최종 사용자 매뉴얼 작성**: `doc/USER_MANUAL.ko.md` 작성 완료.

---

### Phase B. 실사용 검증(Dogfooding) 및 현업형 UI/UX 다듬기 (단기 - 1순위)
1. **웹 UI 전 탭 실사용 점검 및 갭 해소**
   - 8개 LNB 탭(`Overview` ~ `Payroll`)을 브라우저에서 직접 조작하며 `v0.2.0 ~ v0.5.0` 신규 기능(승인 워크플로우, 마감/Period Lock, PDF 출력, 엑셀 일괄 업/다운로드 등)의 화면 노출·동선 누락 여부를 전수 점검.
   - 검색, 필터링, 페이지네이션, 비동기 장애/미연결 안내, 한국어/영어 i18n 일관성 보완.
2. **고밀도 입력 화면의 하이브리드 JS 보강 (Buildless 원칙 유지)**
   - Node.js/React 빌드 체인은 계속 배제하되, 다중 행 전표 입력 및 재고 실사 등 고밀도 화면에 한해 경량 단일 JS(`Alpine.js` 등)를 `//go:embed`로 부분 도입하여 키보드 내비게이션과 즉시 합계 검증 지원.
3. **가상 기업 월말 마감 시뮬레이션 및 공개 릴리스 준비**
   - 기초 세팅 -> 발주/입고 -> 수주/출고 -> 수금/지급 -> 경비 -> 급여 정산 -> 월 마감까지 브라우저 화면만으로 E2E 시뮬레이션 수행.
   - `README.md`에 `doc/USER_MANUAL.ko.md` 및 원커맨드 데모 실행 방법 연결 후 공개 릴리스(`v0.5.0`) 정비.

---

### Phase C. `JSONB` 기반 동적 확장 계층 (`custom_fields`) 도입 (중기 - 2순위)
> PostgreSQL 및 LionSQL 엔진은 이미 `JSONB` 타입을 지원하므로(`00001_init_schema.sql`의 `outbox_events.payload`), 애플리케이션 및 도메인 스키마 레이어의 확장 구조를 구축함.

1. **도메인 마스터/전표 확장 컬럼 추가**
   - `products`, `customers`, `orders`, `journal_entries`, `employees` 등에 `custom_fields JSONB NOT NULL DEFAULT '{}'` 추가 (MariaDB는 `JSON` 타입으로 듀얼 방언 매핑).
2. **커스텀 필드 메타데이터 레지스트리**
   - 엔티티별 동적 필드 정의(필드 키, 라벨, 데이터 타입 `text/number/date/select`, 필수 여부) 저장 및 입력 검증 규칙 구현.
3. **동적 폼/목록/API 자동 바인딩**
   - Go 코드 재컴파일 없이 `htmx` 등록/수정 폼과 상세 테이블, Sonic API JSON 입출력에 커스텀 필드를 동적으로 렌더링·저장.

---

### Phase D. 타겟 시장 집중 및 차세대 아키텍처 고도화 (중장기 - 3순위)
1. **초기 시장 포지셔닝 명확화**
   - 범용 ERP 전면전 대신 **고경합 재고·정산·대량 주문 처리가 병목인 커머스/물류/핀테크 백오피스** 및 **한국형 중소·중견 기업용 경량 고성능 ERP**에 집중하여 실무 규정과 자동화 깊이를 우선 확보.
2. **차세대 기술 로드맵 연동 (`TODO 6.1 ~ 6.5`)**
   - `pglogrepl` 기반 WAL 직접 복제(CDC)로 Outbox 폴링 지연 제거.
   - Apache Arrow / Parquet + DuckDB 기반 OLAP 분석 가속기로 대량 원장·손익 집계 분리.
   - Wasm 런타임 플러그인 및 무중단 핫 리로드(`sync/atomic.Pointer[Config]`) 도입.

---

## 3. 단계별 완료 기준 (Exit Criteria)
- **Phase B 완료 기준**: 브라우저만으로 기초 세팅부터 월 마감·PDF/엑셀 입출력까지 막힘없이 1사이클 완주 가능, `go test -race ./...` 및 `grove test --hermetic` 100% PASS 유지.
- **Phase C 완료 기준**: 고객사 커스텀 필드 3종 추가 시 재컴파일 없이 웹 UI 입력·조회·API 저장 및 PG16/LionSQL/MariaDB 3중 방언 패리티 100% 통과.
