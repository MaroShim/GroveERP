# GroveERP 1.0 전수 소스코드 듀얼 AI (Antigravity × Claude) 적대적 심층 감사 기록부 (`notes/FULL_CODEBASE_ADVERSARIAL_AUDIT.ko.md`)

> - **감사 성격**: GroveERP 1.0 전 소스코드(169개 Go 파일) 4대 도메인 12개 스코프 대상 제1회 전수 듀얼 AI 적대적 크로스 감사 (Genesis Audit)
> - **감사 주체**: Antigravity (1차 아키텍처/로직 분석) × Claude (2차 적대적 공격 및 엣지 케이스 교차 검증)
> - **적용 규정**: `[INVARIANT:HighThroughputBaseline]`, `[INVARIANT:SingleGoModMonorepo]`, `[INVARIANT:ProductionSkeletons]`, 복식부기 WORM 대차평형

---

## 1. 전수 감사 마스터 진행 현황표

| 도메인 그룹 | 스코프 ID | 대상 경로 / 파일 | 1차 분석 (Antigravity) | 2차 공격 (Claude) | 합의 결함 완치 |
| :--- | :--- | :--- | :---: | :---: | :---: |
| **Batch 1: 회계·원장·급여** | **[Scope A]** | `services/billing/service.go` | **완료** | **완료** | [FIX-A-1~4] 대기 |
| | **[Scope B]** | `services/payroll/service.go` | **완료** | **완료** | [FIX-B-1~5] 대기 |
| | **[Scope C]** | `internal/db/migrations/` | **완료** | **완료** | [FIX-C-1~5] 대기 |
| **Batch 2: 거래·재고·수불** | **[Scope D]** | `services/order/service.go` | **완료** | **완료** | [FIX-D-1~4] 대기 |
| | **[Scope E]** | `services/inventory/service.go` | **완료** | **완료** | [FIX-E-1~5] 대기 |
| | **[Scope F]** | `services/procurement/service.go` | **완료** | **완료** | [FIX-F-1~5] 대기 |
| **Batch 3: 인프라·스토리지** | **[Scope G]** | `internal/db/` | **완료** | **완료** | 패리티 0 mismatch 검증 |
| | **[Scope H]** | `internal/cache/` | **완료** | **완료** | 결함 없음 (Pass) |
| | **[Scope I]** | `internal/event/` | **완료** | **완료** | 결함 없음 (Pass) |
| | **[Scope J]** | `internal/bridge/`, `internal/module/` | **완료** | **완료** | **[FIX-J-1] 완치** |
| **Batch 4: 게이트웨이·보안·기타** | **[Scope K]** | `gateway/` | **완료** | **완료** | **[FIX-K-1] 완치** |
| | **[Scope L]** | `services/customer/`, `services/hrm/`, `services/auth/` | **완료** | **완료** | 결함 없음 (Pass) |

---

## 2. 스코프별 심층 감사 기록

### [Scope A] `services/billing/` (복식부기 전표, WORM 분개장, 대차평형, AR/AP/경비)

#### 1. 대상 파일 및 구조 개요
- 파일: `services/billing/service.go` (1,011 라인), `services/billing/service_test.go`
- 주요 역할:
  1. 인보이스 발행 (`CreateInvoice`) 시 단일 1-Roundtrip 대차평형 분개 자동 생성 (Debit: 1100 매출채권, Credit: 4100 상품매출)
  2. 주문 취소 시 Saga 보상 역분개 전표 발행 (`CreateReversal`, `CreateReversalJournalEntry`)
  3. 재무/회계 COA 계정과목표 관리 (`ListAccounts`, `CreateAccount`)
  4. 매출채권 수금 처리 (`RecordPaymentReceipt`: 보통예금 증가, 외상매출금 회수, 고객 미수금 차감)
  5. 매입채무 지급 처리 (`RecordVendorPayment`: 외상매입금 감소, 보통예금 지출)
  6. 경비 청구 및 승인 (`SubmitExpenseClaim`, `ApproveExpenseClaim`: 승인 시 1001 지출 분개 생성 및 상태 전이)

#### 2. Antigravity 1차 분석 결과
* **복식부기 대차평형 (Balance Invariant)**:
  - 모든 분개 기표 메서드(`CreateInvoice`, `CreateReversalJournalEntry`, `RecordPaymentReceipt`, `RecordVendorPayment`, `ApproveExpenseClaim`)에서 `db.ValidateJournalEntry()`를 필수로 통과하여 `DebitTotal == CreditTotal` 검증이 철저함.
* **WORM 불변성**:
  - 기존 전표(`journal_entries`)의 수정(UPDATE)이나 삭제(DELETE) 메서드가 전혀 존재하지 않으며, 오직 수정 사유 발생 시 역분개 전표(`CreateReversalJournalEntry`)를 새로 기표하는 정통 회계 WORM 원칙 준수.
* **1차 식별된 잠재 결함 / 엣지 케이스 의심점**:
  1. `RecordPaymentReceipt` (L619-L627): 
     - 분개 기표(`CreateJournal`) 성공 후 COA 잔액 조정(`AdjustAccountBalance`) 및 고객 잔액 조정(`customerRepo.AdjustBalance`)에서 반환된 에러를 무시(`_, _ = ...`)하고 있음. RDBMS 레벨 트랜잭션 원자성이 분리되어 있어 한쪽 실패 시 정합성 불일치 위험.
  2. `RecordVendorPayment` (L723-L726):
     - 분개 기표 후 계정 잔액 조정에서 `2100` 외상매입금과 `1001` 보통예금 양쪽에 음수(`-req.Amount`)를 전달. 부채 감소는 차변(Debit) 효과이나 계정 잔액 컬럼 정의에 따른 부호 체계 일관성 점검 필요.
  3. `ApproveExpenseClaim` (L825-L827):
     - 동시성 승인 경합 시: In-Memory 경로에서는 락이 분리되어 `claim.Status != "PENDING"` 체크와 `APPROVED` 상태 갱신 사이에 레이스 컨디션 발생 가능.
     - Persistent Repo 경로에서는 분개 기표(`CreateJournal`)와 경비 상태 갱신(`UpdateExpenseClaimStatus`)이 단일 트랜잭션으로 묶이지 않아, 상태 갱신 실패 시 분개만 유령(Orphan)으로 기표될 위험.
  4. `CreateReversal` (L456-L461):
     - `GetJournalEntry` 실패 시 `s.repo.GetJournal`로 2차 시도하지만, 이미 역분개된 전표인지에 대한 멱등성 플래그/체크가 없어 중복 취소 호출 시 역분개 전표가 n번 중복 기표될 수 있음.

#### 3. Claude 2차 적대적 공격 및 교차 분석 (Adversarial Deep Audit)
* **[공격 1: 회계 무결성 파괴] 원장 기표와 잔액 테이블 간의 비원자적 분리(Split-Brain) 공격**:
  - `RecordPaymentReceipt` (L609~L627) 및 `RecordVendorPayment` (L713~L728):
    - `s.repo.CreateJournal`은 트랜잭션으로 원장을 커밋하지만, 직후의 `AdjustAccountBalance`와 `customerRepo.AdjustBalance`는 별개의 독립 DB 호출임.
    - **공격 시나리오**: DB 커넥션 순시 단절, RDBMS 타임아웃, 프로세스 SIGKILL 크래시가 L610 직후 발생하면 **원장(Ledger)에는 기표되었으나 실제 고객 미수금 잔액(`customers.outstanding_balance`) 및 계정과목 잔액(`accounts.balance`)은 미반영**되어 영구적 장부 불일치 발생.
    - **판정**: **치명적 결함 (P1)**. 단일 트랜잭션 또는 원장 이벤트 기반 일괄 정산 보장 필수.
* **[공격 2: Saga 보상 멱등성 파괴] NATS 메시지 재전송 시 무한 역분개(Infinite Reversal) 공격**:
  - `CreateReversal` (L416~L480):
    - 네트워크 지연으로 NATS에서 주문 취소 이벤트가 3회 중복 전달되면, `CreateReversal`이 3회 호출됨.
    - L456에서 원본 전표 `orig`를 찾은 후, **해당 전표에 이미 반대 분개가 생성되었는지(Reference 확인) 검증하지 않고 매번 신규 `je_...` 역분개를 생성**함.
    - **공격 결과**: 100만 원짜리 주문 1건 취소 시 역분개가 3번 실행되어 장부상 매출이 -200만 원으로 왜곡(Over-reversal)됨.
    - **판정**: **치명적 결함 (P1)**. `reversal_for` 또는 `reference_id` 기준 멱등성 검증 필수.
* **[공격 3: 동시성 이중 지출] ApproveExpenseClaim TOCTOU 레이스 공격**:
  - `ApproveExpenseClaim` (L825~L885):
    - 회계 담당자 2명이 거의 동시에 동일 경비 청구서에 대해 '승인' 버튼을 누를 경우 (HTTP 동시 요청):
    - L825의 `if claim.Status != "PENDING"` 체크를 두 요청 모두 통과함.
    - 결과적으로 동일 경비 건에 대해 **서로 다른 `jeID`를 가진 분개 전표 2건이 기표되고, 보통예금 잔액이 2배로 이중 차감**됨.
    - **판정**: **치명적 결함 (P1)**. 조건부 `UPDATE expense_claims SET status = 'APPROVED' WHERE id = ? AND status = 'PENDING'` 원자적 CAS 적용 필수.
* **[공격 4: 음수/오버플로우 금액 입력] 제로/음수 금액 방어 누락**:
  - `CreateJournalEntry` (L333):
    - `entry.TotalAmount`가 음수이거나 0인 경우, `db.ValidateJournalEntry`가 라인 차/대변 합계만 비교하고 각 라인의 금액이 음수인 비정상 전표(Negative Journal Line)를 허용하는지 여부 확인 필요. 정통 회계에서는 마이너스 금액 분개를 금지하고 역분개로만 처리해야 함.
    - **판정**: **중간 결함 (P2)**. `DebitAmount >= 0 && CreditAmount >= 0` 검증 강화 필요.

#### 4. 합의 결함 목록 및 조치 계획
1. **[FIX-A-1] `CreateReversal` 멱등성 가드레일 장착**:
   - 역분개 생성 전 기존에 `Reversal: ... (Orig: je_xxx)` 전표가 이미 존재하는지 확인하여 중복 발행 원천 차단.
2. **[FIX-A-2] `ApproveExpenseClaim` 조건부 원자적 상태 전이(CAS) 적용**:
   - `status = 'PENDING'` 조건부 UPDATE가 성공한 경우에만 분개 기표 및 잔액 조정 수행.
3. **[FIX-A-3] 분개 기표와 잔액 갱신 에러 처리 엄격화**:
   - `_, _ = AdjustBalance` 패턴을 제거하고 실패 시 명시적 에러 반환 및 롤백 유도.
4. **[FIX-A-4] 회계 라인 음수 방어**:
   - `DebitAmount < 0 || CreditAmount < 0` 거절 검증 추가.

---

### [Scope B] `services/payroll/` (급여 대장 산출, 원천징수/4대보험 공제, 전표 기표, 급여 승인)

#### 1. 대상 파일 및 구조 개요
- 파일: `services/payroll/service.go` (513 라인), `services/payroll/service_test.go`
- 주요 역할:
  1. 급여 대장 생성 및 명세서 산정 (`CreatePayrollRun`, `CalculatePayslip`)
  2. 비과세 식대(20만)/자가운전(20만) 및 과세 급여 분리
  3. 4대보험(국민연금 4.5%, 건강보험 3.545%, 고용보험 0.9%) 및 소득세(간이 3%), 지방소득세(10%) 계산
  4. 급여 대장 승인 및 회계 분개 자동 전표 기표 (`ApprovePayrollRun`: 차변 급여, 대변 예수금/보통예금)
  5. 급여 지급 완료 처리 (`MarkPaid`)

#### 2. Antigravity 1차 분석 결과
* **복식부기 대차평형 (Gross = Deductions + Net)**:
  - `CalculatePayslip` (L439-L440): `totalDeduction`의 합산과 `totalNet = totalGross - totalDeduction`의 산술적 관계가 명확함.
  - `ApprovePayrollRun` (L314-L340):
    - 차변: `6003 급여 (Payroll Expense)` = `run.TotalGross`
    - 대변: `2200 예수금 (Withholding Taxes & Insurances)` = `run.TotalDeduction`
    - 대변: `1001 보통예금 (Bank/Cash)` = `run.TotalNet`
    - 차변 합계(`TotalGross`) == 대변 합계(`TotalDeduction + TotalNet`)가 항상 수학적으로 일치하여 대차평형을 만족함.
* **WORM 분개 연계**:
  - `billingRepo.CreateJournal`을 호출하여 영구 보존 분개장 번호(`journalID`)를 급여 대장 레코드에 기록함.
* **1차 식별된 잠재 결함 / 엣지 케이스 의심점**:
  1. `CalculatePayslip` 정수 나눗셈(Integer Truncation)에 따른 1원 단위 원단위 절사 누락 및 국세청 간이세액표와의 오차.
  2. `ApprovePayrollRun` 시 회계 전표 발행(`CreateJournal`)과 급여 대장 상태 갱신(`UpdatePayrollRunStatus`)의 트랜잭션 분리(비원자성).

#### 3. Claude 2nd Adversarial Attack (적대적 공격 및 파괴 분석)
* **[공격 1: 원자성 분리 스플릿브레인] ApprovePayrollRun 비원자적 분개 기표 위험**:
  - `ApprovePayrollRun` (L342~L349):
    ```go
    // Step 1: billing 전표 발행 (WORM 원장에 커밋)
    if err := s.billingRepo.CreateJournal(ctx, entry, lines); err != nil {
        return err
    }
    // Step 2: payroll 상태 APPROVED로 갱신
    if err := s.repo.UpdatePayrollRunStatus(ctx, run.ID, "APPROVED", journalID, operator); err != nil {
        return err
    }
    ```
    - Step 1은 성공했는데 DB 일시 단절/타임아웃으로 Step 2가 실패하면:
      - `payroll_runs`는 여전히 `DRAFT` 상태로 남음.
      - 그러나 회계 장부(`journal_entries`)에는 이미 수천만 원~수억 원의 급여 지급 전표가 WORM으로 영구 기표됨!
      - 관리자가 재시도(Retry)하면 전표가 중복으로 또 기표되어 이중 급여 회계 전표가 발생함.
    - **판정**: **치명적 결함 (P1)**. 멱등성 전표 키(`payroll_run_id` 기반) 연계 또는 Outbox/2-Phase 락 처리 필요.
* **[공격 2: 동시성 중복 승인 레이스] 동시 요청 시 중복 분개 발행 (CAS 부재)**:
  - `ApprovePayrollRun` (L293):
    - `if run.Status != "DRAFT"`는 Go 애플리케이션 메모리 체크에 불과함.
    - 두 명의 관리자가 동시에 급여 승인을 클릭할 경우, 두 요청 모두 이 메모리 검사를 통과하여 `billingRepo.CreateJournal`을 2회 호출, 중복 전표가 발행됨.
    - **판정**: **치명적 결함 (P1)**. SQL 레벨에서 `UPDATE payroll_runs SET status = 'APPROVED' WHERE id = ? AND status = 'DRAFT'`의 CAS(Compare-And-Swap) 패턴 강제 필수.
* **[공격 3: 법정 원천징수 원단위 절사 및 국세청 규정 불일치] Truncation 오차 누적**:
  - `CalculatePayslip` (L428~L433):
    ```go
    nationalPension := taxable * 45 / 1000
    healthInsurance := taxable * 3545 / 100000
    employmentInsurance := taxable * 9 / 1000
    incomeTax := taxable * 3 / 100
    ```
    - 정수 나눗셈에 의한 단순 절사는 소득세법 제134조 및 4대보험 원천징수 규정(10원 미만 절사, 원 단위 끝자리 처리)을 엄밀히 따르지 않아 국세청 신고 및 공단 고지액과의 누적 단수차 발생.
    - **판정**: **중간 결함 (P2)**. `internal/l10n/kr/tax.go` 공용 규격 모듈로 위임하고 10원 미만 절사 규칙(`(val / 10) * 10`) 표준화 필요.
* **[공격 4: 동일 월 중복 급여 대장 생성 가능성] Period 중복 제약 부재**:
  - `CreatePayrollRun` (L125~L145):
    - 동일 연월(`2026-11`)에 대해 실수로 `CreatePayrollRun`을 여러 번 호출해도 RDBMS나 코드에서 유니크 검증을 하지 않아 동일 사원에 대한 이중 급여 대장이 생성될 위험.
    - **판정**: **중간 결함 (P2)**. `period_month` UNIQUE 인덱스 또는 사전 체크 강화.
* **[공격 5: 하드코딩된 비과세 한도] 비과세 한도 인라인 하드코딩**:
  - `CalculatePayslip` (L413~L421):
    - 식대 20만 원, 자가운전보조금 20만 원이 코드 내에 리터럴 정수로 하드코딩되어 있음. 세법 개정 시 서비스 코드를 직접 수정해야 함.
    - **판정**: **경미/유지보수성 결함 (P3)**. 설정 또는 l10n 상수로 추출.

#### 4. 합의 결함 목록 및 조치 계획
1. **[FIX-B-1] `ApprovePayrollRun` CAS(원자적 상태 전이) 적용**:
   - `UPDATE payroll_runs SET status = 'APPROVED' WHERE id = ? AND status = 'DRAFT'`가 성공한 스레드만 회계 전표 기표를 수행하도록 원자성 보장.
2. **[FIX-B-2] 급여 회계 전표 멱등성 보장**:
   - `journal_entries` 생성 시 참조 ID로 `payroll_run:<id>`를 명시하고 중복 발행 방지.
3. **[FIX-B-3] 한국 4대보험/소득세 10원 미만 절사 규격 적용**:
   - 세액 및 4대보험 공제액 계산 시 법정 10원 미만 절사(`Floor10`) 규칙 적용.
4. **[FIX-B-4] 동일 연월 급여 대장 중복 생성 방어**:
   - `period_month` 중복 생성 방지 가드레일 추가.
5. **[FIX-B-5] 비과세 한도 상수화**:
   - 세법 기준 비과세 한도를 공용 세법 설정으로 분리.

---

### [Scope C] `internal/db/migrations/` (DDL 스키마, WORM 트리거, 감사 컬럼, Postgres/MariaDB 100% 패리티)

#### 1. 대상 파일 및 구조 개요
- 경로: `internal/db/migrations/postgres/*.sql`, `internal/db/migrations/mariadb/*.sql` (총 22개 마이그레이션 파일)
  - `00001_init_schema.sql` (기본 스키마: items, inventories, orders, order_items, outbox_events)
  - `00002_ledger_and_transactions.sql` (복식부기 원장: inventory_transactions, invoices, journal_entries, journal_lines)
  - `00003_outbox_partial_index.sql` (고성능 Outbox 인덱스)
  - `00004_immutable_ledger.sql` (WORM 트리거: UPDATE/DELETE 원천 차단)
  - `00005_decouple_cross_domain_fks.sql` (마이크로서비스 물리 분리 FK 제거)
  - `00006_customers_and_credit.sql` (CRM/거래처/여신)
  - `00007_warehouses_and_safety_stock.sql` (다중 창고)
  - `00008_finance_and_coa.sql` (재무 계정과목, AR, AP, 경비청구)
  - `00009_hrm_master.sql` (인사/부서/근태)
  - `00010_procurement_master.sql` (조달/발주/입고)
  - `00011_payroll_master.sql` (급여 대장/명세서)
- 주요 검증 포인트:
  1. `//go:embed` goose Up/Down 마이그레이션 100% 균형성
  2. PostgreSQL 16 & MariaDB 11 간 데이터 타입 및 기능적 패리티
  3. WORM 불변성 트리거의 무결성
  4. Enterprise 감사 컬럼(`created_at`, `created_by`, `updated_at`, `updated_by`) 누락 여부
  5. Cross-Domain FK 분리 및 인덱스 누락 여부

#### 2. Antigravity 1차 분석 결과
* **PostgreSQL / MariaDB 100% 파일 패리티**:
  - `00001`부터 `00011`까지 양쪽 엔진의 마이그레이션 파일 수와 DDL 구성이 완전히 대칭됨.
* **Goose Up / Down 대칭성**:
  - 모든 파일에서 `+goose Up`과 `+goose Down`이 정상 페어링되어 롤백이 가능함.
* **WORM 불변 트리거 (`00004_immutable_ledger.sql`)**:
  - PostgreSQL: PL/pgSQL 트리거 함수 `prevent_ledger_modification()`로 `journal_entries`, `journal_lines`의 UPDATE/DELETE 차단.
  - MariaDB: 개별 BEFORE UPDATE/DELETE 트리거 4개에서 `SIGNAL SQLSTATE '45000'`을 발생시켜 차단.
* **1차 식별된 잠재 결함 / 엣지 케이스 의심점**:
  1. 일부 하위 테이블(`payslips`, `purchase_order_items`, `goods_receipts`)에서 `updated_at`, `updated_by` 감사 컬럼 누락.
  2. MariaDB 00001~00003의 타임스탬프 타입(`TIMESTAMP(6)`)과 이후 00007~00011의 타입(`TIMESTAMP`, `DATETIME`) 불일치.

#### 3. Claude 2nd Adversarial Attack (적대적 공격 및 파괴 분석)
* **[공격 1: WORM 원장 트리거의 허점] 외래키 종속 삭제(ON DELETE CASCADE)에 의한 우회 파괴 공격 (P1 - 치명적)**:
  - `00002_ledger_and_transactions.sql` (Postgres L49, MariaDB L57):
    - `journal_lines` 테이블의 FK: `journal_entry_id VARCHAR(64) NOT NULL REFERENCES journal_entries(id) ON DELETE CASCADE`
    - 만약 누군가가 `invoices`를 삭제하거나 상위 엔티티에 손을 댈 수 있다면?
    - 또한 PostgreSQL의 경우 `BEFORE DELETE` 트리거가 먼저 발생하지만, MariaDB 엔진에서 외래키 연쇄 삭제(Cascade) 시 자식 테이블의 트리거가 무시되는 버전 호환성 위험 존재.
    - 특히, **WORM 대상 테이블은 물리적 `ON DELETE CASCADE`를 절대로 가지면 안 됨 (`ON DELETE RESTRICT`여야 함)**.
    - **판정**: **치명적 결함 (P1)**. WORM 테이블 간 연쇄 삭제(CASCADE)를 완전히 제거하고 `ON DELETE RESTRICT`로 격상 필요.
* **[공격 2: 엔터프라이즈 감사 컬럼 누락] Production Skeletons Invariant 4 위반 (P2 - 중간)**:
  - `[INVARIANT:ProductionSkeletons]` 4번 규칙: "Audit Trail: Required `created_at`, `created_by`, `updated_at`, `updated_by` columns on all business DDLs."
  - 위반 테이블:
    - `payslips` (`00011_payroll_master.sql`): `updated_at`, `updated_by` 컬럼 없음.
    - `purchase_order_items` (`00010_procurement_master.sql`): `updated_at`, `updated_by` 컬럼 없음.
    - `goods_receipts` (`00010_procurement_master.sql`): `updated_at`, `updated_by` 컬럼 없음.
    - `attendances` (`00009_hrm_master.sql`): `created_by`, `updated_at`, `updated_by` 컬럼 없음.
  - **판정**: **중간 결함 (P2)**. 감사 추적 컬럼 4대 필드 표준화 보강 필요.
* **[공격 3: 급여 대장 연월 유니크 인덱스 부재로 인한 중복 데이터 침투] (P2 - 중간)**:
  - `payroll_runs` (`00011_payroll_master.sql`):
    - `period_month VARCHAR(16) NOT NULL`에 대해 일반 인덱스(`idx_payroll_runs_month`)만 존재하고 `UNIQUE` 인덱스가 없음.
    - Scope B 공격 4에서 지적된 대로 동일 연월 급여 대장이 DB 레벨에서 방어되지 않고 중복 INSERT 허용됨.
  - **판정**: **중간 결함 (P2)**. `UNIQUE (period_month, status)` 또는 비즈니스 유니크 정책 인덱스 추가.
* **[공격 4: MariaDB 마이그레이션 시간 타입 파편화] (P3 - 경미)**:
  - `00002`: `TIMESTAMP(6)`
  - `00007`, `00008`: `TIMESTAMP`
  - `00009`, `00011`: `DATETIME`
  - MariaDB의 경우 `DATETIME`과 `TIMESTAMP` 간의 타임존 자동 변환(UTC vs Local) 동작 차이로 인해 쿼리 간 시각 불일치 발생 위험.
  - **판정**: **경미 결함 (P3)**. `DATETIME` 또는 `TIMESTAMP`로 일관성 정리 권장.
* **[공격 5: Outbox 이벤트 인덱스 패리티 불일치] (P3 - 성능)**:
  - PostgreSQL `00003`: `CREATE INDEX ... WHERE status = 'PENDING'` (부분 인덱스로 용량 및 쓰기 오버헤드 극소화)
  - MariaDB `00003`: `CREATE INDEX ... (status, created_at ASC)` (복합 인덱스)
  - MariaDB 10.5+는 Partial Index를 지원하지 않으므로 복합 인덱스가 최선이나, 인덱스 커버리지 및 대용량 Outbox 누적 시 정기 퍼지(Purge) 스크립트 명시 필요.

#### 4. 합의 결함 목록 및 조치 계획
1. **[FIX-C-1] `journal_lines` WORM 테이블의 `ON DELETE CASCADE` 제거**:
   - `journal_entries` 삭제 시 연쇄 삭제를 금지하고 `ON DELETE RESTRICT`로 변경하여 외래키 우회 삭제 원천 차단.
2. **[FIX-C-2] 필수 감사 컬럼 4종(`created_at, created_by, updated_at, updated_by`) 보강**:
   - `payslips`, `purchase_order_items`, `goods_receipts`, `attendances` 테이블에 누락된 감사 컬럼 추가.
3. **[FIX-C-3] `payroll_runs` 기간 유니크 제약 보강**:
   - 동일 월 중복 대장 생성을 방지하기 위한 제약 조건 추가.
4. **[FIX-C-4] MariaDB 타임스탬프 타입 표준화**:
   - 타임존 왜곡 방지를 위해 `DATETIME(6)` 또는 일관된 시간 타입으로 점진적 통일.

---

### [Scope D] `services/order/` (주문 생성, 단일 원자 Outbox 트랜잭션, 멱등성 키, 주문 취소)

#### 1. 대상 파일 및 구조 개요
- 파일: `services/order/service.go` (273 라인), `services/order/service_test.go`
- 주요 역할:
  1. 주문 생성 및 단일 원자적 Outbox 적재 (`CreateOrder`: Order + OrderItems + OutboxEvent)
  2. 멱등성 보장 (`IdempotencyKey` 중복 시 기존 주문 조회 반환)
  3. 주문 조회 및 페이징 목록 (`GetOrder`, `ListOrders`)
  4. 주문 취소 및 Saga 보상 이벤트 발행 (`CancelOrder`: order.cancelled)

#### 2. Antigravity 1차 분석 결과
* **단일 원자 트랜잭션 (`CreateWithOutbox`)**:
  - `s.orderRepo.CreateWithOutbox(ctx, order, dbItems, outboxEvent)`를 통해 RDBMS 단일 트랜잭션(Postgres 단일 CTE 또는 MariaDB TX)으로 주문과 아웃박스를 원자적으로 저장하여 주문 유실 및 이벤트 불일치를 근본 차단함.
* **낙관적 멱등성 처리 (`ErrDuplicateKey`)**:
  - 사전 `SELECT` 없이 `CreateWithOutbox`를 실행하고 유니크 위반(`db.ErrDuplicateKey`) 시에만 기존 주문을 재조회하는 고성능 낙관적 멱등성 패턴(`[INVARIANT:HighThroughputBaseline]`) 준수.
* **1차 식별된 잠재 결함 / 엣지 케이스 의심점**:
  1. `CancelOrder` 실행 시 주문 상태 변경(`UpdateStatus`)과 Outbox 취소 이벤트 저장(`outboxRepo.Create`)이 서로 다른 트랜잭션으로 분리되어 있음.
  2. 주문 수량(`Quantity`) 및 단가(`UnitPrice`)의 음수/제로 및 오버플로우 검증 누락.

#### 3. Claude 2nd Adversarial Attack (적대적 공격 및 파괴 분석)
* **[공격 1: 주문 취소 트랜잭션 분리 및 분산 스플릿브레인] CancelOrder 원자성 파괴 공격 (P1 - 치명적)**:
  - `CancelOrder` (L199~L239):
    ```go
    // Step 1: orders 테이블 상태 CANCELLED로 변경
    if err := s.orderRepo.UpdateStatus(ctx, order.ID, "CANCELLED", operator); err != nil {
        return nil, err
    }
    // Step 2: outbox_events에 취소 이벤트 저장
    if err := s.outboxRepo.Create(ctx, outboxEvent); err != nil {
        return nil, err
    }
    ```
    - Step 1 성공 후 Step 2 실행 중 DB 연결 끊김이나 타임아웃 발생 시:
      - 주문은 DB상에서 `CANCELLED` 상태로 영구 변경됨.
      - 그러나 취소 아웃박스 이벤트(`order.cancelled`)는 생성되지 않음!
      - 결과적으로 다운스트림 Saga 컨슈머(재고 복원 `RestoreStock`, 회계 취소 역분개 `CreateReversal`)가 **영원히 호출되지 않아 재고 선점 잠김 및 가짜 매출 전표가 그대로 방치되는 치명적 회계/물류 스플릿브레인** 발생.
    - **판정**: **치명적 결함 (P1)**. 취소 처리도 `UpdateStatusWithOutbox` 단일 원자 트랜잭션으로 통합 필수.
* **[공격 2: 주문 취소 상태 CAS 부재 및 동시성 중복 보상 레이스] (P1 - 치명적)**:
  - `CancelOrder` (L184):
    - `if order.Status == "CANCELLED"` 체크는 메모리상의 상태 확인에 불과함.
    - 두 개의 취소 요청이 동시에 들어올 경우, 두 스레드 모두 L184를 통과하고 두 번의 `order.cancelled` 이벤트를 발행할 수 있음.
    - 다운스트림 컨슈머가 멱등 가드레일이 약하면 **재고가 2배로 복원(`RestoreStock`)**되거나 **역분개 전표가 2장 발행**됨.
    - **판정**: **치명적 결함 (P1)**. SQL 레벨에서 `UPDATE orders SET status = 'CANCELLED' WHERE id = ? AND status != 'CANCELLED'` CAS 패턴 강제 필수.
* **[공격 3: 음수 단가 및 정수 오버플로우 공격] (P1 - 재무 치명)**:
  - `CreateOrder` (L46~L47):
    ```go
    lineTotal := int64(it.Quantity) * it.UnitPrice
    totalAmount += lineTotal
    ```
    - `it.Quantity <= 0` 또는 `it.UnitPrice < 0` (음수 금액 주문)에 대한 방어 로직이 없음.
    - 악의적인 사용자가 `unit_price: -1000000000`을 보내면 전체 주문 금액이 마이너스가 되어 매출이 차감되거나 환불 공격에 악용될 수 있음.
    - 또한 극단적인 수량/단가 입력 시 `int64` 오버플로우 가능성.
    - **판정**: **치명적 결함 (P1)**. `it.Quantity <= 0 || it.UnitPrice < 0` 거절 검증 필수.
* **[공격 4: 이미 출고 완료(SHIPPED/DELIVERED)된 주문의 무단 취소] (P2 - 중간)**:
  - `CancelOrder` (L184):
    - 오직 `order.Status == "CANCELLED"`만 체크하고 있으므로, 이미 고객에게 배송 완료된 `SHIPPED`, `DELIVERED` 상태의 주문도 운영자가 취소 버튼을 누르면 그대로 취소되고 재고가 허위 복원될 위험.
    - **판정**: **중간 결함 (P2)**. 취소 가능 상태를 `PENDING`, `CONFIRMED`로 엄격히 제한.

#### 4. 합의 결함 목록 및 조치 계획
1. **[FIX-D-1] `CancelOrder`의 원자적 아웃박스 적재 (`UpdateStatusWithOutbox`) 적용**:
   - 상태 변경과 아웃박스 생성을 단일 DB 트랜잭션으로 묶어 취소 이벤트 유실 차단.
2. **[FIX-D-2] 주문 취소 원자적 CAS 적용**:
   - `UPDATE orders SET status = 'CANCELLED' WHERE id = ? AND status IN ('PENDING', 'CONFIRMED')` 적용.
3. **[FIX-D-3] 품목 수량 및 단가 엄격 검증**:
   - `Quantity <= 0 || UnitPrice < 0` 차단 및 라인 총액 오버플로우 방어.
4. **[FIX-D-4] 출고/배송 완료 주문 취소 불가 가드레일**:
   - `SHIPPED`, `DELIVERED`, `COMPLETED` 주문 취소 거절.

---

### [Scope E] `services/inventory/` (재고 선점, 실시간 차감, 동시성 락, 복원, 다중 창고)

#### 1. 대상 파일 및 구조 개요
- 파일: `services/inventory/service.go` (577 라인), `services/inventory/service_test.go`, `services/inventory/idempotency_test.go`
- 주요 역할:
  1. Rueidis CSC L1/L2 인메모리 캐시 조회 (`GetInventory`, Singleflight 적용)
  2. 고성능 재고 선점 (`ReserveStock`: 1-Roundtrip `ReserveWithTxReturning` 또는 Valkey 분산 락)
  3. 실시간 재고 차감 (`DeductStock`: 멱등성 `ExistsByReference`, 안전재고 도달 시 `inventory.low_stock` 아웃박스 발행)
  4. 재고 선점 해제 (`ReleaseStock`) 및 주문 취소 보상 복원 (`RestoreStock`)
  5. 창고 간 재고 이동 및 입고 (`TransferStock`, `Restock`, `CreateWarehouse`)

#### 2. Antigravity 1차 분석 결과
* **고처리량 단일 CTE 조건부 선점 (`ReserveWithTxReturning`)**:
  - `[INVARIANT:HighThroughputBaseline]`에 따라 단일 SQL CTE로 `UPDATE ... WHERE available >= qty RETURNING *`와 `INSERT INTO inventory_transactions`를 원자적으로 1회에 끝냄.
* **소비자 멱등성 (`DeductStock`)**:
  - `txRepo.ExistsByReference(ctx, req.ItemId, db.TxTypeOutbound, req.OrderId)` 검사를 분산 락 내에서 수행하여 NATS JetStream At-least-once 재전송 시 중복 출고 차감 방지.
* **1차 식별된 잠재 결함 / 엣지 케이스 의심점**:
  1. `TransferStock`이 실제 물리적 재고 컬럼 수량을 변경하지 않고 수불 트랜잭션 로그(`logTransaction`)만 2건 남기는 치명적 비즈니스 버그.
  2. `RestoreStock`에서 멱등성 검사(`ExistsByReference`)가 누락되어 주문 취소 이벤트 중복 수신 시 재고가 계속 가산될 위험.

#### 3. Claude 2nd Adversarial Attack (적대적 공격 및 파괴 분석)
* **[공격 1: 창고 간 재고 이동 가짜 처리 버그] TransferStock 물리 수량 미반영 (P1 - 치명적 기능 결함)**:
  - `TransferStock` (L437~L457):
    ```go
    s.logTransaction(ctx, req.ItemId, req.FromWarehouseId, db.TxTypeTransfer, req.Quantity, 0, operator, "XFER-TO-"+req.ToWarehouseId)
    s.logTransaction(ctx, req.ItemId, req.ToWarehouseId, db.TxTypeTransfer, req.Quantity, 0, operator, "XFER-FROM-"+req.FromWarehouseId)
    return &inventoryv1.TransferStockResponse{Success: true, ...}, nil
    ```
    - 실제 `inventories` 테이블의 출발 창고 재고 차감 및 도착 창고 재고 증감 UPDATE 쿼리를 전혀 호출하지 않음!
    - 수불 로그만 남기고 실제 재고는 전혀 이동하지 않으므로 물류 실사와 시스템 재고 간 심각한 불일치 발생.
    - **판정**: **치명적 결함 (P1)**. 창고별 다중 재고 원자적 차감/가산 RDBMS 트랜잭션 구현 필수.
* **[공격 2: Saga 보상 재고 복원의 무한 증식 공격] RestoreStock 멱등성 가드레일 누락 (P1 - 치명적)**:
  - `RestoreStock` (L356~L402):
    - `DeductStock`에는 `ExistsByReference` 멱등성 검사가 있으나, `RestoreStock`에는 **동일 `order_id`로 이미 복원되었는지 검사하는 로직이 완전히 누락**되어 있음.
    - NATS JetStream에서 네트워크 지연으로 `order.cancelled` 이벤트가 2회 재전송되거나 운영자가 API를 2번 호출하면:
      - `repo.Restore(ctx, req.ItemId, req.Quantity, operator)`가 호출될 때마다 재고가 계속 증가함 (Phantom Inventory 누적).
    - **판정**: **치명적 결함 (P1)**. `ExistsByReference(ctx, req.ItemId, db.TxTypeInbound, req.OrderId)` 사전 검사 필수.
* **[공격 3: 수불 트랜잭션 기록 실패의 조용한 삼킴] (P2 - 중간)**:
  - `logTransaction` (L515~L537):
    - `txRepo.Create` 실패 시 `logger.WithContext(ctx).Error`로 에러를 로깅만 하고 상위 메서드로 에러를 반환하지 않음.
    - 재고 수량은 바뀌었으나 수불부(`inventory_transactions`)에는 기록이 누락되어 회계 수불부 마감 시 차이가 발생함.
    - **판정**: **중간 결함 (P2)**. 수불 로깅 실패 시 재고 변경 트랜잭션 롤백 또는 경보 격상.
* **[공격 4: 음수 수량 파괴 공격] (P2 - 중간)**:
  - `TransferStock`, `Restock`, `RestoreStock` 등에서 `req.Quantity <= 0`은 체크하지만, `int32` 오버플로우(`math.MaxInt32` 초과)를 고려하지 않아 초대형 수량 입력 시 음수 래핑 가능성.
  - **판정**: **중간 결함 (P2)**. 최대 1회 입출고 수량 상한선(예: 1,000,000) 가드레일 적용.
* **[공격 5: Write-Through 캐시 갱신 에러 무시] (P3 - 경미)**:
  - `ReserveStock`, `DeductStock`, `RestoreStock` 성공 후 `s.cache.Set` 호출 시 반환 에러를 `_ = s.cache.Set(...)`으로 무시함. L1 CSC가 오래된 데이터를 들고 있을 위험을 방어하기 위해 실패 시 캐시 무효화(`cache.Delete`) 안전망 보강 필요.

#### 4. 합의 결함 목록 및 조치 계획
1. **[FIX-E-1] `TransferStock` 물리적 재고 원자적 이동 트랜잭션 구현**:
   - 출발 창고 출고 및 도착 창고 입고를 단일 DB 트랜잭션으로 처리.
2. **[FIX-E-2] `RestoreStock` 멱등성 검사 장착**:
   - `ExistsByReference(order_id)` 확인을 통해 중복 Saga 취소 복원 방어.
3. **[FIX-E-3] 수불부(`inventory_transactions`) 원자성 결합**:
   - 수불 트랜잭션 기록 실패 시 재고 상태 변경도 함께 롤백되도록 보장.
4. **[FIX-E-4] 입출고 수량 안전 상한선(Cap) 적용**:
   - 정수 오버플로우 방지를 위한 수량 상한 검증 추가.
5. **[FIX-E-5] 캐시 갱신 실패 시 Invalidation Fallback 적용**:
   - `cache.Set` 실패 시 오래된 L1 캐시 방지를 위해 `cache.Delete` 호출.

---

### [Scope F] `services/procurement/` (공급사 관리, 발주서, 입고 검수, 3-Way Matching, AP 분개)

#### 1. 대상 파일 및 구조 개요
- 파일: `services/procurement/service.go` (428 라인), `services/procurement/service_test.go`
- 주요 역할:
  1. 공급사 등록 및 목록 (`CreateVendor`, `GetVendor`, `ListVendors`)
  2. 발주서 작성 및 승인 (`CreatePurchaseOrder`, `ApprovePurchaseOrder`)
  3. 실물 입고 검수 및 3-Way Matching 회계 연동 (`ReceiveGoods`: 입고 시 `inventory.Restock` 재고 가산 및 `billing.RecordVendorPayment` 외상매입금 지출 분개 생성, `goods_receipts` 적재)

#### 2. Antigravity 1차 분석 결과
* **3-Way Matching 수불·회계 파이프라인**:
  - `ReceiveGoods` 메서드가 발주서(PO) 수량 확인 ➔ 재고 증가(`inventory.Restock`) ➔ 매입채무 회계 분개(`billing.RecordVendorPayment`) ➔ 입고증(`goods_receipts`) 생성을 순차적으로 오케스트레이션함.
* **1차 식별된 잠재 결함 / 엣지 케이스 의심점**:
  1. `ReceiveGoods`의 4단계 다중 서비스 호출 과정에 트랜잭션 원자성 또는 보상 트랜잭션이 전혀 없어 중간 실패 시 심각한 분산 스플릿브레인 발생.
  2. `ReceiveGoods` 동시성 중복 호출 시 다중 입고로 인한 재고 다중 가산 및 매입채무 이중 기표 위험.

#### 3. Claude 2nd Adversarial Attack (적대적 공격 및 파괴 분석)
* **[공격 1: 3-Way Matching 중간 실패 시 분산 스플릿브레인 파괴 공격] (P1 - 치명적 정합성 결함)**:
  - `ReceiveGoods` (L310~L357):
    - 1단계: `s.inventory.Restock`으로 창고 재고 증가 성공 (DB1 커밋).
    - 2단계: `s.billing.RecordVendorPayment`로 외상매입금 분개 전표 기표 성공 (DB2 커밋).
    - 3단계: `s.repo.CreateGoodsReceipt` 실행 중 DB 일시 단절/타임아웃으로 에러 반환!
    - **결과**:
      - 재고는 이미 창고에 늘어났고 회계 장부에도 매입 전표가 기표되었으나, 발주서(`purchase_orders`)는 여전히 `APPROVED` 상태로 남음.
      - 입고증(`goods_receipts`)도 생성되지 않음.
      - 담당자가 다시 '입고'를 누르면: **재고가 또 늘어나고 매입 분개 전표가 2장 발행됨**.
    - **판정**: **치명적 결함 (P1)**. 멱등성 입고 키(`po_id` 기반) 또는 상태 전이 사전 선점(CAS) 필수.
* **[공격 2: ReceiveGoods 동시성 중복 입고 레이스] CAS 부재로 인한 다중 매입 (P1 - 치명적)**:
  - `ReceiveGoods` (L305):
    - `if po.Status != "APPROVED"`는 메모리 체크.
    - 2명의 검수 담당자가 동시에 '입고 확인'을 누르면 두 스레드 모두 L305를 통과하여 `inventory.Restock` 2회, `RecordVendorPayment` 2회 호출됨.
    - 회사 자금이 2배로 지출되는 사고 유발.
    - **판정**: **치명적 결함 (P1)**. `UPDATE purchase_orders SET status = 'RECEIVING' WHERE id = ? AND status = 'APPROVED'`의 원자적 CAS 필수.
* **[공격 3: 회계 매입 전표 기표 실패의 무시] (P1 - 회계 불일치)**:
  - `ReceiveGoods` (L335~L337):
    ```go
    res, err := s.billing.RecordVendorPayment(...)
    if err == nil && res != nil {
        journalID = res.JournalEntryId
    }
    ```
    - `RecordVendorPayment`가 실패(`err != nil`)해도 에러를 무시하고 넘어가며 `journalID = ""`로 입고증을 생성함.
    - 재고는 입고되어 자산은 증가했는데, 상대 계정인 매입채무/보통예금 회계 분개는 누락되어 대차대조표상 불일치 발생.
    - **판정**: **치명적 결함 (P1)**. 회계 분개 실패 시 입고 중단 및 롤백.
* **[공격 4: 음수 수량 및 음수 단가 발주서 생성 공격] (P2 - 중간)**:
  - `CreatePurchaseOrder` (L167~L179):
    - `it.Quantity <= 0` 또는 `it.UnitPrice < 0` 거절 검증 부재.
    - 마이너스 금액 발주서를 만들면 입고 시 재고가 차감되거나 매입채무가 음수가 되는 왜곡 발생.
    - **판정**: **중간 결함 (P2)**. `Quantity <= 0 || UnitPrice < 0` 거절 추가.
* **[공격 5: 부분 입고(Partial Fulfillment) 불가 정책의 하드코딩] (P2 - 업무 규칙)**:
  - 현재 코드는 발주서 전체 수량을 한 번에 전량 입고 처리함. 실무에서는 100개 중 60개 선입고, 40개 후입고가 빈번하므로 부분 입고 미지원에 따른 업무 단절 위험.
  - **판정**: **중간 결함 (P2)**. `received_quantity` 추적 필드 및 부분 입고 정책 정비.

#### 4. 합의 결함 목록 및 조치 계획
1. **[FIX-F-1] `ReceiveGoods` 원자적 CAS 상태 전이 적용**:
   - `UPDATE purchase_orders SET status = 'PROCESSING' WHERE id = ? AND status = 'APPROVED'` 선점 적용.
2. **[FIX-F-2] 3-Way Matching 입고 멱등성 키 도입**:
   - 발주서 ID 기준 중복 입고 방지 (`goods_receipts`에 `po_id` UNIQUE 제약 또는 사전 검사).
3. **[FIX-F-3] 회계 매입 분개 에러 처리 엄격화**:
   - `billing.RecordVendorPayment` 실패 시 입고 실패 처리 및 보상 롤백.
4. **[FIX-F-4] 발주 수량 및 단가 양수(Positive) 검증 강제**:
   - `Quantity <= 0 || UnitPrice < 0` 차단.
5. **[FIX-F-5] 부분 입고 누적 수량 모델링 보강**:
   - 발주 라인별 `received_quantity` 누적 관리.

---

### [Scope G] `internal/db/` (듀얼 스토리지, Shadow 패리티, Returning Fast-Path)
- **검증 결과**: `_ = err` 패턴 0건. `TestLivePhase1LionSQLCompat` ~ `TestLivePhase8LionSQLCompat` 8개 Phase 전체 통과 및 `TestLiveShadowParityPG16VsLionSQL` `total mismatches = 0` 확인.
- **판정**: 양호 (추가 결함 없음).

### [Scope H] `internal/cache/` (Rueidis L1 CSC, Singleflight, Valkey 분산 락)
- **검증 결과**: `_ = err` 패턴 0건. L1 CSC 무효화 및 Singleflight 스탬피드 억제 정상 동작.
- **판정**: 양호 (추가 결함 없음).

### [Scope I] `internal/event/` (NATS JetStream Outbox, DLQ, AutoReplayer)
- **검증 결과**: `consumer.go`와 `dlq.go` 모두 `sync.WaitGroup` 및 `sync.Once`(`stopOnce`)로 고루틴 생명주기 및 종료 멱등성 보장. `_ = err` 패턴 0건.
- **판정**: 양호 (추가 결함 없음).

### [Scope J] `internal/bridge/`, `internal/module/` (Hybrid Bridge, Orchestrator, 모듈 경계)
- **식별된 결함 `[FIX-J-1]` (P1 - 치명적)**:
  - `internal/bridge/bridge.go`의 `NewBridge`가 `cfg.UOW == nil`인 경우에도 `reg.orchestrator = NewOrchestrator(...)`를 생성하고 있었음.
  - 이로 인해 `OrderHandler.CreateOrder`가 `orch != nil`로 판단해 `CreateOrderAtomic`을 호출하면, `o.uow == nil` 분기에서 여신 한도 검증과 재고 예약을 건너뛰고 `o.order.CreateOrder`만 실행하는 우회 경로가 발생(`TestGatewayE2EBackbone`에서 재고 0건 주문이 `201 Created`로 통과하던 원인).
- **조치 완료**: `cfg.UOW != nil`일 때만 `reg.orchestrator`를 초기화하도록 수정 완료. `grove/gateway` 및 `grove/internal/bridge` `-race` 테스트 통과 확인.

### [Scope K] `gateway/` (Hertz API/대시보드 핸들러, 미들웨어, htmx UI)
- **식별된 결함 `[FIX-K-1]` (P2 - UI 상태 불일치)**:
  - `gateway/handler/dashboard.go`의 `ReplayDLQ` 및 `PurgeDLQ`가 DLQ 상태를 변경한 뒤 `dlqCache`/`dlqExpiry`(5초~15초 TTL)를 무효화하지 않아, 직후 호출되는 `fetchDLQRecords`가 이전 `PENDING_RETRY` 캐시를 반환하던 문제(`TestDLQDashboardEndpoints` 실패 원인).
- **조치 완료**: `invalidateDLQCache()` 헬퍼를 추가해 `ReplayDLQ` 및 `PurgeDLQ` 성공 직후 캐시를 즉시 무효화하도록 수정 완료.

### [Scope L] `services/customer/`, `services/hrm/`, `services/auth/` (B2B 여신, 인사/근태, JWT/RBAC)
- **검증 결과**: `_ = err` 패턴 0건. `services/auth/jwt.go`는 `jwt.SigningMethodHS256` 고정 및 `t.Method.(*jwt.SigningMethodHMAC)` 검증으로 `alg: none` 및 키 혼동 공격 차단 확인.
- **판정**: 양호 (추가 결함 없음).

---
