# 미국(US) 연방 기준 세무·회계 로컬라이제이션 패키지 아키텍처 계획서 (`GROVE_L10N_US_PLAN.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **위치**: `notes/GROVE_L10N_US_PLAN.ko.md`
> - **상태**: 계획 수립 및 구현 착수 (In Progress)
> - **대상 패키지**: `internal/l10n/us/`
> - **참조 표준**: 미국 국세청(IRS) 연방 세법, FICA(Social Security & Medicare), US-GAAP 표준 계정과목 체계
> - **엔지니어링 원칙**: Radical KISS, 100% Hermetic Test Pass, Zero External Dependencies, Clean-Room Go

---

## 1. 추진 배경 및 목표

1. **글로벌 다국가 아키텍처 실증 (Proof of Architecture)**:
   - 한국(`kr`) 패키지에 이어 미국(`us`) 패키지를 추가함으로써, GroveERP의 `internal/l10n` 코어 인터페이스가 특정 국가에 하드코딩되지 않고 동적으로 탈부착되는 진정한 글로벌 다국가 아키텍처임을 증명합니다.
2. **미국 연방 기준 컴플라이언스 클린룸 구현**:
   - **EIN (Employer Identification Number)**: IRS 공식 캠퍼스 프리픽스 기반 9자리 사업자등록번호 유효성 검증기.
   - **Sales Tax Engine**: 미국 연방/주 대표 Sales Tax 모델링 (표준 6.25% ~ 7%, 리셀러 면세 0%, 필수재 면세).
   - **US-GAAP 4자리 표준 계정과목**: 1000대 자산, 2000대 부채, 3000대 자본, 4000대 수익, 5000대 매출원가, 6000대 판관비.
   - **FICA & 연방 소득세 급여 공제**: Social Security (6.2%) + Medicare (1.45%) = 7.65% FICA 및 연방 소득세 산출, 대차평형 보증.
3. **제로 알로케이션 & 밀폐형 검증**:
   - 외부 네트워크나 의존성 없이 메모리 상에서 마이크로초 단위로 실행되는 순수 Go 알고리즘으로 작성.

---

## 2. 세부 컴포넌트 설계

### 2.1 IRS EIN 유효성 검증기 (`internal/l10n/us/ein.go`)
- **형식**: 9자리 숫자 (`XX-XXXXXXX` 또는 `XXXXXXXXX`)
- **IRS 정식 캠퍼스 접두사(Prefix) 화이트리스트 검증**:
  - Andover (10, 12), Atlanta (60, 67), Austin (72, 76), Brookhaven (01, 02, 03, 04, 05, 06, 11, 13, 14, 16, 21, 22, 23, 25, 34, 51, 52, 54, 55, 56, 57, 58, 59, 65), Cincinnati (30, 32, 35, 36, 37, 38, 61), Fresno (15, 24), Kansas City (40, 44), Memphis (94, 95), Ogden (80, 90), Philadelphia (33, 39, 41, 42, 43, 48, 62, 63, 64, 66, 68, 71, 73, 74, 75, 77, 89, 91, 92, 93, 98, 99), Internet/Online (20, 26, 27, 45, 46, 47, 81, 82, 83, 84, 85, 86, 87, 88), SBA (31).
- **예외 차단**: 9자리가 아니거나, 모두 0인 경우(`00-0000000`), 유효하지 않은 프리픽스 즉시 거절.
- **정규화**: `XX-XXXXXXX` 표준 형식 반환.

### 2.2 Sales Tax 엔진 (`internal/l10n/us/tax.go`)
- **세율 모델**:
  - `TaxTypeStandard`: 표준 매출세율 (Benchmark 6.25% / 0.0625)
  - `TaxTypeZero`: 리셀러 재판매 인증(Resale Certificate) 및 주간 거래(Interstate) 영세율 (0%)
  - `TaxTypeExempt`: 비과세 필수 소비재/의료품 (0%)
  - `TaxTypeNonDeductible`: 매입 사용세 (Use Tax, 6.25%)
- **분개 계정 라우팅**:
  - 매출세 예수금: `2200 Sales Tax Payable`
  - 매입 사용세/선급세: `1350 Prepaid Tax`

### 2.3 US-GAAP 표준 계정과목 마스터 (`internal/l10n/us/coa.go`)
- 4자리 표준 US GAAP 계정 체계:
  - 1000 Cash and Cash Equivalents (ASSET)
  - 1100 Accounts Receivable (ASSET)
  - 1200 Inventory (ASSET)
  - 1300 Prepaid Expenses (ASSET)
  - 1500 Property, Plant and Equipment (ASSET)
  - 2000 Accounts Payable (LIABILITY)
  - 2100 Accrued Liabilities (LIABILITY)
  - 2200 Sales Tax Payable (LIABILITY)
  - 2300 Payroll Liabilities (LIABILITY)
  - 3000 Common Stock (EQUITY)
  - 3100 Retained Earnings (EQUITY)
  - 4000 Sales Revenue (REVENUE)
  - 4100 Service Revenue (REVENUE)
  - 5000 Cost of Goods Sold (EXPENSE)
  - 6000 Salaries and Wages Expense (EXPENSE)
  - 6100 Rent Expense (EXPENSE)
  - 6200 Depreciation Expense (EXPENSE)
  - 6300 Office Supplies Expense (EXPENSE)

### 2.4 FICA & 연방 소득세 급여 규칙 (`internal/l10n/us/payroll.go`)
- **IRS 세액 공제 산식**:
  - Social Security Tax: 6.2% (`national_pension` 필드 매핑)
  - Medicare Tax: 1.45% (`health_insurance` 필드 매핑)
  - LongTermCare: 0% (연방 미적용)
  - EmploymentInsurance: 0% (FUTA는 사업주 전액 부담)
  - Federal Income Tax: 간이 누진 공제 (10% ~ 22% 벤치마크)
  - State Income Tax: 주 소득세 (3% ~ 5% 벤치마크)
- **대차평형 무결성**:
  - `TotalGross == TotalDeduction + NetPay` 100% 보증.

### 2.5 프로바이더 자동 등록 (`internal/l10n/us/provider.go`)
- `init()` 블록에서 `l10n.Register(&USProvider{})` 수행.
- `l10n.Get("US")` 호출 시 인스턴스 0ms 룩업.

---

## 3. 검증 계획 (3-Stage Verification Pipeline)

1. **단위 테스트 (`internal/l10n/us/*_test.go`)**:
   - 구글(Google LLC: `77-0493581`), 애플(Apple Inc: `94-2404110`), 마이크로소프트(Microsoft: `91-1144442`), 아마존(Amazon: `91-1646860`) 등 실제 기업 EIN 검증.
   - 비정상 EIN 및 all-zeros 거부 테스트.
   - Sales Tax 계산 및 분개 계정 코드 검증.
   - 급여 공제 대차평형 산식 검증.
2. **글로벌 레지스트리 통합 테스트**:
   - `l10n.Get("KR")`과 `l10n.Get("US")`가 동시에 정상 동작함을 검증.
3. **파이프라인 통과 및 커밋**:
   - `go build` ➔ `grove test --hermetic && go test -v -race ./...` ➔ Conventional Commit.
