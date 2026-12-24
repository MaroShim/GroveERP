# 국가별 세법·회계 로컬라이제이션 및 대한민국 세무 명세서 (`FISCAL_LOCALIZATION_AND_KOREA_TAX.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **패키지 경로**: `internal/l10n/`, `internal/l10n/kr/`
> - **상태**: 구현 완료 및 검증 통과 (Implemented & Hermetic Verified)
> - **참조 법제**: 대한민국 부가가치세법, 법인세법, 근로기준법, 국민건강보험법, 국민연금법
> - **오픈소스 참고**: Odoo `addons/l10n_kr/` (도메인 규칙 클린룸 참고, LGPL-3.0)

---

## 1. 아키텍처 개요 및 설계 철학

글로벌 ERP 시스템에서 국가별 세법(Tax Law), 법정 계정과목표(Statutory Chart of Accounts), 4대보험 및 원천징수 급여 규정(Payroll Compliance)은 국가마다 판이하게 다릅니다.

GroveERP는 글로벌 ERP 표준인 **국가별-모듈별(Country-First / Regional Package)** 아키텍처를 채택하여, **글로벌 코어 비즈니스 로직의 순수성을 보존하면서도 국가별 세법 컴플라이언스를 무수정으로 결합**합니다.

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
└───────────────────────────┬────────────────────────────┘
                            │ (ISO 국가 코드 동적 주입)
          ┌─────────────────┴─────────────────┐
          ▼                                   ▼
┌────────────────────────┐         ┌────────────────────┐
│   internal/l10n/kr/    │         │  internal/l10n/us/ │
│   [대한민국 패키지]     │         │   [미국 패키지]     │
│  - 사업자등록번호 10자리 │         │  - EIN / SSN 검증  │
│  - 부가가치세법 10%      │         │  - 주별 Sales Tax  │
│  - K-GAAP 표준 계정     │         │  - US GAAP 계정    │
│  - 4대보험/식대 비과세   │         │  - W-2 / FICA / 401k│
└────────────────────────┘         └────────────────────┘
```

### 핵심 설계 원칙
1. **의존성 역전 원칙 (DIP)**:
   - 코어 모듈(`billing`, `payroll`) 내부에는 특정 국가에 종속된 하드코딩(`if country == "KR"`)이 존재하지 않습니다. 코어는 오직 `l10n.TaxEngine`과 `l10n.PayrollRules` 인터페이스에만 의존합니다.
2. **단일 국가 패키지 고응집 (High Cohesion)**:
   - "한국 세법 개정"이나 "4대보험 요율 변경" 발생 시, 분산된 여러 폴더를 수정할 필요 없이 `internal/l10n/kr/` 디렉토리 하나만 수정하면 전사 시스템에 일괄 반영됩니다.
3. **클린룸 구현 (Clean-Room Implementation)**:
   - Odoo의 Python 코드나 XML은 일체 복사하지 않고, 공인된 국세청 세법 산출 공식과 K-GAAP 회계 기준을 토대로 **100% 순수 Go 언어로 백지에서부터 초고속 제로 알로케이션 알고리즘으로 작성**되었습니다.

---

## 2. 코어 지역화 인터페이스 (`internal/l10n/l10n.go`)

### 1) 세무 엔진 인터페이스 (`TaxEngine`)
```go
type TaxType string

const (
    TaxTypeStandard      TaxType = "STANDARD"       // 일반 과세 (10%)
    TaxTypeZero          TaxType = "ZERO_RATE"      // 영세율 (수출)
    TaxTypeExempt        TaxType = "EXEMPT"         // 부가세 면세
    TaxTypeNonDeductible TaxType = "NON_DEDUCTIBLE" // 매입세액 불공제
)

type TaxResult struct {
    TaxType        TaxType `json:"tax_type"`
    BaseAmount     int64   `json:"base_amount"`
    TaxAmount      int64   `json:"tax_amount"`
    TotalAmount    int64   `json:"total_amount"`
    TaxAccountCode string  `json:"tax_account_code"` // e.g. 2550(예수금), 2560(대급금)
    TaxAccountName string  `json:"tax_account_name"`
}

type TaxEngine interface {
    CalculateSalesTax(taxType TaxType, amount int64) (TaxResult, error)
    CalculatePurchaseTax(taxType TaxType, amount int64) (TaxResult, error)
    TaxRate(taxType TaxType) float64
}
```

### 2) 사업자등록번호 검증 인터페이스 (`BusinessNumberValidator`)
```go
type BusinessNumberValidator interface {
    Validate(number string) bool
    Normalize(number string) string
}
```

### 3) 급여 및 법정 공제 인터페이스 (`PayrollRules`)
```go
type PayrollDeductionInput struct {
    BaseSalary         int64 `json:"base_salary"`
    MealAllowance      int64 `json:"meal_allowance"`
    TransportAllowance int64 `json:"transport_allowance"`
    DependentsCount    int   `json:"dependents_count"`
}

type PayrollDeductionResult struct {
    TotalGross          int64 `json:"total_gross"`
    NonTaxableAmount    int64 `json:"non_taxable_amount"`
    TaxableGross        int64 `json:"taxable_gross"`
    NationalPension     int64 `json:"national_pension"`
    HealthInsurance     int64 `json:"health_insurance"`
    LongTermCare        int64 `json:"long_term_care"`
    EmploymentInsurance int64 `json:"employment_insurance"`
    IncomeTax           int64 `json:"income_tax"`
    LocalIncomeTax      int64 `json:"local_income_tax"`
    TotalDeduction      int64 `json:"total_deduction"`
    NetPay              int64 `json:"net_pay"`
}
```

---

## 3. 대한민국 세법 패키지 상세 구현 (`internal/l10n/kr/`)

### 1) 사업자등록번호 10자리 검증기 (`bno.go`)
대한민국 국세청 표준 가중치 `[1, 3, 7, 1, 3, 7, 1, 3, 5]`를 적용한 Modulus 10 체크섬 알고리즘:

$$\text{Sum} = \sum_{i=0}^{7} (D_i \times W_i) + \lfloor \frac{D_8 \times 5}{10} \rfloor + ((D_8 \times 5) \bmod 10)$$

$$\text{Checksum} = (10 - (\text{Sum} \bmod 10)) \bmod 10$$

- **검증 규칙**:
  - `Checksum == D_9` 일치 여부 확인.
  - 단순 0으로만 채워진 번호(`000-00-00000`) 즉시 거부.
  - 하이픈 유무에 상관없이 정규식 컴파일 없이 **0바이트 힙 할당(Zero Allocation)**으로 고속 검증.
- **실증 데이터 검증**:
  - 삼성전자(`124-81-00998`), 카카오(`120-81-47521`), 네이버(`220-81-62517`), 쿠팡(`120-88-00767`), LG전자(`107-86-14075`) 전수 통과.

### 2) 부가가치세(VAT) 10% 엔진 (`tax.go`)
대한민국 부가가치세법 규정에 따른 과세 유형별 자동 분개 라우팅:

| 거래 유형 | 과세 구분 | 부가세율 | 전표 회계 계정 | 회계적 성격 |
|---|---|---|---|---|
| **매출 (Sales)** | 일반과세 (`VAT_10`) | 10% | `2550 부가세예수금` | 유동부채 (국세청 납부 의무) |
| **매출 (Sales)** | 영세율 (`ZERO_RATE`) | 0% | `2550 부가세예수금(영세)` | 세액 0원, 부가세 신고서 매출 반영 |
| **매출/매입** | 면세 (`EXEMPT`) | 0% | 없음 (계정 분개 생략) | 계산서 발행 대상 |
| **매입 (Purchase)**| 일반과세 (`VAT_10`) | 10% | `2560 부가세대급금` | 당좌자산 (매출세액에서 공제 환급) |
| **매입 (Purchase)**| 매입세액불공제 (`NON_DEDUCTIBLE`) | 10% | 없음 (공급가액에 합산) | 비용(접대비) 또는 자산 취득원가 가산 |

- **원 단위 반올림**: `math.Round(amount * 0.10)` 적용으로 국세청 전자세금계산서 공급가액/세액 표기 일치.

### 3) K-GAAP 표준 계정과목표 체계 (`coa.go`)
대한민국 기업회계기준 4자리 표준 코드 매핑:

| 계정 코드 | 계정과목명 | 대분류 | 회계 성격 |
|---|---|---|---|
| **1001** | 현금 | 자산 | 유동/당좌자산 |
| **1002** | 보통예금 | 자산 | 유동/당좌자산 |
| **1080** | 외상매출금 | 자산 | 매출채권 (AR) |
| **1200** | 미수금 | 자산 | 기타채권 |
| **1460** | 상품 | 자산 | 재고자산 |
| **2100** | 외상매입금 | 부채 | 매입채무 (AP) |
| **2180** | 미지급금 | 부채 | 기타채무 |
| **2200** | 예수금 | 부채 | 원천징수 세무 부채 |
| **2550** | 부가세예수금 | 부채 | 매출부가세 부채 |
| **2560** | 부가세대급금 | 자산 | 매입부가세 자산 |
| **3100** | 자본금 | 자본 | 납입자본 |
| **4010** | 상품매출 | 수익 | 주영업 매출 |
| **5010** | 상품매출원가 | 비용 | 매출원가 |
| **8110** | 급여 | 비용 | 판관비 |
| **8130** | 복리후생비 | 비용 | 판관비 |
| **8140** | 여비교통비 | 비용 | 판관비 |

### 4) 급여 및 4대보험 법정 공제 룰 (`payroll.go`)
2026년 대한민국 근로기준법 및 사회보험 요율 완벽 반영:

1. **비과세 소득 한도 (소득세법 제12조)**:
   - **식대 비과세**: 월 200,000원 한도 (초과분은 과세 표준에 합산)
   - **자가운전보조금**: 월 200,000원 한도
   - $\text{TaxableGross} = \text{TotalGross} - \min(\text{Meal}, 200000) - \min(\text{Transport}, 200000)$
2. **4대 사회보험 요율 (근로자 부담분)**:
   - **국민연금**: 과세표준의 4.5% (기준소득월액 하한 39만원 ~ 상한 617만원 적용, 10원 단위 절사)
   - **건강보험**: 과세표준의 3.545% (10원 단위 절사)
   - **노인장기요양보험**: 건강보험료의 12.95% (10원 단위 절사)
   - **고용보험**: 과세표준의 0.9% (10원 단위 절사)
3. **근로소득세 및 지방소득세**:
   - 국세청 근로소득 간이세액표 누진 구간 추정 (월 과세표준 106만원 이하 소득세 면세점).
   - 부양가족 감면: 1인 초과 시 부양가족 1인당 소득세 5% 경감 (최대 30%).
   - 지방소득세: 근로소득세의 10% (10원 단위 절사).
4. **수학적 대차평형 증명 (Mathematical Invariant)**:
   $$\text{TotalGross} \equiv \text{TotalDeduction} + \text{NetPay}$$
   모든 구간에서 1원의 오차도 없이 일치함을 단위 테스트로 보증합니다.

---

## 4. 사용 방법 및 코드 예시

```go
import (
    "grove/internal/l10n"
    _ "grove/internal/l10n/kr" // 대한민국 로컬라이제이션 자동 등록
)

// 1. 사업자등록번호 검증
krProvider, _ := l10n.Get("KR")
isValid := krProvider.BNO().Validate("124-81-00998") // true (삼성전자)

// 2. 매출 부가세 계산
taxRes, _ := krProvider.Tax().CalculateSalesTax(l10n.TaxTypeStandard, 1000000)
// taxRes.BaseAmount == 1000000
// taxRes.TaxAmount == 100000
// taxRes.TaxAccountCode == "2550" (부가세예수금)

// 3. 월 급여 4대보험 및 실수령액 산정
deduction, _ := krProvider.Payroll().CalculateDeductions(l10n.PayrollDeductionInput{
    BaseSalary:         4000000,
    MealAllowance:      200000, // 비과세 20만원 한도 적용
    TransportAllowance: 100000, // 비과세 10만원 적용
    DependentsCount:    1,
})
// deduction.TaxableGross == 4000000
// deduction.NationalPension == 180000
// deduction.HealthInsurance == 141800
// deduction.LongTermCare == 18360
// deduction.EmploymentInsurance == 36000
// TotalGross (4,300,000) == TotalDeduction + NetPay (대차평형 100%)
```

---

## 5. 오픈소스 라이선스 및 준수 사항

- 본 대한민국 로컬라이제이션 패키지는 오픈소스 ERP 선도 프로젝트인 **Odoo Community Edition (`addons/l10n_kr/`, LGPL-3.0)**의 도메인 회계 규칙 및 세법 파라미터를 클린룸(Clean-Room) 방식으로 분석·참고하여 Go 언어로 재구현되었습니다.
- 관련 저작권 및 오픈소스 감사의 글은 프로젝트 루트의 [`NOTICE`](../NOTICE) 파일에 명시되어 있습니다.
