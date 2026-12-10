# GroveERP 엔터프라이즈 코퍼스 기반 20단계 테스트 확충 계획 (`GROVE_ERP_CORPUS_TEST_EXPANSION_PLAN.ko.md`)

> - **최초 작성일**: 2026-12-04
> - **대상 범위**: [`internal/hermetic/`](../internal/hermetic) 및 도메인별 통합 테스트 기반 **상용 ERP 실무 코퍼스 20단계 (Scenario 01 ~ 20)**
> - **구성 전략**:
>   - **Stage 1 (Scenario 01 ~ 10)**: 중소·중견기업(SME) 유통·물류·재무 완결 코어 (RFP/PoC 핵심 관문 통과 목표)
>   - **Stage 2 (Scenario 11 ~ 20)**: 대기업·제조·다법인 엔터프라이즈 풀 스위트 확장 (제조/자산/연결결산/거버넌스/UI 일체화)
> - **참조 코퍼스**: APQC PCF, Odoo / ERPNext / Apache OFBiz 워크플로우, *The Data Model Resource Book*, [`internal/l10n/`](../internal/l10n)

---

## 1. Stage 1: SME 유통 · 물류 · 재무 완결 코어 (Scenario 01 ~ 10)

| 단계 | 영역 | 시나리오명 | 핵심 검증 불변성 (Assertion) |
| :--- | :--- | :--- | :--- |
| **01** | **O2C** | 분할 출고 및 백오더(Backorder) | 10개 주문 중 6개 1차 출고 시 `reserved_quantity` 4개 유지, 6개분 부분 송장 발행, 상태 `PARTIALLY_FULFILLED` -> 잔여 4개 출고 후 `FULFILLED` |
| **02** | **O2C** | 부분 수금 및 여신 한도 차단(Credit Hold) | 부분 입금 반영 후 여신 한도 초과 신규 주문 시도 시 차단(`ErrCreditLimitExceeded`) 및 미수금 잔액 일치 |
| **03** | **O2C** | 반품(RMA) 및 Credit Note 역분개 | 출고 품목 일부 반품 시 가용 재고 복원 + 마이너스 수정 송장(Credit Note) 발행 + WORM 대차일치 역분개 (`Dr == Cr`) |
| **04** | **P2P** | 3-Way Matching Tolerance 차단 | PO(100) 대비 입고(GRN 95) 시 매입송장 100개 청구하면 허용 오차 초과로 차단(`ErrMatchToleranceExceeded`), 95개분만 승인 |
| **05** | **P2P** | 매입 반품(Vendor Return) 및 AP 상계 | 불량 입고분 공급사 반품 시 창고 재고 차감 및 외상매입금(AP) 차감 역분개 자동 생성 |
| **06** | **Inventory** | 창고 간 재고 이동 및 실사 감모 조정 | `wh_default` -> `wh_busan` 이동(`IN_TRANSIT` -> `RECEIVED`) 시 총재고 불변; 실사(Cycle Count) 감모 시 재고감모손실 자동 분개 |
| **07** | **Costing** | 이동평균/FIFO 원가 및 COGS 기표 | 단가 상이한 2회 입고(1,000원, 1,200원) 후 5개 출고 시 매출원가(`Dr. COGS 5,500 / Cr. Inventory 5,500`) 정확 기표 |
| **08** | **R2R** | 회계 기간 마감(Period Close & Lock) | `CLOSED` 마감 기간 일자로 신규 전표/송장 기표 시도 시 명시적 에러(`ErrPeriodClosed`) 반환 및 차기 기간만 허용 |
| **09** | **R2R** | 시산표 및 재무제표 항등식 검증 | 누적 분개 기반 시산표(`총차변 == 총대변`), 손익계산서(매출 - COGS - 비용), 재무상태표(`자산 == 부채 + 자본 + 당기순이익`) 0 오차 성립 |
| **10** | **L10N** | KR/US 세무 및 수정세금계산서 집계 | [`internal/l10n/kr`](../internal/l10n/kr) 부가세(매출/매입세액)·수정사유코드 및 [`internal/l10n/us`](../internal/l10n/us) 주별 Sales Tax 예수금 분개 일치 |

---

## 2. Stage 2: 대기업 · 제조 · 다법인 풀 스위트 확장 (Scenario 11 ~ 20)

| 단계 | 영역 | 시나리오명 | 핵심 검증 불변성 (Assertion) |
| :--- | :--- | :--- | :--- |
| **11** | **Manufacturing** | 다단계 BOM 전개 및 MRP 자동 발주 | 완제품 수주 시 다단계 BOM(자재/반제품) 소요량 전개 후, 안전재고 미달 원자재에 대해 자동 구매요청(PR)/발주(PO) 생성 |
| **12** | **Manufacturing** | 작업지시(Work Order) 및 WIP 원가 대체 | 원자재 불출(`Dr. WIP / Cr. Raw Material`) -> 공정 완료 입고(`Dr. Finished Goods / Cr. WIP`) 원가 합산 정확성 검증 |
| **13** | **Fixed Assets** | 고정자산 취득 · 월별 감가상각 · 처분 | 자산 취득(Capitalization) -> 정액/정률 월별 감가상각 자동 분개(`Dr. Depreciation / Cr. Accum. Depr.`) -> 매각 시 처분손익 기표 |
| **14** | **Multi-Currency** | 외화 거래 실현/미실현 환차손익 평가 | 외화(USD) 송장 발행 후 결제 시 실현 환차손익(`FX Gain/Loss`) 자동 분개 및 월말 기준환율 재평가(Revaluation) |
| **15** | **Multi-Company** | 다법인 내부거래(Intercompany) 및 연결 상계 | 법인 A(매출) <-> 법인 B(매입) 내부거래 시 쌍방 전표 자동 생성 및 연결 결산 시 내부거래 매출/매입·채권/채무 100% 상계 제거 |
| **16** | **Budgeting** | 부서/계정별 예산 통제 및 초과 차단 | 부서별 예산 편성 후 품의/발주 시 가용 예산 초과 차단(`ErrBudgetExceeded`), 집행 후 예산 대비 실적(Budget vs Actual) 일치 |
| **17** | **Governance** | 다단계 전자결재(Approval Chain) 및 전결 | 금액 구간·조직도 기반 순차 결재(팀장 -> 본부장 -> CFO), 반려 시 원복, 대결/전결 규칙 및 상태 머신 무결성 검증 |
| **18** | **Traceability** | Lot/시리얼 추적 및 FEFO 유통기한 출고 | 동일 SKU 다중 Lot 입고 시 유통기한 임박순(FEFO) 자동 할당 및 특정 Lot 리콜(Recall) 역추적(입고->출고 고객) 검증 |
| **19** | **Compliance** | 직무분리(SoD) 및 전수 감사 로그(Audit Trail) | 기안자 == 승인자 동일인 결재 차단(`ErrSoDViolation`), 중요 마스터/전표 변경의 Who/When/Before/After 불변 감사 로그 기록 |
| **20** | **UI / API Parity** | htmx 업무 화면 · RBAC · 멱등성 통합 검증 | 주문/발주/결산/재고 핵심 화면 htmx partial 렌더링, 역할별(RBAC) 접근 제어 및 `Idempotency-Key` 중복 요청 방어 E2E 검증 |

---

## 2-B. Stage 3: 엔터프라이즈 운영 · 대외 연동 · 고가용성 확장 (Scenario 21 ~ 30)

| 단계 | 영역 | 시나리오명 | 핵심 검증 불변성 (Assertion) |
| :--- | :--- | :--- | :--- |
| **21** | **Costing** | 표준원가(Standard Cost) 및 원가 차이 분석 | 표준원가 vs 실제원가 비교 후 가격차이(PPV)·수량차이 자동 산출 및 원가차이 계정 배부 분개 |
| **22** | **Manufacturing** | 공정 라우팅(Routing) 및 설비 능력 계획(CRP) | 작업지시별 공정 순서·표준 공수(Cycle Time) 반영, 작업장(Work Center) 일일 가동 한도 초과 스케줄링 차단 |
| **23** | **Project / WBS** | 프로젝트 회계(WBS) 및 진행률(POC) 매출 인식 | 프로젝트(WBS) 단위 원가/예산 집계 및 투입 원가 기준 진행률(POC) 자동 매출/미청구공사 기표 |
| **24** | **Quality (QMS)** | 입하/공정/출하 품질검사(IQC/OQC) 및 격리 | 입고 시 `QUARANTINE` 분리(가용재고 합산 제외), 합격 시 `AVAILABLE` 전환, 불합격 시 반품/폐기 분개 연계 |
| **25** | **Recurring Billing** | 구독·정기계약 청구 및 선수수익(Deferred) 이연 | 연간 계약 일시 수금 시 선수수익(부채) 계상 후, 매월 결산 시 1/12씩 매출 계정으로 자동 이연 인식 |
| **26** | **Treasury** | 은행 거래내역 자동 대사(Bank Reconciliation) | 입출금 거래내역과 AR/AP 전표 자동 매칭(완전/부분/미확인), 은행 수수료 자동 기표 및 장부-잔액 0 오차 대사 |
| **27** | **External Tax** | 전자세금계산서(ASP) 연동 및 부가세 신고 포맷 | 국세청 수정세금계산서·부가세 합계표 전자신고 포맷 생성, 외부 ASP 전송 실패 시 Outbox/DLQ 재시도 및 상태 동기화 |
| **28** | **Privacy / Security** | 민감정보 필드 암호화·마스킹 및 파기 정책 | 개인정보보호법 대상 컬럼(계좌·식별번호) AES-GCM 암호화 저장, RBAC 권한별 마스킹 출력, 보존연한 만료 데이터 익명화 |
| **29** | **Scale / Partition** | 대용량 원장 파티셔닝 및 100만 행 회귀 게이트 | `journal_lines`·`inventory_transactions` 기간 파티셔닝 적용(PG/LionSQL 각 방언별 파티셔닝 DDL 분리 적용) 및 100만+ 행 환경에서 키셋 페이징/시산표 쿼리 지연 예산 준수 |
| **30** | **HA / Chaos** | 장애 주입(Failover · NATS 단절) 무손실 복구 | DB Read Replica 장애 시 Master 자동 전환, NATS 단절 중 Outbox 적재 후 재연결 시 유실/중복 0건(`0 duplicate`, `0 lost`) 검증 |

---

## 2-C. Stage 4: 실사용자 UX · 문서 출력 · 일괄 입출력 (`v0.5.0`, Scenario 31 ~ 36)

| 단계 | 영역 | 시나리오명 | 핵심 검증 불변성 (Assertion) |
| :--- | :--- | :--- | :--- |
| **31** | **Document PDF** | 거래증빙 PDF 생성 (한글 폰트·사업자/직인) | 견적서·주문서·거래명세서·발주서·송장 PDF 렌더링 시 품목 합계/세액/공급가액 0 오차 및 유효한 PDF 바이트 스트림 출력 |
| **32** | **Finance/HR PDF** | 급여명세서 · 재무제표 인쇄용 PDF 출력 | 급여명세서(4대보험/원천세 항목 일치) 및 시산표·손익계산서·재무상태표 인쇄용 PDF/HTML 리포트 대차 일치 검증 |
| **33** | **Bulk Import** | 엑셀/CSV 마스터·전표 일괄 업로드 | 품목·거래처·기초재고·분개 일괄 업로드 시 사전 Dry-Run 검증, 오류 행(줄 번호/사유) 리포트 반환 및 부분 커밋 방지(원자성) |
| **34** | **Bulk Export** | 대용량 원장·수불부 스트리밍 XLSX/CSV 내보내기 | Keyset 커서(`List*ByCursor`) 기반 스트리밍 다운로드로 대용량 조회 시 메모리 상한 준수 및 UTF-8 BOM(엑셀 한글 깨짐 방지) 포함 |
| **35** | **Grid UX (htmx)** | 다중 품목 입력 그리드 & 실시간 합계 검증 | `html/template` + `htmx` 기반 동적 품목 행 추가/삭제, 단가·수량·세액 실시간 재계산 및 검증 실패 시 입력값 보존 |
| **36** | **Search & KPI** | 통합 검색 · 저장 필터 · 경영진 KPI 대시보드 | 전표/품목/거래처 통합 검색, 기간/상태 필터, 매출·현금흐름·미수/미지급·안전재고 KPI 집계 정확성 검증 |

---

## 3. 전체 구현 로드맵 (10 Phases)

1. **Phase 1 (Scenario 01 ~ 05)**: O2C / P2P 실무 예외 흐름 완성 (분할 출고, 여신 차단, RMA, 3-Way Tolerance, 매입 반품)
2. **Phase 2 (Scenario 06 ~ 10)**: 물류 이동/원가(COGS), 월마감/재무제표(R2R) 및 KR/US 세무 정합성 완성 -> **Stage 1 (`v0.2.0`) 완결**
3. **Phase 3 (Scenario 11 ~ 13, 18)**: 제조(BOM/MRP/Work Order/WIP), 고정자산 감가상각 및 Lot/FEFO 추적 확장
4. **Phase 4 (Scenario 14 ~ 16)**: 다중 통화 환평가, 다법인 연결 상계 및 예산 통제 확장
5. **Phase 5 (Scenario 17, 19, 20)**: 다단계 전자결재, 직무분리(SoD)/감사 로그 및 htmx UI/API 패리티 완성 -> **Stage 2 (`v0.3.0`) 완결**
6. **Phase 6 (Scenario 21 ~ 25)**: 표준원가 차이, 공정 라우팅(CRP), 프로젝트(WBS), 품질검사(QMS), 구독 이연수익 확장
7. **Phase 7 (Scenario 26 ~ 27)**: 은행 자동 대사 및 국세청 전자세금계산서(ASP)/부가세 전자신고 연동
8. **Phase 8 (Scenario 28 ~ 30)**: 개인정보 암호화/마스킹, 100만 행 파티셔닝 성능 게이트 및 HA/Chaos 무손실 검증 -> **Stage 3 (`v0.4.0`) 완결**
9. **Phase 9 (Scenario 31 ~ 34)**: 거래증빙/급여/재무제표 PDF 출력 엔진 및 대용량 XLSX/CSV 일괄 입출력 구현
10. **Phase 10 (Scenario 35 ~ 36)**: htmx 다중 품목 그리드 UX, 통합 검색/필터 및 경영진 KPI 대시보드 완성 -> **Stage 4 (`v0.5.0`) 완결**

---

## 4. 완료 기준 (Definition of Done)

- [ ] **시나리오별 단위 테스트(Unit Test) 필수 작성**: 모든 신규 도메인 규칙·예외 코드(`ErrCreditLimitExceeded`, `ErrMatchToleranceExceeded`, `ErrPeriodClosed`, `ErrBudgetExceeded`, `ErrSoDViolation`, 원가/세액 경계값, 상태 머신 금지 전이)에 대해 독립 단위 테스트 완비 (정상 경로만 테스트 금지)
- [ ] **회귀 테스트(Regression Test) 및 스키마 패리티**: 신규 DDL/쿼리마다 PostgreSQL·MariaDB `+goose Up/Down` 대칭 검증, `sqlc` 재생성 검증 및 `TestMigrationsParityAndAuditColumnsRegression` 계승
- [ ] Stage 1 (Scenario 01 ~ 10) 및 Stage 2 (Scenario 11 ~ 20) Hermetic 스위트 100% PASS (`< 10 ms` 실행 목표)
- [ ] `go build -buildvcs=false -o bin/grove ./cmd/grove && go test -race ./...` 0 data races PASS
- [ ] 모든 회계 이벤트(역분개, COGS, 감가상각, 환평가, 연결 상계 포함)의 WORM 불변성 및 `Dr == Cr` 대차평형 0 오차
- [ ] 각 Phase 완료 시 `doc/HERMETIC_TESTING_GUIDE.ko.md` 및 `TODO.md` 동기화

---

## 5. 릴리즈 태그 계획 (Release & Tagging Roadmap)

| 예정 태그 | 달성 기준 (Milestone Gate) | 핵심 산출물 |
| :--- | :--- | :--- |
| **`v0.1.0`** | 아키텍처 바닥 정비 및 단위/회귀 테스트 보강 완료 *(현재)* | Postgres 최적화 트랜잭션 코어, Dual-DB 벤치마크 검증, `ExecutionScope` · `PostingEngine` · `Governance` 바닥 뼈대 |
| **`v0.2.0`** | **Stage 1 (Scenario 01 ~ 10)** 전수 구현 및 검증 완료 | SME 유통·물류·재무 완결 코어 (분할출고, RMA, 3-Way Tolerance, COGS 원가, 월마감, 재무제표, KR/US 세무) |
| **`v0.3.0`** | **Stage 2 (Scenario 11 ~ 20)** 전수 구현 및 검증 완료 | 엔터프라이즈 풀 스위트 (BOM/MRP/WIP 제조, 고정자산 감가상각, 외화 환평가, 다법인 연결 상계, 예산 통제, 다단계 결재/SoD/UI) |
| **`v0.4.0`** | **Stage 3 (Scenario 21 ~ 30)** 전수 구현 및 검증 완료 | 심화 원가·품질·프로젝트·금융대사·국세청 연동·개인정보 암호화·100만 행 파티셔닝·HA/Chaos 무손실 RC |
| **`v0.5.0`** | **Stage 4 (Scenario 31 ~ 36)** 전수 구현 및 검증 완료 | 실사용자 UX (PDF 거래증빙/급여/재무제표 출력, XLSX/CSV 일괄 입출력, 다중 그리드 UX, 통합 검색/KPI) |
| **`v1.0.0`** | 운영·배포 하드닝 및 최종 상용 검증 완료 | 프로덕션 릴리즈 (고가용성/모니터링/마이그레이션/보안 최종 게이트 통과) |

---

## 6. 성능 보존 구현 가이드라인 (Performance Guardrails for `v0.2.0` & `v0.3.0`)

`v0.2.0`과 `v0.3.0` 컨텐츠를 구현하는 동안에도 `v0.1.0`에서 검증된 고성능(Native PG 16 기준 5K-SKU 80:20 `17K~54K TPS`, HTTP API `5,050 TPS`)을 유지하기 위해 다음 5가지 규율을 준수합니다:

1. **저빈도/배치 연산의 핫패스 분리**:
   - 월마감(`Period Close`), 감가상각, 다법인 연결 상계, 재무제표 집계, MRP 소요량 전개 등은 실시간 주문·재고 핫패스가 아닌 전용 배치/관리 트랜잭션으로 분리합니다.
2. **메타데이터 검증의 L1 메모리 조회 (`~100ns`)**:
   - 회계기간 잠금 여부(`PeriodLock`), 기준환율, KR/US 세율, 결재 규칙, RBAC 권한은 `Rueidis L1 CSC`로 캐싱하여 핫패스에 동기 `SELECT` 왕복을 추가하지 않습니다.
3. **주문/출고 핫패스 내 무거운 동기 부가 쓰기 금지**:
   - 대용량 `Before/After JSON diff` 감사 로그 적재, COGS 사후 정산, 집계 테이블 갱신은 핵심 원장 커밋 후 Outbox/비동기 파이프라인으로 분리합니다.
4. **집합 연산 1-Roundtrip 원칙 (`N+1` 루프 금지)**:
   - 다건 품목, 다중 Lot/FEFO 할당, 다단계 BOM 전개는 루프 단건 쿼리 대신 `VALUES (...)` 또는 `ANY($1)` 기반 집합 쿼리 1회 왕복으로 처리합니다.
   - 예산 잔액/Lot 차감 등 경합 행은 `UPDATE ... WHERE remaining >= qty RETURNING *` 단일 조건부 갱신으로 락 점유 시간을 최소화합니다.
5. **Phase별 벤치마크 회귀 게이트**:
   - 각 Phase 완료 시 `TestLiveRealisticERP3WayCompare` / `TestLive3WayCompare` (및 `grove bench`)를 재실행하여 기존 대비 처리량 저하 여부를 함께 검증합니다.
