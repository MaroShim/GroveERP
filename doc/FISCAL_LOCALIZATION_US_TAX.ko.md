# 미국(US) 연방 세법·회계 로컬라이제이션 명세서 (`FISCAL_LOCALIZATION_US_TAX.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **패키지 경로**: `internal/l10n/us/`
> - **상태**: 구현 완료 및 검증 통과 (Implemented & Hermetic Verified)
> - **참조 법제**: 미국 국세청(IRS) Internal Revenue Code (IRC), FICA (Social Security & Medicare), US-GAAP 회계기준
> - **엔지니어링 원칙**: Radical KISS, 100% Hermetic Test Pass, Zero External Dependencies, Clean-Room Go

---

## 1. 아키텍처 개요 및 설계 철학

글로벌 ERP에서 미국(US) 시장은 부가가치세(VAT)가 아닌 **매출 및 사용세(Sales & Use Tax)** 체계를 따르며, 기업 식별자로 **IRS EIN(Employer Identification Number)**을 사용하고, 회계는 **US-GAAP(Generally Accepted Accounting Principles)** 표준을 준수합니다.

GroveERP는 대한민국(`internal/l10n/kr/`)에 이어 **미국 연방 패키지(`internal/l10n/us/`)**를 클린룸 방식으로 구현하여, 코어 모듈(`billing`, `payroll`, `customer`)의 수정 없이 `internal/l10n.Get("US")`를 통해 동적으로 미국 규정을 로드합니다.

```
┌────────────────────────────────────────────────────────┐
│            GroveERP Core Services (글로벌 공통)           │
│    services/billing   services/customer   services/payroll  │
└───────────────────────────┬────────────────────────────┘
                            │ (DIP 인터페이스 호출)
                            ▼
┌────────────────────────────────────────────────────────┐
│               internal/l10n/ (코어 전략 계약)            │
│  - TaxEngine              - BusinessNumberValidator    │
│  - ChartOfAccountsProvider- PayrollRules               │
└─────────────┬───────────────────────────┬──────────────┘
              │                           │
              ▼                           ▼
┌────────────────────────┐  ┌────────────────────────┐
│   internal/l10n/kr/    │  │   internal/l10n/us/    │
│   [대한민국 패키지]     │  │     [미국 패키지]       │
│  - 사업자등록번호 10자리 │  │  - IRS EIN 9자리      │
│  - 부가가치세법 10%      │  │  - Sales & Use Tax     │
│  - K-GAAP 표준 계정     │  │  - US-GAAP 4자리 계정   │
│  - 4대보험/식대 비과세   │  │  - FICA 7.65% / FIT    │
└────────────────────────┘  └────────────────────────┘
```

---

## 2. 미국 세법 패키지 세부 구현 (`internal/l10n/us/`)

### 1) IRS 공식 EIN 유효성 검증기 (`internal/l10n/us/ein.go`)
- **형식**: 9자리 숫자 (`XX-XXXXXXX`)
- **IRS 정식 캠퍼스 접두사(Prefix) 화이트리스트 기반 O(1) 검증**:
  - Brookhaven: `01`~`06`, `11`, `13`, `14`, `16`, `21`~`23`, `25`, `34`, `51`~`59`, `65`
  - Andover: `10`, `12`
  - Fresno: `15`, `24`
  - Internet / Online 신청: `20`, `26`, `27`, `45`~`47`, `81`~`88`
  - Cincinnati: `30`, `32`, `35`~`38`, `61`
  - SBA (Small Business Administration): `31`
  - Philadelphia: `33`, `39`, `41`~`43`, `48`, `62`~`64`, `66`, `68`, `71`, `73`~`75`, `77`, `89`, `91`~`93`, `98`, `99`
  - Kansas City: `40`, `44`
  - Atlanta: `60`, `67`
  - Austin: `72`, `76`
  - Ogden: `80`, `90`
  - Memphis: `94`, `95`
- **검증 규칙**:
  - 길이가 9자리가 아니거나 모두 0인 경우(`00-0000000`) 즉시 거부.
  - 미배정 접두사(`00`, `07`~`09`, `17`~`19`, `70`, `78`, `79` 등) 즉시 거부.
  - Fortune 500 기업 실 데이터(Google, Apple, Microsoft, Amazon, IBM, Tesla, Meta) 100% PASS 검증.

### 2) 미국 Sales & Use Tax 엔진 (`internal/l10n/us/tax.go`)
- **세율 모델**:
  - `TaxTypeStandard`: 표준 매출세율 (Benchmark 6.25% / 0.0625).
  - `TaxTypeZero`: 리셀러 재판매 인증(Resale Certificate) 및 주간 거래(Interstate Commerce) 영세율 (0%).
  - `TaxTypeExempt`: 비과세 필수재 (의료, 식품, 0%).
  - `TaxTypeNonDeductible`: 타 주 구매 물품에 대한 자체 소비 사용세(Use Tax, 6.25%).
- **회계 분개 라우팅**:
  - 매출세 예수금: `2200 Sales Tax Payable` (부채).
  - 매입 사용세/선급세: `1350 Prepaid Sales & Use Tax` (자산).

### 3) US-GAAP 표준 4자리 계정과목 마스터 (`internal/l10n/us/coa.go`)
- **자산 (1000s Asset)**:
  - `1000`: Cash and Cash Equivalents
  - `1100`: Accounts Receivable (AR)
  - `1200`: Merchandise Inventory
  - `1300`: Prepaid Expenses
  - `1350`: Prepaid Sales & Use Tax
  - `1500`: Property, Plant & Equipment (PPE)
- **부채 (2000s Liability)**:
  - `2000`: Accounts Payable (AP)
  - `2100`: Accrued Expenses
  - `2200`: Sales Tax Payable
  - `2300`: Payroll Liabilities (FICA & Withholding)
- **자본 (3000s Equity)**:
  - `3000`: Common Stock
  - `3100`: Additional Paid-In Capital (APIC)
  - `3200`: Retained Earnings
- **수익 (4000s Revenue)**:
  - `4000`: Product Sales Revenue
  - `4100`: Service & Consulting Revenue
- **비용 (5000s & 6000s Expenses)**:
  - `5000`: Cost of Goods Sold (COGS)
  - `6000`: Salaries and Wages
  - `6100`: Payroll Taxes (Employer FICA)
  - `6200`: Employee Benefits & 401(k)
  - `6300`: Rent & Facilities Expense
  - `6400`: Depreciation & Amortization
  - `6500`: Office Supplies & IT Subscriptions
  - `6600`: Professional & Legal Fees

### 4) FICA & 연방 소득세 급여 규정 (`internal/l10n/us/payroll.go`)
- **연방 급여 공제 산식**:
  - **FICA Social Security (OASDI)**: 과세 급여의 6.2% (`national_pension` 매핑).
  - **FICA Medicare (HI)**: 과세 급여의 1.45% (`health_insurance` 매핑).
  - **Pre-Tax 공제 한도**: IRS Section 132(f) 통근 혜택(월 $315 한도) 및 Section 125 식대 혜택(월 $250 한도).
  - **Federal Income Tax (FIT)**: IRS Pub 15-T 월할 Percentage Method 누진 과세 (10% ~ 24%) 및 부양가족 공제(1인 초과 시 $166/월 공제).
  - **State Income Tax (SIT)**: 4.5% 기준 벤치마크 적용.
- **대차평형 무결성**:
  $$\text{TotalGross} = \text{TotalDeduction} + \text{NetPay}$$
  반올림 오차 없이 100% 평형 보증.

---

## 3. 사용 코드 예시

```go
package main

import (
    "fmt"
    "grove/internal/l10n"
    _ "grove/internal/l10n/us" // US 프로바이더 자동 등록
)

func main() {
    // 1. 미국 로컬라이제이션 프로바이더 룩업
    p, ok := l10n.Get("US")
    if !ok {
        panic("US localization not registered")
    }

    // 2. EIN 유효성 검증 (Google LLC EIN: 77-0493581)
    isValid := p.BNO().Validate("77-0493581")
    fmt.Println("Google EIN Valid:", isValid) // true

    // 3. Sales Tax 계산
    taxRes, _ := p.Tax().CalculateSalesTax(l10n.TaxTypeStandard, 10000)
    fmt.Printf("Tax: $%d, Account: %s (%s)\n", 
        taxRes.TaxAmount, taxRes.TaxAccountCode, taxRes.TaxAccountName)
    // Tax: $625, Account: 2200 (Sales Tax Payable)

    // 4. 급여 공제 산출
    payrollRes, _ := p.Payroll().CalculateDeductions(l10n.PayrollDeductionInput{
        BaseSalary:         6000,
        MealAllowance:      300,
        TransportAllowance: 400,
        DependentsCount:    1,
    })
    fmt.Printf("Gross: $%d, FICA(SS): $%d, FICA(Med): $%d, NetPay: $%d\n",
        payrollRes.TotalGross, payrollRes.NationalPension, payrollRes.HealthInsurance, payrollRes.NetPay)
}
```
