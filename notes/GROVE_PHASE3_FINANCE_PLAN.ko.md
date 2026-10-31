# Grove ERP 도메인 확장 — Phase 3: `finance` 모듈 상세 설계서
> - **최초 작성일**: 2026-11-01
> - **상위 계획**: [`notes/GROVE_MODULES_PLAN.ko.md`](notes/GROVE_MODULES_PLAN.ko.md), [`TODO.md`](TODO.md) (항목 2.3)
> - **목표**: 기존 청구서(`Invoice`) 및 불변 복식부기 분개(`journal_entries`) 기반 위에 표준 계정과목표(`Chart of Accounts`), 매출채권 수금(AR)·미수금 차감, 매입채무 지급(AP), 비용 전표(`Expense Claim`) 및 자동 분개 기표 체계를 클린룸으로 구축

---

## 1. 아키텍처 및 도메인 모델

### 1.1 도메인 엔티티

1. **Account (표준 계정과목표 - Chart of Accounts)**
   - `Code`: 비즈니스 고유 계정 코드 (예: `1001` 현금, `1100` 외상매출금, `2100` 외상매입금, `4001` 상품매출, `5001` 매출원가, `6001` 여비교통비, `6002` 복리후생비)
   - `Name`: 계정과목명 (예: "보통예금", "외상매출금", "상품매출")
   - `Type`: 5대 기본 계정 유형 (`ASSET`, `LIABILITY`, `EQUITY`, `REVENUE`, `EXPENSE`)
   - `Balance`: 현재 누적 잔액 (WORM 차·대변 합계와 일치)
   - `Status`: `ACTIVE` / `INACTIVE`
   - 감사 필드: `created_at`, `created_by`, `updated_at`, `updated_by`

2. **PaymentReceipt (매출채권 수금 / AR)**
   - `ID`: ULID (`rcpt_...`)
   - `CustomerID`: 거래처 ID (`cust_...`)
   - `InvoiceID`: 대상 청구서 ID (`inv_...`, 선택적)
   - `Amount`: 수금 금액 (양수)
   - `PaymentMethod`: `BANK_TRANSFER`, `CARD`, `CASH`
   - `Reference`: 입금자명 또는 거래 참조번호
   - `Status`: `POSTED`
   - 자동 연동:
     - WORM 복식부기 분개: 차변 보통예금(`1001`), 대변 외상매출금(`1100`)
     - B2B 거래처 미수금 잔액(`Customer.outstanding_balance`) 자동 차감 (`-Amount`)

3. **VendorPayment (매입채무 지급 / AP)**
   - `ID`: ULID (`pmt_...`)
   - `VendorID`: 공급사/거래처 ID
   - `Amount`: 지급 금액
   - `PaymentMethod`: `BANK_TRANSFER`
   - `Status`: `POSTED`
   - 자동 연동:
     - WORM 복식부기 분개: 차변 외상매입금(`2100`), 대변 보통예금(`1001`)

4. **ExpenseClaim (비용 전표 및 정산)**
   - `ID`: ULID (`exp_...`)
   - `EmployeeID`: 신청자 식별자 (`emp_...` 또는 `user_id`)
   - `AccountCode`: 비용 계정과목 (예: `6001` 여비교통비, `6002` 복리후생비)
   - `Amount`: 비용 청구 금액
   - `Description`: 사용 목적/적요
   - `Status`: `PENDING` ➔ `APPROVED` / `REJECTED`
   - 승인 시 연동:
     - WORM 복식부기 분개: 차변 해당 비용(`AccountCode`), 대변 보통예금/미지급금(`1001`)

---

## 2. 복식부기 불변식 (WORM Invariants) 연동

모든 수금·지급·비용 승인은 기존의 `db.ValidateJournalEntry` 대차평형 검증기를 통과하여 단일 원자 트랜잭션으로 기록된다.
- **수금(AR) 분개**:
  - `Debit`: 보통예금(`1001`) +Amount
  - `Credit`: 외상매출금(`1100`) +Amount
- **지급(AP) 분개**:
  - `Debit`: 외상매입금(`2100`) +Amount
  - `Credit`: 보통예금(`1001`) +Amount
- **비용 승인 분개**:
  - `Debit`: 비용계정(`AccountCode`) +Amount
  - `Credit`: 보통예금(`1001`) +Amount

---

## 3. 단계별 실행 계획 (Standard 6-Step Pipeline)

1. **Step 1: IDL 계약 정의 (`idl/proto/billing/v1/billing.proto` 또는 `finance.proto`)**
   - `Account`, `PaymentReceipt`, `ExpenseClaim` 메시지
   - `ListAccounts`, `CreateAccount`, `RecordPaymentReceipt`, `SubmitExpenseClaim`, `ApproveExpenseClaim` RPC 정의
   - `./bin/grove idl gen` Kitex & gRPC 스텁 생성

2. **Step 2: Dual RDBMS 스키마 & sqlc 파이프라인**
   - `00008_finance_and_coa.sql` (PostgreSQL/LionSQL & MariaDB/MySQL)
   - `chart_of_accounts`, `payment_receipts`, `expense_claims` 테이블 DDL 및 표준 계정과목 시드 데이터
   - `internal/db/repository.go`에 `FinanceRepository` 인터페이스 확장 및 구현체 작성

3. **Step 3: 도메인 서비스 구현 (`services/billing` 또는 `services/finance`)**
   - 계정과목 조회/등록, 수금 처리 및 거래처 미수금 차감, 비용 전표 승인 및 복식부기 분개 연동

4. **Step 4: Hybrid Bridge & 모듈 생명주기**
   - `internal/bridge/bridge.go`에 `FinanceBridge` (또는 BillingBridge 확장) 연결
   - `internal/module/module.go`에 라우트 등록 (`/api/finance/accounts`, `/api/finance/receipts`, `/api/finance/expenses`)

5. **Step 5: Hermetic E2E 테스트 통합 (`internal/hermetic/harness.go`)**
   - 수금(AR) 발생 ➔ 외상매출금 대차평형 분개 확인 ➔ 거래처 미수금 감소 검증
   - 비용 전표 신청 ➔ 승인 ➔ 비용/현금 대차평형 분개 검증 (< 1ms 보장)

6. **Step 6: 3단계 파이프라인 검증 및 동기화**
   - Build ➔ Hermetic & Race Test ➔ Commit & Push
   - `TODO.md` (항목 2.3 완료) 갱신 및 직후 마일스톤(2.3.1 UI 프레임 개선)으로 전환
