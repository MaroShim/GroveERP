# 멀티콜 단일 바이너리 패턴 (Multi-call Binary Pattern)

> 프로젝트 모토: Grow services together  
> 핵심 설계 철학: Develop as a Monolith, Deploy as Microservices

---

## 1. 개요 및 배경

마이크로서비스 아키텍처(MSA)를 도입할 때 대다수의 엔지니어링 팀은 서비스마다 별도의 `go.mod`와 개별 `main.go` 진입점을 만들고, 서비스 단위로 바이너리를 각각 컴파일(`cmd/order`, `cmd/inventory`, `cmd/billing` 등)하는 방식을 선택합니다.

그러나 Grove 프로젝트는 이전 세대(`reference/MS2-byte`)에서 개별 바이너리 분리 방식을 직접 시도하며 수많은 시행착오를 겪었고, 그 결과 **"단일 모노레포 + 단일 go.mod + 멀티콜 단일 바이너리(Single Multi-call Binary)"** 구조가 마이크로서비스의 장점과 모놀리스의 생산성을 동시에 확보하는 최적의 해법임을 입증하였습니다.

---

## 2. 과거의 시행착오: 다중 바이너리 분리 방식의 한계

과거 `reference/MS2-byte/cmd/`에는 다음과 같이 개별 바이너리들이 분리되어 있었습니다:

```text
reference/MS2-byte/cmd/
├── billing/main.go     # 결제 서비스 전용 바이너리 빌드 진입점
├── gateway/main.go     # 게이트웨이 전용 바이너리 빌드 진입점
├── profile/main.go     # 프로필 서비스 전용 바이너리 빌드 진입점
├── worker/main.go      # 비동기 백그라운드 워커 전용 바이너리 진입점
└── ms2/main.go         # 통합 모놀리스 바이너리 진입점
```

이 구조는 이론적으로는 완벽한 격리처럼 보였으나, 실무 환경에서 다음과 같은 극심한 운영 마찰(Operational Friction)을 유발했습니다:

### 1) CI/CD 빌드 파이프라인의 복잡도 N배 폭증
- 서비스가 늘어날 때마다 Dockerfile, 빌드 스크립트, CI 매트릭스가 N배로 늘어납니다.
- 공통 유틸리티 코드 한 줄을 수정해도 N개의 도커 이미지를 다시 빌드하고 레지스트리에 푸시해야 했습니다.

### 2) 서비스 간 버전 불일치 (Version Drift) 위험
- "주문 서비스는 v1.2 프로토콜인데, 배포된 결제 서비스는 v1.0이라 직렬화 불일치 에러 발생"과 같은 분산 시스템 고유의 버전 파편화 위험이 상존했습니다.

### 3) 로컬 개발 생산성 급락 (Developer Ergonomics)
- 간단한 E2E 흐름 하나를 디버깅하려 해도 4~5개의 터미널 창을 열고 각 바이너리를 일일이 빌드하여 포트별로 띄워야 했습니다.
- IDE 브레이크포인트 디버깅 시 프로세스를 여러 개 어태치(Attach)해야 하므로 개발 몰입감이 크게 저하되었습니다.

---

## 3. 멀티콜 단일 바이너리(Multi-call Binary) 패턴이란?

멀티콜 바이너리 패턴은 리눅스 생태계의 **BusyBox**, HashiCorp의 **Vault/Consul/Nomad**, 쿠버네티스의 **Hyperkube**, 그리고 **Git** CLI에서 널리 검증된 아키텍처 패턴입니다.

하나의 실행 파일(`bin/grove`) 안에 전체 시스템의 도메인 로직, RPC 서버, API 게이트웨이, 데이터베이스 마이그레이션 도구, CLI 유틸리티를 모두 정적으로 컴파일(Static Linking)해 두고, **실행 시 전달되는 인자(Arguments) 또는 플래그에 따라 완전히 다른 프로세스 데몬으로 분기**하여 동작합니다.

```text
                                +--> grove run --mode=monolith               (통합 게이트웨이 + 전체 도메인 0ms 메모리 구동)
                                |
                                +--> grove run --mode=microservice --service=order     (독립 주문 RPC 데몬 :8883)
                                |
[단일 바이너리: bin/grove] ---->+--> grove run --mode=microservice --service=inventory (독립 재고 RPC 데몬 :8882)
                                |
                                +--> grove db migrate                        (내장 goose DDL 스키마 마이그레이터)
                                |
                                +--> grove dev seed                          (원클릭 데모 데이터 멱등 주입기)
                                |
                                +--> grove doctor                            (Rule 28 환경 자가진단기)
```

---

## 4. 다중 바이너리 분리 vs 멀티콜 단일 바이너리 비교

| 평가 항목 | 마이크로서비스별 다중 바이너리 분리 | **Grove의 멀티콜 단일 바이너리 패턴** |
|---|---|---|
| **최종 빌드 산출물** | 서비스별 N개의 실행 파일 및 N개 이미지 | **단 하나의 바이너리(`bin/grove`) 및 단일 Alpine 이미지** |
| **로컬 개발 환경 (DX)** | N개 터미널에서 각각 프로세스 구동 및 중지 | `grove run --mode=monolith` **원클릭 구동 (0ms)** |
| **버전 일관성 (SSOT)** | 서비스 간 커밋 버전 불일치 위험 상존 | **모든 서비스가 단일 Git 커밋의 Protobuf 계약을 100% 공유** |
| **CI/CD 빌드 시간** | 서비스마다 개별 빌드 반복 (수십 분 소요) | **단 1회의 `go build`로 전체 컴포넌트 완성 (< 15초)** |
| **프로덕션 배포 유연성** | 각 서비스 전용 이미지를 매핑하여 배포 | 컨테이너 실행 인자(`args`)만 변경하여 **자유자재로 쪼개어 배포** |
| **코드 공유 및 리팩토링** | `replace` 지옥, 모듈 버전 관리 고통 | 단일 `go.mod` 모노레포로 패키지 간 자유로운 의존성 역전(DIP) |

---

## 5. Grove에서의 구체적 구현 메커니즘

### 1) 진입점 단일화 (`cmd/grove/main.go`)
모든 CLI 서브커맨드와 장기 실행(Long-running) 마이크로서비스 데몬은 단 하나의 `main()` 함수에서 디스패치됩니다:

```go
func main() {
    switch os.Args[1] {
    case "run":
        handleRunCli(os.Args[2:])
    case "db":
        handleDBCli(os.Args[2:])
    case "dev":
        handleDevCli(os.Args[2:])
    case "doctor":
        handleDoctorCli(os.Args[2:])
    case "new":
        handleNewCli(os.Args[2:])
    case "deploy":
        handleDeployCli(os.Args[2:])
    }
}
```

### 2) 하이브리드 브릿지 패턴을 통한 무수정 런타임 전환 (`internal/bridge`)
비즈니스 로직은 자신이 모놀리스 안에서 도는지, 독립 RPC 서버로 분리되어 도는지 전혀 알 필요가 없습니다:

```go
// 모놀리스 모드: 일반 Go 구조체 포인터 주입 (0ms 메모리 호출)
b, _ := bridge.NewBridge(bridge.Config{
    Mode:           "monolith",
    LocalProduct:   productSvc,
    LocalInventory: inventorySvc,
    LocalOrder:     orderSvc,
    LocalBilling:   billingSvc,
})

// 마이크로서비스 모드: Kitex Netpoll RPC 원격 클라이언트 주입 (분산 네트워크 호출)
b, _ := bridge.NewBridge(bridge.Config{
    Mode:          "microservice",
    ProductAddr:   "127.0.0.1:8881",
    InventoryAddr: "127.0.0.1:8882",
    OrderAddr:     "127.0.0.1:8883",
    BillingAddr:   "127.0.0.1:8884",
})
```

### 3) 프로덕션 배포 최적화 (단일 Dockerfile & Nomad/K8s 배포)
도커 이미지는 단 하나(`grove:latest`)만 생성하며, 오케스트레이터(Nomad, Kubernetes)의 Task Spec에서 실행 인자만 다르게 주입합니다:

```hcl
# Nomad Job Spec 예시: 동일한 바이너리로 분산 마이크로서비스 기동
task "gateway" {
  driver = "docker"
  config {
    image = "grove:latest"
    args  = ["run", "--mode=microservice", "--service=gateway"]
  }
}

task "order-service" {
  driver = "docker"
  config {
    image = "grove:latest"
    args  = ["run", "--mode=microservice", "--service=order"]
  }
}

task "inventory-service" {
  driver = "docker"
  config {
    image = "grove:latest"
    args  = ["run", "--mode=microservice", "--service=inventory"]
  }
}
```

---

## 6. 결론

멀티콜 단일 바이너리 패턴은 **"개발할 때는 모놀리스의 극단적인 생산성을 취하고, 배포할 때는 마이크로서비스의 독립적인 확장성을 취한다"**는 Grove의 핵심 모토를 기술적으로 지탱하는 가장 견고한 초석입니다.

이 패턴을 통해 모듈 분리로 인한 의존성 지옥, 배포 파편화, 로컬 디버깅 피로감을 원천 차단하면서도, 언제든지 비즈니스 요구에 맞춰 특정 서비스를 수평 확장(Scale-out)할 수 있는 완벽한 유연성을 달성하였습니다.
