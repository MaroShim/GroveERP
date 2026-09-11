# Grove Production-Ready Architecture Skeletons

> Live Production & Maintenance Guidelines for Grove Platform
> Purpose: Establish non-negotiable architectural skeletons from Day 1 to eliminate technical debt in production.

---

## 1. Overview

마이크로서비스와 ERP 시스템은 런칭 후 운영 단계에서 가장 많은 유지보수 비용이 발생합니다. 본 문서는 PoC 단계에서부터 코드 레벨에 반드시 심어두어야 할 **6대 프로덕션 뼈대(Architecture Skeletons)**의 표준 규격과 Go 구현체 템플릿을 정의합니다.

---

## 2. The 6 Production Skeletons

### Skeleton 1. Unified Domain Error Contract (표준 에러 규격)

#### 1.1 배경 및 목적
- 서비스 간 에러 표현 불일치(평문 string, gRPC status, 무작위 HTTP 500)를 차단.
- 프론트엔드/클라이언트가 에러 원인을 명확히 파악할 수 있는 일관된 JSON 스키마 보장.

#### 1.2 Go 구조체 및 표준 에러 모델
```go
// internal/errors/errors.go
package errors

import "fmt"

type ErrorCode string

const (
    ErrInvalidInput        ErrorCode = "INVALID_INPUT"
    ErrUnauthorized        ErrorCode = "UNAUTHORIZED"
    ErrForbidden           ErrorCode = "FORBIDDEN"
    ErrNotFound            ErrorCode = "NOT_FOUND"
    ErrConflict            ErrorCode = "CONFLICT"
    ErrInventoryShortage   ErrorCode = "INVENTORY_SHORTAGE"
    ErrOrderAlreadyPaid    ErrorCode = "ORDER_ALREADY_PAID"
    ErrInternalServer      ErrorCode = "INTERNAL_SERVER_ERROR"
)

type AppError struct {
    Code       ErrorCode      `json:"code"`
    Message    string         `json:"message"`
    HTTPStatus int            `json:"-"`
    Details    map[string]any `json:"details,omitempty"`
    Err        error          `json:"-"`
}

func (e *AppError) Error() string {
    if e.Err != nil {
        return fmt.Sprintf("[%s] %s: %v", e.Code, e.Message, e.Err)
    }
    return fmt.Sprintf("[%s] %s", e.Code, e.Message)
}

func New(code ErrorCode, message string, httpStatus int) *AppError {
    return &AppError{
        Code:       code,
        Message:    message,
        HTTPStatus: httpStatus,
    }
}
```

#### 1.3 Hertz Gateway 중앙 에러 변환 미들웨어
```go
// internal/gateway/middleware/error.go
func ErrorHandler() app.HandlerFunc {
    return func(ctx context.Context, c *app.RequestContext) {
        c.Next(ctx)

        if len(c.Errors) > 0 {
            err := c.Errors.Last().Err
            var appErr *errors.AppError
            if errors.As(err, &appErr) {
                c.JSON(appErr.HTTPStatus, appErr)
                return
            }
            // 알 수 없는 런타임 에러는 500 마스킹 후 내부 로깅
            c.JSON(consts.StatusInternalServerError, errors.New(
                errors.ErrInternalServer, 
                "An unexpected server error occurred", 
                500,
            ))
        }
    }
}
```

---

### Skeleton 2. Idempotency Key Handling (멱등성 보장 규격)

#### 2.1 배경 및 목적
- 모바일 네트워크 불안정으로 인한 중복 클릭, NATS At-Least-Once 재배달 시 이중 결제/중복 재고 차감 방지.

#### 2.2 요청 규격 및 처리 흐름
- 모든 CUD(POST/PUT/DELETE) 요청 헤더에 `Idempotency-Key: <UUID>` 필수 수용.
- 처리 순서:
  1. `lock:idempotency:<key>` 키로 Valkey `SETNX` 실행 (TTL 120초).
  2. 이미 존재할 경우 `409 Conflict` 또는 캐시된 이전 결과 반환.
  3. 비즈니스 로직 및 DB 커밋 성공 시 상태를 `COMPLETED`로 변경하고 결과 캐싱.

```go
// internal/resilience/idempotency.go
func CheckIdempotency(ctx context.Context, rClient rueidis.Client, key string) (bool, error) {
    if key == "" {
        return true, nil // 키가 없으면 통과 (선택적)
    }
    cmd := rClient.B().Set().Key("idemp:" + key).Value("PROCESSING").Nx().Ex(120).Build()
    resp := rClient.Do(ctx, cmd)
    if resp.Error() != nil {
        return false, resp.Error() // 락 획득 실패 (이미 처리 중)
    }
    return true, nil
}
```

---

### Skeleton 3. Graceful Shutdown & Health Check (배포 생존 규격)

#### 3.1 배경 및 목적
- Nomad 롤링 배포 시 진행 중인 DB 트랜잭션 및 Kitex RPC 요청이 도중에 유실되지 않도록 보장.
- Consul 서비스 디스커버리가 정확한 생존/준비 상태를 감지하도록 표준 엔드포인트 제공.

#### 3.2 헬스체크 엔드포인트 규격
- `/livez` (Liveness): 프로세스가 살아있는지 검사 (단순 200 OK 반환).
- `/readyz` (Readiness): PostgreSQL/MariaDB 커넥션 풀, Valkey 핑, NATS 연결 상태 확인 후 정상일 때만 200 OK 반환.

#### 3.3 Graceful Shutdown 표준 보일러플레이트
```go
// pkg/bootstrap/shutdown.go
func WaitForShutdown(ctx context.Context, timeout time.Duration, cleanup func(ctx context.Context)) {
    quit := make(chan os.Signal, 1)
    signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
    <-quit

    slog.Info("Shutdown signal received, draining active requests...")
    shutdownCtx, cancel := context.WithTimeout(ctx, timeout)
    defer cancel()

    done := make(chan struct{})
    go func() {
        cleanup(shutdownCtx)
        close(done)
    }()

    select {
    case <-done:
        slog.Info("Clean teardown completed successfully")
    case <-shutdownCtx.Done():
        slog.Warn("Teardown timed out, forcing exit")
    }
}
```

---

### Skeleton 4. Audit Trail Metadata (감사 추적 4대 컬럼)

#### 4.1 배경 및 목적
- ERP 및 엔터프라이즈 시스템의 핵심 요구사항인 데이터 불변 이력 추적 및 책임 소명 보장.
- "누가, 언제 이 레코드를 생성/수정했는가?"에 대한 법적 감사 대응.

#### 4.2 DDL 스키마 규격
모든 비즈니스 테이블(orders, items, inventory, invoices 등)은 아래 4대 컬럼을 반드시 포함해야 합니다.

```sql
-- PostgreSQL 방언
created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
created_by  VARCHAR(64) NOT NULL,
updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
updated_by  VARCHAR(64) NOT NULL

-- MariaDB 방언
created_at  DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
created_by  VARCHAR(64) NOT NULL,
updated_at  DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
updated_by  VARCHAR(64) NOT NULL
```

#### 4.3 Context 기반 자동 주입
- Hertz `AuthMiddleware`가 검증된 JWT Claims에서 `user_id`를 추출하여 `ctx`에 저장.
- Repository 레이어는 `ctx`에서 `user_id`를 꺼내 `created_by` / `updated_by`에 전달.

---

### Skeleton 5. Context Deadline & Timeout Hierarchy (장애 전파 격리)

#### 5.1 배경 및 목적
- 슬로우 쿼리나 외부 네트워크 지연 하나로 커넥션 풀 전체가 고갈되어 시스템 전체가 다운되는 연쇄 장애(Cascading Failure) 차단.

#### 5.2 계층형 타임아웃 규칙
- **Gateway HTTP 요청**: 최대 5.0초
- **내부 Kitex RPC 호출**: 최대 2.0초
- **단일 DB 쿼리 실행**: 최대 1.5초
- **Valkey 캐시/락 획득**: 최대 0.2초

```go
// 도메인 서비스 예시
func (s *OrderService) GetItemWithTimeout(ctx context.Context, itemID int64) (*Item, error) {
    ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
    defer cancel()

    return s.productRpcClient.GetItem(ctx, &GetItemReq{Id: itemID})
}
```

---

### Skeleton 6. 12-Factor Hierarchical Configuration (계층형 환경설정)

#### 6.1 배경 및 목적
- 배포 환경(로컬 Mac, CI, 프로덕션 Nomad)마다 코드를 재컴파일하거나 설정 파일을 복사하지 않고, 환경변수만으로 완전 제어.

#### 6.2 3단계 우선순위
1. **CLI 플래그 (`--db-driver=postgres`)**: 최우선 덮어쓰기
2. **OS 환경변수 (`GROVE_DB_DRIVER=postgres`)**: 컨테이너/Nomad 환경 최적
3. **설정 파일 (`config/grove.yaml`)**: 로컬 개발 편의성
4. **기본값 (Built-in Defaults)**: 설정 누락 시 안전한 폴백

```go
// internal/config/config.go
type Config struct {
    AppMode  string `env:"GROVE_APP_MODE" envDefault:"monolith"`
    DBDriver string `env:"GROVE_DB_DRIVER" envDefault:"postgres"`
    DBUrl    string `env:"GROVE_DB_URL" envDefault:"postgres://postgres:postgres@localhost:5432/grove?sslmode=disable"`
    ValkeyUrl string `env:"GROVE_VALKEY_URL" envDefault:"localhost:6379"`
    NatsUrl  string `env:"GROVE_NATS_URL" envDefault:"nats://localhost:4222"`
}
```

---

## 3. Summary Matrix

| Skeleton | 주요 타겟 컴포넌트 | 책임 규격 | 기대 효과 |
| :--- | :--- | :--- | :--- |
| **1. Domain Error** | Gateway & Kitex RPC | `AppError` + 에러 코드 통일 | 클라이언트 에러 분기 및 장애 원인 추적 단축 |
| **2. Idempotency** | Orders & Billing Service | `Idempotency-Key` + Valkey 락 | 결제/주문 이중 트랜잭션 원천 차단 |
| **3. Graceful Shutdown** | All Services (`main.go`) | SIGTERM 핸들러 + `/readyz` | 무중단 롤링 배포 시 데이터 유실 0화 |
| **4. Audit Trail** | Database Schema (DDL) | 4대 메타데이터 컬럼 | 회계 감사 및 데이터 무단 변경 책임 증명 |
| **5. Context Timeout** | All RPC / DB Calls | 계층형 `context.WithTimeout` | 슬로우 쿼리로 인한 커넥션 고갈 방지 |
| **6. 12-Factor Config** | `internal/config` | Env > File > Default 로더 | Nomad/Docker 무수정 환경 바인딩 |
