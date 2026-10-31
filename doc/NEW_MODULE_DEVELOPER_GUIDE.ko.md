# 신규 도메인 모듈 개발 튜토리얼 (`NEW_MODULE_DEVELOPER_GUIDE.ko.md`)

> - **최초 작성일**: 2026-11-01
> - **참조 경로**: `internal/module/module.go`, `services/`, `idl/proto/`
> - **상태**: 구현 표준 가이드 (Architecture Standard)
> - **참조 규칙**: Rule 19 (모듈형 인터페이스 추상화), Invariant 4 (IDL Protobuf SSOT), Invariant 6 (단일 go.mod 모노레포)

---

## 1. 개요 및 모듈 철학

Grove는 **"Develop as a Monolith, Deploy as Microservices" (하이브리드 브릿지 패턴)**을 지향합니다.
모든 새로운 비즈니스 도메인(예: 조달/구매 `procurement`, 제조/생산 `manufacturing`, 자산관리 `asset`)은 독립된 리포지토리가 아닌 단일 루트 `go.mod` 아래 자체 완결형(Self-Contained) 모듈로 개발됩니다.

이 튜토리얼은 가상의 **구매/조달 모듈 (`procurement`)**을 0부터 완성하여 모놀리스 0ms 인메모리 디스패치 및 Kitex Netpoll RPC 마이크로서비스로 동시 구동하는 7단계를 안내합니다.

---

## 2. 모듈 개발 7단계 파이프라인

```mermaid
flowchart TD
    Step1["1. Protobuf IDL 정의 (idl/proto/procurement.proto)"] --> Step2["2. IDL 스텁 생성 (grove idl gen)"]
    Step2 --> Step3["3. goose DDL 마이그레이션 작성"]
    Step3 --> Step4["4. 서비스 도메인 로직 구현 (services/procurement/)"]
    Step4 --> Step5["5. 하이브리드 브릿지 연동 (internal/bridge/)"]
    Step5 --> Step6["6. module.Module 인터페이스 구현 (internal/module/)"]
    Step6 --> Step7["7. 밀폐형 테스트(Hermetic Test) 작성 및 검증"]
```

---

## 3. 단계별 상세 가이드

### 단계 1: Protobuf IDL 정의 (`idl/proto/procurement.proto`)
모든 도메인 모델과 RPC 서비스 계약은 Protobuf로 표준화합니다.

```protobuf
syntax = "proto3";

package procurement.v1;

option go_package = "grove/kitex_gen/procurement/v1;procurementv1";

message PurchaseOrder {
  string id = 1;
  string vendor_id = 2;
  int64 total_amount = 3;
  string status = 4;
}

message CreatePurchaseOrderRequest {
  string vendor_id = 1;
  int64 total_amount = 2;
}

message CreatePurchaseOrderResponse {
  PurchaseOrder order = 1;
}

service ProcurementService {
  rpc CreatePurchaseOrder(CreatePurchaseOrderRequest) returns (CreatePurchaseOrderResponse);
}
```

### 단계 2: IDL 스텁 생성
CLI 명령어로 Kitex Netpoll 스텁을 자동 생성합니다:
```bash
./bin/grove idl gen
```
`grove/kitex_gen/procurement/v1/` 경로에 서버 및 클라이언트 스텁 코드가 생성됩니다.

### 단계 3: goose DDL 마이그레이션 작성
PostgreSQL과 MariaDB 각각에 대해 쌍을 맞춘 증분 마이그레이션을 생성합니다.
- `internal/db/migrations/postgres/00010_procurement.sql`
- `internal/db/migrations/mariadb/00010_procurement.sql`

```sql
-- +goose Up
CREATE TABLE IF NOT EXISTS purchase_orders (
    id VARCHAR(64) PRIMARY KEY,
    vendor_id VARCHAR(64) NOT NULL,
    total_amount BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'DRAFT',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_by VARCHAR(64) NOT NULL DEFAULT 'system',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_by VARCHAR(64) NOT NULL DEFAULT 'system'
);

-- +goose Down
DROP TABLE IF EXISTS purchase_orders;
```

### 단계 4: 서비스 도메인 로직 구현 (`services/procurement/service.go`)
인메모리 및 Kitex RPC 서버 역할을 겸하는 도메인 서비스 구조체를 정의합니다.

```go
package procurement

import (
    "context"
    procurementv1 "grove/kitex_gen/procurement/v1"
    "grove/internal/id"
)

type Service struct{}

func NewService() *Service {
    return &Service{}
}

func (s *Service) CreatePurchaseOrder(ctx context.Context, req *procurementv1.CreatePurchaseOrderRequest) (*procurementv1.CreatePurchaseOrderResponse, error) {
    po := &procurementv1.PurchaseOrder{
        Id:          id.New("po"),
        VendorId:    req.VendorId,
        TotalAmount: req.TotalAmount,
        Status:      "DRAFT",
    }
    // DB 저장 및 비즈니스 로직 수행...
    return &procurementv1.CreatePurchaseOrderResponse{Order: po}, nil
}
```

### 단계 5: 하이브리드 브릿지 연동 (`internal/bridge/`)
`internal/bridge/bridge.go`에 `Procurement()` 접근자를 추가하고, `config.go`에 `LocalProcurement` 또는 원격 RPC 클라이언트를 바인딩합니다.

```go
type BridgeRegistry interface {
    // 기존 도메인들...
    Procurement() procurementv1.ProcurementService
}
```

### 단계 6: `module.Module` 인터페이스 구현
`internal/module/module.go`에 신규 모듈 라이프사이클을 등록합니다:

```go
type procurementModule struct {
    svc *procurement.Service
}

func NewProcurementModule() Module { return &procurementModule{} }

func (m *procurementModule) Name() string        { return "procurement" }
func (m *procurementModule) DefaultPort() string { return "8887" }

func (m *procurementModule) InitLocal(deps Dependencies, cfg *bridge.Config) error {
    m.svc = procurement.NewService()
    cfg.LocalProcurement = m.svc
    return nil
}

func (m *procurementModule) StartWorkers(ctx context.Context, deps Dependencies) (WorkerStopper, error) {
    return func() {}, nil
}

func (m *procurementModule) RunRPCServer(ctx context.Context, deps Dependencies, srvCfg *ipc.ServerTransportResult) error {
    svc := procurement.NewService()
    svr := procurementv1.NewServer(svc, srvCfg.Options...)
    return svr.Run()
}

func (m *procurementModule) RegisterRoutes(h *server.Hertz, b bridge.BridgeRegistry) {
    // REST 엔드포인트 부착 (예: POST /api/procurement/orders)
}

func (m *procurementModule) Permissions() []string {
    return []string{"procurement.order.create", "procurement.order.read"}
}

func (m *procurementModule) Locales() fs.FS {
    return moduleLocales
}
```

그리고 `DefaultRegistry()`에 `NewProcurementModule()`을 한 줄 추가합니다.

### 단계 7: 밀폐형 테스트(Hermetic Test) 작성 및 검증
`internal/hermetic/harness.go`에 새로운 모듈의 검증 단계를 추가하여 180µs의 초고속 테스트 파이프라인에서 함께 회귀 검증되도록 구성합니다.

```bash
# 3단계 검증 파이프라인 수행
go build -buildvcs=false -o bin/grove ./cmd/grove
./bin/grove test --hermetic
go test -v -race ./...
```
모든 테스트가 통과하면 완성입니다.
