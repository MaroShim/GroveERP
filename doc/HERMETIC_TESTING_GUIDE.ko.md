# 0.2ms 밀폐형 테스트(Hermetic Testing) 가이드 (`HERMETIC_TESTING_GUIDE.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **모듈 경로**: `internal/hermetic/`, `cmd/grove/test.go`
> - **상태**: 구현 표준 가이드 (Architecture Standard)
> - **참조 규칙**: Rule 16 (자동 검증 파이프라인), Rule 17 (결정론적 무박편 테스트), Invariant 12 (2계층 테스트 피라미드)

---

## 1. 개요 및 설계 철학

전통적인 마이크로서비스 및 ERP 시스템의 엔드-투-엔드(E2E) 테스트는 Docker Compose로 PostgreSQL, MariaDB, Redis, NATS, PocketBase 컨테이너를 띄우고 네트워크 대기 시간을 감내하느라 회당 수십 초에서 수 분이 소요되는 심각한 피드백 지연을 겪습니다.

Grove는 이러한 생산성 저하를 근본적으로 타파하기 위해 **외부 인프라 제로(Zero-Docker), 0.2ms(~180µs) 이내에 13단계 전 비즈니스 생명주기를 완주하는 밀폐형 테스트 하네스(Hermetic Test Harness)**를 구축하였습니다.

1. **도커 없는 완전 격리 순수 메모리 하네스 (Zero-Docker Hermeticity)**:
   - 네트워크 소켓 I/O, 디스크 I/O를 배제하고 메모리 레포지토리와 인메모리 이벤트 버스를 조립하여 테스트를 수행합니다.
2. **초고속 피드백 루프 (~180µs)**:
   - 주문 생성, 재고 잠금, 비대칭 여신 한도 확인, 분식 방지 복식부기 대차평형, 원자적 취소/역분개 보상, DLQ 격리 및 재처리, HRM 인사 및 근태 검증까지 전 과정을 **0.00018초** 만에 완료합니다.
3. **결정론적 무박편성 (Flake-Free Determinism)**:
   - 임의의 `time.Sleep`을 배제하고 동기식 디스패치와 채널 시그널링만으로 100% 재현 가능한 테스트를 보장합니다 (Rule 17).

---

## 2. 13단계 E2E 검증 생명주기 흐름

`internal/hermetic/harness.go`가 실행하는 13단계 테스트 시나리오는 다음과 같습니다:

```mermaid
flowchart TD
    S1["Step 1: 카탈로그 & 재고 등록 (MacBook Pro 10개, 단가 3,890,000)"] --> S2["Step 2: B2B 고객 등록 & 여신 한도 설정 (한도: 50,000,000)"]
    S2 --> S3["Step 3: 실시간 여신 한도 사전 적합성 검증 (7,780,000 요청)"]
    S3 --> S4["Step 4: 주문 원자적 생성 및 재고 예약 (수량: 2개, 가용: 8개)"]
    S4 --> S5["Step 5: 주문 이행 출고 및 복식부기 전표 자동 기표 (Dr. 1100 / Cr. 4001)"]
    S5 --> S6["Step 6: 계정과목표 잔액 및 엄격한 대차평형 검증 (ΣDebit = ΣCredit)"]
    S6 --> S7["Step 7: 고객 외상매출금(AR) 입금 처리 및 잔액 감소 (5,000,000 상환)"]
    S7 --> S8["Step 8: 공급사 외상매입금(AP) 대금 지급 및 전표 생성"]
    S8 --> S9["Step 9: 임직원 경비 청구 및 재무팀 승인 자동 분개 (6001 여비교통비)"]
    S9 --> S10["Step 10: HRM 조직도 부서 등록 및 인사 마스터 입사 처리"]
    S10 --> S11["Step 11: 일일 근태 및 출퇴근 타임스탬프 원자적 기록"]
    S11 --> S12["Step 12: 원자적 취소/역분개 트랜잭션 검증 (주문 취소 및 재고 100% 환출)"]
    S12 --> S13["Step 13: 3계층 DLQ 오류 격리 및 자동 재시도 복구(AutoReplayer) 검증"]
```

---

## 3. 밀폐형 하네스 핵심 구현 (`internal/hermetic/harness.go`)

### 3.1. 모의 레포지토리 및 브릿지 합성 (Mock Synthesis)
하네스는 `db.RepositoryRegistry` 및 `bridge.BridgeRegistry` 인터페이스를 인메모리 맵 기반 구현체로 조립합니다.

```go
type Harness struct {
    Bridge  *mockBridgeRegistry
    Repo    *mockRepoRegistry
    DLQ     event.DLQManager
    Logger  *zap.Logger
}

func NewHarness() *Harness {
    repo := newMockRepoRegistry()
    bridgeReg := newMockBridgeRegistry(repo)
    return &Harness{
        Bridge: bridgeReg,
        Repo:   repo,
        DLQ:    event.NewMemoryDLQManager(),
        Logger: zap.NewNop(),
    }
}
```

### 3.2. 실행 시간 및 단계별 Assertion
각 단계는 엄격한 불변식을 검증하고 마이크로초 단위의 실행 시간을 측정합니다:

```go
func (h *Harness) RunAll(ctx context.Context) (*Report, error) {
    start := time.Now()
    
    // Step 1 ~ Step 13 순차 실행 및 Invariant 검증
    // ...
    
    elapsed := time.Since(start)
    return &Report{
        TotalSteps: 13,
        PassedSteps: 13,
        Duration: elapsed,
    }, nil
}
```

---

## 4. 밀폐형 테스트 실행 방법

### 4.1. Grove CLI를 통한 실행
```bash
# 밀폐형 하네스 전용 실행
./bin/grove test --hermetic
```

**실행 출력 예시**:
```text
=== GROVE HERMETIC IN-MEMORY E2E HARNESS ===
[Step 1/13] Product & Initial Stock Registration ... PASS (12.4µs)
[Step 2/13] Customer Onboarding & Credit Limit ... PASS (8.1µs)
[Step 3/13] Credit Limit Verification (Under Limit) ... PASS (5.2µs)
[Step 4/13] Order Placement & Stock Lock ... PASS (18.6µs)
[Step 5/13] Order Fulfillment & Journal Posting ... PASS (24.1µs)
[Step 6/13] Chart of Accounts & Balance Invariant ... PASS (7.3µs)
[Step 7/13] Payment Receipt & AR Balance Reduction ... PASS (14.2µs)
[Step 8/13] Vendor Payment & AP Posting ... PASS (11.5µs)
[Step 9/13] Expense Claim Submission & Approval ... PASS (19.8µs)
[Step 10/13] HRM Departments & Employee Onboarding ... PASS (16.2µs)
[Step 11/13] Attendance Tracking & Check-In/Out ... PASS (10.9µs)
[Step 12/13] Distributed Saga Cancellation ... PASS (15.7µs)
[Step 13/13] DLQ Trapping & AutoReplay Recovery ... PASS (16.7µs)
------------------------------------------------------------------
[RESULT] 13/13 Steps PASSED in 180.7µs (0.000181s)
```

### 4.2. Go 표준 테스트 프레임워크와의 결합 (`cmd/grove/test_test.go`)
CI/CD 파이프라인(`go test -v -race ./...`) 내에서도 밀폐형 테스트가 자동으로 동작하도록 표준 Go 테스트로 래핑되어 있습니다:

```go
func TestHermeticHarness(t *testing.T) {
    h := hermetic.NewHarness()
    report, err := h.RunAll(context.Background())
    if err != nil {
        t.Fatalf("hermetic test failed: %v", err)
    }
    if report.PassedSteps != 13 {
        t.Fatalf("expected 13 steps passed, got %d", report.PassedSteps)
    }
    if report.Duration > 50*time.Millisecond {
        t.Fatalf("test was too slow: %v", report.Duration)
    }
}
```

---

## 5. 지속적 통합(CI) 및 3단계 파이프라인 적용 규칙

Grove의 모든 코드 커밋은 다음 3단계 파이프라인(Rule 16)을 무조건 통과해야 합니다:
1. **컴파일 검증**: `go build -buildvcs=false -o bin/grove ./cmd/grove`
2. **초고속 밀폐형 검증**: `./bin/grove test --hermetic` (< 1ms)
3. **전체 패키지 레이스 검증**: `go test -v -race ./...` (0 data races)
