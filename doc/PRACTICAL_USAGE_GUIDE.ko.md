# 실전 예제 중심의 운영 및 비즈니스 사용 가이드 (`PRACTICAL_USAGE_GUIDE.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **문서 유형**: 비즈니스 운영 시나리오 및 실전 사용 가이드 (Enterprise Operations Scenario)
> - **참조 아키텍처**: [`doc/HIGH_VELOCITY_ARCHITECTURE.ko.md`](HIGH_VELOCITY_ARCHITECTURE.ko.md)
> - **참조 규정**: Rule 2 (RDBMS SSOT), Rule 18 (스타일 무결성 및 이모지 엄금), Rule 42 (플랜 및 문서 영속화)

---

## 1. 개요 및 시나리오 배경

이 문서는 Grove 플랫폼의 전체 구현체(ERP 5대 도메인 + 하이브리드 브릿지 + NATS JetStream + 복식부기 분개 + htmx 웹 대시보드)를 기반으로, **실제 상거래 및 유통 기업이 하루 동안 시스템을 운영하는 전체 라이프사이클**을 구체적인 예시와 수식, API 호출 흐름으로 설명합니다.

### 1.1. 가상 운영 기업 프로필
- **기업명**: (주)그로브테크 (GroveTech Inc.)
- **업종**: IT 하드웨어 유통 및 기업용(B2B) 솔루션 공급
- **직원 수**: 50명 (기술연구소, 영업본부, 재무회계팀, 인사총무팀)
- **주요 취급 품목**: 맥북 프로 16인치 (`prod_mbp16`, 3,890,000원), 커스텀 키보드 등
- **운영 인프라**: 단 1대의 클라우드 가상 서버(1 vCPU / 1GB RAM)에 단일 실행 파일(`bin/grove`)로 구동.

---

## 2. (주)그로브테크의 하루 운영 타임라인 (E2E 비즈니스 시나리오)

```mermaid
flowchart TD
    T0855["08:55 임직원 출근 체크 (HRM Attendance)"] --> T1000["10:00 물류센터 대량 입고 & 저재고 경보 해제 (Logistics Restock)"]
    T1000 --> T1130["11:30 B2B 외상 주문 접수 & 0ms 여신 한도 검증 (CRM + Order)"]
    T1130 --> T1400["14:00 주문 체결 & 복식부기 회계 원장 즉시 원자적 기표 (Atomic ACID Tx)"]
    T1400 --> T1530["15:30 고객 외상매출금(AR) 입금 처리 & 미수금 차감 (Finance AR)"]
    T1530 --> T1630["16:30 출장비 경비 청구 및 승인 분개 (Finance Expense)"]
    T1630 --> T1730["17:30 긴급 주문 취소 & 원자적 재고 환출/회계 역분개 (Atomic Reversal)"]
```

---

### 08:55 | 임직원 출근 및 일일 근태 기록 (`HRM`)

전사 임직원이 브라우저에서 대시보드(`http://localhost:8080/dashboard`)에 접속하여 출근 버튼을 클릭합니다.

- **HTTP 호출**:
  ```http
  POST /api/hrm/attendance
  Content-Type: application/json

  {
    "employee_id": "emp_01J8ABC1234567890DEFGHJKMN",
    "work_date": "2026-11-01",
    "check_in": "08:55",
    "status": "PRESENT"
  }
  ```
- **시스템 처리**:
  - `attendances` 테이블에 복합 유니크 제약조건(`employee_id`, `work_date`)을 기반으로 당일 근태 레코드가 저장됩니다.
  - 로그인 계정 DB(PocketBase)와 인사 비즈니스 엔티티(RDBMS `employees`)가 철저히 분리되어 있어, 권한 위임과 인사 정보 격리가 안전하게 보장됩니다 (Invariant 1).

---

### 10:00 | 물류센터 대량 입고 및 안전재고 경보 해제 (`Logistics`)

부산 물류센터(`WH-BUSAN`)에 맥북 프로 100대가 화물로 도착하여 창고 선반에 입고됩니다.

- **HTTP 호출**:
  ```http
  POST /api/inventory/prod_mbp16/restock
  Authorization: Bearer <TOKEN>
  Content-Type: application/json

  {
    "quantity": 100,
    "warehouse_id": "WH-BUSAN",
    "reference": "PO-2026-1101-01",
    "operator": "ops_manager"
  }
  ```
- **시스템 처리**:
  1. `inventories.quantity`가 100만큼 즉시 원자적 증가합니다.
  2. 불변 수불부(`inventory_transactions`)에 `RESTOCK` 감사 로그가 생성됩니다.
  3. L1 캐시 무효화(CSC Invalidation)가 실행되어 전역 인스턴스에 즉각 전파됩니다.
  4. 웹 대시보드 우측 상단의 `[LOW STOCK WARNING]` 붉은색 경보 배지가 안전 재고 상회 판정 즉시 꺼지고 정상(`ACTIVE`)으로 복귀합니다.

---

### 11:30 | B2B 대형 고객사의 외상 주문 접수 & 0ms 여신 검증 (`CRM` + `Order`)

우수 거래처인 **(주)넥서스 로지스틱스**에서 맥북 프로 10대(총액 38,900,000원)의 외상 구매 주문을 요청합니다.

- **HTTP 호출**:
  ```http
  POST /api/orders
  Authorization: Bearer <TOKEN>
  Content-Type: application/json

  {
    "customer_id": "cust_nexus_corp",
    "items": [
      { "item_id": "prod_mbp16", "quantity": 10 }
    ]
  }
  ```
- **시스템 처리**:
  1. **사전 여신 한도 검증 (0ms 인메모리 판정)**:
     - 고객사 여신 한도(`credit_limit`): 50,000,000원
     - 기존 외상 미수금(`outstanding_balance`): 10,000,000원
     - 가용 여신(Available Credit):
       $$\text{가용 여신} = 50,000,000 - 10,000,000 = 40,000,000\text{원}$$
     - 주문 요청 금액(38,900,000원) $\le$ 40,000,000원이므로 **주문 승인**. (만약 한도를 초과했다면 `400 Credit Limit Exceeded`로 즉각 거절됩니다.)
  2. **재고 예약 및 단일 원자 트랜잭션 (Single Atomic Tx)**:
     - `inventories.reserved_quantity`가 10 증가하여 다른 주문자의 선점을 차단합니다.
     - `orders` 테이블 레코드와 NATS 전송용 `outbox_events` 레코드가 단 1회의 DB 트랜잭션으로 원자적 커밋됩니다 (Rule 1).

---

### 14:00 | 주문 체결 및 복식부기 회계 원장 즉시 원자적 기표 (`Finance & Core Kernel`)

주문이 생성되는 즉시(`CreateOrderAtomic`), 단일 RDBMS ACID 트랜잭션 내에서 재고 차감과 복식부기 회계 전표가 동기적으로 즉시 체결됩니다.

- **시스템 처리 (단일 ACID 트랜잭션 Unit of Work)**:
  1. **실물 재고 차감**:
     - `inventories.quantity` 및 `reserved_quantity`가 즉시 차감됩니다.
     - 수불부에 `type='DEDUCT'` 레코드가 영구 보존됩니다.
  2. **복식부기 전표 자동 생성 (WORM 불변 원장)**:
     - GAAP 기준 복식부기 분개가 사람의 수작업이나 비동기 지연 없이 즉시 발생합니다:
       - **차변 (자산 증가)**: 외상매출금 (`1100`) 38,900,000원
       - **대변 (수익 발생)**: 상품매출 (`4001`) 38,900,000원
     - 대차평형($\sum \text{Debit} = \sum \text{Credit}$)이 엄격히 검증되고 `journal_entries` 및 `journal_lines`에 동시 기록됩니다.
  3. **고객 여신 잔액 동시 갱신**:
     - 넥서스 로지스틱스의 외상 한도 잔액이 $10,000,000 \to 48,900,000$원으로 즉시 반영됩니다.
  4. **위성 알림 이벤트 발행**:
     - 코어 트랜잭션 커밋과 함께 `outbox_events`에 기록된 이벤트가 NATS JetStream을 통해 배송팀 슬랙 채널 및 고객 알림톡으로 전파됩니다.

---

### 15:30 | 고객사 외상대금 입금 처리 (`Finance AR`)

넥서스 로지스틱스가 보통예금 계좌로 외상 대금 중 20,000,000원을 무통장 입금합니다.

- **HTTP 호출**:
  ```http
  POST /api/finance/receipts
  Authorization: Bearer <TOKEN>
  Content-Type: application/json

  {
    "customer_id": "cust_nexus_corp",
    "amount": 20000000,
    "payment_method": "BANK_TRANSFER",
    "reference": "국민은행 넥서스 대금입금 TX-9921"
  }
  ```
- **시스템 처리**:
  1. `payment_receipts` 입금 영수 전표 생성.
  2. 자동 복식부기 전표 기표:
     - **차변 (자산 증가)**: 보통예금 (`1001`) 20,000,000원
     - **대변 (자산 감소)**: 외상매출금 (`1100`) 20,000,000원
  3. 넥서스 로지스틱스의 외상 미수금이 $48,900,000 \to 28,900,000$원으로 즉각 감소하며, 추가 주문을 위한 가용 여신 한도가 2,110만 원으로 복원됩니다.

---

### 16:30 | 임직원 출장비 경비 청구 및 재무팀 승인 (`Finance Expense`)

영업본부 김과장이 대구 고객사 출장 후 KTX 교통비 영수증(85,000원)을 청구합니다.

1. **경비 청구 제출**:
   ```http
   POST /api/finance/expenses
   Authorization: Bearer <TOKEN>
   Content-Type: application/json

   {
     "employee_id": "emp_01J8ABC1234567890DEFGHJKMN",
     "account_code": "6001",
     "amount": 85000,
     "description": "대구 고객사 외상 수금 미팅 KTX 왕복"
   }
   ```
   - 상태가 `PENDING`으로 등록됩니다. (아직 회계 장부에는 반영되지 않음)
2. **재무팀 관리자 승인**:
   ```http
   POST /api/finance/expenses/exp_01J8K3XYZ901234567890EXP/approve
   Authorization: Bearer <TOKEN>
   ```
   - 상태가 `APPROVED`로 변경되며, 즉시 회계 전표가 발행됩니다:
     - **차변 (비용 발생)**: 여비교통비 (`6001`) 85,000원
     - **대변 (자산 감소)**: 보통예금 (`1001`) 85,000원

---

### 17:30 | 돌발 사고: 긴급 주문 취소와 원자적 재고 환출/회계 역분개

출고 전 다른 일반 고객이 주문 취소를 요청합니다.

1. **주문 취소 트리거**:
   ```http
   POST /api/orders/ord_01J8DEF5678901234567890ABC/cancel
   Authorization: Bearer <TOKEN>
   ```
2. **단일 원자적 취소 및 회계 역분개 (Atomic Reversal)**:
   - 분산 사가의 복잡한 비동기 조율기 없이, 단일 DB 트랜잭션 내에서 모든 정합성을 즉시 회복합니다:
     - 주문 상태를 `CANCELLED`로 변경합니다.
     - 묶여 있던 예약 재고를 100% 원상 복구(`RELEASE`)하여 가용 재고로 즉시 환원합니다.
     - 이미 기표된 회계 전표에 대해 역분개(Reversal Journal Entry)를 발행하여 대차 장부를 원상복구합니다:
       - **차변 (수익 차감)**: 상품매출 (`4001`) 취소금액
       - **대변 (자산 감소)**: 외상매출금 (`1100`) 취소금액
     - 고객 여신 잔액을 즉시 복원합니다.
3. **위성 시스템 장애 방어 (DLQ 자가 치유)**:
   - 코어 트랜잭션 취소 완료 후, 외부 PG사 취소 웹훅이나 알림 전송 실패 시 이벤트가 **3단계 DLQ(Dead Letter Queue)**에 안전하게 격리됩니다.
   - 백그라운드 `AutoReplayer`가 지연 재시도를 수행하여 관리자의 개입 없이도 외부 연동 유실 0건을 달성합니다.

---

## 3. 비즈니스 관점에서의 가치와 적용 분야

### 3.1. 중소기업/스타트업의 실전 통합 ERP 즉시 구축
- 도입 비용이 수천만 원에서 수억 원에 달하는 무거운 외산 ERP(SAP, Oracle)나 복잡한 패키지 대신, **상품 + 물류재고 + B2B여신 + 복식부기 + 인사근태**를 하나의 가벼운 시스템으로 즉시 시작할 수 있습니다.

### 3.2. 이커머스/B2B 플랫폼의 초고성능 백본 엔진
- 모바일 앱, 웹 쇼핑몰, 대리점 B2B 포털, 창고 PDA 스캐너 등 어떤 프론트엔드가 붙더라도 Grove의 REST API / Kitex RPC를 통해 주문과 재고를 안전하게 락킹하고 처리합니다.

### 3.3. 무설치 빌드리스 백오피스
- Node.js나 Webpack 빌드 도구 없이, 웹 브라우저에서 즉시 열리는 htmx 기반 반응형 대시보드를 통해 업무를 즉시 처리할 수 있습니다.

---

## 4. 엔지니어링 및 인프라 관점에서의 가치

1. **월 5,000원 수준의 초저비용 인프라 운영**:
   - 컨테이너 10개, Node 서버, 무거운 WAS를 띄울 필요 없이 단일 바이너리(`bin/grove`)만 올리면 소형 가상 서버에서도 충분히 구동됩니다.
2. **코드 수정 없는 마이크로서비스 전환 (Hybrid Bridge)**:
   - 단일 프로세스 모놀리스(`--mode=monolith`)로 운영하다가 트래픽이 폭증하면, 비즈니스 코드를 전혀 수정하지 않고 `--mode=microservice` 플래그로 6개 독립 Kitex RPC 서버로 쪼개어 분산 클라우드에 배포할 수 있습니다.
3. **180µs(~0.00018초) 초고속 검증 루프**:
   - 새로운 비즈니스 로직을 추가한 뒤 무거운 도커 컨테이너 없이 `./bin/grove test --hermetic`을 실행하면 0.2ms 만에 전 과정의 정합성이 완벽하게 검증됩니다.

---

## 5. 실전 조작 가이드 (Quick Start)

### 5.1. 서버 구동
```bash
# 단일 바이너리 모놀리스 통합 모드로 구동
./bin/grove run --mode=monolith --db=postgres
```

### 5.2. 대시보드 접속 및 탐색
- **웹 대시보드 URL**: [http://localhost:8080/dashboard](http://localhost:8080/dashboard)
- **주요 뷰 메뉴**:
  - `[01] Overview`: 전사 관제 지표, 실시간 알림 피드, 3단계 DLQ 배지
  - `[02] CRM & B2B`: 거래처 신용 등급, 여신 한도 및 실시간 미수금 잔액
  - `[03] Logistics`: 다중 창고 등록, 안전재고 임계치 및 원클릭 입고
  - `[04] Finance`: 계정과목표(COA), 외상매출금 수금, 경비 청구 및 승인
  - `[05] HRM & Org`: 조직도 부서 트리, 임직원 마스터 및 출근/퇴근 기록
  - `[06] Events & DLQ`: 실시간 이벤트 스트리밍 및 격리 오류 원클릭 재처리
