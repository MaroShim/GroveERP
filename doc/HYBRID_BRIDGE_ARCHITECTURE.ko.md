# 하이브리드 브릿지 아키텍처 (`HYBRID_BRIDGE_ARCHITECTURE.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **패키지 경로**: `internal/bridge/`
> - **상태**: 구현 완료 (Production & Hermetic Verified)
> - **참조 규칙**: Invariant 0 (모놀리스로 개발하고 마이크로서비스로 배포한다), Invariant 4 (IDL Protobuf SSOT), Invariant 5 (네트워크 격리 및 UDS/shmipc 최적화)

---

## 1. 개요 및 설계 철학

전통적인 소프트웨어 아키텍처는 "모놀리스의 편리한 개발 경험과 0ms 메모리 호출"과 "마이크로서비스의 독립 배포 및 결함 격리" 사이에서 양자택일을 강요받아 왔습니다.

GroveERP는 **하이브리드 브릿지 패턴(Hybrid Bridge Pattern)**을 통해 이 트레이드오프를 원천 해소합니다:

```
[비즈니스 로직 및 핸들러 계층]
               │
        BridgeRegistry (DIP 인터페이스)
         ├── Product()
         ├── Inventory()
         ├── Order()
         ├── Billing()
         ├── Customer()
         ├── HRM()
         ├── Procurement()
         └── Payroll()
               │
      ┌────────┴────────┐
      ▼                 ▼
[Local In-Memory]  [Remote Kitex RPC]
(--mode=monolith)  (--mode=microservice)
  0ms 직접 함수 호출    TCP / UDS / shmipc
  힙 할당 제로 포인터    분산 네트워크 격리
```

### 핵심 불변식
1. **비즈니스 로직 무수정 불변식 (Zero Code Change)**:
   - 게이트웨이 핸들러, Saga 오케스트레이터, 배경 워커는 하부 실행 엔진이 로컬 메모리인지 원격 네트워크인지 전혀 알지 못합니다.
   - 단일 플래그(`--mode=monolith` vs `--mode=microservice`) 하나로 런타임 디스패치가 0ms 메모리 호출 또는 분산 RPC로 전환됩니다.
2. **IDL Protobuf 계약 단일 진실천 (SSOT)**:
   - 모든 브릿지 메서드의 시그니처와 데이터 구조체는 `idl/proto/*.proto`에서 자동 생성된 Kitex/Protobuf 규격을 100% 동일하게 공유합니다.
3. **제로-오버헤드 로컬 디스패치 (0ms)**:
   - 모놀리스 모드에서는 네트워크 직렬화/역직렬화(Serialization/Deserialization) 과정을 완전히 우회하여 Go 함수 호출 오버헤드(~0ns)만 발생합니다.

---

## 2. 브릿지 인터페이스 계층 구조

모든 도메인 모듈은 `internal/bridge/bridge.go`에 정의된 DIP 인터페이스를 구현합니다:

```go
type BridgeRegistry interface {
    Product()     ProductBridge
    Inventory()   InventoryBridge
    Order()       OrderBridge
    Billing()     BillingBridge
    Customer()    CustomerBridge
    HRM()         HRMBridge
    Procurement() ProcurementBridge
    Payroll()     PayrollBridge
    Mode()        string
}
```

각 도메인 브릿지는 Protobuf 계약과 1:1로 일치합니다:

```go
type InventoryBridge interface {
    GetInventory(ctx context.Context, req *inventoryv1.GetInventoryRequest) (*inventoryv1.GetInventoryResponse, error)
    ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error)
    DeductStock(ctx context.Context, req *inventoryv1.DeductStockRequest) (*inventoryv1.DeductStockResponse, error)
    RestoreStock(ctx context.Context, req *inventoryv1.RestoreStockRequest) (*inventoryv1.RestoreStockResponse, error)
    Restock(ctx context.Context, req *inventoryv1.RestockRequest) (*inventoryv1.RestockResponse, error)
    // ...
}
```

---

## 3. 디스패치 엔진 구현 비교

### 1. 로컬 모놀리스 모드 (`localInventoryBridge`)
```go
type localInventoryBridge struct {
    svc inventoryv1.InventoryService
}

func (b *localInventoryBridge) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
    // 0ms 직접 메모리 함수 호출 (네트워크 I/O 및 직렬화 비용 제로)
    return b.svc.ReserveStock(ctx, req)
}
```

### 2. 원격 마이크로서비스 모드 (`remoteInventoryBridge`)
```go
type remoteInventoryBridge struct {
    client inventoryservice.Client
}

func (b *remoteInventoryBridge) ReserveStock(ctx context.Context, req *inventoryv1.ReserveStockRequest) (*inventoryv1.ReserveStockResponse, error) {
    // Bytedance Netpoll I/O 다중화 기반 고성능 RPC 전송
    return b.client.ReserveStock(ctx, req)
}
```

---

## 4. IPC 가속화 및 점진적 폴백 계층

원격 마이크로서비스 모드에서도 GroveERP는 운영체제 환경에 따라 최적의 IPC 전송 계층을 자동 선택합니다:

1. **Linux 프로덕션 (Nomad 클러스터 동일 호스트)**:
   - Bytedance `shmipc-go` 공유 메모리 드라이버를 통해 제로카피(Zero-Copy) 메모리 전송 활성화 (`--enable-shmipc`).
2. **POSIX 개발 환경 (macOS / Linux 로컬 개발)**:
   - Unix Domain Socket (`.sock`) 파일 기반 통신으로 TCP 루프백 네트워크 스택 오버헤드 제거.
3. **분산 네트워크 (이종 호스트 간 호출)**:
   - Kitex Netpoll TCP 파이프라인 + Sonic SIMD 인코딩을 통해 1GbE/10GbE 대역폭 극대화.

---

## 5. 실행 및 전환 방법

### 모놀리스 구동 (로컬 개발, 단일 컨테이너, 디버깅 최적화)
```bash
# 단일 바이너리로 8개 도메인 모듈을 인메모리 0ms 브릿지로 구동
grove run --mode=monolith --port=8080
```

### 마이크로서비스 구동 (Nomad/K8s 분산 클러스터 배포)
```bash
# 1. API 게이트웨이 구동 (모든 호출을 원격 Kitex RPC로 위임)
grove run --mode=microservice --service=gateway --port=8080

# 2. 독립 도메인 서비스 각각 분산 구동
grove run --mode=microservice --service=product --port=8881
grove run --mode=microservice --service=inventory --port=8882
grove run --mode=microservice --service=order --port=8883
grove run --mode=microservice --service=billing --port=8884
grove run --mode=microservice --service=customer --port=8885
grove run --mode=microservice --service=hrm --port=8886
grove run --mode=microservice --service=procurement --port=8887
grove run --mode=microservice --service=payroll --port=8888
```

---

## 6. 결론 및 성능 이점

- **개발 생산성**: 로컬 개발 시 8개 서버를 개별 실행하거나 포트 충돌을 고민할 필요 없이 `grove run --mode=monolith` 1회 실행으로 모든 기능 디버깅 및 브레이크포인트 추적 가능.
- **성능 극대화**: 모놀리스 모드에서는 벤치마크 기준 초당 수만 건의 트랜잭션을 수백 마이크로초(`µs`) 내에 처리.
- **운영 유연성**: 비즈니스 확장으로 특정 모듈(예: `order`나 `inventory`)에 부하가 집중될 경우, 코드 수정 없이 Nomad 잡 스펙(`grove-microservices.nomad.hcl`)만 배포하여 수평 확장(Scale-Out) 완료.
