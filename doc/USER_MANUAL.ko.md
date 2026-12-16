# GroveERP 사용자 매뉴얼 (`USER_MANUAL.ko.md`)

> - **최초 작성일**: 2026-12-10
> - **대상 버전**: GroveERP v0.4.x
> - **접속 주소**: `http://localhost:8080/dashboard` (기본 로컬 실행 기준)
> - **관련 문서**: [`doc/PRACTICAL_USAGE_GUIDE.ko.md`](PRACTICAL_USAGE_GUIDE.ko.md), [`doc/LOCAL_LIFECYCLE_CLI.ko.md`](LOCAL_LIFECYCLE_CLI.ko.md), [`doc/API_REFERENCE.md`](API_REFERENCE.md)

---

## 1. 개요

GroveERP는 단일 실행 파일(`bin/grove`)로 구동되는 Go 기반 고성능 ERP 플랫폼입니다. 별도의 프론트엔드 빌드 없이 내장된 웹 대시보드(`html/template` + `htmx`)를 통해 **영업/고객(CRM), 물류/재고(Logistics), 구매(Procurement), 재무/회계(Finance), 인사/근태(HRM), 급여(Payroll), 이벤트/장애 복구(Events & DLQ)** 업무를 처리할 수 있습니다.

이 문서는 실제 현업 담당자와 운영자가 웹 대시보드 화면을 보며 초기 세팅부터 일일 업무 처리까지 바로 따라 할 수 있도록 작성된 **화면 중심 사용자 매뉴얼**입니다.

---

## 2. 서버 실행 및 접속 방법

### 2.1. 로컬 서버 제어 (`bin/grove` CLI)
터미널에서 프로젝트 루트(`/Users/maro/Projects/grove`)로 이동해 다음 명령으로 서버를 켜고 끌 수 있습니다.

| 명령 | 설명 |
| :--- | :--- |
| `./bin/grove start` | 백그라운드 데몬으로 GroveERP 서버 시작 |
| `./bin/grove stop` | 실행 중인 GroveERP 서버 중지 |
| `./bin/grove restart` | 서버 재시작 |
| `./bin/grove status` | 현재 서버 실행 여부, PID, 포트 상태 확인 |
| `./bin/grove doctor` | DB, 캐시, NATS, 포트 등 9개 항목 자가 진단 |

### 2.2. 주요 웹 접속 URL

| 경로 | 용도 |
| :--- | :--- |
| `http://localhost:8080/` 또는 `/dashboard` | GroveERP 메인 웹 대시보드 |
| `http://localhost:8080/swagger` | OpenAPI 3.0 / Swagger API 대화형 문서 |
| `http://localhost:16686` | Jaeger 분산 추적(APM) UI (트레이서 활성화 시) |
| `http://localhost:8080/livez`, `/readyz` | 서버 생존 및 준비 상태 헬스 체크 |

---

## 3. 대시보드 화면 구조

웹 대시보드에 접속하면 크게 **상단 배너(Top Banner)**, **좌측 메뉴(LNB)**, **중앙 작업 영역(Workspace)** 세 부분으로 구성됩니다.

### 3.1. 상단 배너 (Top Banner)
- **로고 (`[GROVE-ERP]`)**: 클릭 시 공식 사이트(`groveerp.com`)로 이동합니다.
- **시스템 상태 배지**:
  - `Mode`: 현재 실행 모드 (`monolith` 또는 `microservice`)
  - `Arch`: `Hybrid Bridge (0ms/RPC)`
  - `Build`: `Pure HTML + htmx`
  - **DLQ 배지**: Dead Letter Queue에 격리된 실패 메시지 건수 표시
  - `[SYNCING...]`: 5초 주기 자동 갱신 또는 요청 처리 중일 때 표시되는 동기화 인디케이터
- **인증 영역 (`auth-bar`)**:
  - 비로그인 시 `[LOGIN]` 버튼이 표시되며, 클릭하면 로그인 모달 창이 열립니다.
  - 로그인 시 현재 계정 정보와 `[LOGOUT]` 버튼이 표시됩니다.
- **유틸리티 버튼**:
  - `[JAEGER :16686]`: 새 탭에서 Jaeger 트레이싱 UI 열기
  - `[SWAGGER API]`: 새 탭에서 Swagger API 문서 열기
  - `[THEME: DARK]` / `[THEME: LIGHT]`: 다크 테마와 라이트 테마 즉시 전환 (브라우저 `localStorage`에 저장)
  - `[LANG: KO]` / `[LANG: EN]`: 한국어(`ko`) / 영어(`en`) UI 언어 전환

### 3.2. 좌측 내비게이션 바 (LNB) 및 로컬 상태 박스
좌측 `[NAVIGATION]` 패널에서 8개 업무 탭을 전환할 수 있습니다. 탭을 클릭하면 전체 페이지를 새로고침하지 않고 중앙 작업 영역(`#workspace`)만 즉시 교체됩니다.

1. `[01] Overview` - 시스템 전체 현황 및 주요 KPI
2. `[02] CRM & B2B` - B2B 거래처 마스터 및 여신 한도 관리
3. `[03] Logistics` - 품목 카탈로그 및 다중 창고 재고/보충
4. `[04] Finance` - 계정과목(COA), 수금(AR), 지급(AP), 경비 청구, 복식부기 원장
5. `[05] HRM & Org` - 부서 조직도, 임직원 마스터, 일일 근태 기록
6. `[06] Events & DLQ` - 주문 백본 실행, Dead Letter Queue 재처리, 실시간 알림 피드
7. `[07] Procurement & PO` - 공급사(Vendor) 마스터, 구매발주(PO), 3-Way Matching
8. `[08] Payroll & Salary` - 급여 구조 마스터, 월별 급여 배치, 명세서 공제 내역

좌측 하단 `[LOCALITY]` 박스에서는 현재 연결된 DB 엔진(`Engine`), IPC 전송 방식(`IPC`), L1 클라이언트 캐시 적중률(`L1 CSC`)을 상시 확인할 수 있습니다.

---

## 4. 로그인 및 초기 도입 순서 (Day-1 세팅)

### 4.1. 로그인 방법
1. 상단 배너의 `[LOGIN]` 버튼을 클릭합니다.
2. 이메일(`Email`)과 비밀번호(`Password`)를 입력하고 로그인합니다.
3. API를 직접 호출해야 하는 경우 `/api/auth/token` 또는 `/api/auth/login` 엔드포인트로 JWT 토큰을 발급받을 수 있습니다.
4. `POST /api/events/dlq/:id/replay` 등 일부 운영 API는 관리자/운영자(`operator`) 권한이 필요합니다.

### 4.2. 신규 도입 시 권장 등록 순서
데이터 간 참조 관계(거래처 ID, 품목 ID, 직원 ID 등)가 있으므로 처음 시스템을 세팅할 때는 아래 순서대로 기초 데이터를 등록하는 것이 좋습니다.

1. **`[05] HRM & Org`**: 부서 생성 -> 임직원 등록
2. **`[04] Finance`**: 기본 계정과목(COA) 확인 및 추가 계정 등록
3. **`[03] Logistics`**: 취급 품목(SKU, 품목명, 단가) 등록
4. **`[02] CRM & B2B`**: 매출처(B2B 고객) 및 여신 한도 등록
5. **`[07] Procurement & PO`**: 매입처(공급사) 등록 -> 발주/입고로 기초 재고 확보 (또는 `[03] Logistics`에서 재고 보충)

---

## 5. 메뉴별 상세 사용법

### 5.1. `[01] Overview` (종합 현황)
시스템 가동 상태와 핵심 비즈니스 수치를 한눈에 확인하는 초기 화면입니다.

- **`[SYS.01] Platform Operational Topology & Metrics`**:
  - 5초마다 자동 갱신(`every 5s`)되며 DB 드라이버, 캐시 상태, 메시지 버스 연결 상태를 표시합니다.
- **`[KPI.01] Real-Time Enterprise Metrics`**:
  - **Active Products**: 등록된 품목 수
  - **Total Orders**: 처리된 총 주문 건수
  - **B2B Customers**: 활성 B2B 거래처 수
  - **Dead Letter Queue**: 처리 실패 후 격리된 메시지 수 (0건이면 정상 녹색, 1건 이상이면 위험 적색 표시)
- **`[KPI.02] Unified Order Search & Executive KPI`**:
  - 주문/고객 ID 검색(`q`), 상태 필터(`PENDING`, `CONFIRMED`, `CANCELLED`)로 매칭 건수, 매출 합계, 안전재고 경보 수, 미수금 총액을 실시간 집계합니다.
  - 상단 `[Export Orders CSV]` 버튼을 누르면 전체 주문 내역을 CSV 파일(`grove-orders.csv`)로 즉시 다운로드합니다.
- **`[ARCH.02] Cloud-Native Stack Health`**:
  - Gateway(Hertz), RPC Mesh(Kitex), Database SSOT, Distributed Lock(Valkey + Rueidis), Event Bus(NATS JetStream) 구성 요약 확인.

---

### 5.2. `[02] CRM & B2B` (거래처 및 여신 관리)
B2B 고객사를 등록하고 외상 거래 한도(Credit Limit)와 결제 조건을 관리합니다.

- **거래처 등록 폼 (`[CRM.01]`)**:
  - `Company / Partner Name` (필수): 거래처명 (예: `Acme Corporation`)
  - `Tax ID` (필수): 사업자등록번호 (예: `123-45-67890`)
  - `Tier`: 거래처 등급 (`STANDARD`, `VIP`, `ENTERPRISE`)
  - `Credit Limit (KRW)` (필수): 여신 한도 금액 (원, 기본값 `10000000`)
  - `Payment Terms`: 결제 조건 (`NET30`, `NET60`, `COD`)
  - **`Register Customer`** 버튼을 누르면 즉시 하단 거래처 목록 테이블에 추가됩니다.
- **자동 갱신**: 거래처 목록은 5초마다 갱신되며, 주문 체결(여신 사용) 및 수금(미수금 차감) 결과가 반영됩니다.

---

### 5.3. `[03] Logistics` (품목 및 재고 관리)
판매/구매 대상 품목을 등록하고 창고별 재고와 안전재고 상태를 관리합니다.

- **품목 등록 (`[PRD.02] Product Catalog SSOT`)**:
  - `SKU Code` (필수): 품목 고유 코드 (예: `LAPTOP-PRO`)
  - `Product Name` (필수): 품목명 (예: `Pro Laptop 16`)
  - `Price (KRW)` (필수): 기준 단가 (원)
  - **`Catalog Item`** 버튼을 눌러 품목을 등록합니다.
- **품목 CSV 일괄 업로드 (`Bulk CSV Product Import`)**:
  - `sku,name,price` 헤더 형식의 CSV 데이터를 붙여넣고 **`Dry-Run Validate`**를 누르면 사전 검증 결과(오류 행 번호 및 사유)를 확인합니다.
  - 오류가 0건일 때 **`Commit Import`**를 누르면 전체 품목이 일괄 등록됩니다.
- **실시간 재고 현황 (`[INV.04] Live Multi-Warehouse Stock & Safety Thresholds`)**:
  - 5초마다 재고 목록이 자동 갱신됩니다.
  - 가용 재고가 안전재고(Safety Threshold) 이하로 내려가면 경보 상태가 표시됩니다.
  - 각 품목 행의 **Restock(입고 보충)** 폼/버튼을 이용해 즉시 재고를 보충할 수 있습니다.

---

### 5.4. `[04] Finance` (재무 및 회계 원장)
계정과목 관리, 수금/지급 처리, 경비 청구/승인, 복식부기 원장 조회를 수행합니다.

1. **`[FIN.01] Standard Chart of Accounts (COA)` (계정과목 관리)**:
   - `Account Code` (필수): 계정 코드 (예: `7001`)
   - `Account Name` (필수): 계정과목명 (예: `Interest Revenue`)
   - `Type`: 계정 구분 (`ASSET` 자산, `LIABILITY` 부채, `EQUITY` 자본, `REVENUE` 수익, `EXPENSE` 비용)
   - **`Create Account`** 클릭 시 계정과목 테이블에 즉시 반영됩니다.

2. **`[FIN.02] AR Cash Receipt & AP Vendor Payment` (수금 및 지급)**:
   - **1. Record Payment Receipt (AR 미수금 수금)**:
     - `Customer ID` (필수): 수금 대상 거래처 ID
     - `Amount (KRW)` (필수): 입금액 (1원 이상)
     - `Method`: 결제 수단 (`BANK_TRANSFER`, `CARD`, `CASH`)
     - **`Post Receipt`** 클릭 시 거래처 미수금 잔액이 차감되고 WORM 회계 분개(현금/예금 차변, 외상매출금 대변)가 자동 생성됩니다.
   - **2. Record Vendor Payment (AP 외상매입금 지급)**:
     - `Vendor ID` (필수): 지급 대상 공급사 ID
     - `Amount (KRW)` (필수): 지급액 (1원 이상)
     - **`Disburse Payment`** 클릭 시 외상매입금 감소 분개가 자동 기표됩니다.

3. **`[FIN.03] Expense Claims & Approval Workflow` (경비 청구 및 승인)**:
   - `Employee ID` (필수): 청구 직원 ID
   - `Account Code`: 비용 계정 (`6001 - 여비교통비`, `6002 - 복리후생비`, `5001 - 매출원가`)
   - `Amount (KRW)` (필수): 청구 금액
   - `Description / Purpose` (필수): 지출 내역 및 사유
   - **`Submit Claim`**으로 경비를 청구한 뒤, 하단 목록에서 **`Approve`** 버튼을 누르면 차/대변 균형 검증 후 원장에 확정 기표됩니다.

4. **`[ACC.05] Double-Entry Accounting Ledger` (복식부기 원장 및 재무제표 PDF)**:
   - 5초마다 자동 갱신되며, 모든 주문/수금/지급/경비/구매입고/급여에서 발생한 차변(Dr)/대변(Cr) 전표 내역을 실시간으로 조회합니다.
   - 헤더 우측의 **`[Financial Statements PDF]`** 버튼을 클릭하면 시산표·손익계산서·대차대조표 요약 PDF를 다운로드할 수 있습니다.
   - GroveERP 원장은 WORM(Write-Once-Read-Many) 원칙을 따르므로 기존 전표를 직접 수정/삭제하지 않고 취소 시 역분개(Reversal) 전표가 생성됩니다.

---

### 5.5. `[05] HRM & Org` (인사, 조직, 근태)
부서 계층, 임직원 프로필, 일일 출퇴근 근태를 관리합니다.

1. **`[HRM.01] Departments & Organization Hierarchy` (부서 관리)**:
   - `Dept Code` (필수): 부서 코드 (예: `DESIGN`)
   - `Department Name` (필수): 부서명 (예: `Product Design`)
   - `Parent Dept ID` (선택): 상위 부서 ID
   - **`Create Dept`** 클릭 시 부서가 생성됩니다.

2. **`[HRM.03] Daily Attendance & Check-In` (일일 근태 기록)**:
   - `Employee ID` (필수): 직원 ID (예: `emp_admin`)
   - `Date (YYYY-MM-DD)`: 근무 일자
   - `Check In` / `Check Out`: 출근/퇴근 시각 (예: `09:00`, `18:00`)
   - `Status`: 근태 상태 (`PRESENT` 정상출근, `REMOTE` 재택, `LATE` 지각, `LEAVE` 휴가)
   - **`Log Attendance`** 클릭 시 근태 테이블에 기록됩니다.

3. **`[HRM.02] Employee Directory & Master Profiles` (임직원 마스터)**:
   - `Emp Number` (필수): 사번 (예: `EMP-2026-002`)
   - `Full Name` (필수): 성명
   - `Email` (필수): 이메일
   - `Dept ID`: 소속 부서 ID
   - `Position`: 직급/직책 (예: `SENIOR`)
   - `IdP User ID`: 인증 시스템(PocketBase) 사용자 ID (연동 시 입력)
   - **`Register Employee`** 클릭 시 임직원이 등록됩니다.

4. **`[HRM.04] Annual Leave Entitlement` (연차 유급휴가 산정, 근로기준법 제60조)**:
   - `Hire Date`, `Target Date`, `Attendance (0~1.0)` 입력 후 **`Calculate Leave`**를 누르면 1년 미만 월차(최대 11일) 및 1년 이상 15일+매 2년 1일 가산(최대 25일) 규칙에 따른 발생 연차를 즉시 산출합니다.

5. **`[HRM.05] Overtime / Night / Holiday & 52h Cap` (시간외수당 및 주 52시간 점검)**:
   - `Monthly Ordinary Wage`(월 통상임금), `Overtime (min)`, `Night (min)`, `Holiday (min)`, `Weekly Hrs`를 입력 후 **`Calc Overtime`**을 누르면 월 209시간 기준 통상시급, 연장(1.5x)/야간(0.5x)/휴일(1.5x) 가산수당 및 주 52시간 초과 경고(`WARNING: 52h EXCEEDED`)를 확인합니다.

---

### 5.6. `[06] Events & DLQ` (주문 백본, 이벤트, 장애 재처리)
주문 실행(재고 잠금 -> DB 저장 -> Outbox -> NATS 이벤트 발행), 주문 취소(Saga 보상), DLQ 재처리 및 알림 피드를 다룹니다.

1. **`[ORD.03] E2E Order Backbone Execution Flow` (주문 실행 및 취소)**:
   - `Customer ID` (필수): 주문 고객 ID (기본값 `cust_corp_42`)
   - `Target SKU` (필수): 주문 품목 SKU (예: `ITEM-101`)
   - `Quantity` (필수): 주문 수량
   - `Unit Price` (필수): 단가
   - **`Dispatch Order`**를 클릭하면 여신 검증 -> 재고 예약/차감 -> 주문 생성 -> Outbox/NATS 이벤트 발행 -> 원장 기표가 순차적으로 실행됩니다.
   - 하단 주문 목록에서 **`PDF`** 버튼을 누르면 해당 주문서 PDF(`order-<id>.pdf`)를 다운로드할 수 있고, **`Cancel`** 버튼을 클릭하면 Saga 보상 트랜잭션이 동작해 예약/차감된 재고를 복구하고 회계 역분개 전표를 생성합니다.
- **`[ORD.04] Multi-Item Quote & Order Grid Calculator (VAT 10%)`**:
  - `+ Add Row`로 여러 품목 행을 추가하고 수량·단가를 입력하면 공급가액, 부가가치세(10%), 합계 금액이 실시간 재계산됩니다.

2. **`[DLQ.06] Dead Letter Queue & Smart Auto-Replay Safety Net`**:
   - NATS JetStream 소비자 처리 중 일시적 장애로 실패한 이벤트가 `GROVE_EVENTS_DLQ`에 격리됩니다(5초 자동 갱신).
   - **자동 재처리**: AutoReplayer가 지수 백오프/지연 재시도를 수행합니다.
   - **수동 재처리 (`Replay`)**: 특정 실패 건을 즉시 원래 토픽으로 재발행합니다.
   - **전체 삭제 (`Purge All`)**: 테스트 데이터나 더 이상 처리하지 않을 DLQ 레코드를 일괄 정리합니다(확인 창 표시).

3. **`[NOTIF.01] Real-time Platform Notification Feed & Audit Stream`**:
   - 최근 100건(Ring Buffer 100)의 시스템 주요 이벤트 및 감사 알림을 5초 주기로 표시합니다.

---

### 5.7. `[07] Procurement & PO` (구매 및 3-Way Matching)
공급사 관리부터 발주, 승인, 입고 및 매입 채무(AP) 자동 분개까지의 P2P(Procure-to-Pay) 흐름을 처리합니다.

1. **`[PROCUREMENT.01] Vendor & Supplier Master` (공급사 등록)**:
   - `Vendor Code` (필수): 공급사 코드 (예: `VEND-SAMSUNG`)
   - `Vendor Name` (필수): 공급사명
   - `Contact Email` (필수): 담당자 이메일
   - `Phone`: 연락처
   - `Payment Terms`: 결제 조건 (`NET30`, `NET60`, `COD`)
   - **`Register Vendor`**로 공급사를 등록합니다.

2. **`[PROCUREMENT.02] Purchase Orders & 3-Way Matching` (구매 발주 및 입고)**:
   - **발주 생성**: `Vendor ID / Code`, `Product Item ID`, `Quantity`, `Unit Price (KRW)` 입력 후 **`Create PO`** 클릭.
   - **발주 승인**: 목록에서 **`Approve`** 버튼 클릭.
   - **입고 처리**: 물품이 창고에 도착하면 **`Receive`** 버튼 클릭. 이때 3-Way Matching이 실행되어 **PO 상태 완료 -> 재고 자동 증가 -> AP 외상매입금 원장 자동 분개**가 한 번에 처리됩니다.

---

### 5.8. `[08] Payroll & Salary` (급여 구조 및 월별 급여 정산)
임직원별 급여 항목을 설정하고 월말 일괄 급여 계산 및 법정 공제, 회계 기표(H2R Settlement)를 수행합니다.

1. **`[PAYROLL.01] Employee Compensation & Salary Structure Master` (급여 구조 등록)**:
   - `Employee ID` (필수): 직원 ID 또는 사번
   - `Base Salary (KRW)` (필수): 기본급 (기본값 `4000000`)
   - `Meal Allowance`: 식대 수당 (기본값 `200000`)
   - `Transport Allowance`: 교통비 수당 (기본값 `100000`)
   - **`Save Structure`**로 급여 구조를 저장합니다.

2. **`[PAYROLL.02] Monthly Payroll Batch Run & Double-Entry Journal` (월별 급여 배치)**:
   - `Period Month`에 정산 대상 월(`YYYY-MM`, 예: `2026-11`)을 입력하고 **`Execute Batch Calculation`**을 클릭합니다.
   - 등록된 모든 임직원의 4대보험(국민연금, 건강보험, 장기요양, 고용보험) 및 소득세/지방소득세가 계산되어 급여 실행 건(Payroll Run)이 생성됩니다.
   - 목록에서 **`Approve`** 버튼을 클릭하면 급여 비용 및 예수금/미지급금 복식부기 전표가 회계 원장에 자동 기표됩니다.

3. **`[PAYROLL.03] Payslip Statutory Deduction Breakdown` (명세서 및 PDF 출력)**:
   - 배치 계산된 직원별 급여명세서와 4대보험 및 소득세 공제 상세 내역을 확인하며, 각 행의 **`PDF`** 버튼을 눌러 급여명세서 PDF를 출력할 수 있습니다.

4. **`[PAYROLL.04] Statutory Severance & Retirement Tax Settlement` (퇴직금 및 퇴직소득세 산정)**:
   - `Hire Date`, `Retire Date`, `3-Month Total Wages (KRW)`, `Daily Ordinary Wage` 입력 후 **`Calc Severance`**를 누르면 1년(365일) 이상 자격 판정, 통상임금 하한 보정, 퇴직금 총액, 근속연수공제·환산급여 기반 퇴직소득세/지방소득세 및 실지급액을 산출합니다.

---

## 6. 핵심 업무 흐름 요약

| 업무 사이클 | 화면 이동 순서 | 결과 (자동 처리) |
| :--- | :--- | :--- |
| **O2C (수주 -> 출고 -> 수금)** | `[02] CRM` 거래처 확인 -> `[03] Logistics` 재고 확인 -> `[06] Events` 주문 실행(`Dispatch Order`) -> `[04] Finance` 수금(`Post Receipt`) | 재고 예약/차감, 매출 및 AR 원장 기표, 수금 시 미수금 차감 및 현금 분개 |
| **주문 취소 (Saga 보상)** | `[06] Events` 주문 목록에서 `Cancel` 클릭 | 재고 자동 복구 + 원장 역분개 전표 생성 |
| **P2P (발주 -> 입고 -> 지급)** | `[07] Procurement` 공급사/PO 생성 -> `Approve` -> `Receive` -> `[04] Finance` 지급(`Disburse Payment`) | 창고 재고 증가, AP 매입 분개 생성, 지급 시 AP 잔액 차감 |
| **H2R (인사 -> 근태 -> 급여)** | `[05] HRM` 직원/근태 등록 -> `[08] Payroll` 급여 구조 저장 -> 월별 배치 계산 -> `Approve` | 4대보험/소득세 계산, 급여명세서 생성, 급여 원장 자동 기표 |

---

## 7. 문제 해결 및 운영 팁

- **주문이 거절되거나 에러가 날 때**:
  - **재고 부족**: `[03] Logistics`에서 해당 품목의 가용 재고를 확인하고 `Restock`으로 재고를 보충하세요.
  - **여신 한도 초과**: `[02] CRM & B2B`에서 거래처의 `Credit Limit` 대비 현재 미수금 잔액을 확인하고, `[04] Finance`에서 수금(`Post Receipt`)을 먼저 처리하세요.
- **화면에 데이터 반영이 늦거나 이벤트가 안 넘어갈 때**:
  - `[06] Events & DLQ` 탭에서 실패한 메시지가 있는지 확인하고, 필요 시 `Replay`를 눌러 재처리하세요.
  - NATS나 DB 연결 상태를 점검하려면 터미널에서 `./bin/grove doctor`를 실행하세요.
- **API 자동화나 외부 연동이 필요할 때**:
  - 상단 `[SWAGGER API]` 버튼(`http://localhost:8080/swagger`)에서 모든 REST API 스펙과 요청/응답 형식을 확인하고 테스트할 수 있습니다.
