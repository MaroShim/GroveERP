# 차기 ERP 도메인 모듈 후보 및 확장 로드맵 (`FUTURE_MODULE_CANDIDATES.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **문서 유형**: ERP 모듈 확장 기획 및 도메인 시너지 명세서 (ERP Domain Module Expansion Roadmap)
> - **참조 아키텍처**: [`notes/GROVE_MODULES_PLAN.ko.md`](../notes/GROVE_MODULES_PLAN.ko.md), [`doc/NEW_MODULE_DEVELOPER_GUIDE.ko.md`](NEW_MODULE_DEVELOPER_GUIDE.ko.md)
> - **참조 규정**: Invariant 4 (IDL Protobuf SSOT), Invariant 6 (단일 go.mod 모노레포), Rule 18 (스타일 무결성 및 이모지 엄금), Rule 42 (플랜 및 문서 영속화)

---

## 1. 개요 및 현재 도메인 베이스라인

Grove는 현재 6대 핵심 도메인 모듈을 기반으로 안정적인 B2B 거래 및 내부 관리 코어를 갖추고 있습니다:
1. `product`: 상품 카탈로그, SKU, 단가 관리
2. `inventory`: 다중 물류 거점, 안전재고 임계치 및 저재고 경보, 재고 수불부
3. `customer`: B2B 법인 고객사, 사업자번호, 여신 한도 및 실시간 미수금 잔액
4. `order`: 주문 접수, Outbox 원자적 이벤트 발행, 분산 Saga 취소 보상
5. `finance`: 표준 계정과목표(COA), WORM 불변 복식부기 원장, AR 수금/AP 지급/경비 정산
6. `hrm`: 조직도 부서 트리, PocketBase 격리 사원 마스터, 일일 근태 출퇴근 타임스탬프

이 문서는 기존 6대 모듈과 유기적으로 결합하여 엔터프라이즈 ERP로서의 비즈니스 완결성을 극대화할 수 있는 **차기 신규 모듈 후보군 6선**과 도입 로드맵을 정의합니다.

---

## 2. 최우선 추천 후보 3선 (Highest Synergy)

### 2.1. 구매 및 조달 모듈 (`procurement` / Purchasing) — [적극 추천 1순위]
- **도입 목적**:
  - 현재는 고객 대상 판매 주문(Sales Order)과 수기 재고 입고만 존재합니다.
  - 외부 공급사(Vendor)에 정식 발주하고, 입고 검수 후 매입 대금을 정산하는 **구매-물류-회계 3각 대조(3-Way Matching)**를 완성합니다.
- **기존 모듈과의 연동 흐름**:
  1. 재고 모듈에서 안전재고 경보 이벤트 발생 (`inventory.low_stock`).
  2. 구매 모듈에서 공급사 발주서(**PO: Purchase Order**) 자동/수동 작성 및 결재.
  3. 물류창고에 화물 도착 시 **입고 전표(GR: Goods Receipt)** 처리 $\to$ `inventories` 재고 자동 증가.
  4. 재무 모듈(`finance`)에서 발주서(PO)-입고전표(GR)-세금계산서를 대조(3-Way Matching)하여 **외상매입금(AP: Vendor Payment) 전표 자동 기표**.
- **핵심 엔티티**: `vendors`, `purchase_orders`, `purchase_order_items`, `goods_receipts`

---

### 2.2. 급여 관리 모듈 (`payroll` / Salary & Compensation) — [적극 추천 2순위]
- **도입 목적**:
  - 이미 구축된 `hrm`(임직원 마스터 + 일일 근태 출퇴근 타임스탬프)과 `finance`(복식부기 회계 원장)를 잇는 가장 강력한 연결 고리입니다.
- **기존 모듈과의 연동 흐름**:
  1. 매월 말 `hrm`의 `attendances` 테이블에서 사원별 실근무 일수, 연장근로, 결근 데이터를 집계.
  2. 기본급 + 수당 - 공제액(소득세, 4대 보험 등)을 반영한 **월 급여 명세서(Payslip)** 자동 산출.
  3. 급여 확정 시 `finance` 모듈에 자동으로 **복식부기 전표 기표**:
     - **차변 (비용)**: 급여비용 (`5000`대 또는 `6000`대)
     - **대변 (부채/자산)**: 예수금 (`2200` 세금공제분) + 보통예금 (`1001` 실지급액)
- **핵심 엔티티**: `salary_structures`, `payroll_runs`, `payslips`, `tax_deductions`

---

### 2.3. 생산 및 제조 모듈 (`manufacturing` / MRP & BOM) — [적극 추천 3순위]
- **도입 목적**:
  - Grove를 단순 도소매 유통 ERP에서 **제조/생산 엔터프라이즈 ERP**로 도약시키는 핵심 모듈입니다.
- **기존 모듈과의 연동 흐름**:
  1. **자재명세서(BOM: Bill of Materials)** 정의:
     - 예: 완제품 "맥북 프로 패키지 1대" = 본체 1개 + 충전 어댑터 1개 + 포장 박스 1개.
  2. **작업 지시서(Work Order)** 발행 및 생산 공정 착수.
  3. 생산 완료 시 단일 트랜잭션으로 원자재 3종은 재고 차감(`DEDUCT`), 완제품 1개는 신규 재고 입고(`RESTOCK`) 처리.
- **핵심 엔티티**: `bills_of_materials`, `bom_items`, `work_orders`, `production_logs`

---

## 3. 엔터프라이즈 확장 후보 3선 (Enterprise Completeness)

### 3.1. 고정자산 관리 모듈 (`assets` / Fixed Asset Management)
- **도입 목적**:
  - 기업이 보유한 기계장비, 차량, IT 서버/노트북, 사무실 집기 등 고정자산의 전 수명주기 관리.
- **연동 흐름**:
  - 자산 취득 등록 $\to$ 시리얼 넘버 및 담당 사원(`hrm.employee_id`) 매핑.
  - 매월 말 **감가상각비(Depreciation)** 자동 계산(정액법/정률법) $\to$ `finance` 복식부기 전표(차변: 감가상각비 / 대변: 감가상각누계액) 자동 분개.
- **핵심 엔티티**: `fixed_assets`, `depreciation_schedules`, `asset_disposals`

---

### 3.2. 세일즈 파이프라인 및 견적 모듈 (`sales_pipeline` / CRM Leads & Deals)
- **도입 목적**:
  - 현재 `customer` 모듈(거래처 마스터 + 여신 한도)의 앞단(Front-Funnel)을 담당하는 영업 파이프라인.
- **연동 흐름**:
  - 잠재 고객(Lead) 발굴 $\to$ 영업 기회(Deal) 진척도 관리 $\to$ **견적서(Quotation)** 발행 $\to$ 고객 수락 시 클릭 한 번으로 `order` 모듈의 정식 주문으로 자동 승격.
- **핵심 엔티티**: `leads`, `deals`, `quotations`, `quotation_items`

---

### 3.3. 품질 검수 모듈 (`qa` / Quality Assurance & Inspection)
- **도입 목적**:
  - 정밀기기, 식품 유통, 화학 등 엄격한 품질 규격이 필요한 산업군 대응.
- **연동 흐름**:
  - 물류 입고 또는 생산 완료 직후 재고를 즉시 가용 상태로 풀지 않고 `HOLD(검수 대기)` 창고로 격리.
  - QA 담당자의 전수/샘플링 검사 통과 시 정상 창고(`WH-MAIN`)로 이동, 불합격 시 반품/폐기 전표 생성.
- **핵심 엔티티**: `inspection_plans`, `inspection_orders`, `defect_records`

---

## 4. 전사 모듈 간 유기적 시너지 맵

```mermaid
graph TD
    Sales["세일즈 & 견적 (Sales Pipeline)"] -->|수주 확정| Order["주문 (Order) [기존]"]
    Order -->|완제품 소진| MRP["제조 & BOM (Manufacturing)"]
    MRP -->|원자재 부족| Proc["구매 & 조달 (Procurement)"]
    Proc -->|자재 입고 검수| QA["품질 검수 (QA)"]
    QA -->|합격| Inv["물류 & 창고 (Inventory) [기존]"]
    
    Proc -->|3-Way Matching| Fin["재무 & 회계 (Finance) [기존]"]
    
    HRM["인사 & 근태 (HRM) [기존]"] -->|출결/근태 데이터| Payroll["급여 관리 (Payroll)"]
    Payroll -->|급여 지급 분개| Fin
    
    Asset["고정자산 (Asset)"] -->|월말 감가상각| Fin
```

---

## 5. 도메인 모듈 신규 도입 시 표준 개발 체크리스트

모든 신규 모듈 개발은 [`doc/NEW_MODULE_DEVELOPER_GUIDE.ko.md`](NEW_MODULE_DEVELOPER_GUIDE.ko.md) 표준 파이프라인을 준수합니다:
1. `idl/proto/<module>/v1/*.proto` 정의 및 `grove idl gen` 스텁 생성.
2. `internal/db/migrations`에 goose 듀얼 DDL(PostgreSQL & MariaDB) 작성 (Cross-Domain FK 배제).
3. `services/<module>/` 내 비즈니스 로직 작성 및 Rueidis L1 CSC 캐싱 결합.
4. `internal/bridge/` 인터페이스 확장 (하이브리드 브릿지 연동).
5. `internal/module/module.go`에 `Module` 인터페이스 구현체 및 권한 등록.
6. `internal/hermetic/harness.go`에 검증 단계 추가 (180µs 무인프라 초고속 검증).
7. 3단계 파이프라인 검증 통과: `go build` $\to$ `grove test --hermetic` $\to$ `go test -race ./...`.
